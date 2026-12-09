package assistanthttp_test

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/routecatalog"
	"github.com/savorum/savorum/internal/storage/sqlite/sqlitetest"
	"github.com/savorum/savorum/internal/transport/accounthttp"
	"github.com/savorum/savorum/internal/transport/assistanthttp"
	"github.com/savorum/savorum/internal/transport/discoveryhttp"

	"github.com/danielgtaylor/huma/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type assistantRoundTripper func(*http.Request) (*http.Response, error)

func (f assistantRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAssistantOAuthApprovalAndMCPBoundary(t *testing.T) {
	store, err := sqlitetest.Open(t.Context(), filepath.Join(t.TempDir(), "assistant.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	user, err := store.BootstrapAdmin(access.SystemContext(t.Context()), "owner", "Owner", "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}

	session, err := store.CreateSession(t.Context(), user.UserID, "local", 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"detail":"expected object"}`))

			return
		}

		w.Header().Set("ETag", `"2"`)

		if err := json.NewEncoder(w).Encode(map[string]any{"received": body, "if_match": r.Header.Get("If-Match"), "idempotency_key": r.Header.Get("Idempotency-Key")}); err != nil {
			t.Error(err)
		}
	})

	routes := routecatalog.New()
	for _, route := range []routecatalog.Route{
		{Method: http.MethodGet, Path: "/api/v1/recipes", Scope: routecatalog.ScopeRecipesRead},
		{Method: http.MethodPost, Path: "/api/v1/recipes", Scope: routecatalog.ScopeRecipesWrite},
		{Method: http.MethodPut, Path: "/api/v1/recipes/{id}", Scope: routecatalog.ScopeRecipesWrite},
	} {
		routes.Register(route, func(http.ResponseWriter, *http.Request) {})
	}

	newAssistant := func(allowLAN bool) http.Handler {
		gate := accounthttp.New(store, store, store, store, accounthttp.Options{Enabled: true, Routes: routes}, next)

		schema := &huma.OpenAPI{Paths: map[string]*huma.PathItem{"/api/v1/recipes": {Get: &huma.Operation{OperationID: "list-recipes"}}}}

		handler, err := assistanthttp.New(store, gate, schema, assistanthttp.Options{Enabled: true, AllowLANHTTP: allowLAN})
		if err != nil {
			t.Fatal(err)
		}

		delete(schema.Paths, "/api/v1/recipes")

		return handler
	}
	handler := discoveryhttp.Handler(newAssistant(false), discoveryhttp.Options{})

	call := func(method, path, body, auth string, browser, csrf bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, "https://recipes.example"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		if strings.HasPrefix(path, "/oauth/") && path != "/oauth/register" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}

		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-11-25")

		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}

		if browser {
			req.AddCookie(&http.Cookie{Name: httpsecurity.SessionCookie, Value: session.Token, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}

		if csrf {
			req.Header.Set("X-CSRF-Token", session.CSRF)
		}

		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)

		return out
	}
	insecure := httptest.NewRequestWithContext(t.Context(), "POST", "http://192.168.1.20/oauth/device", strings.NewReader("client_id=savorum-device"))
	insecureResponse := httptest.NewRecorder()
	handler.ServeHTTP(insecureResponse, insecure)

	if insecureResponse.Code != 400 || !strings.Contains(insecureResponse.Body.String(), "https_required") {
		t.Fatal("renewable authorization allowed insecure LAN HTTP")
	}

	configured := discoveryhttp.Handler(newAssistant(false), discoveryhttp.Options{PublicURL: func(context.Context) string { return "https://recipes.example" }})
	insecureResponse = httptest.NewRecorder()
	configured.ServeHTTP(insecureResponse, httptest.NewRequestWithContext(t.Context(), "POST", "http://192.168.1.20/oauth/device", strings.NewReader("client_id=savorum-device")))

	if insecureResponse.Code != 400 || !strings.Contains(insecureResponse.Body.String(), "https_required") {
		t.Fatal("configured HTTPS origin masked insecure request transport")
	}

	optedIn := discoveryhttp.Handler(newAssistant(true), discoveryhttp.Options{})
	lanRequest := httptest.NewRequestWithContext(t.Context(), "POST", "http://192.168.1.20/oauth/device", strings.NewReader("client_id=savorum-device"))
	lanRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	lanResponse := httptest.NewRecorder()
	optedIn.ServeHTTP(lanResponse, lanRequest)

	if lanResponse.Code != 200 {
		t.Fatalf("explicit LAN opt-in rejected: %d", lanResponse.Code)
	}

	if out := call("GET", "/.well-known/oauth-authorization-server", "", "", false, false); out.Code != 200 || !strings.Contains(out.Body.String(), "S256") {
		t.Fatal("missing OAuth discovery")
	}

	if out := call("POST", "/mcp", `{}`, "", false, false); out.Code != 401 || !strings.Contains(out.Header().Get("WWW-Authenticate"), "resource_metadata") {
		t.Fatal("missing MCP challenge")
	}

	if out := call("POST", "/oauth/register", `{"redirect_uris":["http://evil.example/callback"]}`, "", false, false); out.Code != 400 {
		t.Fatal("insecure redirect accepted")
	}

	response := call("POST", "/oauth/register", `{"client_name":"Test assistant","redirect_uris":["https://client.example/callback"],"token_endpoint_auth_method":"none"}`, "", false, false)

	var client identity.OAuthClient

	if response.Code != 201 {
		t.Fatalf("register: %d", response.Code)
	}

	if err = json.Unmarshal(response.Body.Bytes(), &client); err != nil {
		t.Fatal(err)
	}

	verifier := strings.Repeat("v", 43)
	digest := sha256.Sum256([]byte(verifier))
	query := url.Values{"client_id": {client.ClientID}, "redirect_uri": {"https://client.example/callback"}, "scope": {"read write"}, "response_type": {"code"}, "resource": {"https://recipes.example/mcp"}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "state": {"client-state"}}

	for _, scope := range []string{"write", "offline_access", "write offline_access"} {
		query.Set("scope", scope)

		for _, request := range []struct{ method, path, body string }{
			{"GET", "/oauth/authorize?" + query.Encode(), ""},
			{"POST", "/oauth/device", url.Values{"scope": {scope}}.Encode()},
		} {
			out := call(request.method, request.path, request.body, "", false, false)
			if out.Code != 400 || !strings.Contains(out.Body.String(), "invalid_scope") {
				t.Errorf("%s with scope %q: got %d %s", request.path, scope, out.Code, out.Body.String())
			}
		}
	}

	query.Set("scope", "read write")

	response = call("GET", "/oauth/authorize?"+query.Encode(), "", "", false, false)
	if response.Code != 303 {
		t.Fatalf("authorize: %d", response.Code)
	}

	location, err := url.Parse(response.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}

	code := location.Query().Get("code")
	if out := call("GET", "/api/v1/account/authorization?code="+code, "", "", false, false); out.Code != 401 {
		t.Fatal("approval request exposed without login")
	}

	body := fmt.Sprintf(`{"code":%q,"library_id":"default","access":"read","remember":true}`, code)
	if out := call("POST", "/api/v1/account/authorization", body, "", true, false); out.Code != 403 {
		t.Fatal("CSRF bypass")
	}

	response = call("POST", "/api/v1/account/authorization", body, "", true, true)
	if response.Code != 200 {
		t.Fatalf("approve: %d", response.Code)
	}

	var approved struct {
		RedirectURI string `json:"redirect_uri"`
	}
	if err = json.Unmarshal(response.Body.Bytes(), &approved); err != nil {
		t.Fatal(err)
	}

	redirect, err := url.Parse(approved.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}

	if redirect.Host != "client.example" || redirect.Query().Get("state") != "client-state" || redirect.Query().Get("iss") != "https://recipes.example" {
		t.Fatal("redirect binding lost")
	}

	values := url.Values{"grant_type": {"authorization_code"}, "client_id": {client.ClientID}, "redirect_uri": {"https://client.example/callback"}, "resource": {"https://recipes.example/mcp"}, "code": {redirect.Query().Get("code")}, "code_verifier": {verifier}}

	response = call("POST", "/oauth/token", values.Encode(), "", false, false)
	if response.Code != 200 {
		t.Fatalf("exchange: %d", response.Code)
	}

	var grant identity.ConnectionCredentials
	if err = json.Unmarshal(response.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}

	if grant.RefreshToken == "" || grant.AccessToken == "" {
		t.Fatal("missing credentials")
	}

	sdk := mcp.NewClient(&mcp.Implementation{Name: "integration-test", Version: "1"}, nil)

	sdkSession, err := sdk.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: "https://recipes.example/mcp", HTTPClient: &http.Client{Transport: assistantRoundTripper(func(req *http.Request) (*http.Response, error) {
		req = req.Clone(req.Context())
		req.Header.Set("Authorization", "Bearer "+grant.AccessToken)
		// The test transport preserves the HTTPS origin without a network listener.
		req.TLS = &tls.ConnectionState{}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)

		return recorder.Result(), nil
	})}}, nil)
	if err != nil {
		t.Fatalf("SDK connection: %v", err)
	}
	defer sdkSession.Close()

	tools, err := sdkSession.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("SDK tool discovery: %v", err)
	}

	for topic, want := range map[string]bool{"": false, "connect": true} {
		help, err := sdkSession.CallTool(t.Context(), &mcp.CallToolParams{Name: "savorum_help", Arguments: map[string]any{"topic": topic}})
		if err != nil || help.IsError {
			t.Fatalf("savorum_help topic %q: %v", topic, err)
		}

		if text, ok := help.Content[0].(*mcp.TextContent); !ok || strings.Contains(text.Text, "/oauth/device") != want {
			t.Fatalf("savorum_help topic %q returned the wrong guide", topic)
		}
	}

	help, err := sdkSession.CallTool(t.Context(), &mcp.CallToolParams{Name: "savorum_help", Arguments: map[string]any{"path": "/api/v1/recipes"}})
	if err != nil || help.IsError {
		t.Fatalf("schema lookup: %v, %v", help, err)
	}

	if text, ok := help.Content[0].(*mcp.TextContent); !ok || !strings.Contains(text.Text, "list-recipes") {
		t.Fatalf("missing cached operation: %v", help.Content)
	}

	result, err := sdkSession.CallTool(t.Context(), &mcp.CallToolParams{Name: "savorum_read", Arguments: map[string]any{"path": "/api/v1/recipes"}})
	if err != nil || result.IsError {
		t.Fatalf("SDK read: %v", err)
	}

	if out := call("POST", "/api/v1/account/tokens", `{}`, grant.AccessToken, false, false); out.Code != 403 {
		t.Fatal("connection minted a credential")
	}

	if out := call("GET", "/api/v1/recipes", "", grant.AccessToken, false, false); out.Code != 200 {
		t.Fatal("approved read denied")
	}

	response = call("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"savorum_read","arguments":{"path":"/api/v1/recipes"}}}`, grant.AccessToken, false, false)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `\"ok\":true`) {
		t.Fatalf("MCP read failed: %d %s", response.Code, response.Body.String())
	}

	response = call("POST", "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"savorum_write","arguments":{"path":"/api/v1/recipes","method":"POST","body":{"title":"Soup"}}}}`, grant.AccessToken, false, false)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"isError":true`) || !strings.Contains(response.Body.String(), `\"status\":403`) || !strings.Contains(response.Body.String(), "recipes:write") {
		t.Fatalf("MCP bypassed write permissions: %s", response.Body.String())
	}

	if out := call("GET", "/api/v1/recipes?x=1", "", grant.AccessToken, false, false); out.Code != 200 {
		t.Fatal("query failed")
	}

	if response = call("GET", "/api/v1/account/connections", "", "", true, false); response.Code != 200 {
		t.Fatal("list failed")
	}

	var connections struct {
		Connections []struct {
			ID        string    `json:"id"`
			ExpiresAt time.Time `json:"expires_at"`
		} `json:"connections"`
	}
	if err = json.Unmarshal(response.Body.Bytes(), &connections); err != nil {
		t.Fatal(err)
	}

	if len(connections.Connections) != 1 || connections.Connections[0].ExpiresAt.IsZero() {
		t.Fatal("missing connected assistant or expiry")
	}

	if out := call("DELETE", "/api/v1/account/connections/"+url.PathEscape(connections.Connections[0].ID), "", "", true, true); out.Code != 200 {
		t.Fatal("disconnect failed")
	}

	if out := call("POST", "/mcp", `{}`, grant.AccessToken, false, false); out.Code != 401 {
		t.Fatal("disconnected MCP accepted")
	}

	query.Set("state", "write-state")

	response = call("GET", "/oauth/authorize?"+query.Encode(), "", "", false, false)
	if response.Code != 303 {
		t.Fatalf("write authorize: %d", response.Code)
	}

	if location, err = url.Parse(response.Header().Get("Location")); err != nil {
		t.Fatal(err)
	}

	response = call("POST", "/api/v1/account/authorization", fmt.Sprintf(`{"code":%q,"library_id":"default","access":"write","remember":true}`, location.Query().Get("code")), "", true, true)
	if response.Code != 200 {
		t.Fatalf("write approve: %d", response.Code)
	}

	if err = json.Unmarshal(response.Body.Bytes(), &approved); err != nil {
		t.Fatal(err)
	}

	if redirect, err = url.Parse(approved.RedirectURI); err != nil {
		t.Fatal(err)
	}

	values.Set("code", redirect.Query().Get("code"))

	response = call("POST", "/oauth/token", values.Encode(), "", false, false)
	if response.Code != 200 {
		t.Fatalf("write exchange: %d", response.Code)
	}

	var writeGrant identity.ConnectionCredentials
	if err = json.Unmarshal(response.Body.Bytes(), &writeGrant); err != nil {
		t.Fatal(err)
	}

	writeSession, err := sdk.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: "https://recipes.example/mcp", HTTPClient: &http.Client{Transport: assistantRoundTripper(func(req *http.Request) (*http.Response, error) {
		req = req.Clone(req.Context())
		req.Header.Set("Authorization", "Bearer "+writeGrant.AccessToken)
		req.TLS = &tls.ConnectionState{}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)

		return recorder.Result(), nil
	})}}, nil)
	if err != nil {
		t.Fatalf("SDK write connection: %v", err)
	}
	defer writeSession.Close()

	result, err = writeSession.CallTool(t.Context(), &mcp.CallToolParams{Name: "savorum_write", Arguments: map[string]any{"path": "/api/v1/recipes/r1", "method": "PUT", "revision": "1", "idempotency_key": "retry-1", "body": map[string]any{"title": "Soup", "servings": 4}}})
	if err != nil || result.IsError {
		t.Fatalf("SDK object write: %v %+v", err, result)
	}

	written, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(written), `"status":200`) || !strings.Contains(string(written), `"received":{"servings":4,"title":"Soup"}`) || !strings.Contains(string(written), `"if_match":"\"1\""`) || !strings.Contains(string(written), `"etag":"\"2\""`) || !strings.Contains(string(written), `"idempotency_key":"retry-1"`) {
		t.Fatalf("object body not forwarded: %s", written)
	}
}
