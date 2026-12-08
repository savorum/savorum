// Package sqlite is Savorum's persistence: the schema, its migrations, and the
// repository implementations the application services are constructed with. It
// depends on the domain packages and never the other way round.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/savorum/savorum/internal/access"

	"github.com/savorum/savorum/internal/assets"
)

var _ assets.Repository = (*AssetStore)(nil)

// AuthorizeAssetIngest checks current editor authority before reading upload bytes.
func (s *AssetStore) AuthorizeAssetIngest(ctx context.Context) error {
	return s.authorizeScope(ctx, access.Editor)
}

// RegisterStoredAsset records blob in the current library. A re-upload of
// unreferenced bytes restarts their garbage-collection grace period.
func (s *AssetStore) RegisterStoredAsset(ctx context.Context, blob assets.Blob, orphanedAt time.Time) (assets.Blob, error) {
	if err := s.authorizeScope(ctx, access.Editor); err != nil {
		return assets.Blob{}, err
	}

	var phashArg any
	if blob.PHash != nil {
		phashArg = int64(*blob.PHash) //nolint:gosec // SQLite stores 64-bit integer values as signed int64, preserving bit pattern
	}

	return inTxResult(ctx, s.core, "stored asset registration", func(transaction *sql.Tx) (assets.Blob, error) {
		result, err := transaction.ExecContext(ctx, `
		INSERT INTO assets (
			id, content_hash, media_type, size, storage_key, created_at, orphaned_at, phash
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (content_hash) DO UPDATE SET
			storage_key = excluded.storage_key,
			phash = COALESCE(assets.phash, excluded.phash),
			orphaned_at = CASE
				WHEN EXISTS (
					SELECT 1 FROM retained_asset_references
					WHERE retained_asset_references.asset_id = assets.id
				) THEN NULL
				ELSE excluded.orphaned_at
			END
		WHERE assets.media_type = excluded.media_type
		  AND assets.size = excluded.size
		  AND (assets.storage_key IS NULL OR assets.storage_key = excluded.storage_key)`,
			blob.ID, blob.ContentHash, blob.MediaType, blob.Size, blob.StorageKey,
			formatTime(blob.CreatedAt), formatTime(orphanedAt), phashArg,
		)
		if err != nil {
			return assets.Blob{}, fmt.Errorf("upsert stored asset: %w", err)
		}

		affected, err := result.RowsAffected()
		if err != nil {
			return assets.Blob{}, fmt.Errorf("read stored asset upsert result: %w", err)
		}

		if affected != 1 {
			return assets.Blob{}, fmt.Errorf("asset metadata conflicts with its content hash: %w", assets.ErrInvalid)
		}

		if _, err := transaction.ExecContext(ctx, "INSERT INTO library_assets(library_id,asset_id) VALUES(?,?) ON CONFLICT DO NOTHING", scopeID(ctx), blob.ID); err != nil {
			return assets.Blob{}, fmt.Errorf("register library asset: %w", err)
		}

		registered, err := scanBlob(transaction.QueryRowContext(ctx, storedAssetQuery, blob.ID, scopeID(ctx)))
		if err != nil {
			return assets.Blob{}, fmt.Errorf("read registered asset: %w", err)
		}

		return registered, nil
	})
}

// ReuseStoredAsset authorizes ingestion of bytes the current library already
// registers. Unreferenced bytes restart their garbage-collection grace period.
func (s *AssetStore) ReuseStoredAsset(ctx context.Context, id assets.ID, orphanedAt time.Time) (assets.Blob, error) {
	if err := s.authorizeScope(ctx, access.Editor); err != nil {
		return assets.Blob{}, err
	}

	return inTxResult(ctx, s.core, "stored asset reuse", func(transaction *sql.Tx) (assets.Blob, error) {
		if _, err := transaction.ExecContext(ctx, `
		UPDATE assets SET orphaned_at = ?
		WHERE id = ? AND orphaned_at IS NOT NULL
		  AND EXISTS(SELECT 1 FROM library_assets WHERE asset_id = assets.id AND library_id = ?)`,
			formatTime(orphanedAt), id, scopeID(ctx)); err != nil {
			return assets.Blob{}, fmt.Errorf("refresh reused asset: %w", err)
		}

		blob, err := scanBlob(transaction.QueryRowContext(ctx, storedAssetQuery, id, scopeID(ctx)))
		if errors.Is(err, sql.ErrNoRows) {
			return assets.Blob{}, assets.ErrNotFound
		}

		if err != nil {
			return assets.Blob{}, fmt.Errorf("read reused asset: %w", err)
		}

		return blob, nil
	})
}

const storedAssetQuery = `
	SELECT id, content_hash, media_type, size, storage_key, created_at, orphaned_at, phash
	FROM assets WHERE id = ? AND storage_key IS NOT NULL
	  AND EXISTS(SELECT 1 FROM library_assets WHERE asset_id = assets.id AND library_id = ?)`

