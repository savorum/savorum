package accounthttp

import (
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/routecatalog"
)

type route struct {
	routecatalog.Route
	serve    func(*Handler, http.ResponseWriter, *http.Request)
	describe func(*huma.OpenAPI) *huma.Operation
}

func routes() []route {
	return slices.Concat(passkeyRoutes(), provisioningRoutes(), accountRoutes())
}

func (h *Handler) registerRoutes(mux *routecatalog.Mux) {
	for _, route := range routes() {
		mux.Register(route.Route, func(w http.ResponseWriter, r *http.Request) { route.serve(h, w, r) })
	}
}
