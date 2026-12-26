package v1

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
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

type countingEventReader struct {
	inner event.Reader
	reads atomic.Int64
}

func (c *countingEventReader) ReadEvents(ctx context.Context, after string, limit int) (event.Page, error) {
	c.reads.Add(1)
	return c.inner.ReadEvents(ctx, after, limit)
}

func (c *countingEventReader) SubscribeEvents(ctx context.Context) (event.Subscription, error) {
	subscriber, ok := c.inner.(event.Subscriber)
	if !ok {
		return nil, fmt.Errorf("reader does not implement event.Subscriber")
	}

	sub, err := subscriber.SubscribeEvents(ctx)
	if err != nil {
		return nil, err
	}

	return &countingSubscription{inner: sub, reads: &c.reads}, nil
}

type countingSubscription struct {
	inner event.Subscription
	reads *atomic.Int64
}

func (c *countingSubscription) ReadEvents(ctx context.Context, after string, limit int) (event.Page, error) {
	c.reads.Add(1)
	return c.inner.ReadEvents(ctx, after, limit)
}

func (c *countingSubscription) Wait(ctx context.Context) error { return c.inner.Wait(ctx) }
func (c *countingSubscription) Close()                         { c.inner.Close() }

func BenchmarkIdleSSEStreamsInteractiveReadLatency(b *testing.B) {
	ctx := access.SystemContext(b.Context())
	dbPath := filepath.Join(b.TempDir(), "bench.db")

	db, err := sqlite.Open(ctx, dbPath, sqlite.WithReaders(8))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	accounts := sqlite.NewAccountStore(db)
	libStore := sqlite.NewLibraryStore(db)
	integrations := sqlite.NewIntegrationStore(db)

	owner, err := accounts.BootstrapAdmin(ctx, "bench-owner", "Owner", "a long benchmark password")
	if err != nil {
		b.Fatal(err)
	}

	ownerCtx := access.WithLibrary(identity.WithPrincipal(ctx, owner), "default")

	recipes, err := library.NewServices(libStore, units.DefaultCatalog())
	if err != nil {
		b.Fatal(err)
	}

	for i := range 20 {
		doc := testfixture.Document()
		doc.ID = recipe.RecipeID(fmt.Sprintf("bench-recipe-%02d", i))

		doc.Title = fmt.Sprintf("Benchmark Recipe %d", i)
		if _, err := recipes.Create(ownerCtx, doc); err != nil {
			b.Fatal(err)
		}
	}

	initialPage, err := integrations.ReadEvents(ownerCtx, "", 100)
	if err != nil {
		b.Fatal(err)
	}

	// Create 25 users (4 streams per user = 100 concurrent idle SSE streams).
	type streamUser struct {
		principal identity.Principal
	}

	users := make([]streamUser, 25)
	for i := range users {
		u, err := accounts.CreateLocalUser(ownerCtx, owner.UserID, fmt.Sprintf("bench-user-%d", i), fmt.Sprintf("User %d", i), "a long benchmark password")
		if err != nil {
			b.Fatal(err)
		}

		if err := accounts.SetLibraryMember(ownerCtx, "default", u.UserID, access.Viewer, false); err != nil {
			b.Fatal(err)
		}

		sess, err := accounts.CreateSession(ctx, u.UserID, "local", time.Hour, 24*time.Hour)
		if err != nil {
			b.Fatal(err)
		}

		u.CredentialID = sess.ID
		u.Method = "local"
		users[i] = streamUser{principal: u}
	}

	counter := &countingEventReader{inner: integrations}

	var reader event.Reader = counter

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("bench", "1"))
	shutdown := make(chan struct{})
	registerEvents(api, reader, shutdown)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var idx int

		_, _ = fmt.Sscanf(r.Header.Get("X-Bench-User"), "%d", &idx)
		reqCtx := access.WithLibrary(identity.WithPrincipal(r.Context(), users[idx].principal), "default")
		mux.ServeHTTP(w, r.WithContext(reqCtx))
	})

	server := httptest.NewServer(handler)
	defer server.Close()

	streamCtx, cancelStreams := context.WithCancel(context.Background())
	defer cancelStreams()

	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()

			req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL+"/api/v1/events?after="+initialPage.Cursor, nil)
			if err != nil {
				return
			}

			req.Header.Set("X-Bench-User", fmt.Sprintf("%d", n/4))

			resp, err := server.Client().Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()

			buf := make([]byte, 256)
			for {
				if _, err := resp.Body.Read(buf); err != nil {
					return
				}
			}
		}(i)
	}

	// Let all 100 streams connect and settle.
	time.Sleep(500 * time.Millisecond)

	readsBefore := counter.reads.Load()

	// Measure interactive reads over 5 seconds.
	const measureDuration = 5 * time.Second

	deadline := time.Now().Add(measureDuration)

	var (
		latencies []time.Duration
		latMu     sync.Mutex
		readWG    sync.WaitGroup
	)
	for range 8 {
		readWG.Go(func() {
			var local []time.Duration

			for time.Now().Before(deadline) {
				start := time.Now()

				_, err := libStore.List(ownerCtx, library.ListOptions{Limit: 20})
				if err != nil {
					return
				}

				local = append(local, time.Since(start))
			}

			latMu.Lock()

			latencies = append(latencies, local...)

			latMu.Unlock()
		})
	}

	readWG.Wait()

	readsAfter := counter.reads.Load()

	close(shutdown)
	cancelStreams()
	wg.Wait()

	slices.Sort(latencies)

	var p50, p95, p99 time.Duration
	if len(latencies) > 0 {
		p50 = latencies[len(latencies)*50/100]
		p95 = latencies[len(latencies)*95/100]
		p99 = latencies[len(latencies)*99/100]
	}

	readEventsPerSec := float64(readsAfter-readsBefore) / measureDuration.Seconds()
	b.ReportMetric(readEventsPerSec, "ReadEvents/s")
	b.ReportMetric(float64(p50.Microseconds())/1000.0, "p50_ms")
	b.ReportMetric(float64(p95.Microseconds())/1000.0, "p95_ms")
	b.ReportMetric(float64(p99.Microseconds())/1000.0, "p99_ms")
	b.Logf("100 idle SSE streams over %v: ReadEvents calls=%d (%.1f/s), interactive reads=%d, p50=%v, p95=%v, p99=%v",
		measureDuration, readsAfter-readsBefore, readEventsPerSec, len(latencies), p50, p95, p99)
}
