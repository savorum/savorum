package sqlite

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/meal"
)

// SuggestRecipes reads a bounded recipe projection using the supported search grammar.
func (s *LibraryStore) SuggestRecipes(ctx context.Context, q string, limit, offset int) ([]library.Summary, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	search, err := library.ParseSearchQuery(q)
	if err != nil {
		return nil, err
	}

	values, _, err := s.listRecipePage(ctx, library.ListOptions{Query: q, Search: search, State: library.StateActive, Sort: library.ListSortRelevance, Limit: limit, Offset: offset}, false)

	return values, err
}

// LookupRecipes reads display projections for explicit library entry IDs.
func (s *LibraryStore) LookupRecipes(ctx context.Context, ids []string) ([]library.Summary, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return []library.Summary{}, nil
	}

	keys := make([]library.EntryID, len(ids))
	for i, id := range ids {
		keys[i] = library.EntryID(id)
	}

	values, _, err := s.listRecipePage(ctx, library.ListOptions{EntryIDs: keys, State: library.StateActive, Sort: library.ListSortTitleAsc, Limit: len(ids)}, false)
	if err != nil {
		return nil, err
	}

	trashed, _, err := s.listRecipePage(ctx, library.ListOptions{EntryIDs: keys, State: library.StateTrash, Sort: library.ListSortTitleAsc, Limit: len(ids)}, false)

	return append(values, trashed...), err
}

// SuggestBooks reads a bounded page without book memberships.
func (s *LibraryStore) SuggestBooks(ctx context.Context, q string, limit, offset int) ([]library.BookSelectionSummary, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	return s.selectBooks(ctx, nil, q, limit, offset)
}

// LookupBooks reads display metadata for explicit book IDs.
func (s *LibraryStore) LookupBooks(ctx context.Context, ids []string) ([]library.BookSelectionSummary, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return []library.BookSelectionSummary{}, nil
	}

	return s.selectBooks(ctx, ids, "", len(ids), 0)
}

// selectBooks reads the selected library; callers authorize it.
func (s *LibraryStore) selectBooks(ctx context.Context, ids []string, q string, limit, offset int) ([]library.BookSelectionSummary, error) {
	where := "library_id=? AND deleted_at IS NULL"
	args := []any{scopeID(ctx)}

	if len(ids) > 0 {
		where += " AND id IN (" + sqlPlaceholders(len(ids)) + ")"
		for _, id := range ids {
			args = append(args, id)
		}
	} else {
		where += " AND (instr(savorum_author_name(title),savorum_author_name(?))>0 OR instr(savorum_author_name(author),savorum_author_name(?))>0 OR instr(savorum_author_name(subtitle),savorum_author_name(?))>0)"

		args = append(args, q, q, q)
	}

	args = append(args, limit, offset)

	return queryPartialList(ctx, s.db, "read selections", `SELECT id,revision,kind,title,subtitle,author,editor,edition,COALESCE(cover_asset_id,'') FROM books WHERE `+where+` ORDER BY title COLLATE NOCASE,id LIMIT ? OFFSET ?`, func(row rowScanner) (library.BookSelectionSummary, error) {
		var v library.BookSelectionSummary
		if err := row.Scan(&v.ID, &v.Revision, &v.Kind, &v.Title, &v.Subtitle, &v.Author, &v.Editor, &v.Edition, &v.CoverAssetID); err != nil {
			return library.BookSelectionSummary{}, fmt.Errorf("scan book selection: %w", err)
		}

		return v, nil
	}, args...)
}

// SuggestSavedMeals reads names and dish counts without loading dishes.
func (s *LibraryStore) SuggestSavedMeals(ctx context.Context, q string, limit, offset int) ([]meal.SavedMealSummary, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, err
	}

	return queryPartialList(ctx, s.db, "read selections", `SELECT id,revision,name,(SELECT json_group_array(display_name) FROM (SELECT display_name FROM saved_meal_dishes WHERE saved_meal_id=saved_meals.id ORDER BY position,id)),(SELECT count(*) FROM saved_meal_dishes WHERE saved_meal_id=saved_meals.id) FROM saved_meals WHERE library_id=? AND (instr(savorum_author_name(name),savorum_author_name(?))>0 OR EXISTS(SELECT 1 FROM saved_meal_dishes WHERE saved_meal_id=saved_meals.id AND instr(savorum_author_name(display_name),savorum_author_name(?))>0)) ORDER BY name COLLATE NOCASE,id LIMIT ? OFFSET ?`, func(row rowScanner) (meal.SavedMealSummary, error) {
		var (
			v     meal.SavedMealSummary
			names string
		)
		if err := row.Scan(&v.ID, &v.Revision, &v.Name, &names, &v.DishCount); err != nil {
			return meal.SavedMealSummary{}, fmt.Errorf("scan saved meal selection: %w", err)
		}

		if err := json.Unmarshal([]byte(names), &v.DishNames); err != nil {
			return meal.SavedMealSummary{}, operationError("read dish names", err)
		}

		return v, nil
	}, scopeID(ctx), q, q, limit, offset)
}
