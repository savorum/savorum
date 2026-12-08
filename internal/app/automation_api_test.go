package app_test

import (
	"net/http"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

func TestExportJobsProduceADownloadableArtifact(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	entry := h.recipe()
	queued := decode[map[string]any](t, h.send(http.MethodPost, "/api/v1/export-jobs", map[string]any{"format": "sref", "recipes": []string{entry}}, http.StatusAccepted))
	path := "/api/v1/jobs/" + text(t, queued, "id")

	finished := h.waitFor(path)
	if finished["state"] != "completed" {
		t.Fatalf("export job = %v", finished)
	}

	h.send(http.MethodGet, path+"/items", nil, http.StatusOK)
	h.send(http.MethodGet, text(t, finished, "download_url"), nil, http.StatusOK)
}

const recipeText = `Tomato Soup

Ingredients
- 2 cups tomatoes
- 1 cup water

Instructions
1. Simmer the tomatoes in the water.
2. Blend until smooth.
`

func TestImportJobsAreReviewedCommittedAndCancelled(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	queue := func(key string) string {
		job := decode[map[string]any](t, h.send(http.MethodPost, "/api/v1/import-jobs", map[string]any{"kind": "text", "text": recipeText, "policy": "preview-only"}, http.StatusAccepted, "Idempotency-Key", key))

		return "/api/v1/jobs/" + text(t, job, "id")
	}

	reviewed := queue("review")
	if state := h.waitFor(reviewed)["state"]; state != "awaiting-review" {
		t.Fatalf("import job state = %v", state)
	}

	h.send(http.MethodGet, reviewed+"/preview", nil, http.StatusOK)

	current := h.send(http.MethodGet, reviewed, nil, http.StatusOK)
	h.send(http.MethodPost, reviewed+"/commit", map[string]any{"policy": "allow-warnings"}, http.StatusOK, "If-Match", current.Header().Get("ETag"))

	settled := h.waitFor(reviewed)
	if settled["state"] != "completed" || settled["finished"] != float64(1) || settled["id"] != settled["import_job_id"] {
		t.Fatalf("committed import = %v", settled)
	}

	replayed := decode[map[string]any](t, h.send(http.MethodPost, reviewed+"/commit", map[string]any{"policy": "allow-warnings"}, http.StatusOK))
	if replayed["id"] != settled["id"] || replayed["revision"] != settled["revision"] {
		t.Fatalf("replayed commit = %v", replayed)
	}

	items := decode[struct {
		Items []struct {
			Status string
			Import *struct{ Title string }
		}
	}](t, h.send(http.MethodGet, reviewed+"/items", nil, http.StatusOK))
	if len(items.Items) != 1 || items.Items[0].Status != "succeeded" || items.Items[0].Import == nil || items.Items[0].Import.Title == "" {
		t.Fatalf("committed items = %+v", items.Items)
	}

	final := h.send(http.MethodGet, reviewed, nil, http.StatusOK)
	if final.Header().Get("ETag") == current.Header().Get("ETag") {
		t.Fatal("completed import retained review ETag")
	}

	h.send(http.MethodPost, reviewed+"/resume", nil, http.StatusPreconditionFailed, "If-Match", current.Header().Get("ETag"))

	cancelled := queue("cancel")
	h.waitFor(cancelled)
	current = h.send(http.MethodGet, cancelled, nil, http.StatusOK)
	h.send(http.MethodPost, cancelled+"/cancel", nil, http.StatusOK, "If-Match", current.Header().Get("ETag"))

	if state := decode[map[string]any](t, h.send(http.MethodGet, cancelled, nil, http.StatusOK))["state"]; state != "cancelled" {
		t.Fatalf("cancelled import job state = %v", state)
	}
}

func TestAnInterruptedExportJobIsResumed(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	entry := h.recipe()
	queued := decode[map[string]any](t, h.send(http.MethodPost, "/api/v1/export-jobs", map[string]any{"format": "sref", "recipes": []string{entry}}, http.StatusAccepted))
	path := "/api/v1/jobs/" + text(t, queued, "id")
	h.waitFor(path)

	account := decode[struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}](t, h.send(http.MethodGet, "/api/v1/account", nil, http.StatusOK))

	// A process that stopped mid-job leaves it interrupted; the state is
	// recorded directly because a test cannot stop the process.
	ctx := access.WithLibrary(identity.WithPrincipal(t.Context(), identity.Principal{UserID: account.User.ID, InstanceAdmin: true}), "default")

	record, err := h.store.AutomationJob(ctx, text(t, queued, "id"))
	if err != nil {
		t.Fatal(err)
	}

	record.Job.State = "interrupted"

	if err := h.store.SaveAutomationJob(ctx, &record); err != nil {
		t.Fatal(err)
	}

	current := h.send(http.MethodGet, path, nil, http.StatusOK)
	h.send(http.MethodPost, path+"/resume", nil, http.StatusOK, "If-Match", current.Header().Get("ETag"))

	if state := decode[map[string]any](t, h.send(http.MethodGet, path, nil, http.StatusOK))["state"]; state == "interrupted" {
		t.Fatal("resumed export job is still interrupted")
	}
}

func TestBulkFacetsUpdatesRecipeOrganization(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	entry := h.recipe()
	facet := decode[struct {
		ID string `json:"id"`
	}](t, h.send(http.MethodPost, "/api/v1/facets", map[string]any{"kind": "course", "value": "Dinner"}, http.StatusCreated))

	org := decode[struct {
		Revision uint64 `json:"revision"`
	}](t, h.send(http.MethodGet, "/api/v1/recipes/"+entry+"/organization", nil, http.StatusOK))

	applied := decode[struct {
		Items []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Revision uint64 `json:"revision"`
		} `json:"items"`
	}](t, h.send(http.MethodPost, "/api/v1/bulk/recipes/facets", map[string]any{
		"items":      []map[string]any{{"id": entry, "revision": org.Revision}},
		"add_facets": []string{facet.ID},
	}, http.StatusOK))

	if len(applied.Items) != 1 || applied.Items[0].Status != "succeeded" || applied.Items[0].Revision <= org.Revision {
		t.Fatalf("bulk facets = %+v", applied)
	}

	after := decode[struct {
		FacetIDs []string `json:"facet_ids"`
	}](t, h.send(http.MethodGet, "/api/v1/recipes/"+entry+"/organization", nil, http.StatusOK))

	if len(after.FacetIDs) != 1 || after.FacetIDs[0] != facet.ID {
		t.Fatalf("organization facets = %v, want [%s]", after.FacetIDs, facet.ID)
	}
}
