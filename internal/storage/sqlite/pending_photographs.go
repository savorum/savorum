package sqlite

import (
	"context"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/library"
)

// ListPendingPhotographs lists recipes with deferred photographs across every
// library, so only system work without a principal may call it.
func (s *LibraryStore) ListPendingPhotographs(ctx context.Context, after library.EntryID, limit int) ([]library.PendingPhotographs, error) {
	if _, ok := identity.FromContext(ctx); ok || !access.IsSystem(ctx) {
		return nil, access.ErrForbidden
	}

	return queryList(ctx, s.db, "read recipes with pending photographs", `
		SELECT r.library_id, r.id
		FROM library_recipes r JOIN libraries l ON l.id = r.library_id
		WHERE r.deleted_at IS NULL AND l.deleted_at IS NULL AND r.id > ?
		  AND json_array_length(r.document_json, '$.extensions_raw."x-org.savorum.pending-images".deferred') > 0
		ORDER BY r.id
		LIMIT ?`, func(row rowScanner) (library.PendingPhotographs, error) {
		var entry library.PendingPhotographs

		err := row.Scan(&entry.LibraryID, &entry.EntryID)

		return entry, err
	}, string(after), limit)
}
