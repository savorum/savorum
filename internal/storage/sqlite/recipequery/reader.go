package recipequery

import "github.com/savorum/savorum/internal/library"

// Scope is the library and reader a search runs for.
type Scope struct {
	LibraryID string
	UserID    string
}

// UserState joins the reader's state for each recipes row as user_state.
// Every per-reader value below reads that alias.
func (s Scope) UserState() Fragment {
	return SQL(` LEFT JOIN recipe_user_state AS user_state ON user_state.entry_id = recipes.id AND user_state.user_id = ?`, s.UserID)
}

// Favorite is what a summary shows and favorite: matches. A trashed recipe is
// never a favorite.
func Favorite() Fragment {
	return SQL(`CASE WHEN recipes.deleted_at IS NULL THEN COALESCE(user_state.favorite, 0) ELSE 0 END`)
}

// TimesCooked counts the reader's cooking records and their imported cook
// counts.
func (s Scope) TimesCooked() Fragment {
	return SQL(`(COALESCE(user_state.times_cooked, 0) + COALESCE((SELECT SUM(count) FROM recipe_imported_cook_count_baselines WHERE entry_id = recipes.id AND user_id = ?), 0))`, s.UserID)
}

// LastCooked is the reader's latest dated cooking.
func LastCooked() Fragment {
	return SQL(`user_state.last_cooked`)
}

// readerConditions filters by the reader's own state. It reports whether a
// condition reads user_state; favorites are read as a set instead.
func (s Scope) readerConditions(search library.SearchCriteria) ([]Fragment, bool) {
	var conditions []Fragment

	if search.Favorite != nil {
		// The set form of Favorite: a trashed recipe is never a favorite.
		favorites := SQL(`recipes.id IN (SELECT entry_id FROM recipe_user_state WHERE user_id = ? AND favorite = 1)`, s.UserID)
		if *search.Favorite {
			conditions = append(conditions, Concat(SQL("(recipes.deleted_at IS NULL AND "), favorites, SQL(")")))
		} else {
			conditions = append(conditions, Concat(SQL("(recipes.deleted_at IS NOT NULL OR NOT "), favorites, SQL(")")))
		}
	}

	readsState := len(conditions)

	if search.MinRating != nil {
		conditions = append(conditions, SQL(`user_state.rating >= ?`, *search.MinRating))
	}

	made := or(SQL(`user_state.last_cooked IS NOT NULL`), Concat(s.TimesCooked(), SQL(" > 0")))

	if search.MadeNever {
		conditions = append(conditions, not(made))
	}

	if search.MadeEver {
		conditions = append(conditions, made)
	}

	if search.MinCookCount != nil {
		conditions = append(conditions, Concat(s.TimesCooked(), SQL(" >= ?", *search.MinCookCount)))
	}

	if search.MaxCookCount != nil {
		conditions = append(conditions, Concat(s.TimesCooked(), SQL(" <= ?", *search.MaxCookCount)))
	}

	if search.MadeBefore != "" {
		conditions = append(conditions, SQL(`substr(user_state.last_cooked, 1, 10) < ?`, search.MadeBefore))
	}

	if search.MadeAfter != "" {
		conditions = append(conditions, SQL(`substr(user_state.last_cooked, 1, 10) > ?`, search.MadeAfter))
	}

	return conditions, len(conditions) > readsState
}
