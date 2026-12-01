package recipequery

import (
	"strings"
	"testing"

	"github.com/savorum/savorum/internal/library"
)

// TestEveryPlaceholderHasItsArgument compiles every sort and ranking mode with
// every filter, and checks that each query binds exactly its placeholders.
func TestEveryPlaceholderHasItsArgument(t *testing.T) {
	t.Parallel()

	search, err := library.ParseSearchQuery(`soup tag:a -tag:b course:c -cuisine:d method:e dietary:f book:g -book:h ` +
		`source:i -source:j author:k -author:l ingredient:m -ingredient:豆腐 lang:en -lang:fr time:<=30m active:<1h ` +
		`favorite:true rating:4 made:yes made:>=2 made:<5 made:before:2026-01-01 made:after:2025-01-01 ` +
		`review:required missing:either import:job stated:vegan -stated:keto free:peanuts -free:milk`)
	if err != nil {
		t.Fatal(err)
	}

	sorts := []library.ListSort{
		"", library.ListSortRelevance, library.ListSortUpdatedDesc, library.ListSortTitleAsc, library.ListSortRatingDesc,
		library.ListSortTotalTimeAsc, library.ListSortCookedDesc, library.ListSortCreatedDesc, library.ListSortCookedAsc,
		library.ListSortActiveTimeAsc, library.ListSortTimesCookedDesc, library.ListSortRandom,
	}

	for _, alternatives := range []map[string][]string{nil, {"soup": {"soup", "soap"}}} {
		search.TextAlternatives = alternatives

		for _, sort := range sorts {
			plan, ok, err := New(Scope{LibraryID: "library", UserID: "reader"}, library.ListOptions{
				Search: search, Sort: sort, State: library.StateActive, EntryIDs: []library.EntryID{"a", "b"},
			})
			if err != nil || !ok {
				t.Fatalf("sort %q: %v, %v", sort, ok, err)
			}

			for name, query := range map[string]Fragment{"page": plan.Page(10, 0, true), "ordered": plan.Ordered("recipes.id"), "count": plan.Count()} {
				if placeholders := strings.Count(query.SQL, "?"); placeholders != len(query.Args) {
					t.Errorf("sort %q, %s query: %d placeholders, %d arguments", sort, name, placeholders, len(query.Args))
				}
			}
		}
	}
}
