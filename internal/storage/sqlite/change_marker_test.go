package sqlite

import (
	"path/filepath"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

func TestChangeMarkerFollowsCommittedRowChanges(t *testing.T) {
	ctx := access.SystemContext(t.Context())
	path := filepath.Join(t.TempDir(), "savorum.db")

	store, err := OpenStores(ctx, path, WithSQLiteHeadroom())
	if err != nil {
		t.Fatal(err)
	}

	opened := marker(t, store)

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = OpenStores(ctx, path, WithSQLiteHeadroom())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	if reopened := marker(t, store); reopened != opened {
		t.Fatal("reopening an unchanged database replaced the change marker")
	}

	if _, err := store.db.ExecContext(ctx, "UPDATE libraries SET name=name WHERE id='missing'"); err != nil {
		t.Fatal(err)
	}

	if marker(t, store) != opened {
		t.Fatal("a write that changed no rows replaced the change marker")
	}

	principal, err := store.LocalPrincipal(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.CreateLibrary(access.WithLibrary(identity.WithPrincipal(ctx, principal), "default"), "Second"); err != nil {
		t.Fatal(err)
	}

	changed := marker(t, store)
	if changed == opened {
		t.Fatal("a committed change kept the change marker")
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tx.ExecContext(ctx, "UPDATE libraries SET name='Rolled back'"); err != nil {
		t.Fatal(err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	if marker(t, store) != changed {
		t.Fatal("a rolled back change replaced the change marker")
	}
}

func TestUnfencedOpenReplacesChangeMarkerOnEachCommit(t *testing.T) {
	ctx := access.SystemContext(t.Context())
	path := filepath.Join(t.TempDir(), "savorum.db")

	store, err := OpenStores(ctx, path, WithSQLiteHeadroom())
	if err != nil {
		t.Fatal(err)
	}

	fenced := marker(t, store)

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = OpenStores(ctx, path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	if marker(t, store) != fenced {
		t.Fatal("reopening an unchanged database without a capacity fence replaced the change marker")
	}

	principal, err := store.LocalPrincipal(ctx)
	if err != nil {
		t.Fatal(err)
	}

	libCtx := access.WithLibrary(identity.WithPrincipal(ctx, principal), "default")
	if _, err := store.CreateLibrary(libCtx, "Second"); err != nil {
		t.Fatal(err)
	}

	first := marker(t, store)
	if first == fenced {
		t.Fatal("first committed write on unfenced writer kept the change marker")
	}

	if _, err := store.CreateLibrary(libCtx, "Third"); err != nil {
		t.Fatal(err)
	}

	if second := marker(t, store); second == first {
		t.Fatal("second committed write on unfenced writer kept the change marker")
	}
}

func marker(t *testing.T, store *Store) string {
	t.Helper()

	token, err := store.ChangeMarker(access.SystemContext(t.Context()))
	if err != nil || len(token) != 32 {
		t.Fatalf("change marker %q: %v", token, err)
	}

	return token
}
