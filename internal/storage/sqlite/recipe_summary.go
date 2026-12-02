package sqlite

import (
	"context"
	"fmt"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/storage/sqlite/recipequery"
)

// summaryColumns are read by scanSummaryTotal, in order. Per-reader values come
// from recipequery, so a summary shows what filters and sorts read.
func summaryColumns(scope recipequery.Scope) recipequery.Fragment {
	return recipequery.Concat(recipequery.SQL(`recipes.id, recipes.document_id, recipes.title, recipes.description,
		recipes.authors_json, recipes.active_time, recipes.total_time, recipes.revision,
		recipes.created_at, recipes.updated_at, recipes.deleted_at,
		primary_usage.asset_id, primary_usage.local_asset_id,
		COALESCE(primary_blob.media_type, ''), COALESCE(primary_usage.alt, ''),
		COALESCE(primary_usage.caption, ''), primary_blob.storage_key IS NOT NULL, `),
		recipequery.Favorite(), recipequery.SQL(", "), scope.TimesCooked(), recipequery.SQL(", "),
		recipequery.LastCooked(), recipequery.SQL(", recipes.language"))
}

// summaryImageJoins add each recipe's primary image.
const summaryImageJoins = `
		LEFT JOIN recipe_revision_assets AS primary_usage
		  ON primary_usage.entry_id = recipes.id
		 AND primary_usage.revision = recipes.revision
		 AND primary_usage.asset_id = recipes.primary_asset_id
		 AND primary_usage.is_primary = 1
		LEFT JOIN assets AS primary_blob ON primary_blob.id = primary_usage.asset_id`

// summariesByID reads summaries for the given entries, in the given order.
func (s *LibraryStore) summariesByID(ctx context.Context, ids []library.EntryID) ([]library.Summary, error) {
	if len(ids) == 0 {
		return []library.Summary{}, nil
	}

	args := make([]any, len(ids))
	for index, id := range ids {
		args[index] = id
	}

	scope := queryScope(ctx)
	query := recipequery.Concat(recipequery.SQL("SELECT "), summaryColumns(scope), recipequery.SQL(" FROM library_recipes AS recipes"),
		scope.UserState(), recipequery.SQL(summaryImageJoins+" WHERE recipes.id IN ("+recipequery.Placeholders(len(ids))+")", args...))

	rows, err := s.db.QueryContext(ctx, query.SQL, query.Args...)
	if err != nil {
		return nil, fmt.Errorf("query library recipes: %w", err)
	}
	defer rows.Close()

	byID := make(map[library.EntryID]library.Summary, len(ids))

	for rows.Next() {
		entry, _, err := scanSummaryTotal(rows, false)
		if err != nil {
			return nil, fmt.Errorf("scan library recipe: %w", err)
		}

		byID[entry.ID] = entry
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate library recipes: %w", err)
	}

	entries := make([]library.Summary, 0, len(ids))
	for _, id := range ids {
		if entry, ok := byID[id]; ok {
			entries = append(entries, entry)
		}
	}

	return entries, nil
}

func (s *LibraryStore) populateRecipeSummaryAssociations(ctx context.Context, entries []library.Summary) error {
	if len(entries) == 0 {
		return nil
	}

	indexes := make(map[library.EntryID]int, len(entries))

	args := make([]any, len(entries))
	for index := range entries {
		indexes[entries[index].ID] = index
		args[index] = entries[index].ID
	}

	placeholders := sqlPlaceholders(len(entries))

	rows, err := s.db.QueryContext(ctx, `
		SELECT recipe_tags.entry_id, tags.id, tags.name, COALESCE(tags.color, '')
		FROM recipe_tags
		JOIN tags ON tags.id = recipe_tags.tag_id
		WHERE recipe_tags.entry_id IN (`+placeholders+`)
		ORDER BY recipe_tags.entry_id, tags.name COLLATE NOCASE, tags.id`, args...)
	if err != nil {
		return fmt.Errorf("query batched recipe tags: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			entryID library.EntryID
			tag     library.Tag
		)
		if err := rows.Scan(&entryID, &tag.ID, &tag.Name, &tag.Color); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan batched recipe tag: %w", err)
		}

		if index, ok := indexes[entryID]; ok {
			entries[index].Tags = append(entries[index].Tags, tag)
		}
	}

	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate batched recipe tags: %w", err)
	}

	if err := rows.Close(); err != nil {
		return fmt.Errorf("close batched recipe tags: %w", err)
	}

	if err := s.appendSummaryFacets(ctx, entries, indexes, args, placeholders); err != nil {
		return err
	}

	// Curated membership and cookbook provenance are reported separately.
	if err := s.appendSummaryBooks(ctx, entries, indexes, args, `
		SELECT book_entries.entry_id, books.id, books.kind, books.title
		FROM book_entries
		JOIN books ON books.id = book_entries.book_id
		WHERE book_entries.entry_id IN (`+placeholders+`)
		ORDER BY book_entries.entry_id, books.title COLLATE NOCASE, books.id`,
		func(summary *library.Summary, book library.BookSummary) {
			summary.Books = append(summary.Books, book)
		}); err != nil {
		return fmt.Errorf("query batched recipe book membership: %w", err)
	}

	if err := s.appendSummaryBooks(ctx, entries, indexes, args, `
		SELECT DISTINCT recipe_sources.entry_id, books.id, books.kind, books.title
		FROM recipe_sources
		JOIN books ON books.id = recipe_sources.publication_book_id
		WHERE recipe_sources.entry_id IN (`+placeholders+`)
		ORDER BY recipe_sources.entry_id, books.title COLLATE NOCASE, books.id`,
		func(summary *library.Summary, book library.BookSummary) {
			summary.SourceBooks = append(summary.SourceBooks, book)
		}); err != nil {
		return fmt.Errorf("query batched recipe source books: %w", err)
	}

	return nil
}

func (s *LibraryStore) appendSummaryFacets(ctx context.Context, entries []library.Summary, indexes map[library.EntryID]int, args []any, placeholders string) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT recipe_facets.entry_id, facets.id, facets.kind, facets.name
		FROM recipe_facets
		JOIN facets ON facets.id = recipe_facets.facet_id
		WHERE recipe_facets.entry_id IN (`+placeholders+`)
		ORDER BY recipe_facets.entry_id, facets.kind, facets.name COLLATE NOCASE, facets.id`, args...)
	if err != nil {
		return fmt.Errorf("query batched recipe facets: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			entryID library.EntryID
			facet   library.Facet
		)
		if err := rows.Scan(&entryID, &facet.ID, &facet.Kind, &facet.Value); err != nil {
			return fmt.Errorf("scan batched recipe facet: %w", err)
		}

		if index, ok := indexes[entryID]; ok {
			entries[index].Facets = append(entries[index].Facets, facet)
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate batched recipe facets: %w", err)
	}

	return nil
}

func (s *LibraryStore) appendSummaryBooks(
	ctx context.Context,
	entries []library.Summary,
	indexes map[library.EntryID]int,
	args []any,
	query string,
	collect func(*library.Summary, library.BookSummary),
) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query summary books: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			entryID library.EntryID
			book    library.BookSummary
		)
		if err := rows.Scan(&entryID, &book.ID, &book.Kind, &book.Title); err != nil {
			return fmt.Errorf("scan summary book: %w", err)
		}

		if index, ok := indexes[entryID]; ok {
			collect(&entries[index], book)
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate summary books: %w", err)
	}

	return nil
}
