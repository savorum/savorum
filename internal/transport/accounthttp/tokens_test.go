package accounthttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/routecatalog"
)

func TestTokenScopesFailClosedAtAccountBoundary(t *testing.T) {
	t.Parallel()

	routes := routecatalog.New()
	for _, route := range []routecatalog.Route{
		{Method: http.MethodGet, Path: "/api/v1/recipes", Scope: routecatalog.ScopeRecipesRead},
		{Method: http.MethodPost, Path: "/api/v1/recipes", Scope: routecatalog.ScopeRecipesWrite},
		{Method: http.MethodPost, Path: "/api/v1/recipes/lookup", Scope: routecatalog.ScopeRecipesRead},
		{Method: http.MethodPost, Path: "/api/v1/books/lookup", Scope: routecatalog.ScopeLibraryRead},
		{Method: http.MethodPost, Path: "/api/v1/ingredient-lines/parse", Scope: routecatalog.ScopeRecipesRead},
		{Method: http.MethodGet, Path: "/api/v1/jobs/{id}", Scope: routecatalog.ScopeAny},
		{Method: http.MethodPut, Path: "/api/v1/configuration"},
	} {
		routes.Register(route, func(http.ResponseWriter, *http.Request) {})
	}

	h := New(nil, nil, nil, nil, Options{Enabled: true, Routes: routes}, nil)

	for _, test := range []struct {
		method, path string
		scopes       []string
		allowed      bool
	}{
		{"GET", "/api/v1/recipes", []string{"recipes:read"}, true},
		{"HEAD", "/api/v1/recipes", []string{"recipes:read"}, true},
		{"GET", "/api/v1/recipes", []string{"recipes:write"}, false},
		{"POST", "/api/v1/recipes", []string{"recipes:read"}, false},
		{"POST", "/api/v1/recipes/lookup", []string{"recipes:read"}, true},
		{"POST", "/api/v1/recipes/lookup", []string{"library:read"}, false},
		{"PUT", "/api/v1/recipes/lookup", []string{"recipes:read"}, false},
		{"POST", "/api/v1/books/lookup", []string{"library:read"}, true},
		{"POST", "/api/v1/ingredient-lines/parse", []string{"recipes:read"}, true},
		{"POST", "/api/v1/ingredient-lines/future-operation", []string{"recipes:read"}, false},
		{"GET", "/api/v1/jobs/j1", []string{"imports:write"}, true},
		{"GET", "/api/v1/jobs/j1", nil, false},
		{"PUT", "/api/v1/configuration", []string{"library:write"}, false},
		{"GET", "/api/v1/libraries", []string{"library:read"}, true},
		{"GET", "/api/v1/libraries", []string{"recipes:read"}, false},
		{"PUT", "/api/v1/libraries/default/members/user", []string{"library:write"}, false},
		{"GET", "/api/v1/account", []string{"recipes:read"}, false},
		{"POST", "/api/v1/account/tokens", []string{"library:write"}, false},
		{"GET", "/api/v1/users", []string{"library:read"}, false},
		{"GET", "/api/v1/future-admin-feature", []string{"library:read"}, false},
	} {
		r := httptest.NewRequestWithContext(t.Context(), test.method, test.path, nil)
		if got := h.tokenAllows(r, identity.PersonalToken{Scopes: test.scopes}); got != test.allowed {
			t.Errorf("%s %s with %v: %v", test.method, test.path, test.scopes, got)
		}
	}
}

func TestTokensReachNothingWithoutRouteRequirements(t *testing.T) {
	t.Parallel()

	h := New(nil, nil, nil, nil, Options{Enabled: true}, nil)

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/recipes", nil)
	if h.tokenAllows(r, identity.PersonalToken{Scopes: []string{"recipes:read"}}) {
		t.Fatal("token reached a route with no declared scope")
	}
}
