package v1

import "github.com/savorum/savorum/internal/recipe"

// RecipeDependency includes the active library entry for a referenced recipe.
type RecipeDependency struct {
	recipe.RecipeReference
	EntryID string `json:"entry_id,omitempty" readOnly:"true" doc:"The active library entry carrying recipe_id, when one exists"`
}

func toDomainRecipeReference(value *RecipeDependency) *recipe.RecipeReference {
	return mapPtr(value, func(value RecipeDependency) recipe.RecipeReference {
		return value.RecipeReference
	})
}

func fromDomainRecipeReference(value *recipe.RecipeReference) *RecipeDependency {
	return mapPtr(value, func(value recipe.RecipeReference) RecipeDependency {
		return RecipeDependency{RecipeReference: value}
	})
}

func nutritionStatements(values []recipe.NutritionStatement) []recipe.NutritionStatement {
	return mapSlice(values, func(value recipe.NutritionStatement) recipe.NutritionStatement {
		value.Nutrients = listItems(value.Nutrients)
		return value
	})
}
