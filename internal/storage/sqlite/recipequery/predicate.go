package recipequery

import "github.com/savorum/savorum/internal/library"

// where is the predicate a search denotes apart from its text, which the plan
// applies by reading only the text's matches. It reports false when nothing
// can match.
func (s Scope) where(state library.State, search library.SearchCriteria, entryIDs []library.EntryID) (Fragment, bool) {
	// A fixed state predicate, rather than a bound one, keeps the
	// active/deleted index visible to the planner.
	var conditions []Fragment

	switch state {
	case library.StateActive:
		conditions = append(conditions, SQL("recipes.deleted_at IS NULL"))
	case library.StateTrash:
		conditions = append(conditions, SQL("recipes.deleted_at IS NOT NULL"))
	default:
		return Fragment{}, false
	}

	conditions = append(conditions, SQL("recipes.library_id = ?", s.LibraryID))

	for _, value := range search.Ingredients {
		condition, ok := s.ingredientCondition(value)
		if !ok {
			return Fragment{}, false
		}

		conditions = append(conditions, condition)
	}

	for _, value := range search.ExcludeIngredients {
		if condition, ok := s.ingredientCondition(value); ok {
			conditions = append(conditions, not(condition))
		}
	}

	conditions = append(conditions, s.organizationConditions(search)...)
	conditions = append(conditions, documentConditions(search)...)
	reader, _ := s.readerConditions(search)
	conditions = append(conditions, reader...)

	if len(entryIDs) > 0 {
		args := make([]any, len(entryIDs))
		for index, id := range entryIDs {
			args[index] = string(id)
		}

		conditions = append(conditions, SQL("recipes.id IN ("+Placeholders(len(entryIDs))+")", args...))
	}

	return And(conditions...), true
}
