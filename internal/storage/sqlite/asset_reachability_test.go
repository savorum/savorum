package sqlite_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/storage/files"
	"github.com/savorum/savorum/internal/storage/sqlite"
	"github.com/savorum/savorum/internal/units"
)

const reachabilityGracePeriod = 24 * time.Hour

type reachabilityFixture struct {
	store   *sqlite.Store
	assets  *assets.Service
	library *library.Services
	now     time.Time
}

func newReachabilityFixture(t *testing.T) *reachabilityFixture {
	t.Helper()

	root := t.TempDir()

	store, err := sqlite.OpenStores(access.SystemContext(context.Background()), filepath.Join(root, "library.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	blobStore, err := files.NewAssetStore(filepath.Join(root, "assets"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}

	fixture := &reachabilityFixture{store: store, now: time.Date(2026, time.September, 10, 12, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return fixture.now }

	if fixture.assets, err = assets.NewService(store, blobStore, assets.WithClock(clock)); err != nil {
		t.Fatal(err)
	}

	if fixture.library, err = library.NewServices(store, units.DefaultCatalog(), library.WithClock(clock)); err != nil {
		t.Fatal(err)
	}

	return fixture
}

func (f *reachabilityFixture) ingest(t *testing.T, content string) assets.Blob {
	t.Helper()

	size := int64(len(content))

	blob, err := f.assets.Ingest(access.SystemContext(context.Background()), bytes.NewReader([]byte(content)), assets.IngestOptions{Size: &size, MediaType: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}

	return blob
}

// assertOrphanedAt checks the asset's grace period start; nil means a retained
// reference still holds it.
func (f *reachabilityFixture) assertOrphanedAt(t *testing.T, id assets.ID, want *time.Time) {
	t.Helper()

	metadata, err := f.assets.Metadata(access.SystemContext(context.Background()), id)
	if err != nil {
		t.Fatal(err)
	}

	switch {
	case want == nil && metadata.OrphanedAt != nil:
		t.Fatalf("asset orphaned at %v while a retained reference exists", metadata.OrphanedAt)
	case want != nil && metadata.OrphanedAt == nil:
		t.Fatalf("asset has no orphan timestamp, want %v", want)
	case want != nil && !metadata.OrphanedAt.Equal(*want):
		t.Fatalf("asset orphaned at %v, want the last reference's removal time %v", metadata.OrphanedAt, want)
	}
}

func (f *reachabilityFixture) assertCollectedAfterGracePeriod(t *testing.T, id assets.ID) {
	t.Helper()

	ctx := access.SystemContext(context.Background())

	removed, err := f.assets.CollectGarbage(ctx, reachabilityGracePeriod)
	if err != nil || removed != 0 {
		t.Fatalf("asset collected inside its grace period: removed=%d err=%v", removed, err)
	}

	f.now = f.now.Add(reachabilityGracePeriod + time.Second)

	if removed, err = f.assets.CollectGarbage(ctx, reachabilityGracePeriod); err != nil || removed < 1 {
		t.Fatalf("asset not collected after its grace period: removed=%d err=%v", removed, err)
	}

	if _, err := f.assets.Metadata(ctx, id); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("collected asset remains readable: %v", err)
	}
}

func TestAssetGracePeriodStartsWhenLastReferenceIsPurged(t *testing.T) {
	ctx := access.SystemContext(context.Background())
	fixture := newReachabilityFixture(t)
	blob := fixture.ingest(t, "shared cover and source image")

	book, err := fixture.library.CreateBook(ctx, library.Book{
		Kind: library.BookPersonal, Title: "Shared cover", CoverAssetID: string(blob.ID),
	})
	if err != nil {
		t.Fatal(err)
	}

	document := testfixture.Document()
	document.ID = "shared-source-document"

	entry, err := fixture.library.Create(ctx, document)
	if err != nil {
		t.Fatal(err)
	}

	if err := fixture.store.AttachSource(ctx, library.SourceAttachment{
		EntryID: entry.ID, Revision: entry.Revision, AssetID: string(blob.ID),
		Filename: "shared.png", MediaType: blob.MediaType, Size: blob.Size,
	}); err != nil {
		t.Fatal(err)
	}

	fixture.assertOrphanedAt(t, blob.ID, nil)

	// The book stops referencing the shared image first.
	if err := fixture.library.DeleteBook(ctx, book.ID, book.Revision); err != nil {
		t.Fatal(err)
	}

	if err := fixture.library.PurgeBook(ctx, book.ID, book.Revision+1); err != nil {
		t.Fatal(err)
	}

	fixture.assertOrphanedAt(t, blob.ID, nil)

	// The recipe source outlives the book by two grace periods, so the image
	// must not become collectable until the recipe purge starts a new one.
	fixture.now = fixture.now.Add(2 * reachabilityGracePeriod)

	trashed, err := fixture.library.Trash(ctx, entry.ID, entry.Revision)
	if err != nil {
		t.Fatal(err)
	}

	if err := fixture.library.Purge(ctx, entry.ID, trashed.Revision); err != nil {
		t.Fatal(err)
	}

	purgedAt := fixture.now
	fixture.assertOrphanedAt(t, blob.ID, &purgedAt)
	fixture.assertCollectedAfterGracePeriod(t, blob.ID)
}

func TestAssetGracePeriodStartsWhenARefreshDropsItFromTheSourceBaseline(t *testing.T) {
	ctx := access.SystemContext(context.Background())
	fixture := newReachabilityFixture(t)

	// An uploaded source image starts pending, with its own orphan timestamp.
	blob := fixture.ingest(t, "source-only image")

	document := testfixture.Document()
	document.ID = "baseline-source-document"
	snapshot := document
	snapshot.Assets = []recipe.Asset{{ID: "source", Path: "assets/source.txt", MediaType: blob.MediaType, SHA256: blob.ContentHash, Size: blob.Size}}

	// The chosen recipe leaves the image out, so only the baseline retains it.
	imported, err := fixture.store.ImportMany(ctx, []library.ImportMutation{{ID: "baseline-entry", Recipe: document, SourceSnapshot: &snapshot, Timestamp: fixture.now}})
	if err != nil {
		t.Fatal(err)
	}

	fixture.assertOrphanedAt(t, blob.ID, nil)

	// The baseline outlives the upload by two grace periods before a refresh
	// replaces it with a source that no longer has the image.
	fixture.now = fixture.now.Add(2 * reachabilityGracePeriod)

	refreshed := document
	refreshed.Title += " revised"
	expected := imported[0].Recipe

	if _, err := fixture.store.ImportMany(ctx, []library.ImportMutation{{
		ID: "baseline-entry", ExpectedRevision: imported[0].Revision, ExpectedRecipe: &expected,
		Recipe: refreshed, SourceSnapshot: &refreshed, Timestamp: fixture.now,
	}}); err != nil {
		t.Fatal(err)
	}

	releasedAt := fixture.now
	fixture.assertOrphanedAt(t, blob.ID, &releasedAt)
	fixture.assertCollectedAfterGracePeriod(t, blob.ID)
}
