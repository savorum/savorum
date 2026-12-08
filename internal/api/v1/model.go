package v1

import "github.com/savorum/savorum/internal/recipe"

// RecipeDocument is the API representation of a recipe document.
type RecipeDocument struct {
	SchemaVersion        int                          `json:"schema_version" minimum:"1" maximum:"1"`
	ID                   string                       `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"Portable recipe document identifier"`
	Title                string                       `json:"title" minLength:"1" maxLength:"1000"`
	Description          string                       `json:"description,omitempty" maxLength:"1000000"`
	Language             string                       `json:"language,omitempty" maxLength:"255"`
	SourceLocale         string                       `json:"source_locale,omitempty" maxLength:"255"`
	Authors              []recipe.Author              `json:"authors,omitempty" maxItems:"100"`
	Source               *recipe.Source               `json:"source,omitempty"`
	Yields               []recipe.Yield               `json:"yields,omitempty" maxItems:"100" doc:"Independent authored yield assertions in source order. None is primary; which one a reader scales by is their own state"`
	Nutrition            []recipe.NutritionStatement  `json:"nutrition,omitempty" maxItems:"100" doc:"Authored nutrition statements, each with its own basis. Savorum does not calculate nutrition"`
	DietaryClaims        []recipe.DietaryClaim        `json:"dietary_claims,omitempty" maxItems:"1000" doc:"Dietary suitability the source stated; never derived from ingredients"`
	AllergenDeclarations []recipe.AllergenDeclaration `json:"allergen_declarations,omitempty" maxItems:"1000" doc:"Allergen presence, precaution, and absence the source stated; an unmentioned substance is unknown"`
	Times                *recipe.Times                `json:"times,omitempty"`
	Categories           []string                     `json:"categories,omitempty" maxItems:"1000" doc:"Ordered source-authored broad classifications"`
	Courses              []string                     `json:"courses,omitempty" maxItems:"1000" doc:"Ordered source-authored meal-role classifications"`
	Keywords             []string                     `json:"keywords,omitempty" maxItems:"1000"`
	Cuisines             []string                     `json:"cuisines,omitempty" maxItems:"1000"`
	CookingMethods       []string                     `json:"cooking_methods,omitempty" maxItems:"1000" doc:"Ordered source-authored cooking-method labels"`
	Published            string                       `json:"published,omitempty" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}(?:[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]+)?(?:[Zz]|[+-][0-9]{2}:[0-9]{2}))?$" doc:"Authored recipe or source-work publication date or date-time"`
	Modified             string                       `json:"modified,omitempty" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}(?:[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]+)?(?:[Zz]|[+-][0-9]{2}:[0-9]{2}))?$" doc:"Authored recipe or source-work modification date or date-time"`
	Notes                []string                     `json:"notes,omitempty" maxItems:"1000"`
	Variants             []recipe.Variant             `json:"variants,omitempty" maxItems:"1000" doc:"Authored alternate realizations of this recipe, in source order. Preserved content, not a machine-applicable delta: identify one as a variant and show what it says rather than trying to apply it"`
	Equipment            []recipe.Equipment           `json:"equipment,omitempty" maxItems:"1000" doc:"Ordered equipment the recipe identifies as required or expected; recipe content, not kitchen inventory"`
	Translations         []recipe.Translation         `json:"translations,omitempty" maxItems:"1000" doc:"Declared relationships to other renditions of this recipe in other languages. Each rendition is its own recipe; a relationship shares no content"`
	IngredientSections   []IngredientSection          `json:"ingredient_sections" maxItems:"1000"`
	InstructionSections  []InstructionSection         `json:"instruction_sections" maxItems:"1000"`
	Assets               []recipe.Asset               `json:"assets,omitempty" maxItems:"10000"`
	ImageRefs            []string                     `json:"image_refs,omitempty" maxItems:"10000"`
	PrimaryImage         string                       `json:"primary_image,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Extensions           map[string]any               `json:"extensions_raw,omitempty"`
	// Only the stored recipe supplies opaque SREF fields.
	SREFOpaque map[string]any `json:"sref_opaque_raw,omitempty" readOnly:"true"`
}

// IngredientSection groups ingredients under an optional authored heading.
type IngredientSection struct {
	ID          string       `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Title       string       `json:"title,omitempty" maxLength:"1000"`
	Ingredients []Ingredient `json:"ingredients" minItems:"1" nullable:"false" maxItems:"10000"`
}

