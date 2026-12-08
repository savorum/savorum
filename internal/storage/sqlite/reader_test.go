package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/assets"
)

func insertTestAsset(t *testing.T, store *Store, index int, orphanedAt any) assets.ID {
	t.Helper()

	hash := fmt.Sprintf("%064x", index)
	id := "sha256:" + hash

	if _, err := store.db.ExecContext(access.SystemContext(t.Context()), `INSERT INTO assets(id,content_hash,media_type,size,storage_key,created_at,orphaned_at) VALUES(?,?,?,?,?,?,?)`,
		id, hash, "image/png", 1, "sha256/"+hash[:2]+"/"+hash[2:4]+"/"+hash, time.Now().Format(time.RFC3339Nano), orphanedAt); err != nil {
		t.Fatal(err)
	}

	return assets.ID(id)
}

func holdWriter(t *testing.T, store *Store) func() {
	t.Helper()

	connection, err := store.db.Conn(access.SystemContext(t.Context()))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := connection.ExecContext(access.SystemContext(t.Context()), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}

	return func() {
		_, _ = connection.ExecContext(context.WithoutCancel(access.SystemContext(t.Context())), "ROLLBACK")
		_ = connection.Close()
	}
}

func TestReadersResolveTheWritersFunctions(t *testing.T) {
	store, err := OpenStores(t.Context(), filepath.Join(t.TempDir(), "savorum.db"), WithReaders(2))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	writer := savorumFunctions(t, store.db.raw)
	if len(writer) == 0 {
		t.Fatal("the writer resolves no Savorum SQL functions")
	}

	if reader := savorumFunctions(t, store.db.read); !slices.Equal(reader, writer) {
		t.Fatalf("reader functions = %v, want the writer's %v", reader, writer)
	}
}

func savorumFunctions(t *testing.T, db *sql.DB) []string {
	t.Helper()

	rows, err := db.QueryContext(t.Context(), "SELECT DISTINCT name FROM pragma_function_list WHERE name GLOB 'savorum_*' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var names []string

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}

		names = append(names, name)
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	return names
}

func TestReadsProceedWhileWriterTransactionIsOpen(t *testing.T) {
	store, err := OpenStores(access.SystemContext(t.Context()), filepath.Join(t.TempDir(), "savorum.db"), WithReaders(2))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	release := holdWriter(t, store)
	defer release()

	ctx, cancel := context.WithTimeout(access.SystemContext(t.Context()), 5*time.Second)
	defer cancel()

	if _, err := store.SchemaVersion(ctx); err != nil {
		t.Fatal("read waited for the writer:", err)
	}

	tx, err := store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal("read-only transaction waited for the writer:", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "CREATE TABLE refused(id INTEGER)"); err == nil {
		t.Fatal("read-only connection accepted a write")
	}
}

func TestSnapshotDoesNotBlockWritersAndKeepsOneState(t *testing.T) {
	root := t.TempDir()

	store, err := OpenStores(access.SystemContext(t.Context()), filepath.Join(root, "savorum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	insertTestAsset(t, store, 1, nil)

	release := holdWriter(t, store)
	listed, finish := make(chan []assets.Blob, 1), make(chan struct{})
	result := make(chan error, 1)
	destination := filepath.Join(root, "snapshot.db")

	go func() {
		result <- store.CreateSnapshot(access.SystemContext(t.Context()), destination, func(_ int, blobs []assets.Blob) error {
			listed <- blobs

			<-finish

			return nil
		})
	}()

	var blobs []assets.Blob
	select {
	case blobs = <-listed:
	case err := <-result:
		t.Fatal("snapshot failed:", err)
	case <-time.After(10 * time.Second):
		t.Fatal("snapshot waited for the writer")
	}

	release()
	insertTestAsset(t, store, 2, nil)
	close(finish)

	if err := <-result; err != nil {
		t.Fatal(err)
	}

	if len(blobs) != 1 {
		t.Fatalf("snapshot listed %d assets", len(blobs))
	}

	copied, err := sql.Open("sqlite", "file:"+filepath.ToSlash(destination)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()

	var count int
	if err := copied.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM assets").Scan(&count); err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("snapshot database has %d assets, listed 1", count)
	}
}

func TestOrphanDeletionWaitsForSnapshot(t *testing.T) {
	root := t.TempDir()

	store, err := OpenStores(access.SystemContext(t.Context()), filepath.Join(root, "savorum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	orphanedAt := time.Now().Add(-time.Hour).UTC()
	id := insertTestAsset(t, store, 1, formatTime(orphanedAt))

	copying, finish := make(chan struct{}), make(chan struct{})
	snapshot := make(chan error, 1)

	go func() {
		snapshot <- store.CreateSnapshot(access.SystemContext(t.Context()), filepath.Join(root, "snapshot.db"), func(int, []assets.Blob) error {
			close(copying)
			<-finish

			return nil
		})
	}()

	<-copying

	removed := make(chan struct{})
	deletion := make(chan error, 1)

	go func() {
		_, err := store.DeleteOrphanedAsset(access.SystemContext(t.Context()), id, time.Now().UTC(), func(assets.Blob) error {
			close(removed)
			return nil
		})
		deletion <- err
	}()

	select {
	case <-removed:
		t.Fatal("orphan bytes were removed while a snapshot was copying them")
	case <-time.After(200 * time.Millisecond):
	}

	close(finish)

	if err := <-snapshot; err != nil {
		t.Fatal(err)
	}

	if err := <-deletion; err != nil {
		t.Fatal(err)
	}

	select {
	case <-removed:
	default:
		t.Fatal("orphan deletion did not run after the snapshot")
	}
}

func TestDefaultReadersIsBounded(t *testing.T) {
	previous := runtime.GOMAXPROCS(0)

	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	for _, tc := range []struct {
		procs int
		want  int
	}{
		{1, 2},
		{4, 4},
		{64, maxDefaultReaders},
	} {
		runtime.GOMAXPROCS(tc.procs)

		if got := DefaultReaders(); got != tc.want {
			t.Fatalf("DefaultReaders() with GOMAXPROCS=%d = %d, want %d", tc.procs, got, tc.want)
		}
	}

	runtime.GOMAXPROCS(64)

	store, err := OpenStores(t.Context(), filepath.Join(t.TempDir(), "savorum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if got := store.db.read.Stats().MaxOpenConnections; got != maxDefaultReaders {
		t.Fatalf("reader pool MaxOpenConnections = %d, want %d", got, maxDefaultReaders)
	}
}
