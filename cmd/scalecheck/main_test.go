package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/app"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/devtools/scalefixture"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/storage/files"
	"github.com/savorum/savorum/internal/storage/sqlite/sqlitetest"
	"github.com/savorum/savorum/internal/units"
)

func TestSeededBrowseWorkload(t *testing.T) {
	ctx := context.Background()

	store, err := sqlitetest.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	blobs, err := files.NewAssetStore(t.TempDir(), 64<<20)
	if err != nil {
		t.Fatal(err)
	}

	if err := scalefixture.Seed(ctx, store.DB, blobs, 100); err != nil {
		t.Fatal(err)
	}

	assetService, err := assets.NewService(store, blobs)
	if err != nil {
		t.Fatal(err)
	}

	application, err := app.New(app.SQLite(store.DB), units.DefaultCatalog(), app.Options{Assets: assetService})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := application.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	// Exercise the request resolver, rather than passing the seeder's principal
	// to the read: both sides must independently choose the same persisted user.
	if err := requestScaleEndpoint(ctx, application, 100, "/api/v1/recipes?q=favorite%3Atrue&limit=50", fixtureLabelCounts(100)); err != nil {
		t.Fatal(err)
	}

	principal, err := store.LocalPrincipal(ctx)
	if err != nil {
		t.Fatal(err)
	}

	ctx = access.WithLibrary(identity.WithPrincipal(ctx, principal), "default")
	if err := verifyFixture(ctx, store.DB, 100, scalefixture.Policy()); err != nil {
		t.Fatal(err)
	}

	service, err := library.NewServices(store, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	var measured []string

	measure := func(name string, _ int, fn func() error) error {
		measured = append(measured, name)
		return fn()
	}
	if _, err := benchmarkReads(ctx, application, service, 100, 1, true, measure); err != nil {
		t.Fatal(err)
	}

	for _, required := range []string{"list", "search", "filter", "pagination", "tags", "facets", "library_total", "image_card"} {
		if !slices.Contains(measured, required) {
			t.Errorf("browse omits %s", required)
		}
	}

	for _, excluded := range []string{"open", "image_original", "image_reader"} {
		if slices.Contains(measured, excluded) {
			t.Errorf("browse includes %s", excluded)
		}
	}

	if err := store.DeleteFacet(ctx, "fscale-course-0", 1, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := verifyFixture(ctx, store.DB, 100, scalefixture.Policy()); err == nil {
		t.Error("accepted a fixture with missing facets")
	}

	if err := requestScaleEndpoint(ctx, application, 100, "/api/v1/recipes?limit=50", fixtureLabelCounts(100)); err == nil {
		t.Error("accepted recipe summaries with missing facets")
	}
}

func TestTaxonomyResponseRequiresRecipeCounts(t *testing.T) {
	labels := fixtureLabelCounts(100)

	for path, prefix := range map[string]string{"/api/v1/tags": "tscale", "/api/v1/facets": "fscale-"} {
		var items []map[string]string

		for id := range labels {
			if strings.HasPrefix(id, prefix) {
				items = append(items, map[string]string{"id": id})
			}
		}

		body, err := json.Marshal(map[string]any{"items": items})
		if err != nil {
			t.Fatal(err)
		}

		if err := verifyTaxonomyResponse(body, path, 100, labels); err == nil {
			t.Errorf("%s accepted missing counts", path)
		}
	}
}
