package recipequery

import "github.com/savorum/savorum/internal/library"

// Plan is one compiled search. A page, the full ordered list, and the count
// all read the same predicate and ordering.
type Plan struct {
	scope Scope
	// matches selects the rowid of each recipe the text matches; it is empty
	// for a search without text.
	matches Fragment
	// misspellings records that matches include title or author terms
	// within typing distance, beyond the full-text matches.
	misspellings bool
	// scores selects each full-text match's rowid and relevance score when
	// relevance orders the results.
	scores Fragment
	// readsState records that the predicate or ordering reads user_state.
	readsState bool
	where      Fragment
	order      Fragment
}

// New compiles a search for a reader. It reports false when nothing can match.
//
// A search with text reads only the recipes its text matches. Relevance ranks
// them by full-text score; when some word may also match a title or author
// term within typing distance, exact matches rank first.
func New(scope Scope, options library.ListOptions) (Plan, bool, error) {
	if options.Sort == "" {
		options.Sort = library.ListSortRelevance
	}

	order, err := scope.order(options.Sort, options.Seed)
	if err != nil {
		return Plan{}, false, err
	}

	plan := Plan{scope: scope, readsState: readsState(options.Sort)}
	search := options.Search

	if search.Text != "" {
		matches, ok := scope.textMatches(search)
		if !ok {
			return Plan{}, false, nil
		}

		plan.matches = matches
		plan.misspellings = len(search.TextAlternatives) > 0

		if options.Sort == library.ListSortRelevance {
			// bm25 is read where the full-text match runs, not in an ordering.
			plan.scores = SQL(`SELECT rowid, bm25(library_recipes_fts, 20, 10, 1, 4) AS score
				FROM library_recipes_fts WHERE library_recipes_fts MATCH ?`, Expression(search.Text))

			exact := SQL("text_scores.rowid IS NOT NULL")
			if plan.misspellings {
				exact = Concat(SQL("text_scores.rowid IS NOT NULL OR ("), exactNameCondition(search), SQL(")"))
			}

			order = Concat(SQL("CASE WHEN "), exact, SQL(" THEN 0 ELSE 1 END, COALESCE(text_scores.score, 0), "), order)
		}

		search.Text = ""
	}

	where, ok := scope.where(options.State, search, options.EntryIDs)
	if !ok {
		return Plan{}, false, nil
	}

	_, readsState := scope.readerConditions(search)
	plan.readsState = plan.readsState || readsState
	plan.where = where
	plan.order = order

	return plan, true, nil
}

// CountsWhilePaging reports whether a page reads every match to order them,
// as a search with text does, so the total costs least as part of the page.
// A list without text reads only its page and counts from narrow indexes.
func (p Plan) CountsWhilePaging() bool {
	return p.matches.SQL != ""
}

// Page is a common table expression page(rowid[, total]) holding the matches
// at offset. Read it with PageRows, which restores their order. A search
// with text already reads every match, so it counts them in the same pass.
func (p Plan) Page(limit, offset int, withTotal bool) Fragment {
	total := ""
	if withTotal {
		total = ", COUNT(*) OVER () AS total"
	}

	return Concat(p.ctes(true, SQL("page AS MATERIALIZED (SELECT recipes.rowid AS rowid"+total+" FROM ")), p.source(true),
		SQL(" WHERE "), p.where, SQL(" ORDER BY "), p.order, SQL(" LIMIT ? OFFSET ?) ", limit, offset))
}

// PageRows selects columns from the page in match order, joining the reader's
// state as user_state and then joins.
func (p Plan) PageRows(columns, joins Fragment) Fragment {
	return Concat(SQL("SELECT "), columns, SQL(" FROM page JOIN library_recipes AS recipes ON recipes.rowid = page.rowid"),
		p.ranking(), p.scope.UserState(), joins, SQL(" ORDER BY "), p.order)
}

// Ordered selects columns from every match in order.
func (p Plan) Ordered(columns string) Fragment {
	return Concat(p.ctes(true, SQL("")), SQL("SELECT "+columns+" FROM "), p.source(true), SQL(" WHERE "), p.where, SQL(" ORDER BY "), p.order)
}

// Count counts every match.
func (p Plan) Count() Fragment {
	return Concat(p.ctes(false, SQL("")), SQL("SELECT COUNT(*) FROM "), p.source(false), SQL(" WHERE "), p.where)
}

// ctes declares the text's matches and, when ordering reads them, their
// scores, followed by next. When every match is a full-text match, the
// matches are read from the scores, so the full-text index is searched once.
func (p Plan) ctes(ordered bool, next Fragment) Fragment {
	var ctes []Fragment

	if p.matches.SQL != "" {
		matches := p.matches

		if ordered && p.scores.SQL != "" {
			ctes = append(ctes, Concat(SQL("text_scores AS MATERIALIZED ("), p.scores, SQL(")")))

			if !p.misspellings {
				matches = SQL("SELECT rowid FROM text_scores")
			}
		}

		ctes = append(ctes, Concat(SQL("text_matches AS MATERIALIZED ("), matches, SQL(")")))
	}

	if next.SQL != "" {
		ctes = append(ctes, next)
	}

	if len(ctes) == 0 {
		return Fragment{}
	}

	return Concat(SQL("WITH "), join(", ", ctes), SQL(" "))
}

func (p Plan) source(ordered bool) Fragment {
	from := SQL("library_recipes AS recipes")
	if p.matches.SQL != "" {
		from = SQL("text_matches CROSS JOIN library_recipes AS recipes ON recipes.rowid = text_matches.rowid")
	}

	if ordered {
		from = Concat(from, p.ranking())
	}

	if p.readsState {
		from = Concat(from, p.scope.UserState())
	}

	return from
}

// ranking joins what the ordering reads beyond recipes and user_state.
func (p Plan) ranking() Fragment {
	if p.scores.SQL == "" {
		return Fragment{}
	}

	return SQL(" LEFT JOIN text_scores ON text_scores.rowid = recipes.rowid")
}

// readsState reports whether a sort orders by the reader's own state.
func readsState(sort library.ListSort) bool {
	return sort == library.ListSortCookedDesc || sort == library.ListSortCookedAsc ||
		sort == library.ListSortTimesCookedDesc || sort == library.ListSortRatingDesc
}
