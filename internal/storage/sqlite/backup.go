package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/memoryspace"
	sqliteDriver "modernc.org/sqlite"
)

type onlineBackuper interface {
	NewBackup(string) (*sqliteDriver.Backup, error)
}

// CreateSnapshot creates an online SQLite backup from one read transaction and
// invokes finishSnapshot with its schema version and listed assets. Writers
// continue while it runs; orphaned asset deletion waits until finishSnapshot
// has copied every listed blob.
func (s *DB) CreateSnapshot(ctx context.Context, databaseDestination string, finishSnapshot func(int, []assets.Blob) error) error {
	return s.createSnapshot(ctx, databaseDestination, 0, 0, finishSnapshot)
}

// CreateBoundedSnapshot bounds both database pages and asset rows before copying.
func (s *DB) CreateBoundedSnapshot(ctx context.Context, databaseDestination string, maxBytes int64, maxAssets int, finishSnapshot func(int, []assets.Blob) error) error {
	if maxBytes < 1 || maxAssets < 1 {
		return errors.New("snapshot byte and asset bounds must be positive")
	}

	return s.createSnapshot(ctx, databaseDestination, maxBytes, maxAssets, finishSnapshot)
}

func (s *core) createSnapshot(ctx context.Context, databaseDestination string, maxBytes int64, maxAssets int, finishSnapshot func(int, []assets.Blob) error) error {
	if finishSnapshot == nil {
		return errors.New("snapshot asset callback is required")
	}

	s.snapshots.RLock()
	defer s.snapshots.RUnlock()

	connection, err := s.db.reader().Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire snapshot connection: %w", err)
	}
	defer connection.Close()

	if _, err := connection.ExecContext(ctx, "BEGIN"); err != nil {
		return fmt.Errorf("begin coherent snapshot: %w", err)
	}

	defer func() { _, _ = connection.ExecContext(context.WithoutCancel(ctx), "ROLLBACK") }()

	// BEGIN and this SELECT pin the WAL read snapshot for sqlite3_backup_step.
	var schemaVersion int
	if err := connection.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&schemaVersion); err != nil {
		return fmt.Errorf("read snapshot schema version: %w", err)
	}

	if err := snapshotPageBound(ctx, connection, maxBytes); err != nil {
		return err
	}

	var inventoryBytes uint64
	if err := connection.QueryRowContext(ctx, `SELECT COALESCE(SUM(2048+4*(length(id)+length(content_hash)+length(media_type)+length(storage_key))),0) FROM assets WHERE storage_key IS NOT NULL`).Scan(&inventoryBytes); err != nil {
		return fmt.Errorf("inspect snapshot metadata capacity: %w", err)
	}

	releaseInventory, err := memoryspace.Shared.Reserve(inventoryBytes, 16<<20)
	if err != nil {
		return fmt.Errorf("reserve snapshot metadata: %w", err)
	}
	defer releaseInventory()

	rows, err := connection.QueryContext(ctx, `
		SELECT id, content_hash, media_type, size, storage_key, created_at, orphaned_at, phash
		FROM assets WHERE storage_key IS NOT NULL ORDER BY id`)
	if err != nil {
		return fmt.Errorf("query snapshot assets: %w", err)
	}

	blobs := []assets.Blob{}

	defer rows.Close()

	for rows.Next() {
		if maxAssets > 0 && len(blobs) >= maxAssets {
			return errors.New("SQLite snapshot exceeds its asset count bound")
		}

		blob, err := scanBlob(rows)
		if err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan snapshot asset: %w", err)
		}

		blobs = append(blobs, blob)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate snapshot assets: %w", err)
	}

	if err := rows.Close(); err != nil {
		return fmt.Errorf("close snapshot assets: %w", err)
	}

	if err := copySnapshotDatabase(ctx, connection, databaseDestination, maxBytes); err != nil {
		return err
	}

	return finishSnapshot(schemaVersion, blobs)
}

func snapshotPageBound(ctx context.Context, connection *sql.Conn, maxBytes int64) error {
	if maxBytes > 0 {
		var pages, size int64
		if err := connection.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
			return fmt.Errorf("read snapshot page count: %w", err)
		}

		if err := connection.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); err != nil {
			return fmt.Errorf("read snapshot page size: %w", err)
		}

		if pages < 0 || size < 1 || pages > maxBytes/size {
			return errors.New("SQLite snapshot exceeds its byte bound")
		}
	}

	return nil
}

// copySnapshotDatabase copies the database as seen by connection's open read
// transaction.
func copySnapshotDatabase(ctx context.Context, backupConnection *sql.Conn, destination string, maxBytes int64) error {
	if err := backupConnection.Raw(func(raw any) error {
		backuper, ok := raw.(onlineBackuper)
		if !ok {
			return errors.New("SQLite driver does not support online backup")
		}

		backup, err := backuper.NewBackup(destination)
		if err != nil {
			return fmt.Errorf("start online SQLite backup: %w", err)
		}

		pages := int32(-1)
		if maxBytes > 0 {
			pages = 128
		}

		for {
			if err := ctx.Err(); err != nil {
				_ = backup.Finish()
				return err
			}

			more, err := backup.Step(pages)
			if err != nil {
				_ = backup.Finish()
				return fmt.Errorf("copy SQLite backup pages: %w", err)
			}

			if !more {
				break
			}
		}

		return backup.Finish()
	}); err != nil {
		return fmt.Errorf("create online SQLite backup: %w", err)
	}

	return nil
}
