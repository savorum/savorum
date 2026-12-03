package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/library"
)

var emptyTestDatabase = testfixture.DatabaseTemplate(func(path string) error {
	store, err := OpenStores(access.SystemContext(context.Background()), path)
	if err != nil {
		return err
	}

	return store.Close()
})

// OpenTestStore opens an isolated copy of a migrated empty database.
// Migration and file-policy tests use Open directly.
// Store joins every domain of one database for tests that cross domains.
type Store struct {
	*core
	*DB
	*LibraryStore
	*AssetStore
	*AccountStore
	*InstanceStore
	*PlanningStore
	*IntegrationStore
}

// Stores joins every domain of db.
func Stores(db *DB) *Store {
	return &Store{
		core: db.core, DB: db, LibraryStore: NewLibraryStore(db), AssetStore: NewAssetStore(db), AccountStore: NewAccountStore(db),
		InstanceStore: NewInstanceStore(db), PlanningStore: NewPlanningStore(db), IntegrationStore: NewIntegrationStore(db),
	}
}

// LocalPrincipal resolves the local account.
func (s *Store) LocalPrincipal(ctx context.Context) (identity.Principal, error) {
	return s.AccountStore.LocalPrincipal(ctx)
}

// OpenStores opens path and joins every domain of the database.
func OpenStores(ctx context.Context, path string, options ...OpenOption) (*Store, error) {
	db, err := Open(ctx, path, options...)
	if err != nil {
		return nil, err
	}

	return Stores(db), nil
}

func OpenTestStore(ctx context.Context, t testing.TB) *Store {
	t.Helper()

	path, err := emptyTestDatabase(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	store, err := OpenStores(ctx, path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	return store
}

func TestStoreFixturesKeepIndependentState(t *testing.T) {
	t.Parallel()

	ctx := access.SystemContext(t.Context())
	first := OpenTestStore(ctx, t)
	second := OpenTestStore(ctx, t)

	firstID, err := first.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}

	secondID, err := second.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if firstID == secondID {
		t.Fatal("fixtures share an instance identity")
	}

	stamp := time.Now()
	if err := first.CreateTag(ctx, library.Tag{ID: "fixture-only", Name: "First fixture", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}); err != nil {
		t.Fatal(err)
	}

	for _, store := range []*Store{second, OpenTestStore(ctx, t)} {
		tags, err := store.ListTags(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if len(tags) != 0 {
			t.Fatal("fixture mutation leaked into another database")
		}
	}
}
