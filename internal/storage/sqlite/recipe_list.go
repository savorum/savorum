package sqlite

import (
	"context"
	"fmt"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/storage/sqlite/recipequery"
)

func queryScope(ctx context.Context) recipequery.Scope {
	return recipequery.Scope{LibraryID: scopeID(ctx), UserID: currentUserID(ctx)}
}

func (s *LibraryStore) listRecipePage(ctx context.Context, options library.ListOptions, withTotal bool) ([]library.Summary, int, error) {
	var err error

	options.Search, err = s.expandNameSearch(ctx, options.Search)
	if err != nil {
		return nil, 0, err
	}

	if options.GroupTranslations && options.State == library.StateActive {
		sets, err := s.translationSets(ctx)
		if err != nil {
			return nil, 0, err
		}

		if len(sets) > 0 {
			return s.listGroupedRecipePage(ctx, options, sets)
		}
	}

	scope := queryScope(ctx)

	plan, ok, err := recipequery.New(scope, options)
	if err != nil {
		return nil, 0, err
	}

	if !ok {
		return []library.Summary{}, 0, nil
	}

	windowed := withTotal && plan.CountsWhilePaging()

	columns := summaryColumns(scope)
	if windowed {
		columns = recipequery.Concat(columns, recipequery.SQL(", page.total"))
	}

	// The page is bounded before joining images, so a broad match pays that
	// join only for the rows it returns.
	query := recipequery.Concat(plan.Page(options.Limit, options.Offset, windowed), plan.PageRows(columns, recipequery.SQL(summaryImageJoins)))

	rows, err := s.db.QueryContext(ctx, query.SQL, query.Args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query library recipes: %w", err)
	}
	defer rows.Close()

	entries := make([]library.Summary, 0)
	count := 0

	for rows.Next() {
		entry, total, err := scanSummaryTotal(rows, windowed)
		if err != nil {
			return nil, 0, fmt.Errorf("scan library recipe: %w", err)
		}

		count = total

		entries = append(entries, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate library recipes: %w", err)
	}

	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close library recipes: %w", err)
	}

	// A page past the end carries no row to read the total from.
	if withTotal && (!windowed || len(entries) == 0 && options.Offset > 0) {
		count, err = s.count(ctx, plan)
		if err != nil {
			return nil, 0, err
		}
	}

	if options.State == library.StateActive {
		if err := s.populateRecipeSummaryAssociations(ctx, entries); err != nil {
			return nil, 0, err
		}
	}

	return entries, count, nil
}

func (s *LibraryStore) countSummaries(ctx context.Context, options library.ListOptions) (int, error) {
	var err error

	options.Search, err = s.expandNameSearch(ctx, options.Search)
	if err != nil {
		return 0, err
	}

	plan, ok, err := recipequery.New(queryScope(ctx), options)
	if err != nil || !ok {
		return 0, err
	}

	return s.count(ctx, plan)
}

func (s *LibraryStore) count(ctx context.Context, plan recipequery.Plan) (int, error) {
	query := plan.Count()

	var total int
	if err := s.db.QueryRowContext(ctx, query.SQL, query.Args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("count library recipes: %w", err)
	}

	return total, nil
}
