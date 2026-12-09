// Package accounthttp serves browser sessions, personal API tokens, accounts,
// users and libraries, and authorizes every other API request before it
// reaches the next handler.
package accounthttp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/contextkey"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/routecatalog"
	"github.com/savorum/savorum/internal/transport/discoveryhttp"
)

// Options controls authentication deployment policy.
type Options struct {
	Cookies              httpsecurity.BrowserCookies
	TokenPolicy          identity.TokenPolicy
	Enabled              bool
	IdleLifetime         time.Duration
	AbsoluteLifetime     time.Duration
	PublicURL            func(context.Context) (string, error)
	ConnectOrigin        string
	ResolveConnectOrigin func() string
	// Routes states what the routes of the next handler require. Without it,
	// every unsafe library request needs an editor.
	Routes Routes
}

// Routes resolves the requirements of the routes the next handler serves.
type Routes interface {
	Match(*http.Request) (routecatalog.Route, bool)
	LibraryRole(*http.Request) access.Role
}
type (
	// Gate resolves identity before dispatching protected application requests.
	Gate struct {
		store   SessionAuthenticator
		options Options
		next    http.Handler
		routes  *routecatalog.Mux
	}
	browser struct {
		principal     identity.Principal
		session       identity.Session
		token         string
		personalToken *identity.PersonalToken
	}
)

var browserKey contextkey.Key[browser]

const (
	sessionCookie = httpsecurity.SessionCookie
	libraryCookie = httpsecurity.LibraryCookie
)

// New constructs the browser account and library authorization boundary.
func New(auth SessionAuthenticator, accounts AccountStore, admin AdminUserStore, membership LibraryMembershipStore, options Options, next http.Handler) *Gate {
	routes := routecatalog.New()
	h := &Handler{store: accounts, admin: admin, membership: membership, options: options}
	h.registerRoutes(routes)

	return &Gate{store: auth, options: options, next: next, routes: routes}
}

func (h *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/v1/health" {
		h.next.ServeHTTP(w, r)
		return
	}

	// no-transform keeps CDNs from weakening ETags.
	w.Header().Set("Cache-Control", "no-store, no-transform")

	b, ok := h.resolveBrowser(w, r)
	if !ok {
		return
	}

	correlation := make([]byte, 16)
	if _, err := rand.Read(correlation); err != nil {
		problem(w, 500, problemAccountUnavailable)
		return
	}

	ctx := withBrowser(identity.WithCorrelation(r.Context(), hex.EncodeToString(correlation)), b)
	r = r.WithContext(ctx)

	route, _ := h.matchRoute(r)
	if !route.Public && b.principal.UserID == "" {
		challenge(w, problemAuthenticationRequired, "Sign in, or send a personal API token as \"Authorization: Bearer <token>\". Create a token in Savorum under Account, API tokens (/account/tokens). /llms.txt explains the API.")
		return
	}

	if h.csrfRequired(r, b, route) {
		if !h.store.CheckCSRF(ctx, b.token, r.Header.Get("X-CSRF-Token")) {
			problem(w, 403, problemCSRFRequired)
			return
		}
	}

	if _, own := h.routes.Match(r); own {
		h.routes.ServeHTTP(w, r)
		return
	}

	if route.Public || strings.HasPrefix(r.URL.Path, "/api/v1/instance-webhooks") {
		h.next.ServeHTTP(w, r)
		return
	}

	// Instance controls and preferences do not require library membership.
	if h.serveIndependent(w, r, b) {
		return
	}

	libs, err := h.store.Libraries(ctx)
	if err != nil {
		problem(w, 500, problemLibrariesUnavailable)
		return
	}

	if b.personalToken != nil && len(b.personalToken.Libraries) > 0 {
		libs = slices.DeleteFunc(libs, func(l access.Library) bool { return !slices.Contains(b.personalToken.Libraries, l.ID) })
	}

	selected := selectedLibrary(h.options.Cookies, r, libs)
	if selected == "" {
		problem(w, 403, problemLibraryMembershipRequired)
		return
	}

	if err := h.store.AuthorizeLibrary(ctx, selected, access.Viewer); err != nil {
		problem(w, 403, problemAccessDenied)
		return
	}

	if role := h.libraryRole(r); role != access.Viewer {
		if err := h.store.AuthorizeLibrary(ctx, selected, role); err != nil {
			problem(w, 403, problemAccessDenied)
			return
		}
	}

	h.next.ServeHTTP(w, r.WithContext(access.WithLibrary(ctx, selected)))
}

func (h *Gate) csrfRequired(r *http.Request, b browser, route routecatalog.Route) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}

	if route.Public {
		return false
	}

	return h.options.Enabled && b.personalToken == nil
}