// GetStoredAsset returns the stored blob identified by id.
func (s *AssetStore) GetStoredAsset(ctx context.Context, id assets.ID) (assets.Blob, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return assets.Blob{}, err
	}

	blob, err := scanBlob(s.db.QueryRowContext(ctx, storedAssetQuery, id, scopeID(ctx)))
	if errors.Is(err, sql.ErrNoRows) {
		return assets.Blob{}, assets.ErrNotFound
	}

	if err != nil {
		return assets.Blob{}, fmt.Errorf("read stored asset: %w", err)
	}

	return blob, nil
}

// StoredAssetExists reports whether any library on the instance registers id
// with stored bytes. It is a maintenance query and is not library-scoped.
func (s *AssetStore) StoredAssetExists(ctx context.Context, id assets.ID) (bool, error) {
	if err := requireSystem(ctx); err != nil {
		return false, err
	}

	var exists bool
	if err := s.db.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM assets WHERE id = ? AND storage_key IS NOT NULL)", id,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("check stored asset: %w", err)
	}

	return exists, nil
}

// ListStoredAssets returns every blob with filesystem storage.
func (s *AssetStore) ListStoredAssets(ctx context.Context) ([]assets.Blob, error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}

	return queryList(ctx, s.db, "stored assets", `
		SELECT id, content_hash, media_type, size, storage_key, created_at, orphaned_at, phash
		FROM assets WHERE storage_key IS NOT NULL ORDER BY id`, scanBlob)
}

// ListOrphanedAssets returns unreferenced blobs orphaned no later than cutoff.
func (s *AssetStore) ListOrphanedAssets(ctx context.Context, cutoff time.Time, limit int) ([]assets.Blob, error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}

	return queryList(ctx, s.db, "orphaned assets", `
		SELECT id, content_hash, media_type, size, storage_key, created_at, orphaned_at, phash
		FROM assets
		WHERE orphaned_at IS NOT NULL
		  AND orphaned_at <= ?
		  AND NOT EXISTS (
			SELECT 1 FROM retained_asset_references
			WHERE retained_asset_references.asset_id = assets.id
		  )
		ORDER BY orphaned_at, id
		LIMIT ?`, scanBlob, formatTime(cutoff), limit)
}

// DeleteOrphanedAsset deletes eligible metadata after deleteBlob removes its bytes.
func (s *AssetStore) DeleteOrphanedAsset(ctx context.Context, id assets.ID, cutoff time.Time, deleteBlob func(assets.Blob) error) (bool, error) {
	if err := requireSystem(ctx); err != nil {
		return false, err
	}

	ctx = capacityCleanup(ctx)

	if deleteBlob == nil {
		return false, errors.New("delete orphaned asset blob callback is required")
	}

	s.snapshots.Lock()
	defer s.snapshots.Unlock()

	connection, err := s.db.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("acquire orphaned asset connection: %w", err)
	}
	defer connection.Close()

	if _, err := connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return false, fmt.Errorf("begin orphaned asset deletion: %w", err)
	}

	committed := false
	defer func() {
		if !committed {
			_, _ = connection.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
	}()

	row := connection.QueryRowContext(ctx, `
		SELECT id, content_hash, media_type, size, storage_key, created_at, orphaned_at, phash
		FROM assets
		WHERE id = ?
		  AND orphaned_at IS NOT NULL
		  AND orphaned_at <= ?
		  AND NOT EXISTS (
			SELECT 1 FROM retained_asset_references
			WHERE retained_asset_references.asset_id = assets.id
		  )`, id, formatTime(cutoff))

	blob, err := scanBlob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("recheck orphaned asset: %w", err)
	}

	if err := deleteBlob(blob); err != nil {
		return false, err
	}

	result, err := connection.ExecContext(ctx, "DELETE FROM assets WHERE id = ?", id)
	if err != nil {
		return false, fmt.Errorf("delete orphaned asset metadata: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read orphaned asset delete result: %w", err)
	}

	if affected != 1 {
		return false, errors.New("orphaned asset disappeared during deletion")
	}

	if _, err := connection.ExecContext(ctx, "COMMIT"); err != nil {
		return false, fmt.Errorf("commit orphaned asset deletion: %w", err)
	}

	committed = true

	return true, nil
}

func scanBlob(source rowScanner) (assets.Blob, error) {
	var (
		blob       assets.Blob
		storageKey sql.NullString
		createdAt  string
		orphanedAt sql.NullString
		phashVal   sql.NullInt64
	)
	if err := source.Scan(
		&blob.ID, &blob.ContentHash, &blob.MediaType, &blob.Size,
		&storageKey, &createdAt, &orphanedAt, &phashVal,
	); err != nil {
		return assets.Blob{}, err
	}

	if phashVal.Valid {
		val := uint64(phashVal.Int64) //nolint:gosec // SQLite signed int64 represents 64-bit uint64 pHash bit pattern
		blob.PHash = &val
	}

	if storageKey.Valid {
		blob.StorageKey = storageKey.String
	}

	var err error

	blob.CreatedAt, err = parseTime(createdAt, "asset created_at")
	if err != nil {
		return assets.Blob{}, err
	}

	if blob.OrphanedAt, err = parseNullableTime(orphanedAt, "asset orphaned_at"); err != nil {
		return assets.Blob{}, err
	}

	return blob, nil
}
