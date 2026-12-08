// Package v1 defines the stored recipe document.
package v1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/savorum/savorum/internal/recipe"
)

// Document preserves v1 field order for bytewise import comparisons.
type Document struct {
	SchemaVersion int             `json:"schema_version"`
	ID            recipe.RecipeID `json:"id"`
	Title         string          `json:"title"`
	Description   string          `json:"description,omitempty"`
	Language      string          `json:"language,omitempty"`
	SourceLocale  string          `json:"source_locale,omitempty"`
	Authors       []recipe.Author `json:"authors,omitempty"`
	Source        *recipe.Source  `json:"source,omitempty"`
	// LegacyYield is read from older documents and never written.
	LegacyYield          *recipe.Yield                `json:"yield,omitempty"`
	Yields               []recipe.Yield               `json:"yields,omitempty"`
	Nutrition            []recipe.NutritionStatement  `json:"nutrition,omitempty"`
	DietaryClaims        []recipe.DietaryClaim        `json:"dietary_claims,omitempty"`
	AllergenDeclarations []recipe.AllergenDeclaration `json:"allergen_declarations,omitempty"`
	Times                *recipe.Times                `json:"times,omitempty"`
	Categories           []string                     `json:"categories,omitempty"`
	Courses              []string                     `json:"courses,omitempty"`
	Keywords             []string                     `json:"keywords,omitempty"`
	Cuisines             []string                     `json:"cuisines,omitempty"`
	CookingMethods       []string                     `json:"cooking_methods,omitempty"`
	Published            string                       `json:"published,omitempty"`
	Modified             string                       `json:"modified,omitempty"`
	Notes                []string                     `json:"notes,omitempty"`
	Variants             []recipe.Variant             `json:"variants,omitempty"`
	Equipment            []recipe.Equipment           `json:"equipment,omitempty"`
	Translations         []recipe.Translation         `json:"translations,omitempty"`
	IngredientSections   []recipe.IngredientSection   `json:"ingredient_sections"`
	InstructionSections  []recipe.InstructionSection  `json:"instruction_sections"`
	Assets               []recipe.Asset               `json:"assets,omitempty"`
	ImageRefs            []string                     `json:"image_refs,omitempty"`
	PrimaryImage         string                       `json:"primary_image,omitempty"`
	Extensions           map[string]any               `json:"extensions_raw,omitempty"`
	SREFOpaque           map[string]any               `json:"sref_opaque_raw,omitempty"`
}

// Decode reads one stored recipe document. Unknown members are rejected.
func Decode(data []byte) (Document, error) {
	var document Document

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&document); err != nil {
		return Document{}, fmt.Errorf("decode recipe document: %w", err)
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return Document{}, errors.New("decode recipe document: trailing JSON value")
		}

		return Document{}, fmt.Errorf("decode recipe document trailer: %w", err)
	}

	return document, nil
}