// Ingredient describes one ingredient occurrence or authored choice.
type Ingredient struct {
	Alternatives  []Ingredient           `json:"alternatives,omitempty" minItems:"2" maxItems:"100" doc:"Ordered complete authored branches; nested choices are refused"`
	Relation      string                 `json:"relation,omitempty" enum:"or,and_or,preferred"`
	ID            string                 `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Name          string                 `json:"name,omitempty" minLength:"1" maxLength:"1000"`
	Quantity      *recipe.Quantity       `json:"quantity,omitempty"`
	Optional      bool                   `json:"optional,omitempty" doc:"The author sanctioned leaving this occurrence out. It belongs to the occurrence, never to the ingredient: the same thing may be optional in a garnish section and required by the method"`
	Note          string                 `json:"note,omitempty" maxLength:"1000000"`
	SourceText    string                 `json:"source_text,omitempty" maxLength:"1000000"`
	Normalization *recipe.Normalization  `json:"normalization,omitempty"`
	PackageSize   *recipe.SimpleQuantity `json:"package_size,omitempty"`
	Temperature   *Temperature           `json:"temperature,omitempty"`
	Recipe        *RecipeDependency      `json:"recipe,omitempty" doc:"The recipe that makes this ingredient, as the source identified it. Its content is not included"`
}

// InstructionSection groups recipe steps under an optional heading.
type InstructionSection struct {
	ID    string `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Title string `json:"title,omitempty" maxLength:"1000"`
	Steps []Step `json:"steps" minItems:"1" nullable:"false" maxItems:"10000"`
}

