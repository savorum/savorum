package recipequery

import (
	"fmt"

	"github.com/savorum/savorum/internal/library"
)

// order sorts matches. Every ordering ends with the recipe identifier, so
// pages never overlap or skip.
func (s Scope) order(sort library.ListSort, seed int64) (Fragment, error) {
	switch sort {
	case library.ListSortRelevance, library.ListSortUpdatedDesc:
		return SQL("recipes.updated_at DESC, recipes.id"), nil
	case library.ListSortTitleAsc:
		return SQL("recipes.title COLLATE NOCASE ASC, recipes.id"), nil
	case library.ListSortCreatedDesc:
		return SQL("recipes.created_at DESC, recipes.id"), nil
	case library.ListSortTotalTimeAsc:
		return durationOrder("recipes.total_time"), nil
	case library.ListSortActiveTimeAsc:
		return durationOrder("recipes.active_time"), nil
	case library.ListSortCookedDesc:
		return SQL("user_state.last_cooked IS NULL ASC, user_state.last_cooked DESC, recipes.updated_at DESC, recipes.id"), nil
	case library.ListSortCookedAsc:
		return SQL("user_state.last_cooked IS NULL ASC, user_state.last_cooked ASC, recipes.title COLLATE NOCASE ASC, recipes.id"), nil
	case library.ListSortTimesCookedDesc:
		return Concat(s.TimesCooked(), SQL(" DESC, recipes.title COLLATE NOCASE ASC, recipes.id")), nil
	case library.ListSortRandom:
		return SQL("savorum_shuffle(recipes.id, ?), recipes.id", seed), nil
	case library.ListSortRatingDesc:
		return SQL("user_state.rating IS NULL ASC, user_state.rating DESC, recipes.updated_at DESC, recipes.id"), nil
	default:
		return Fragment{}, fmt.Errorf("unsupported recipe list sort %q: %w", sort, library.ErrInvalidSearch)
	}
}

func durationOrder(column string) Fragment {
	return SQL(fmt.Sprintf("savorum_duration(COALESCE(%[1]s, '')) = '' ASC, CAST(savorum_duration(COALESCE(%[1]s, '')) AS INTEGER) ASC, recipes.title COLLATE NOCASE ASC, recipes.id", column))
}
