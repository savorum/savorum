package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/storage/sqlite/recipequery"
)

func (s *LibraryStore) translationSets(ctx context.Context) ([][]library.TranslationMember, error) {
	var present bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM library_recipes
		WHERE library_id = ? AND deleted_at IS NULL AND translations_json <> '[]')`, scopeID(ctx)).Scan(&present); err != nil {
		return nil, fmt.Errorf("check for translations: %w", err)
	}

	if !present {
		return nil, nil
	}

	members, err := s.TranslationMembers(ctx)
	if err != nil {
		return nil, err
	}

	return library.TranslationSets(members), nil
}

// listGroupedRecipePage orders every match, replaces each translation set by
// the rendition preferred among its matching members at the position of its
// best-ranked match, and then pages the result.
func (s *LibraryStore) listGroupedRecipePage(ctx context.Context, options library.ListOptions, sets [][]library.TranslationMember) ([]library.Summary, int, error) {
	ordered, err := s.matchingRecipeIDs(ctx, options)
	if err != nil {
		return nil, 0, err
	}

	setOf := map[library.EntryID]int{}

	for index, set := range sets {
		for _, member := range set {
			setOf[member.ID] = index
		}
	}

	matched := map[library.EntryID]bool{}
	matchedMembers := make([][]library.TranslationMember, len(sets))

	for _, id := range ordered {
		matched[id] = true

		if index, grouped := setOf[id]; grouped {
			for _, member := range sets[index] {
				if member.ID == id {
					matchedMembers[index] = append(matchedMembers[index], member)
				}
			}
		}
	}

	results := make([]library.EntryID, 0, len(ordered))
	emitted := map[int]bool{}

	for _, id := range ordered {
		index, grouped := setOf[id]
		if !grouped {
			results = append(results, id)
			continue
		}

		if !emitted[index] {
			emitted[index] = true
			results = append(results, library.PreferredRendition(matchedMembers[index], options.PreferredLanguages))
		}
	}

	// Without a search every recipe matches, which says nothing about why.
	searching := strings.TrimSpace(options.Query) != ""
	total := len(results)
	start := min(options.Offset, total)
	end := min(start+options.Limit, total)

	entries, err := s.summariesByID(ctx, results[start:end])
	if err != nil {
		return nil, 0, err
	}

	for position := range entries {
		index, grouped := setOf[entries[position].ID]
		if !grouped {
			continue
		}

		for _, member := range sets[index] {
			if member.ID != entries[position].ID {
				entries[position].Translations = append(entries[position].Translations, library.SummaryRendition{
					ID: member.ID, Title: member.Title, Language: member.Language, Matched: searching && matched[member.ID],
				})
			}
		}
	}

	if err := s.populateRecipeSummaryAssociations(ctx, entries); err != nil {
		return nil, 0, err
	}

	return entries, total, nil
}

// matchingRecipeIDs returns the identity of every match in list order.
func (s *LibraryStore) matchingRecipeIDs(ctx context.Context, options library.ListOptions) ([]library.EntryID, error) {
	plan, ok, err := recipequery.New(queryScope(ctx), options)
	if err != nil || !ok {
		return nil, err
	}

	query := plan.Ordered("recipes.id")

	rows, err := s.db.QueryContext(ctx, query.SQL, query.Args...)
	if err != nil {
		return nil, fmt.Errorf("query matching recipes: %w", err)
	}

	return scanRowsNonNil(rows, "matching recipes", func(rows *sql.Rows) (library.EntryID, error) {
		var id library.EntryID
		if err := rows.Scan(&id); err != nil {
			return id, fmt.Errorf("scan matching recipe: %w", err)
		}

		return id, nil
	})
}
