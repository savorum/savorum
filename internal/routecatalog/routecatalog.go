// Package routecatalog serves HTTP routes through net/http and records what
// each route requires, so authorization reads the same registration that
// serves and documents the route.
package routecatalog

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/access"
)

// Route identifies one method-specific HTTP route and what it requires.
type Route struct {
	Method string
	Path   string
	// Public routes run without a signed-in principal, and CSRF does not apply.
	Public bool
	// Role is the library role an unsafe method needs. Empty means editor.
	Role access.Role
	// Scope is the personal API token scope the route needs. Empty means no
	// token may call it.
	Scope TokenScope
}

// TokenScope is a personal API token scope.
type TokenScope string

// Token scopes a route may need.
const (
	ScopeRecipesRead  TokenScope = "recipes:read"
	ScopeRecipesWrite TokenScope = "recipes:write"
	ScopeLibraryRead  TokenScope = "library:read"
	ScopeLibraryWrite TokenScope = "library:write"
	ScopeImportsWrite TokenScope = "imports:write"
	// ScopeAny admits a token with any scope. The operation checks the
	// token's scopes for each item it returns or changes.
	ScopeAny TokenScope = "scoped"
)

// Admits reports whether a token with scopes may call a route needing s.
func (s TokenScope) Admits(scopes []string) bool {
	if s == ScopeAny {
		return len(scopes) > 0
	}

	return s != "" && slices.Contains(scopes, string(s))
}

const (
	publicKey = "savorum.public"
	roleKey   = "savorum.library-role"
	scopeKey  = "savorum.token-scope"
)

// PublicOperation is Huma operation metadata for a route that runs without a
// signed-in principal.
func PublicOperation() map[string]any { return map[string]any{publicKey: true} }

// RoleOperation is Huma operation metadata for an unsafe operation that a
// library member with role may call.
func RoleOperation(role access.Role) map[string]any { return map[string]any{roleKey: role} }

// ScopeOperation is Huma operation metadata for an operation a personal API
// token with scope may call, merged with any further metadata.
func ScopeOperation(scope TokenScope, metadata ...map[string]any) map[string]any {
	operation := map[string]any{scopeKey: scope}
	for _, m := range metadata {
		maps.Copy(operation, m)
	}

	return operation
}

// Mux records method routes registered on its embedded ServeMux.
type Mux struct {
	*http.ServeMux
	routes     []Route
	patterns   map[string]Route
	operations *http.ServeMux
	wrap       func(http.Handler) http.Handler
}

// New returns an empty recording mux.
func New() *Mux {
	return &Mux{ServeMux: http.NewServeMux(), patterns: map[string]Route{}}
}

// Wrap makes every handler registered afterwards with HandleFunc or Register pass through wrap.
func (m *Mux) Wrap(wrap func(http.Handler) http.Handler) { m.wrap = wrap }

// HandleFunc records a method-specific pattern and registers its handler.
func (m *Mux) HandleFunc(pattern string, handler http.HandlerFunc) {
	method, path, found := strings.Cut(pattern, " ")
	if !found {
		m.serve(pattern, handler)

		return
	}

	m.Register(Route{Method: method, Path: path}, handler)
}

// Register records route and serves handler for it.
func (m *Mux) Register(route Route, handler http.HandlerFunc) {
	pattern := route.Method + " " + route.Path
	m.routes = append(m.routes, route)
	m.patterns[pattern] = route
	m.serve(pattern, handler)
}

// RegisterOperation serves a typed operation with its declared access requirements.
func (m *Mux) RegisterOperation(op *huma.Operation, handler http.HandlerFunc) {
	m.Register(operationRoute(op), handler)
}

func operationRoute(operation *huma.Operation) Route {
	return Route{
		Method: operation.Method, Path: operation.Path,
		Public: metadataValue[bool](operation, publicKey),
		Role:   metadataValue[access.Role](operation, roleKey),
		Scope:  metadataValue[TokenScope](operation, scopeKey),
	}
}

func metadataValue[T any](operation *huma.Operation, key string) T {
	value, exists := operation.Metadata[key]
	if !exists {
		var zero T
		return zero
	}

	typed, ok := value.(T)
	if !ok {
		panic(fmt.Sprintf("%s %s: invalid %s metadata (%T)", operation.Method, operation.Path, key, value))
	}

	return typed
}

func (m *Mux) serve(pattern string, handler http.HandlerFunc) {
	if m.wrap != nil {
		m.Handle(pattern, m.wrap(handler))

		return
	}

	m.ServeMux.HandleFunc(pattern, handler)
}

// Describe records the operations in document, which operations serves, so
// Match resolves them. Operation metadata from PublicOperation, RoleOperation
// and ScopeOperation sets the route's requirements. A route registered with
// HandleFunc or Register keeps the requirements it was registered with.
func (m *Mux) Describe(operations *http.ServeMux, document *huma.OpenAPI) {
	m.operations = operations

	for _, path := range slices.Sorted(maps.Keys(document.Paths)) {
		item := document.Paths[path]
		for _, operation := range []*huma.Operation{item.Get, item.Head, item.Post, item.Put, item.Patch, item.Delete, item.Options} {
			if operation == nil {
				continue
			}

			pattern := operation.Method + " " + operation.Path
			if _, direct := m.patterns[pattern]; direct {
				continue
			}

			m.patterns[pattern] = operationRoute(operation)
		}
	}
}

// DescribeOperations records any operations added to document after Describe.
func (m *Mux) DescribeOperations(document *huma.OpenAPI) {
	m.Describe(m.operations, document)
}

// Match returns the recorded route that serves r.
func (m *Mux) Match(r *http.Request) (Route, bool) {
	for _, mux := range []*http.ServeMux{m.ServeMux, m.operations} {
		if mux == nil {
			continue
		}

		if _, pattern := mux.Handler(r); pattern != "" {
			if route, found := m.patterns[pattern]; found {
				return route, true
			}
		}
	}

	return Route{}, false
}

// LibraryRole returns the library role r needs: viewer for safe methods, and
// for an unsafe method the route's role, or editor.
func (m *Mux) LibraryRole(r *http.Request) access.Role {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return access.Viewer
	}

	if route, found := m.Match(r); found && route.Role != "" {
		return route.Role
	}

	return access.Editor
}

// Lookup returns the route recorded for method and the pattern path.
func (m *Mux) Lookup(method, path string) (Route, bool) {
	route, found := m.patterns[method+" "+path]

	return route, found
}

// Routes returns the method routes registered with HandleFunc or Register, in
// registration order.
func (m *Mux) Routes() []Route {
	return slices.Clone(m.routes)
}
