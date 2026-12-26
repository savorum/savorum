package v1

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/event"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/storage/sqlite"
	"github.com/savorum/savorum/internal/units"
)

type sseTestHarness struct {
	dbPath       string
	db           *sqlite.DB
	accounts     *sqlite.AccountStore
	libStore     *sqlite.LibraryStore
	integrations *sqlite.IntegrationStore
	recipes      *library.Services
	owner        identity.Principal
	counter      *countingEventReader
	server       *httptest.Server
	shutdown     chan struct{}
}

func (h *sseTestHarness) ownerContext(ctx context.Context) context.Context {
	return access.WithLibrary(identity.WithPrincipal(access.SystemContext(ctx), h.owner), "default")
}

func newSSETestHarness(t *testing.T, principalFn func(*http.Request) (identity.Principal, string)) *sseTestHarness {
	t.Helper()

	ctx := access.SystemContext(t.Context())
	dbPath := filepath.Join(t.TempDir(), "sse.db")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	accounts := sqlite.NewAccountStore(db)
	libStore := sqlite.NewLibraryStore(db)
	integrations := sqlite.NewIntegrationStore(db)

	owner, err := accounts.BootstrapAdmin(ctx, "sse-owner", "Owner", "a long sse test password")
	if err != nil {
		t.Fatal(err)
	}

	recipes, err := library.NewServices(libStore, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	counter := &countingEventReader{inner: integrations}
	shutdown := make(chan struct{})

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("sse-test", "1"))
	registerEventStream(api, counter, counter, shutdown)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, libID := owner, "default"
		if principalFn != nil {
			p, libID = principalFn(r)
		}

		reqCtx := access.WithLibrary(identity.WithPrincipal(r.Context(), p), libID)
		mux.ServeHTTP(w, r.WithContext(reqCtx))
	})

	server := httptest.NewServer(handler)

	t.Cleanup(func() {
		select {
		case <-shutdown:
		default:
			close(shutdown)
		}

		server.Close()
	})

	return &sseTestHarness{
		dbPath:       dbPath,
		db:           db,
		accounts:     accounts,
		libStore:     libStore,
		integrations: integrations,
		recipes:      recipes,
		owner:        owner,
		counter:      counter,
		server:       server,
		shutdown:     shutdown,
	}
}

func TestIdleSSEStreamDoesNotPollReadEvents(t *testing.T) {
	h := newSSETestHarness(t, nil)

	start, err := h.integrations.ReadEvents(h.ownerContext(t.Context()), "", 100)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.server.URL+"/api/v1/events?after="+start.Cursor, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := h.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	// Wait over 2 seconds (which would have caused 2+ polling ticks previously).
	time.Sleep(2200 * time.Millisecond)

	if calls := h.counter.reads.Load(); calls != 1 {
		t.Fatalf("idle SSE stream called ReadEvents %d times over 2.2s, want 1 (initial read only)", calls)
	}

	cancel()
}

func TestSSEDeliveryLatencyUnder50ms(t *testing.T) {
	h := newSSETestHarness(t, nil)
	ownerCtx := h.ownerContext(t.Context())

	start, err := h.integrations.ReadEvents(ownerCtx, "", 100)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.server.URL+"/api/v1/events?after="+start.Cursor, nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := h.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body := resp.Body
	frameReceived := make(chan time.Time, 1)

	go func() {
		scanner := bufio.NewScanner(body)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "event: change") {
				frameReceived <- time.Now()
				return
			}
		}
	}()

	time.Sleep(50 * time.Millisecond)

	doc := testfixture.Document()
	doc.ID = recipe.RecipeID("latency-test-recipe")

	if _, err := h.recipes.Create(ownerCtx, doc); err != nil {
		t.Fatal(err)
	}

	committedAt := time.Now()

	select {
	case receivedAt := <-frameReceived:
		latency := receivedAt.Sub(committedAt)
		if latency >= 50*time.Millisecond {
			t.Fatalf("SSE delivery latency = %v, want < 50ms", latency)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for change SSE frame")
	}
}

