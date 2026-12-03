package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/storagebudget"
)

const fullQuotaPassword = "disposable full quota password"

func TestAFullLibraryStillSignsInDeletesAndRecoversSpace(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the full server")
	}

	directory := t.TempDir()
	database := filepath.Join(directory, "savorum.db")
	assetDirectory := filepath.Join(directory, "assets")

	admin := invocation{arguments: []string{"user", "create-admin", "--database", database, "--login", "chef", "--password-file", "-"}, input: fullQuotaPassword + "\n"}.run(t)
	if admin.code != exitSuccess {
		t.Fatalf("create administrator: %d %s", admin.code, admin.stderr)
	}

	limit := storagebudget.ManifestAllowance + databaseFootprint(t, database) + 3<<20
	server := startQuotaServer(t, database, assetDirectory, limit)
	owner := server.signIn(t)

	created, body := owner.do(t, http.MethodPost, "/api/v1/recipes", "application/json", []byte(`{"schema_version":1,"id":"full-quota-stock","title":"Stock","ingredient_sections":[],"instruction_sections":[]}`))
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create recipe = %d %s", created.StatusCode, body)
	}

	var recipe struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &recipe); err != nil || recipe.ID == "" {
		t.Fatalf("create recipe response %s: %v", body, err)
	}

	uploads := 0

	for {
		response, body := owner.do(t, http.MethodPost, "/api/v1/assets", "application/octet-stream", randomBytes(t, 256<<10))
		if response.StatusCode == http.StatusInsufficientStorage {
			break
		}

		if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
			t.Fatalf("upload %d = %d %s", uploads, response.StatusCode, body)
		}

		uploads++
		if uploads > 64 {
			t.Fatalf("%d uploads never reached the %d-byte limit", uploads, limit)
		}
	}

	if uploads == 0 {
		t.Fatal("the library was full before anything was uploaded")
	}

	// Recipe changes queue work for the background workers, which must back
	// off at the limit rather than stop the server.
	server.alive(t, 2*time.Second)

	signedIn := server.signIn(t)
	if response, body := signedIn.do(t, http.MethodGet, "/api/v1/recipes", "", nil); response.StatusCode != http.StatusOK {
		t.Fatalf("list recipes at the limit = %d %s", response.StatusCode, body)
	}

	trashed, body := signedIn.do(t, http.MethodDelete, "/api/v1/recipes/"+recipe.ID, "", nil, "If-Match", created.Header.Get("ETag"))
	if trashed.StatusCode >= 300 {
		t.Fatalf("trash recipe at the limit = %d %s", trashed.StatusCode, body)
	}

	inTrash, body := signedIn.do(t, http.MethodGet, "/api/v1/trash/recipes/"+recipe.ID, "", nil)
	if inTrash.StatusCode != http.StatusOK {
		t.Fatalf("read trashed recipe at the limit = %d %s", inTrash.StatusCode, body)
	}

	if response, body := signedIn.do(t, http.MethodDelete, "/api/v1/trash/recipes/"+recipe.ID, "", nil, "If-Match", inTrash.Header.Get("ETag")); response.StatusCode >= 300 {
		t.Fatalf("delete trashed recipe at the limit = %d %s", response.StatusCode, body)
	}

	server.alive(t, time.Second)
	server.stop(t)

	collected := savorum(t, "gc-assets", "--database", database, "--assets", assetDirectory, "--grace", "0s")
	if collected.code != exitSuccess || !strings.Contains(collected.stderr, fmt.Sprintf("removed %d orphaned", uploads)) {
		t.Fatalf("gc-assets = %d %q %q", collected.code, collected.stdout, collected.stderr)
	}

	server = startQuotaServer(t, database, assetDirectory, limit)
	recovered := server.signIn(t)

	if response, body := recovered.do(t, http.MethodPost, "/api/v1/assets", "application/octet-stream", randomBytes(t, 256<<10)); response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		t.Fatalf("upload after collection = %d %s", response.StatusCode, body)
	}

	server.stop(t)
}