// Step is one authored recipe instruction.
type Step struct {
	ID             string                 `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Title          string                 `json:"title,omitempty" maxLength:"1000" doc:"Optional authored heading for this instruction"`
	Text           string                 `json:"text,omitempty" maxLength:"1000000" doc:"Instruction prose; a step requires a title or text"`
	IngredientUses []recipe.IngredientUse `json:"ingredient_uses,omitempty" maxItems:"10000"`
	ImageRefs      []string               `json:"image_refs,omitempty" maxItems:"10000"`
	TimingRefs     []string               `json:"timing_refs,omitempty" maxItems:"50" doc:"Canonical timing assertions this step is associated with"`
	Temperatures   []Temperature          `json:"temperatures,omitempty" maxItems:"100"`
}

func toDomain(document RecipeDocument) recipe.Document {
	return recipe.Document{
		SchemaVersion: document.SchemaVersion,
		ID:            recipe.RecipeID(document.ID), Title: document.Title, Description: document.Description,
		Language: document.Language, SourceLocale: document.SourceLocale,
		Authors: document.Authors, Source: document.Source,
		Yields: document.Yields, Nutrition: nutritionStatements(document.Nutrition), Times: document.Times,
		DietaryClaims: document.DietaryClaims, AllergenDeclarations: document.AllergenDeclarations,
		Categories: append([]string(nil), document.Categories...), Courses: append([]string(nil), document.Courses...),
		Keywords: append([]string(nil), document.Keywords...), Cuisines: append([]string(nil), document.Cuisines...),
		CookingMethods: append([]string(nil), document.CookingMethods...), Published: document.Published, Modified: document.Modified,
		Notes: append([]string(nil), document.Notes...), Variants: document.Variants, Equipment: document.Equipment,
		Translations:        document.Translations,
		IngredientSections:  toDomainIngredientSections(document.IngredientSections),
		InstructionSections: toDomainInstructionSections(document.InstructionSections),
		Assets:              listItems(document.Assets), ImageRefs: append([]string(nil), document.ImageRefs...), PrimaryImage: document.PrimaryImage,
		Extensions: document.Extensions,
	}
}

func fromDomain(document recipe.Document) RecipeDocument {
	return RecipeDocument{
		SchemaVersion: document.SchemaVersion,
		ID:            string(document.ID), Title: document.Title, Description: document.Description,
		Language: document.Language, SourceLocale: document.SourceLocale,
		Authors: document.Authors, Source: document.Source,
		Yields: document.Yields, Nutrition: nutritionStatements(document.Nutrition), Times: document.Times,
		DietaryClaims: document.DietaryClaims, AllergenDeclarations: document.AllergenDeclarations,
		Categories: append([]string(nil), document.Categories...), Courses: append([]string(nil), document.Courses...),
		Keywords: append([]string(nil), document.Keywords...), Cuisines: append([]string(nil), document.Cuisines...),
		CookingMethods: append([]string(nil), document.CookingMethods...), Published: document.Published, Modified: document.Modified,
		Notes: append([]string(nil), document.Notes...), Variants: document.Variants, Equipment: document.Equipment,
		Translations:        document.Translations,
		IngredientSections:  fromDomainIngredientSections(document.IngredientSections),
		InstructionSections: fromDomainInstructionSections(document.InstructionSections),
		Assets:              listItems(document.Assets), ImageRefs: append([]string(nil), document.ImageRefs...), PrimaryImage: document.PrimaryImage,
		Extensions: document.Extensions, SREFOpaque: document.SREFOpaque,
	}
}

func toDomainIngredientSections(sections []IngredientSection) []recipe.IngredientSection {
	return mapItems(sections, func(section IngredientSection) recipe.IngredientSection {
		return recipe.IngredientSection{ID: section.ID, Title: section.Title, Ingredients: mapItems(section.Ingredients, toDomainIngredient)}
	})
}

func toDomainIngredient(ingredient Ingredient) recipe.Ingredient {
	return recipe.Ingredient{
		Alternatives: mapSlice(ingredient.Alternatives, toDomainIngredient), Relation: ingredient.Relation, ID: ingredient.ID, Name: ingredient.Name, Quantity: inputQuantity(ingredient.Quantity),
		Optional: ingredient.Optional,
		Note:     ingredient.Note, SourceText: ingredient.SourceText, Normalization: inputNormalization(ingredient.Normalization),
		PackageSize: ingredient.PackageSize, Temperature: mapPtr(ingredient.Temperature, toDomainTemperature),
		Recipe: toDomainRecipeReference(ingredient.Recipe),
	}
}

func fromDomainIngredientSections(sections []recipe.IngredientSection) []IngredientSection {
	return mapItems(sections, func(section recipe.IngredientSection) IngredientSection {
		return IngredientSection{ID: section.ID, Title: section.Title, Ingredients: mapItems(section.Ingredients, fromDomainIngredient)}
	})
}

func fromDomainIngredient(ingredient recipe.Ingredient) Ingredient {
	return Ingredient{
		Alternatives: mapSlice(ingredient.Alternatives, fromDomainIngredient), Relation: ingredient.Relation, ID: ingredient.ID, Name: ingredient.Name, Quantity: ingredient.Quantity,
		Optional: ingredient.Optional,
		Note:     ingredient.Note, SourceText: ingredient.SourceText, Normalization: ingredient.Normalization,
		PackageSize: ingredient.PackageSize, Temperature: mapPtr(ingredient.Temperature, fromDomainTemperature),
		Recipe: fromDomainRecipeReference(ingredient.Recipe),
	}
}

func toDomainInstructionSections(sections []InstructionSection) []recipe.InstructionSection {
	return mapItems(sections, func(section InstructionSection) recipe.InstructionSection {
		return recipe.InstructionSection{ID: section.ID, Title: section.Title, Steps: mapItems(section.Steps, toDomainStep)}
	})
}

func toDomainStep(step Step) recipe.Step {
	return recipe.Step{ID: step.ID, Title: step.Title, Text: step.Text, IngredientUses: step.IngredientUses, ImageRefs: append([]string(nil), step.ImageRefs...), TimingRefs: append([]string(nil), step.TimingRefs...), Temperatures: mapItems(step.Temperatures, toDomainTemperature)}
}

func fromDomainInstructionSections(sections []recipe.InstructionSection) []InstructionSection {
	return mapItems(sections, func(section recipe.InstructionSection) InstructionSection {
		return InstructionSection{ID: section.ID, Title: section.Title, Steps: mapItems(section.Steps, fromDomainStep)}
	})
}

func fromDomainStep(step recipe.Step) Step {
	return Step{ID: step.ID, Title: step.Title, Text: step.Text, IngredientUses: step.IngredientUses, ImageRefs: append([]string(nil), step.ImageRefs...), TimingRefs: append([]string(nil), step.TimingRefs...), Temperatures: mapItems(step.Temperatures, fromDomainTemperature)}
}
