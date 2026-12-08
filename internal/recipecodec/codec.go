// Package recipecodec encodes versioned recipe snapshots.
package recipecodec

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/savorum/savorum/internal/recipe"
	codecV1 "github.com/savorum/savorum/internal/recipecodec/v1"
)

// CurrentVersion is the recipe document schema written by this build.
const CurrentVersion = recipe.CurrentDocumentSchemaVersion

// Recipe codec errors distinguish unknown schemas from discriminator mismatches.
var (
	ErrUnsupportedSchemaVersion = errors.New("unsupported recipe document schema version")
	ErrSchemaVersionMismatch    = errors.New("recipe document schema version does not match its storage discriminator")
)

// UnsupportedSchemaVersionError records the unknown recipe schema version.
type UnsupportedSchemaVersionError struct {
	Version          int
	SupportedThrough int
}

func (e *UnsupportedSchemaVersionError) Error() string {
	return fmt.Sprintf("recipe requires document schema version %d; this Savorum version supports through version %d", e.Version, e.SupportedThrough)
}

func (*UnsupportedSchemaVersionError) Unwrap() error {
	return ErrUnsupportedSchemaVersion
}

// Encode returns canonical document bytes and their schema version.
func Encode(document recipe.Document) ([]byte, int, error) {
	if document.SchemaVersion != CurrentVersion {
		return nil, 0, &UnsupportedSchemaVersionError{Version: document.SchemaVersion, SupportedThrough: CurrentVersion}
	}

	encoded, err := json.Marshal(fromDomain(document))
	if err != nil {
		return nil, 0, fmt.Errorf("encode schema v%d recipe document: %w", CurrentVersion, err)
	}

	return encoded, CurrentVersion, nil
}

// Decode reads a schema-versioned document into the current domain model.
func Decode(data []byte, schemaVersion int) (recipe.Document, error) {
	if schemaVersion != CurrentVersion {
		return recipe.Document{}, &UnsupportedSchemaVersionError{Version: schemaVersion, SupportedThrough: CurrentVersion}
	}

	stored, err := codecV1.Decode(data)
	if err != nil {
		return recipe.Document{}, err
	}

	if stored.SchemaVersion != schemaVersion {
		return recipe.Document{}, fmt.Errorf("%w: JSON says %d, row says %d", ErrSchemaVersionMismatch, stored.SchemaVersion, schemaVersion)
	}

	if len(stored.Yields) == 0 && stored.LegacyYield != nil {
		stored.Yields = []recipe.Yield{*stored.LegacyYield}
	}

	document := toDomain(stored)
	if err := identifyStoredVariantScopes(document); err != nil {
		return recipe.Document{}, err
	}

	return document, nil
}

// Bind positional scopes in stored snapshots before an edit can reorder the variants.
func identifyStoredVariantScopes(document recipe.Document) error {
	scopes, _ := document.Extensions[recipe.ScopedExtensionsMember].(map[string]any)
	if len(scopes) == 0 && len(document.SREFOpaque) == 0 {
		return nil
	}

	for index, variant := range document.Variants {
		if variant.ID == "" {
			continue
		}

		target := "variant:" + variant.ID

		position := "variants/" + strconv.Itoa(index)
		for _, scope := range []struct {
			members map[string]any
			from    string
		}{{scopes, position}, {document.SREFOpaque, "document/" + position}} {
			if data, found := scope.members[scope.from]; found {
				if _, collision := scope.members[target]; collision {
					return fmt.Errorf("conflicting stored scopes for variant %q", variant.ID)
				}

				scope.members[target] = data
				delete(scope.members, scope.from)
			}
		}
	}

	return nil
}

func toDomain(document codecV1.Document) recipe.Document {
	return recipe.Document{
		SchemaVersion:        CurrentVersion,
		ID:                   document.ID,
		Title:                document.Title,
		Description:          document.Description,
		Language:             document.Language,
		SourceLocale:         document.SourceLocale,
		Authors:              document.Authors,
		Source:               document.Source,
		Yields:               document.Yields,
		Nutrition:            document.Nutrition,
		DietaryClaims:        document.DietaryClaims,
		AllergenDeclarations: document.AllergenDeclarations,
		Times:                document.Times,
		Categories:           document.Categories,
		Courses:              document.Courses,
		Keywords:             document.Keywords,
		Cuisines:             document.Cuisines,
		CookingMethods:       document.CookingMethods,
		Published:            document.Published,
		Modified:             document.Modified,
		Notes:                document.Notes,
		Variants:             document.Variants,
		Equipment:            document.Equipment,
		Translations:         document.Translations,
		IngredientSections:   document.IngredientSections,
		InstructionSections:  withStepArrays(document.InstructionSections),
		Assets:               document.Assets,
		ImageRefs:            document.ImageRefs,
		PrimaryImage:         document.PrimaryImage,
		Extensions:           document.Extensions,
		SREFOpaque:           document.SREFOpaque,
	}
}

func fromDomain(document recipe.Document) codecV1.Document {
	return codecV1.Document{
		SchemaVersion:        CurrentVersion,
		ID:                   document.ID,
		Title:                document.Title,
		Description:          document.Description,
		Language:             document.Language,
		SourceLocale:         document.SourceLocale,
		Authors:              document.Authors,
		Source:               document.Source,
		Yields:               document.Yields,
		Nutrition:            document.Nutrition,
		DietaryClaims:        document.DietaryClaims,
		AllergenDeclarations: document.AllergenDeclarations,
		Times:                document.Times,
		Categories:           document.Categories,
		Courses:              document.Courses,
		Keywords:             document.Keywords,
		Cuisines:             document.Cuisines,
		CookingMethods:       document.CookingMethods,
		Published:            document.Published,
		Modified:             document.Modified,
		Notes:                document.Notes,
		Variants:             document.Variants,
		Equipment:            document.Equipment,
		Translations:         document.Translations,
		IngredientSections:   document.IngredientSections,
		InstructionSections:  withStepArrays(document.InstructionSections),
		Assets:               document.Assets,
		ImageRefs:            document.ImageRefs,
		PrimaryImage:         document.PrimaryImage,
		Extensions:           document.Extensions,
		SREFOpaque:           document.SREFOpaque,
	}
}

// Stored instruction sections encode missing steps as an empty array.
func withStepArrays(sections []recipe.InstructionSection) []recipe.InstructionSection {
	sections = slices.Clone(sections)
	for i := range sections {
		if sections[i].Steps == nil {
			sections[i].Steps = []recipe.Step{}
		}
	}

	return sections
}