type quotaServer struct {
	origin string
	cancel context.CancelFunc
	exited chan result
}

func startQuotaServer(t *testing.T, database, assetDirectory string, limit int64) *quotaServer {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	address := listener.Addr().String()
	_ = listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	server := &quotaServer{origin: "http://" + address, cancel: cancel, exited: make(chan result, 1)}

	go func() {
		server.exited <- invocation{ctx: ctx, arguments: []string{
			"serve", "--database", database, "--assets", assetDirectory, "--listen", address,
			"--auth-enabled", "--dns-sd=false", "--durable-byte-limit", fmt.Sprint(limit),
		}}.run(t)
	}()

	t.Cleanup(func() { server.stop(t) })

	probe := &quotaClient{origin: server.origin, http: &http.Client{Timeout: time.Second}}
	deadline := time.Now().Add(30 * time.Second)

	for {
		if probe.ready(t) {
			return server
		}

		select {
		case exited := <-server.exited:
			t.Fatalf("server exited during startup: %d %s", exited.code, exited.stderr)
		case <-time.After(50 * time.Millisecond):
		}

		if time.Now().After(deadline) {
			t.Fatal("server did not become ready")
		}
	}
}

func (s *quotaServer) alive(t *testing.T, period time.Duration) {
	t.Helper()

	select {
	case exited := <-s.exited:
		s.exited <- exited

		t.Fatalf("server stopped at the storage limit: %d %s", exited.code, exited.stderr)
	case <-time.After(period):
	}
}

func (s *quotaServer) stop(t *testing.T) {
	t.Helper()

	if s.cancel == nil {
		return
	}

	s.cancel()
	s.cancel = nil

	select {
	case exited := <-s.exited:
		if exited.code != exitSuccess {
			t.Fatalf("server shutdown = %d %s", exited.code, exited.stderr)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("server did not shut down")
	}
}

type quotaClient struct {
	origin string
	csrf   string
	http   *http.Client
}

func (s *quotaServer) signIn(t *testing.T) *quotaClient {
	t.Helper()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &quotaClient{origin: s.origin, http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}

	response, body := client.do(t, http.MethodPost, "/api/v1/account/login", "application/json", []byte(`{"login":"chef","password":"`+fullQuotaPassword+`"}`))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("sign in = %d %s", response.StatusCode, body)
	}

	var session struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(body, &session); err != nil || session.CSRF == "" {
		t.Fatalf("sign-in response %s carries no CSRF token: %v", body, err)
	}

	client.csrf = session.CSRF

	return client
}

type quotaReply struct {
	StatusCode int
	Header     http.Header
}

func (c *quotaClient) ready(t *testing.T) bool {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, c.origin+"/api/v1/health", nil)
	if err != nil {
		t.Fatal(err)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return false
	}

	_ = response.Body.Close()

	return response.StatusCode == http.StatusOK
}

func (c *quotaClient) do(t *testing.T, method, path, contentType string, body []byte, headers ...string) (quotaReply, []byte) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), method, c.origin+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Origin", c.origin)

	if c.csrf != "" {
		request.Header.Set("X-CSRF-Token", c.csrf)
	}

	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	if path == "/api/v1/assets" {
		request.Header.Set("X-Asset-Media-Type", contentType)
	}

	for index := 0; index+1 < len(headers); index += 2 {
		request.Header.Set(headers[index], headers[index+1])
	}

	response, err := c.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	defer response.Body.Close()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}

	return quotaReply{StatusCode: response.StatusCode, Header: response.Header}, data
}

func databaseFootprint(t *testing.T, database string) int64 {
	t.Helper()

	var total int64

	for _, suffix := range []string{"", "-wal"} {
		info, err := os.Stat(database + suffix)
		if err == nil {
			total += info.Size()
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}

	return total
}

func randomBytes(t *testing.T, size int) []byte {
	t.Helper()

	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}

	return data
}