func selectedLibrary(cookies httpsecurity.BrowserCookies, r *http.Request, libs []access.Library) string {
	if id := r.Header.Get("X-Savorum-Library"); id != "" {
		for _, l := range libs {
			if l.ID == id {
				return id
			}
		}

		return ""
	}

	if getBrowser(r).personalToken != nil {
		if len(libs) > 0 {
			return libs[0].ID
		}

		return ""
	}

	if c, err := cookies.Read(r, libraryCookie); err == nil {
		for _, l := range libs {
			if l.ID == c.Value {
				return l.ID
			}
		}
	}

	if len(libs) > 0 {
		return libs[0].ID
	}

	return ""
}

func withBrowser(ctx context.Context, b browser) context.Context {
	if b.principal.UserID != "" {
		ctx = identity.WithPrincipal(ctx, b.principal)
	}

	if b.personalToken != nil {
		ctx = identity.WithPersonalToken(ctx, *b.personalToken)
	}

	return browserKey.With(ctx, b)
}

func getBrowser(r *http.Request) browser {
	b, ok := browserKey.Get(r.Context())
	if !ok {
		panic("account handler missing browser context")
	}

	return b
}

func (h *Gate) libraryRole(r *http.Request) access.Role {
	if h.options.Routes != nil {
		return h.options.Routes.LibraryRole(r)
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return access.Viewer
	}

	return access.Editor
}

func (h *Gate) resolveBrowser(w http.ResponseWriter, r *http.Request) (browser, bool) {
	var (
		b   browser
		err error
	)

	if authorization := r.Header.Get("Authorization"); authorization != "" {
		if !h.options.Enabled {
			challenge(w, problemInvalidCredentials, "This instance runs in local mode and accepts no API tokens. Send requests without an Authorization header.")
			return b, false
		}

		if !strings.HasPrefix(authorization, "Bearer ") {
			challenge(w, problemInvalidCredentials, "Send a personal API token as \"Authorization: Bearer <token>\". Create one in Savorum under Account, API tokens (/account/tokens).")
			return b, false
		}

		var token identity.PersonalToken

		b.principal, token, err = h.store.ResolvePersonalToken(r.Context(), strings.TrimPrefix(authorization, "Bearer "))
		if err != nil {
			challenge(w, problemInvalidCredentials, "This API token is not valid. It may have expired or been revoked. Create a new one in Savorum under Account, API tokens (/account/tokens).")
			return b, false
		}

		if token.Audience != "" && token.Audience != discoveryhttp.Origin(r.Context())+"/mcp" {
			challenge(w, problemInvalidCredentials, "This connection belongs to another Savorum address.")
			return b, false
		}

		if !h.tokenAllows(r, token) {
			detail := "This API token cannot use this operation. GET /api/v1/capabilities lists the token's permissions."
			if scope := h.TokenScope(r); scope != "" && scope != routecatalog.ScopeAny {
				detail = "This API token needs the " + string(scope) + " permission. Create a token that includes it in Savorum under Account, API tokens (/account/tokens)."
			}

			httpsecurity.WriteProblem(w, http.StatusForbidden, problemTokenScopeRequired.String(), detail)

			return b, false
		}

		b.personalToken = &token
	} else if !h.options.Enabled {
		b.principal, err = h.store.LocalPrincipal(r.Context())
	} else if h.options.Cookies.Validate(r) != nil {
		problem(w, 401, problemInvalidCredentials)
		return b, false
	} else if c, e := h.options.Cookies.Read(r, sessionCookie); e == nil {
		b.token = c.Value
		b.principal, b.session, err = h.store.ResolveSession(r.Context(), b.token)
	}

	if err != nil && !errors.Is(err, identity.ErrCredentials) {
		problem(w, 500, problemAccountUnavailable)
		return b, false
	}

	return b, true
}

func (h *Gate) serveIndependent(w http.ResponseWriter, r *http.Request, b browser) bool {
	if strings.HasPrefix(r.URL.Path, "/api/v1/me/") {
		h.next.ServeHTTP(w, r)
		return true
	}

	if !strings.HasPrefix(r.URL.Path, "/api/v1/instance/") {
		return false
	}

	if b.personalToken != nil {
		problem(w, 403, problemAccessDenied)
		return true
	}

	h.next.ServeHTTP(w, r)

	return true
}

// TokenScope returns the token scope registered for the request.
func (h *Gate) TokenScope(r *http.Request) routecatalog.TokenScope {
	route, found := h.matchRoute(r)
	if !found {
		return ""
	}

	return route.Scope
}

func (h *Gate) tokenAllows(r *http.Request, t identity.PersonalToken) bool {
	return h.TokenScope(r).Admits(t.Scopes)
}

func (h *Gate) matchRoute(r *http.Request) (routecatalog.Route, bool) {
	if route, found := h.routes.Match(r); found {
		return route, true
	}

	if h.options.Routes != nil {
		return h.options.Routes.Match(r)
	}

	return routecatalog.Route{}, false
}
