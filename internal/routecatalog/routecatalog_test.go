package routecatalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/savorum/savorum/internal/access"
)

func TestMuxRecordsMethodRoutesWithoutExposingMutableState(t *testing.T) {
	t.Parallel()

	mux := New()
	mux.HandleFunc("GET /first", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /second/{id}", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/ordinary", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

	want := []Route{{Method: "GET", Path: "/first"}, {Method: "POST", Path: "/second/{id}"}}
	if got := mux.Routes(); !reflect.DeepEqual(got, want) {
		t.Fatalf("routes = %#v, want %#v", got, want)
	}

	got := mux.Routes()
	got[0].Path = "/changed"

	if current := mux.Routes(); !reflect.DeepEqual(current, want) {
		t.Fatalf("returned route slice mutated catalog: %#v", current)
	}

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ordinary", nil))

	if response.Code != http.StatusNoContent {
		t.Fatalf("ordinary route status = %d", response.Code)
	}
}

func TestMatchReadsRequirementsFromDirectRoutesAndOperations(t *testing.T) {
	t.Parallel()

	mux := New()
	mux.Register(Route{Method: http.MethodPost, Path: "/direct/{id}", Role: access.Viewer}, func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /plain", func(http.ResponseWriter, *http.Request) {})

	operations := http.NewServeMux()
	api := humago.New(operations, huma.DefaultConfig("test", "1"))
	huma.Register(api, huma.Operation{OperationID: "open", Method: http.MethodGet, Path: "/api/open", Metadata: PublicOperation()}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	huma.Register(api, huma.Operation{OperationID: "personal", Method: http.MethodPut, Path: "/api/items/{id}", Metadata: RoleOperation(access.Viewer)}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	huma.Register(api, huma.Operation{OperationID: "shared", Method: http.MethodPost, Path: "/api/items"}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	mux.Handle("/api/", operations)
	mux.Describe(operations, api.OpenAPI())

	for _, check := range []struct {
		method, path string
		role         access.Role
	}{
		{http.MethodPost, "/direct/7", access.Viewer},
		{http.MethodPost, "/plain", access.Editor},
		{http.MethodPut, "/api/items/7", access.Viewer},
		{http.MethodPost, "/api/items", access.Editor},
		{http.MethodGet, "/api/items", access.Viewer},
		{http.MethodDelete, "/unknown", access.Editor},
	} {
		request := httptest.NewRequestWithContext(t.Context(), check.method, check.path, nil)
		if role := mux.LibraryRole(request); role != check.role {
			t.Errorf("%s %s role = %s, want %s", check.method, check.path, role, check.role)
		}
	}

	open, found := mux.Match(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/open", nil))
	if !found || !open.Public {
		t.Fatalf("public operation = %+v, %t", open, found)
	}

	if _, found := mux.Match(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/nowhere", nil)); found {
		t.Fatal("matched an unregistered path")
	}
}

func TestMatchReadsTokenScopes(t *testing.T) {
	t.Parallel()

	mux := New()
	mux.Register(Route{Method: http.MethodPost, Path: "/api/upload", Scope: ScopeRecipesWrite}, func(http.ResponseWriter, *http.Request) {})

	operations := http.NewServeMux()
	api := humago.New(operations, huma.DefaultConfig("test", "1"))
	huma.Register(api, huma.Operation{OperationID: "read", Method: http.MethodGet, Path: "/api/items", Metadata: ScopeOperation(ScopeLibraryRead)}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	huma.Register(api, huma.Operation{OperationID: "lookup", Method: http.MethodPost, Path: "/api/items/lookup", Metadata: ScopeOperation(ScopeLibraryRead, RoleOperation(access.Viewer))}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	huma.Register(api, huma.Operation{OperationID: "closed", Method: http.MethodDelete, Path: "/api/items"}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	huma.Register(api, huma.Operation{OperationID: "upload", Method: http.MethodPost, Path: "/api/upload"}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	mux.Handle("/api/", operations)
	mux.Describe(operations, api.OpenAPI())

	for _, check := range []struct {
		method, path string
		scope        TokenScope
		role         access.Role
	}{
		{http.MethodGet, "/api/items", ScopeLibraryRead, ""},
		{http.MethodHead, "/api/items", ScopeLibraryRead, ""},
		{http.MethodPost, "/api/items/lookup", ScopeLibraryRead, access.Viewer},
		{http.MethodDelete, "/api/items", "", ""},
		{http.MethodPost, "/api/upload", ScopeRecipesWrite, ""},
	} {
		route, _ := mux.Match(httptest.NewRequestWithContext(t.Context(), check.method, check.path, nil))
		if route.Scope != check.scope || route.Role != check.role {
			t.Errorf("%s %s = %+v, want scope %q role %q", check.method, check.path, route, check.scope, check.role)
		}
	}
}

func TestTokenScopeAdmits(t *testing.T) {
	t.Parallel()

	for _, check := range []struct {
		scope  TokenScope
		scopes []string
		want   bool
	}{
		{"", []string{"recipes:read"}, false},
		{ScopeRecipesRead, []string{"recipes:read"}, true},
		{ScopeRecipesRead, []string{"recipes:write"}, false},
		{ScopeAny, []string{"imports:write"}, true},
		{ScopeAny, nil, false},
	} {
		if got := check.scope.Admits(check.scopes); got != check.want {
			t.Errorf("%q admits %v = %t", check.scope, check.scopes, got)
		}
	}
}

func TestRegistrationRejectsMalformedRole(t *testing.T) {
	mux := New()
	defer func() {
		if recover() == nil || len(mux.Routes()) != 0 {
			t.Fatal("registered a route with malformed role metadata")
		}
	}()

	mux.RegisterOperation(&huma.Operation{Method: http.MethodDelete, Path: "/restricted", Metadata: map[string]any{roleKey: "admin"}}, func(http.ResponseWriter, *http.Request) {})
}
