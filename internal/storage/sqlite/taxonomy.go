package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/savorum/savorum/internal/access"

	"github.com/savorum/savorum/internal/library"
)

// CreateTag stores a new tag.
func (s *LibraryStore) CreateTag(ctx context.Context, tag library.Tag) error {
	return s.inAuthorizedTx(ctx, access.Editor, "creation", func(tx *sql.Tx) error {
		if err := recordCreation(ctx, tx, tag.ID); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx, `
			INSERT INTO tags (library_id,id, name, normalized_name, color, revision, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			scopeID(ctx), tag.ID, tag.Name, library.NormalizeName(tag.Name), nullableString(tag.Color), tag.Revision,
			formatTime(tag.CreatedAt), formatTime(tag.UpdatedAt))
		if err != nil {
			if isConstraint(err) {
				return tagConflict(ctx, tx, tag)
			}

			return fmt.Errorf("insert tag: %w", err)
		}

		return nil
	})
}

// GetTag returns the tag identified by id.
func (s *LibraryStore) GetTag(ctx context.Context, id string) (library.Tag, error) {
	if err := s.scopedObject(ctx, "tags", id, access.Viewer); err != nil {
		return library.Tag{}, err
	}

	tag, err := scanTag(s.db.QueryRowContext(ctx, `
		SELECT id, name, COALESCE(color, ''), revision, created_at, updated_at
		FROM tags WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return library.Tag{}, library.ErrNotFound
	}

	if err != nil {
		return library.Tag{}, fmt.Errorf("read tag: %w", err)
	}

	return tag, nil
}

// ListTags returns tags in their display order.
func (s *LibraryStore) ListTags(ctx context.Context) ([]library.Tag, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	result, err := queryList(ctx, s.db, "tags", `
		SELECT id, name, COALESCE(color, ''), revision, created_at, updated_at
		FROM tags WHERE library_id=? ORDER BY name COLLATE NOCASE, id`, scanTag, scopeID(ctx))
	if err != nil {
		return nil, err
	}

	counts, err := s.labelCounts(ctx, "recipe_tags", "tag_id")
	if err != nil {
		return nil, err
	}

	for index := range result {
		result[index].RecipeCount = counts[result[index].ID]
	}

	return result, nil
}

// ReplaceTag updates a tag when its revision matches expectedRevision.
func (s *LibraryStore) ReplaceTag(ctx context.Context, expectedRevision uint64, tag library.Tag) (library.Tag, error) {
	if err := s.scopedObject(ctx, "tags", tag.ID, access.Editor); err != nil {
		return library.Tag{}, err
	}

	var current uint64
	if err := s.db.QueryRowContext(ctx, "SELECT revision FROM tags WHERE id = ?", tag.ID).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return library.Tag{}, library.ErrNotFound
	} else if err != nil {
		return library.Tag{}, fmt.Errorf("read tag revision: %w", err)
	}

	if current != expectedRevision {
		return library.Tag{}, &library.PreconditionError{Expected: expectedRevision, Current: current}
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE tags
		SET name = ?, normalized_name = ?, color = ?, revision = revision + 1, updated_at = ?
		WHERE id = ? AND revision = ?`,
		tag.Name, library.NormalizeName(tag.Name), nullableString(tag.Color), formatTime(tag.UpdatedAt), tag.ID, expectedRevision)
	if err != nil {
		if isConstraint(err) {
			return library.Tag{}, tagConflict(ctx, s.db, tag)
		}

		return library.Tag{}, fmt.Errorf("update tag: %w", err)
	}

	if affected, err := result.RowsAffected(); err != nil {
		return library.Tag{}, fmt.Errorf("read tag update result: %w", err)
	} else if affected != 1 {
		return library.Tag{}, &library.PreconditionError{Expected: expectedRevision, Current: current}
	}

	return s.GetTag(ctx, tag.ID)
}

// DeleteTag removes a tag, and takes it off every recipe that carries it, when
// its revision matches expectedRevision.
func (s *LibraryStore) DeleteTag(ctx context.Context, id string, expectedRevision uint64, timestamp time.Time) error {
	return s.removeTaxonomy(ctx, tagTaxonomy, id, expectedRevision, nil, timestamp)
}

// MergeTag replaces a tag with targetID when the source revision matches.
func (s *LibraryStore) MergeTag(ctx context.Context, id string, expectedRevision uint64, targetID string, timestamp time.Time) error {
	return s.removeTaxonomy(ctx, tagTaxonomy, id, expectedRevision, &targetID, timestamp)
}

// CreateFacet stores a new facet.
func (s *LibraryStore) CreateFacet(ctx context.Context, facet library.Facet) error {
	return s.inAuthorizedTx(ctx, access.Editor, "creation", func(tx *sql.Tx) error {
		if err := recordCreation(ctx, tx, facet.ID); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx, `
			INSERT INTO facets (library_id,id, kind, name, normalized_name, revision, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			scopeID(ctx), facet.ID, facet.Kind, facet.Value, library.NormalizeName(facet.Value), facet.Revision,
			formatTime(facet.CreatedAt), formatTime(facet.UpdatedAt))
		if err != nil {
			if isConstraint(err) {
				return facetConflict(ctx, tx, facet)
			}

			return fmt.Errorf("insert facet: %w", err)
		}

		return nil
	})
}

