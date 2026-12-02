package v1

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/savorum/savorum/internal/access"
)

func TestOperationsDeclareTheLibraryRoleTheirWritesNeed(t *testing.T) {
	t.Parallel()

	handler, _, _ := testAPI(t)

	for _, check := range []struct {
		method, path string
		role         access.Role
	}{
		{http.MethodGet, "/api/v1/recipes", access.Viewer},
		{http.MethodPost, "/api/v1/recipes", access.Editor},
		{http.MethodPost, "/api/v1/recipes/import-package", access.Editor},
		{http.MethodPost, "/api/v1/recipes/lookup", access.Viewer},
		{http.MethodPost, "/api/v1/books/lookup", access.Viewer},
		{http.MethodPost, "/api/v1/ingredient-lines/parse", access.Viewer},
		{http.MethodPut, "/api/v1/recipes/r1/organization", access.Viewer},
		{http.MethodPost, "/api/v1/recipes/r1/cookings", access.Viewer},
		{http.MethodPost, "/api/v1/saved-views", access.Viewer},
		{http.MethodDelete, "/api/v1/saved-views/v1", access.Viewer},
		{http.MethodPost, "/api/v1/shopping/lists/l1/changes", access.Viewer},
		{http.MethodPost, "/api/v1/shopping/lists", access.Editor},
		{http.MethodPost, "/api/v1/shopping/lists/l1/apply", access.Editor},
		{http.MethodPost, "/api/v1/exports/sref-bundle", access.Viewer},
		{http.MethodPost, "/api/v1/print/documents", access.Viewer},
	} {
		request := httptest.NewRequestWithContext(t.Context(), check.method, check.path, nil)
		if role := handler.LibraryRole(request); role != check.role {
			t.Errorf("%s %s needs %s, want %s", check.method, check.path, role, check.role)
		}
	}

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/capabilities", nil)
	if route, found := handler.Match(request); !found || !route.Public {
		t.Fatalf("capabilities route = %+v, %t", route, found)
	}
}

func TestOnlyTheBulkReadIsOpenToViewers(t *testing.T) {
	t.Parallel()

	for action, viewer := range map[string]bool{"read": true, "trash": false, "restore": false, "tags": false, "facets": false, "book": false} {
		operation := bulkOperation(action)

		got := true
		for key, value := range viewerWrite() {
			got = got && operation[key] == value
		}

		if got != viewer {
			t.Errorf("bulk %s viewer=%t", action, got)
		}
	}
}
