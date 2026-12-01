package recipequery

import (
	"strings"

	"github.com/savorum/savorum/internal/library"
)

// Expression is the full-text query for search text: every word as a quoted
// prefix, and a word in an unspaced script also as a phrase of its bigrams.
func Expression(text string) string {
	terms := library.SearchWords(text)
	parts := make([]string, 0, len(terms))

	for _, term := range terms {
		escaped := `"` + strings.ReplaceAll(term, `"`, `""`) + `"*`
		if bigrams := library.UnspacedQueryBigrams(term); len(bigrams) > 0 {
			phrase := `"` + strings.ReplaceAll(strings.Join(bigrams, " "), `"`, `""`) + `"`
			parts = append(parts, "("+escaped+" OR "+phrase+")")

			continue
		}

		parts = append(parts, escaped)
	}

	return strings.Join(parts, " AND ")
}

// textMatches selects the rowid of every recipe the search text matches, in
// any library or state. Each word may also match an indexed title or author
// term within typing distance. It reports false when the text can match
// nothing.
func (s Scope) textMatches(search library.SearchCriteria) (Fragment, bool) {
	if Expression(search.Text) == "" {
		return Fragment{}, false
	}

	if len(search.TextAlternatives) == 0 {
		return SQL(`SELECT rowid FROM library_recipes_fts WHERE library_recipes_fts MATCH ?`, Expression(search.Text)), true
	}

	var words []Fragment

	for _, word := range library.SearchWords(search.Text) {
		matches := SQL(`SELECT rowid FROM library_recipes_fts WHERE library_recipes_fts MATCH ?`, Expression(word))
		if alternatives := search.TextAlternatives[word]; len(alternatives) > 0 {
			matches = Concat(SQL("SELECT rowid FROM ("), matches, SQL(" UNION "), s.nameTermMatches(alternatives), SQL(")"))
		}

		words = append(words, matches)
	}

	return join(" INTERSECT ", words), true
}

func (s Scope) nameTermMatches(terms []string) Fragment {
	args := make([]any, 0, len(terms)+1)
	args = append(args, s.LibraryID)

	for _, term := range terms {
		args = append(args, term)
	}

	return SQL(`SELECT recipes.rowid FROM recipe_name_term_entries AS term_entry
		JOIN library_recipes AS recipes ON recipes.id = term_entry.entry_id
		WHERE term_entry.library_id = ? AND term_entry.term IN (`+Placeholders(len(terms))+`)`, args...)
}

// exactNameCondition matches the search text without typing distance, which
// ranks exact matches first.
func exactNameCondition(search library.SearchCriteria) Fragment {
	var conditions []Fragment

	for _, word := range library.SearchWords(search.Text) {
		condition := fullTextCondition(Expression(word))
		if len(search.TextAlternatives[word]) > 0 {
			condition = or(condition, nameTermCondition([]string{library.NormalizeName(word)}))
		}

		conditions = append(conditions, condition)
	}

	return And(conditions...)
}

func fullTextCondition(expression string) Fragment {
	return SQL(`recipes.rowid IN (SELECT rowid FROM library_recipes_fts WHERE library_recipes_fts MATCH ?)`, expression)
}

func nameTermCondition(terms []string) Fragment {
	args := make([]any, len(terms))
	for index, term := range terms {
		args[index] = term
	}

	return SQL(`EXISTS (SELECT 1 FROM recipe_name_term_entries AS term_entry
		WHERE term_entry.entry_id = recipes.id AND term_entry.library_id = recipes.library_id
		AND term_entry.term IN (`+Placeholders(len(terms))+`))`, args...)
}

// ingredientCondition matches an ingredient name. Unspaced scripts match any
// substring; other scripts match word prefixes. It reports false when the
// value has no words.
func (s Scope) ingredientCondition(value string) (Fragment, bool) {
	trimmed := strings.TrimSpace(value)

	if library.HasUnspacedScript(trimmed) {
		return Concat(SQL(`EXISTS (SELECT 1 FROM recipe_ingredient_names AS ingredient
			WHERE ingredient.library_id = ? AND ingredient.entry_id = recipes.id AND `, s.LibraryID),
			nameContains("ingredient.name", trimmed), SQL(")")), true
	}

	expression := Expression(trimmed)
	if expression == "" {
		return Fragment{}, false
	}

	return SQL(`recipes.id IN (SELECT ingredient.entry_id FROM recipe_ingredient_names AS ingredient
		JOIN recipe_ingredient_names_fts ON recipe_ingredient_names_fts.rowid = ingredient.id
		WHERE ingredient.library_id = ? AND recipe_ingredient_names_fts MATCH ?)`, s.LibraryID, expression), true
}
