package accounthttp

import (
	"net/http"
	"strings"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/routecatalog"
)

// viewerRoutes stands in for the API's route metadata: each pattern is an
// unsafe route a library viewer may call.
func viewerRoutes(patterns ...string) *routecatalog.Mux {
	mux := routecatalog.New()

	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		mux.Register(routecatalog.Route{Method: method, Path: path, Role: access.Viewer}, func(http.ResponseWriter, *http.Request) {})
	}

	return mux
}
