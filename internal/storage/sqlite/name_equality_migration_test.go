package sqlite

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

// TestNameEqualityMigrationRefoldsNamesAndIndexesTrash upgrades names stored
// with the earlier lowercase rule, including two that fold to one name, and a
// trashed recipe that typo-tolerant search did not index.
func TestNameEqualityMigrationRefoldsNamesAndIndexesTrash(t *testing.T) {
	t.Parallel()

	ctx := access.SystemContext(t.Context())
	if err := registerSearchFunctions(); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "name-equality-upgrade.db")

	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}

	partial := Stores(&DB{&core{db: &writerDB{raw: database}, dsn: path, path: path}})

	t.Cleanup(func() { _ = partial.Close() })

	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}

	for index, migration := range migrations[:21] {
		if err := partial.applyMigration(ctx, migration, index == 0); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().UTC()

	for _, fixture := range []struct {
		id, author string
	}{{"tagged", "Julia Child"}, {"trashed", "Ottolenghi"}} {
		document := testfixture.Document()
		document.ID = recipe.RecipeID(fixture.id)
		document.Authors = []recipe.Author{{Name: fixture.author}}

		entry := library.Entry{ID: library.EntryID(fixture.id), Recipe: document, Revision: 1, CreatedAt: now, UpdatedAt: now}
		if err := partial.Create(ctx, entry, library.RevisionMetadata{Cause: library.RevisionCauseAPI}); err != nil {
			t.Fatal(err)
		}
	}

	timestamp := now.Format(time.RFC3339Nano)

	for _, tag := range []struct{ id, name string }{
		{"street", "Straße"}, {"cream", "Crème"}, {"measure", "Maß"}, {"mass", "MASS"},
	} {
		if _, err := database.ExecContext(ctx, `INSERT INTO tags(id,name,normalized_name,revision,created_at,updated_at) VALUES(?,?,?,1,?,?)`,
			tag.id, tag.name, strings.ToLower(tag.name), timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
	}

	for _, tag := range []string{"street", "cream"} {
		if _, err := database.ExecContext(ctx, `INSERT INTO recipe_tags(entry_id,tag_id) VALUES('tagged',?)`, tag); err != nil {
			t.Fatal(err)
		}
	}

	earlier, err := library.NewServices(partial, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := earlier.Trash(ctx, "trashed", 1); err != nil {
		t.Fatal(err)
	}

	if err := partial.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := OpenStores(ctx, path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	service, err := library.NewServices(store, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	for query, state := range map[string]library.State{
		"tag:STRASSE":    library.StateActive,
		"tag:crème":      library.StateActive,
		"Otolenghi":      library.StateTrash,
		"tag:\"Straße\"": library.StateActive,
	} {
		items, err := service.List(ctx, library.ListOptions{Query: query, State: state})
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}

		var found []library.EntryID
		for _, item := range items {
			found = append(found, item.ID)
		}

		want := []library.EntryID{"tagged"}
		if state == library.StateTrash {
			want = []library.EntryID{"trashed"}
		}

		if !slices.Equal(found, want) {
			t.Errorf("%s in %s matches %v, want %v", query, state, found, want)
		}
	}
}
