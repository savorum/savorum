package sqlite

import (
	"context"
	"fmt"

	"github.com/savorum/savorum/internal/library"
)

const maximumExpandedWords = 8

func (s *LibraryStore) expandNameSearch(ctx context.Context, search library.SearchCriteria) (library.SearchCriteria, error) {
	if search.TextAlternatives != nil {
		return search, nil
	}

	search.TextAlternatives = map[string][]string{}
	words := library.SearchWords(search.Text)
	expanded := 0
	seen := map[string]bool{}

	for _, word := range words {
		if seen[word] || expanded >= maximumExpandedWords {
			continue
		}

		seen[word] = true
		keys := library.AuthorSearchKeys(word)

		if len(keys) == 0 {
			continue
		}

		expanded++

		alternatives, err := s.nameTermAlternatives(ctx, word, keys)
		if err != nil {
			return search, err
		}

		// The word itself is always first; only a misspelling widens the search.
		if len(alternatives) > 1 {
			search.TextAlternatives[word] = alternatives
		}
	}

	return search, nil
}

func (s *LibraryStore) nameTermAlternatives(ctx context.Context, word string, keys []string) ([]string, error) {
	args := []any{scopeID(ctx)}
	for _, key := range keys {
		args = append(args, key)
	}

	args = append(args, authorCandidateLimit)
	placeholders := sqlPlaceholders(len(keys))

	rows, err := s.db.QueryContext(ctx, `SELECT keys.term FROM recipe_name_term_keys AS keys
		WHERE keys.library_id=? AND keys.key IN (`+placeholders+`)
		GROUP BY keys.term ORDER BY keys.term LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("query indexed name terms: %w", err)
	}
	defer rows.Close()

	alternatives := []string{library.NormalizeName(word)}

	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return nil, fmt.Errorf("scan indexed name term: %w", err)
		}

		if library.NormalizeName(word) != term && library.AuthorTypoMatch(word, term) {
			alternatives = append(alternatives, term)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate indexed name terms: %w", err)
	}

	return alternatives, nil
}
