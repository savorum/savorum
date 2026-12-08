package exchange

import (
	"slices"
	"sort"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

// decisionKind translates the action a person took into the resolution input
// it supplies. Choosing one identity for one measure is an occurrence
// interpretation; choosing a convention is an ingredient convention; keeping
// the wording is neither, and records that a person reviewed it.
func decisionKind(interpretation string) string {
	switch interpretation {
	case ResolutionConvention:
		return DecisionIngredientConvention
	case ResolutionKeepWritten:
		return DecisionReviewedAsWritten
	default:
		return DecisionOccurrenceInterpretation
	}
}

// conventionSelections records what the convention expanded to, so the decision
// can be read back without re-expanding the word under a later registry.
func conventionSelections(interpretation MeasurementResolutionInterpretation) []string {
	if interpretation.Kind != ResolutionConvention {
		return nil
	}

	profile, found := units.DefaultCatalog().ConventionProfileFor(units.Convention(interpretation.Convention))
	if !found {
		return nil
	}

	return profile.Selections()
}

func findIngredient(document *recipe.Document, id string) *recipe.Ingredient {
	for sectionIndex := range document.IngredientSections {
		for ingredientIndex := range document.IngredientSections[sectionIndex].Ingredients {
			ingredient := &document.IngredientSections[sectionIndex].Ingredients[ingredientIndex]
			if ingredient.ID == id {
				return ingredient
			}
		}
	}

	return nil
}

// Resolution replaces ingredient values. Other fields are shared read-only
// with the preview and its undo snapshot.
func resolutionWorkingDocument(document recipe.Document) recipe.Document {
	document.IngredientSections = slices.Clone(document.IngredientSections)
	for i, section := range document.IngredientSections {
		document.IngredientSections[i].Ingredients = slices.Clone(section.Ingredients)
	}

	return document
}

func sortedDocumentIDs(values map[string]recipe.Document) []string {
	result := make([]string, 0, len(values))
	for id := range values {
		result = append(result, id)
	}

	sort.Strings(result)

	return result
}

func stringSet(values []string) map[string]bool {
	result := make(map[string]bool, len(values))
	for _, value := range values {
		result[value] = true
	}

	return result
}

func pluralResolution(count int, one, many string) string {
	if count == 1 {
		return one
	}

	return many
}