// GetFacet returns the facet identified by id.
func (s *LibraryStore) GetFacet(ctx context.Context, id string) (library.Facet, error) {
	if err := s.scopedObject(ctx, "facets", id, access.Viewer); err != nil {
		return library.Facet{}, err
	}

	facet, err := scanFacet(s.db.QueryRowContext(ctx, `
		SELECT id, kind, name, revision, created_at, updated_at
		FROM facets WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return library.Facet{}, library.ErrNotFound
	}

	if err != nil {
		return library.Facet{}, fmt.Errorf("read facet: %w", err)
	}

	return facet, nil
}

// ListFacets returns facets of kind in their display order.
func (s *LibraryStore) ListFacets(ctx context.Context, kind library.FacetKind) ([]library.Facet, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	query := `SELECT id, kind, name, revision, created_at, updated_at FROM facets WHERE library_id=?`
	args := []any{scopeID(ctx)}

	if kind != "" {
		query += " AND kind = ?"

		args = append(args, kind)
	}

	query += " ORDER BY kind, name COLLATE NOCASE, id"

	result, err := queryList(ctx, s.db, "facets", query, scanFacet, args...)
	if err != nil {
		return nil, err
	}

	counts, err := s.labelCounts(ctx, "recipe_facets", "facet_id")
	if err != nil {
		return nil, err
	}

	for index := range result {
		result[index].RecipeCount = counts[result[index].ID]
	}

	return result, nil
}

// ReplaceFacet updates a facet when its revision matches expectedRevision.
func (s *LibraryStore) ReplaceFacet(ctx context.Context, expectedRevision uint64, facet library.Facet) (library.Facet, error) {
	if err := s.scopedObject(ctx, "facets", facet.ID, access.Editor); err != nil {
		return library.Facet{}, err
	}

	var current uint64
	if err := s.db.QueryRowContext(ctx, "SELECT revision FROM facets WHERE id = ?", facet.ID).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return library.Facet{}, library.ErrNotFound
	} else if err != nil {
		return library.Facet{}, fmt.Errorf("read facet revision: %w", err)
	}

	if current != expectedRevision {
		return library.Facet{}, &library.PreconditionError{Expected: expectedRevision, Current: current}
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE facets
		SET kind = ?, name = ?, normalized_name = ?, revision = revision + 1, updated_at = ?
		WHERE id = ? AND revision = ?`,
		facet.Kind, facet.Value, library.NormalizeName(facet.Value), formatTime(facet.UpdatedAt), facet.ID, expectedRevision)
	if err != nil {
		if isConstraint(err) {
			return library.Facet{}, facetConflict(ctx, s.db, facet)
		}

		return library.Facet{}, fmt.Errorf("update facet: %w", err)
	}

	if affected, err := result.RowsAffected(); err != nil {
		return library.Facet{}, fmt.Errorf("read facet update result: %w", err)
	} else if affected != 1 {
		return library.Facet{}, &library.PreconditionError{Expected: expectedRevision, Current: current}
	}

	return s.GetFacet(ctx, facet.ID)
}

// DeleteFacet removes a facet, and takes it off every recipe that carries it,
// when its revision matches expectedRevision.
func (s *LibraryStore) DeleteFacet(ctx context.Context, id string, expectedRevision uint64, timestamp time.Time) error {
	return s.removeTaxonomy(ctx, facetTaxonomy, id, expectedRevision, nil, timestamp)
}

type taxonomyTable struct{ table, assignments, column string }

var (
	tagTaxonomy   = taxonomyTable{"tags", "recipe_tags", "tag_id"}
	facetTaxonomy = taxonomyTable{"facets", "recipe_facets", "facet_id"}
)

//nolint:gosec // Only tagTaxonomy and facetTaxonomy supply SQL identifiers.
func (s *LibraryStore) removeTaxonomy(ctx context.Context, kind taxonomyTable, id string, expected uint64, target *string, at time.Time) error {
	if target != nil {
		if err := s.scopedObject(ctx, kind.table, *target, access.Editor); err != nil {
			return err
		}
	}

	if err := s.scopedObject(ctx, kind.table, id, access.Editor); err != nil {
		return err
	}

	return s.inTx(ctx, "remove "+kind.table, func(tx *sql.Tx) error {
		if err := requireTaxonomyRevision(ctx, tx, kind.table, id, expected); err != nil {
			return err
		}

		if target != nil {
			if err := kind.checkMergeTarget(ctx, tx, id, *target); err != nil {
				return err
			}
		}

		if err := advanceAssignedOrganizationRevisions(ctx, tx, kind.assignments, kind.column, id, at); err != nil {
			return err
		}

		if target != nil {
			move := "INSERT OR IGNORE INTO " + kind.assignments + " (entry_id," + kind.column + ") SELECT entry_id,? FROM " + kind.assignments + " WHERE " + kind.column + "=?"
			if _, err := tx.ExecContext(ctx, move, *target, id); err != nil {
				return fmt.Errorf("move %s assignments: %w", kind.table, err)
			}
		}

		if _, err := tx.ExecContext(ctx, "DELETE FROM "+kind.assignments+" WHERE "+kind.column+"=?", id); err != nil {
			return fmt.Errorf("remove %s assignments: %w", kind.table, err)
		}

		_, err := tx.ExecContext(ctx, "DELETE FROM "+kind.table+" WHERE id=? AND revision=?", id, expected)

		return operationError("remove "+kind.table, err)
	})
}

// MergeFacet replaces a facet with targetID when the source revision matches.
func (s *LibraryStore) MergeFacet(ctx context.Context, id string, expectedRevision uint64, targetID string, timestamp time.Time) error {
	return s.removeTaxonomy(ctx, facetTaxonomy, id, expectedRevision, &targetID, timestamp)
}

func requireTaxonomyRevision(ctx context.Context, tx *sql.Tx, table, id string, expected uint64) error {
	var current uint64

	query := "SELECT revision FROM " + table + " WHERE id = ?"
	if err := tx.QueryRowContext(ctx, query, id).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	} else if err != nil {
		return fmt.Errorf("read taxonomy revision: %w", err)
	}

	if current != expected {
		return &library.PreconditionError{Expected: expected, Current: current}
	}

	return nil
}

