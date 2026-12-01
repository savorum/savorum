package recipequery

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
)

func documentConditions(search library.SearchCriteria) []Fragment {
	var conditions []Fragment

	for _, value := range search.Languages {
		conditions = append(conditions, languageCondition(value))
	}

	for _, value := range search.ExcludeLanguages {
		conditions = append(conditions, not(languageCondition(value)))
	}

	for _, filter := range search.TotalTime {
		conditions = append(conditions, durationCondition("recipes.total_time", filter))
	}

	for _, filter := range search.ActiveTime {
		conditions = append(conditions, durationCondition("recipes.active_time", filter))
	}

	// The recipes one import saved; skipped and failed items have no entry.
	for _, value := range search.Imports {
		conditions = append(conditions, SQL(`EXISTS (SELECT 1 FROM import_job_items
			JOIN import_jobs ON import_jobs.id = import_job_items.job_id
			WHERE import_job_items.entry_id = recipes.id AND import_job_items.job_id = ?
			  AND import_job_items.state = 'imported' AND import_jobs.library_id = recipes.library_id)`, value))
	}

	for _, diet := range search.StatedDiets {
		conditions = append(conditions, statedDietCondition(diet))
	}

	for _, diet := range search.ExcludeStatedDiets {
		conditions = append(conditions, not(statedDietCondition(diet)))
	}

	for _, substance := range search.StatedFreeFrom {
		conditions = append(conditions, freeFromCondition(substance))
	}

	for _, substance := range search.ExcludeStatedFreeFrom {
		conditions = append(conditions, not(freeFromCondition(substance)))
	}

	if condition, ok := missingCondition(search.MissingContent); ok {
		conditions = append(conditions, condition)
	}

	if search.ReviewRequired != nil {
		condition := reviewCondition()
		if !*search.ReviewRequired {
			condition = not(condition)
		}

		conditions = append(conditions, condition)
	}

	return conditions
}

// languageCondition matches a tag and its regional forms: "en" matches "en"
// and "en-GB".
func languageCondition(value string) Fragment {
	value = strings.ToLower(strings.TrimSpace(value))

	return SQL(`(lower(recipes.language) = ? OR substr(lower(recipes.language), 1, ?) = ?)`,
		value, utf8.RuneCountInString(value)+1, value+"-")
}

func durationCondition(column string, filter library.TimeFilter) Fragment {
	return SQL(fmt.Sprintf(`(savorum_duration(COALESCE(%[1]s, '')) <> '' AND CAST(savorum_duration(COALESCE(%[1]s, '')) AS INTEGER) %[2]s ?)`,
		column, filter.Op), int64(filter.Duration))
}

// Stated claims match only unconditional whole-recipe claims the source made.
func statedDietCondition(diet string) Fragment {
	return SQL(`EXISTS (SELECT 1 FROM json_each(recipes.document_json, '$.dietary_claims') AS claim
		WHERE json_extract(claim.value, '$.diet') = ? AND json_extract(claim.value, '$.suitability') = 'suitable'
		AND json_extract(claim.value, '$.condition') IS NULL AND json_extract(claim.value, '$.variant_ref') IS NULL)`,
		strings.ReplaceAll(strings.ToLower(strings.TrimSpace(diet)), "-", "_"))
}

func freeFromCondition(substance string) Fragment {
	return Concat(SQL(`EXISTS (SELECT 1 FROM json_each(recipes.document_json, '$.allergen_declarations') AS claim
		WHERE json_extract(claim.value, '$.presence') = 'free_from'
		AND json_extract(claim.value, '$.condition') IS NULL AND json_extract(claim.value, '$.variant_ref') IS NULL AND `),
		nameEquals("json_extract(claim.value, '$.substance')", substance), SQL(")"))
}

func missingCondition(content string) (Fragment, bool) {
	ingredients := SQL(`COALESCE(json_array_length(recipes.document_json, '$.ingredient_sections'), 0) = 0`)
	instructions := SQL(`COALESCE(json_array_length(recipes.document_json, '$.instruction_sections'), 0) = 0`)

	switch content {
	case "ingredients":
		return ingredients, true
	case "instructions":
		return instructions, true
	case "either":
		return or(ingredients, instructions), true
	case "both":
		return Concat(SQL("("), And(ingredients, instructions), SQL(")")), true
	default:
		return Fragment{}, false
	}
}

// reviewCondition finds an ingredient with an unconfirmed normalization
// warning. The prefix marks an interpretation somebody chose during review;
// the legacy sentence is how rows written before it read.
func reviewCondition() Fragment {
	return SQL(`EXISTS (
		SELECT 1
		FROM json_each(recipes.document_json, '$.ingredient_sections') AS ingredient_section
		JOIN json_each(ingredient_section.value, '$.ingredients') AS ingredient
		WHERE json_array_length(json_extract(ingredient.value, '$.normalization.warnings')) > 0
		  AND COALESCE(json_extract(ingredient.value, '$.normalization.review'), '') <> 'confirmed'
		  AND NOT (
			json_extract(ingredient.value, '$.normalization.method') = 'inferred'
			AND json_extract(ingredient.value, '$.normalization.review') = 'corrected'
			AND json_array_length(json_extract(ingredient.value, '$.normalization.warnings')) = 1
			AND (
			      json_extract(ingredient.value, '$.normalization.warnings[0]') LIKE ? || '%'
			   OR json_extract(ingredient.value, '$.normalization.warnings[0]') = ?
			)
		  )
	)`, recipe.ImportReviewUnitPrefix, recipe.ImportReviewUnitWarningLegacy)
}