func TestSSERevocationAndExpiryClosesIdleStreamWithinOneSecond(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, h *sseTestHarness) (principal identity.Principal, libID string, trigger func() error)
	}{
		{
			name: "session revocation",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				sysCtx := access.SystemContext(t.Context())

				sess, err := h.accounts.CreateSession(sysCtx, h.owner.UserID, "local", time.Hour, 24*time.Hour)
				if err != nil {
					t.Fatal(err)
				}

				p := h.owner
				p.CredentialID = sess.ID
				p.Method = "local"

				return p, "default", func() error {
					return h.accounts.RevokeSession(h.ownerContext(t.Context()), h.owner.UserID, sess.ID)
				}
			},
		},
		{
			name: "personal token revocation",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				ownerCtx := h.ownerContext(t.Context())

				grant, err := h.accounts.CreatePersonalToken(ownerCtx, identity.TokenRequest{
					Name:      "SSE token",
					Scopes:    []string{"recipes:read"},
					Libraries: []string{"default"},
				}, identity.TokenPolicy{})
				if err != nil {
					t.Fatal(err)
				}

				p, _, err := h.accounts.ResolvePersonalToken(access.SystemContext(t.Context()), grant.Secret)
				if err != nil {
					t.Fatal(err)
				}

				return p, "default", func() error {
					return h.accounts.RevokePersonalToken(ownerCtx, grant.ID)
				}
			},
		},
		{
			name: "user disablement",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				ownerCtx := h.ownerContext(t.Context())

				u, err := h.accounts.CreateLocalUser(ownerCtx, h.owner.UserID, "disable-target", "Disable Target", "a long member password")
				if err != nil {
					t.Fatal(err)
				}

				if err := h.accounts.SetLibraryMember(ownerCtx, "default", u.UserID, access.Viewer, false); err != nil {
					t.Fatal(err)
				}

				return u, "default", func() error {
					return h.accounts.DisableUser(ownerCtx, h.owner.UserID, u.UserID, true)
				}
			},
		},
		{
			name: "library membership removal",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				ownerCtx := h.ownerContext(t.Context())

				u, err := h.accounts.CreateLocalUser(ownerCtx, h.owner.UserID, "member-target", "Member Target", "a long member password")
				if err != nil {
					t.Fatal(err)
				}

				if err := h.accounts.SetLibraryMember(ownerCtx, "default", u.UserID, access.Viewer, false); err != nil {
					t.Fatal(err)
				}

				return u, "default", func() error {
					return h.accounts.SetLibraryMember(ownerCtx, "default", u.UserID, "", false)
				}
			},
		},
		{
			name: "library deletion",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				ownerCtx := h.ownerContext(t.Context())

				lib, err := h.accounts.CreateLibrary(ownerCtx, "Disposable Library")
				if err != nil {
					t.Fatal(err)
				}

				return h.owner, lib.ID, func() error {
					return h.accounts.DeleteLibrary(ownerCtx, lib.ID, "Disposable Library")
				}
			},
		},
		{
			name: "session wall-clock expiry",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				sysCtx := access.SystemContext(t.Context())

				sess, err := h.accounts.CreateSession(sysCtx, h.owner.UserID, "local", time.Hour, 24*time.Hour)
				if err != nil {
					t.Fatal(err)
				}

				rawDB, err := sql.Open("sqlite", h.dbPath)
				if err != nil {
					t.Fatal(err)
				}
				defer rawDB.Close()

				exp := time.Now().Unix() + 2
				if _, err := rawDB.ExecContext(sysCtx, `UPDATE browser_sessions SET idle_expires=?, absolute_expires=? WHERE id=?`, exp, exp, sess.ID); err != nil {
					t.Fatal(err)
				}

				p := h.owner
				p.CredentialID = sess.ID
				p.Method = "local"

				return p, "default", func() error {
					// No explicit mutation needed: wall-clock expiry must close the stream.
					return nil
				}
			},
		},
		{
			name: "personal token wall-clock expiry",
			setup: func(t *testing.T, h *sseTestHarness) (identity.Principal, string, func() error) {
				t.Helper()
				sysCtx := access.SystemContext(t.Context())

				grant, err := h.accounts.CreatePersonalToken(h.ownerContext(t.Context()), identity.TokenRequest{
					Name:      "Expiring SSE token",
					Scopes:    []string{"recipes:read"},
					Libraries: []string{"default"},
				}, identity.TokenPolicy{})
				if err != nil {
					t.Fatal(err)
				}

				rawDB, err := sql.Open("sqlite", h.dbPath)
				if err != nil {
					t.Fatal(err)
				}
				defer rawDB.Close()

				exp := time.Now().Unix() + 2
				if _, err := rawDB.ExecContext(sysCtx, `UPDATE personal_tokens SET expires_at=? WHERE id=?`, exp, grant.ID); err != nil {
					t.Fatal(err)
				}

				p, _, err := h.accounts.ResolvePersonalToken(sysCtx, grant.Secret)
				if err != nil {
					t.Fatal(err)
				}

				return p, "default", func() error {
					// No explicit mutation needed: wall-clock expiry must close the stream.
					return nil
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				activePrincipal atomic.Pointer[identity.Principal]
				activeLibrary   atomic.Pointer[string]
			)

			h := newSSETestHarness(t, func(*http.Request) (identity.Principal, string) {
				return *activePrincipal.Load(), *activeLibrary.Load()
			})

			p, libID, trigger := tc.setup(t, h)
			activePrincipal.Store(&p)
			activeLibrary.Store(&libID)

			pCtx := access.WithLibrary(identity.WithPrincipal(access.SystemContext(t.Context()), p), libID)

			start, err := h.integrations.ReadEvents(pCtx, "", 100)
			if err != nil {
				t.Fatal(err)
			}

			reqCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, h.server.URL+"/api/v1/events?after="+start.Cursor, nil)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := h.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}

			body := resp.Body
			closed := make(chan struct{}, 1)

			go func() {
				buf := make([]byte, 256)
				for {
					_, err := body.Read(buf)
					if err != nil {
						closed <- struct{}{}
						return
					}
				}
			}()

			time.Sleep(50 * time.Millisecond)

			triggeredAt := time.Now()

			if err := trigger(); err != nil {
				t.Fatalf("trigger %s: %v", tc.name, err)
			}

			maxWait := time.Second
			if strings.Contains(tc.name, "wall-clock expiry") {
				// Credential expires within 2s, plus ~25ms boundary buffer (still far below 15s heartbeat).
				maxWait = 2500 * time.Millisecond
			}

			select {
			case <-closed:
				elapsed := time.Since(triggeredAt)
				if elapsed > maxWait {
					t.Fatalf("%s closed stream in %v, want <= %v", tc.name, elapsed, maxWait)
				}
			case <-time.After(maxWait):
				t.Fatalf("%s did not close idle SSE stream within %v (reads=%d)", tc.name, maxWait, h.counter.reads.Load())
			}
		})
	}
}

// Verify that event.Reader-only mocks still work without implementing event.Subscriber.
func TestFallbackReaderOnlyStillWorks(t *testing.T) {
	reader := &streamReader{}
	if _, ok := any(reader).(event.Subscriber); ok {
		t.Fatal("streamReader must not implement event.Subscriber")
	}

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("fallback", "1"))
	registerEvents(api, reader, nil)

	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(access.SystemContext(t.Context()), 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/events", server.URL), nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
	}

	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}

	if reader.calls.Load() != 2 {
		t.Fatalf("fallback reader calls = %d, want 2", reader.calls.Load())
	}
}
