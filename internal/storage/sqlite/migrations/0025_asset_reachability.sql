-- An asset is retained by any of these references. Orphan marking and the
-- collector read this definition so they cannot disagree about ownership.
CREATE VIEW retained_asset_references (asset_id) AS
SELECT asset_id FROM recipe_revision_assets
UNION ALL
SELECT cover_asset_id FROM books WHERE cover_asset_id IS NOT NULL
UNION ALL
SELECT cover_asset_id FROM book_revisions WHERE cover_asset_id IS NOT NULL
UNION ALL
SELECT asset_id FROM recipe_source_attachments
UNION ALL
SELECT asset_id FROM recipe_source_import_baseline_assets;

-- A retained reference keeps an asset reachable regardless of a timestamp
-- recorded while another owner still existed.
UPDATE assets
SET orphaned_at = NULL
WHERE orphaned_at IS NOT NULL
  AND EXISTS (
      SELECT 1
      FROM retained_asset_references
      WHERE retained_asset_references.asset_id = assets.id
  );

DROP TRIGGER books_attach_cover_asset;
DROP TRIGGER books_replace_cover_asset;
DROP TRIGGER books_release_cover_asset;

CREATE TRIGGER books_attach_cover_asset
AFTER INSERT ON books
WHEN new.cover_asset_id IS NOT NULL
BEGIN
    UPDATE assets SET orphaned_at = NULL WHERE id = new.cover_asset_id;
END;

CREATE TRIGGER books_replace_cover_asset
AFTER UPDATE OF cover_asset_id ON books
BEGIN
    UPDATE assets SET orphaned_at = NULL WHERE id = new.cover_asset_id;
    UPDATE assets
    SET orphaned_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
    WHERE id = old.cover_asset_id
      AND old.cover_asset_id IS NOT new.cover_asset_id
      AND NOT EXISTS (
          SELECT 1
          FROM retained_asset_references
          WHERE retained_asset_references.asset_id = assets.id
      );
END;

CREATE TRIGGER books_release_cover_asset
AFTER DELETE ON books
WHEN old.cover_asset_id IS NOT NULL
BEGIN
    UPDATE assets
    SET orphaned_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
    WHERE id = old.cover_asset_id
      AND NOT EXISTS (
          SELECT 1
          FROM retained_asset_references
          WHERE retained_asset_references.asset_id = assets.id
      );
END;