func (kind taxonomyTable) checkMergeTarget(ctx context.Context, tx *sql.Tx, id, target string) error {
	query := "SELECT 1 FROM tags WHERE id=?"
	args := []any{target}

	if kind == facetTaxonomy {
		query = "SELECT kind=(SELECT kind FROM facets WHERE id=?) FROM facets WHERE id=?"
		args = []any{id, target}
	}

	var compatible bool

	err := tx.QueryRowContext(ctx, query, args...).Scan(&compatible)
	if errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	}

	if err != nil {
		return fmt.Errorf("read taxonomy merge target: %w", err)
	}

	if !compatible {
		return library.ErrConflict
	}

	return nil
}

func advanceAssignedOrganizationRevisions(ctx context.Context, tx *sql.Tx, assignmentTable, idColumn, id string, timestamp time.Time) error {
	//nolint:gosec // the concatenated text is placeholders and column constants; every value is a bound argument
	query := `UPDATE recipe_organization_state
		SET revision = revision + 1, updated_at = ?
		WHERE entry_id IN (SELECT entry_id FROM ` + assignmentTable + ` WHERE ` + idColumn + ` = ?)`
	if _, err := tx.ExecContext(ctx, query, formatTime(timestamp), id); err != nil {
		return fmt.Errorf("advance affected organization revisions: %w", err)
	}

	return nil
}

