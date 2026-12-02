package accounthttp

import (
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/routecatalog"
)

type route struct {
	routecatalog.Route
	serve     func(*Handler, http.ResponseWriter, *http.Request)
	available func(*Handler) bool
	describe  func(*huma.OpenAPI) *huma.Operation
}

func routes() []route {
	return slices.Concat(passkeyRoutes(), provisioningRoutes(), accountRoutes())
}

func (h *Handler) registerRoutes() {
	for _, route := range routes() {
		if route.available != nil && !route.available(h) {
			continue
		}

		h.routes.Register(route.Route, func(w http.ResponseWriter, r *http.Request) { route.serve(h, w, r) })
	}
}

func (h *Handler) matchRoute(r *http.Request) (routecatalog.Route, bool) {
	if route, found := h.routes.Match(r); found {
		return route, true
	}

	if h.options.Routes != nil {
		return h.options.Routes.Match(r)
	}

	return routecatalog.Route{}, false
}