func scanTag(source rowScanner) (library.Tag, error) {
	var (
		tag                  library.Tag
		createdAt, updatedAt string
	)
	if err := source.Scan(&tag.ID, &tag.Name, &tag.Color, &tag.Revision, &createdAt, &updatedAt); err != nil {
		return library.Tag{}, err
	}

	var err error

	tag.CreatedAt, err = parseTime(createdAt, "tag created_at")
	if err != nil {
		return library.Tag{}, err
	}

	tag.UpdatedAt, err = parseTime(updatedAt, "tag updated_at")
	if err != nil {
		return library.Tag{}, err
	}

	return tag, nil
}

func scanFacet(source rowScanner) (library.Facet, error) {
	var (
		facet                library.Facet
		createdAt, updatedAt string
	)
	if err := source.Scan(&facet.ID, &facet.Kind, &facet.Value, &facet.Revision, &createdAt, &updatedAt); err != nil {
		return library.Facet{}, err
	}

	var err error

	facet.CreatedAt, err = parseTime(createdAt, "facet created_at")
	if err != nil {
		return library.Facet{}, err
	}

	facet.UpdatedAt, err = parseTime(updatedAt, "facet updated_at")
	if err != nil {
		return library.Facet{}, err
	}

	return facet, nil
}

func (s *LibraryStore) labelCounts(ctx context.Context, table, column string) (map[string]uint64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT assignment.`+column+`, COUNT(*)
		FROM `+table+` AS assignment
		JOIN library_recipes AS recipes ON recipes.id = assignment.entry_id
		WHERE recipes.library_id = ? AND recipes.deleted_at IS NULL
		GROUP BY assignment.`+column, scopeID(ctx))
	if err != nil {
		return nil, fmt.Errorf("count label recipes: %w", err)
	}
	defer rows.Close()

	counts := map[string]uint64{}

	for rows.Next() {
		var (
			id    string
			count uint64
		)

		if err := rows.Scan(&id, &count); err != nil {
			return nil, fmt.Errorf("scan label count: %w", err)
		}

		counts[id] = count
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate label counts: %w", err)
	}

	return counts, nil
}

func tagConflict(ctx context.Context, db rowQueryer, tag library.Tag) error {
	return nameConflict(ctx, db, `SELECT EXISTS (SELECT 1 FROM tags WHERE library_id = ? AND normalized_name = ? AND id <> ?)`,
		scopeID(ctx), library.NormalizeName(tag.Name), tag.ID)
}

func facetConflict(ctx context.Context, db rowQueryer, facet library.Facet) error {
	return nameConflict(ctx, db, `SELECT EXISTS (SELECT 1 FROM facets WHERE library_id = ? AND kind = ? AND normalized_name = ? AND id <> ?)`,
		scopeID(ctx), facet.Kind, library.NormalizeName(facet.Value), facet.ID)
}

func nameConflict(ctx context.Context, db rowQueryer, query string, args ...any) error {
	var taken bool
	if err := db.QueryRowContext(ctx, query, args...).Scan(&taken); err != nil {
		return fmt.Errorf("check name conflict: %w", err)
	}

	if taken {
		return library.ErrNameInUse
	}

	return library.ErrConflict
}
