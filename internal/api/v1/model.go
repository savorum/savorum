package v1

import "github.com/savorum/savorum/internal/recipe"

// RecipeDocument is the API representation of a recipe document.
type RecipeDocument struct {
	SchemaVersion        int                   `json:"schema_version" minimum:"1" maximum:"1"`
	ID                   string                `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"Portable recipe document identifier"`
	Title                string                `json:"title" minLength:"1" maxLength:"1000"`
	Description          string                `json:"description,omitempty" maxLength:"1000000"`
	Language             string                `json:"language,omitempty" maxLength:"255"`
	SourceLocale         string                `json:"source_locale,omitempty" maxLength:"255"`
	Authors              []Author              `json:"authors,omitempty" maxItems:"100"`
	Source               *Source               `json:"source,omitempty"`
	Yields               []Yield               `json:"yields,omitempty" maxItems:"100" doc:"Independent authored yield assertions in source order. None is primary; which one a reader scales by is their own state"`
	Nutrition            []NutritionStatement  `json:"nutrition,omitempty" maxItems:"100" doc:"Authored nutrition statements, each with its own basis. Savorum does not calculate nutrition"`
	DietaryClaims        []DietaryClaim        `json:"dietary_claims,omitempty" maxItems:"1000" doc:"Dietary suitability the source stated; never derived from ingredients"`
	AllergenDeclarations []AllergenDeclaration `json:"allergen_declarations,omitempty" maxItems:"1000" doc:"Allergen presence, precaution, and absence the source stated; an unmentioned substance is unknown"`
	Times                *Times                `json:"times,omitempty"`
	Categories           []string              `json:"categories,omitempty" maxItems:"1000" doc:"Ordered source-authored broad classifications"`
	Courses              []string              `json:"courses,omitempty" maxItems:"1000" doc:"Ordered source-authored meal-role classifications"`
	Keywords             []string              `json:"keywords,omitempty" maxItems:"1000"`
	Cuisines             []string              `json:"cuisines,omitempty" maxItems:"1000"`
	CookingMethods       []string              `json:"cooking_methods,omitempty" maxItems:"1000" doc:"Ordered source-authored cooking-method labels"`
	Published            string                `json:"published,omitempty" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}(?:[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]+)?(?:[Zz]|[+-][0-9]{2}:[0-9]{2}))?$" doc:"Authored recipe or source-work publication date or date-time"`
	Modified             string                `json:"modified,omitempty" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}(?:[Tt][0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]+)?(?:[Zz]|[+-][0-9]{2}:[0-9]{2}))?$" doc:"Authored recipe or source-work modification date or date-time"`
	Notes                []string              `json:"notes,omitempty" maxItems:"1000"`
	Variants             []Variant             `json:"variants,omitempty" maxItems:"1000" doc:"Authored alternate realizations of this recipe, in source order. Preserved content, not a machine-applicable delta: identify one as a variant and show what it says rather than trying to apply it"`
	Equipment            []Equipment           `json:"equipment,omitempty" maxItems:"1000" doc:"Ordered equipment the recipe identifies as required or expected; recipe content, not kitchen inventory"`
	Translations         []Translation         `json:"translations,omitempty" maxItems:"1000" doc:"Declared relationships to other renditions of this recipe in other languages. Each rendition is its own recipe; a relationship shares no content"`
	IngredientSections   []IngredientSection   `json:"ingredient_sections" maxItems:"1000"`
	InstructionSections  []InstructionSection  `json:"instruction_sections" maxItems:"1000"`
	Assets               []Asset               `json:"assets,omitempty" maxItems:"10000"`
	ImageRefs            []string              `json:"image_refs,omitempty" maxItems:"10000"`
	PrimaryImage         string                `json:"primary_image,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	// Extensions holds SREF extension members Savorum does not interpret. They
	// are round-tripped so editing a recipe never discards what another
	// application put in it.
	Extensions map[string]any `json:"extensions_raw,omitempty"`
	// SREFOpaque holds future standardized SREF members. Clients must preserve
	// this opaque sidecar and must not interpret or edit its contents.
	SREFOpaque map[string]any `json:"sref_opaque_raw,omitempty" readOnly:"true"`
}

// Author identifies an author of a recipe.
type Author struct {
	Name      string `json:"name" minLength:"1" maxLength:"1000"`
	Kind      string `json:"kind,omitempty" enum:"person,organization,other" doc:"Absent when the source does not support a defensible classification"`
	KindLabel string `json:"kind_label,omitempty" maxLength:"1000" doc:"Source-authored classification used only with kind other"`
	URL       string `json:"url,omitempty" format:"uri" pattern:"^[A-Za-z][A-Za-z0-9+.-]*:" maxLength:"10000"`
}

// Source identifies where the recipe originated.
type Source struct {
	Name        string `json:"name,omitempty" maxLength:"1000" doc:"Portable source name credited by the recipe"`
	URL         string `json:"url,omitempty" format:"uri" maxLength:"10000" doc:"Portable canonical source URL"`
	Application string `json:"application,omitempty" maxLength:"1000" doc:"Portable source application or format identity; namespaces source_id"`
	SourceID    string `json:"source_id,omitempty" maxLength:"1000" doc:"Identifier within application; never a Savorum library or publication ID"`
	RetrievedAt string `json:"retrieved_at,omitempty" format:"date-time" doc:"Supplementary retrieval time; does not identify a source"`
	Attribution string `json:"attribution,omitempty" maxLength:"1000000" doc:"Portable source credit or attribution"`
}

// Yield describes the amount of food produced by the recipe.
type Yield struct {
	Text     string    `json:"text,omitempty" maxLength:"1000"`
	Quantity *Quantity `json:"quantity,omitempty"`
	Label    string    `json:"label,omitempty" maxLength:"1000"`
}

// IngredientSection groups ingredients under an optional authored heading.
type IngredientSection struct {
	ID          string       `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Title       string       `json:"title,omitempty" maxLength:"1000"`
	Ingredients []Ingredient `json:"ingredients" minItems:"1" nullable:"false" maxItems:"10000"`
}

// Variant is one authored alternate realization of the recipe. A reader must
// present it as a variant rather than as a generic note, and is never required
// to work out what applying it would mean.
type Variant struct {
	ID    string `json:"id,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"Recipe-local identifier that claims use to scope themselves to this variant"`
	Title string `json:"title,omitempty" maxLength:"1000"`
	Text  string `json:"text" minLength:"1" maxLength:"1000000"`
}

// Equipment describes equipment used by a recipe.
type Equipment struct {
	Name     string    `json:"name" minLength:"1" maxLength:"1000" doc:"Authored equipment description; not a normalized registry identity"`
	Quantity *Quantity `json:"quantity,omitempty" doc:"Authored equipment count or measure; does not automatically scale with recipe yield"`
	Note     string    `json:"note,omitempty" maxLength:"1000000"`
}

// Translation declares another rendition of a recipe. Title, recipe_id, and url
// identify the counterpart; at least one is present.
type Translation struct {
	Relation string `json:"relation" enum:"original,translation,alternate" doc:"original: this recipe was translated from the counterpart; translation: the counterpart was translated from this recipe; alternate: the same recipe in another language with no stated direction"`
	Language string `json:"language" minLength:"2" maxLength:"255" doc:"The counterpart's primary language as a BCP 47 tag"`
	Title    string `json:"title,omitempty" maxLength:"1000" doc:"The counterpart's title as authored"`
	RecipeID string `json:"recipe_id,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"The counterpart's portable recipe document ID, not a library entry ID"`
	URL      string `json:"url,omitempty" format:"uri" maxLength:"10000" doc:"Where the counterpart is published"`
}

// Ingredient describes one ingredient occurrence or authored choice.
type Ingredient struct {
	Alternatives  []Ingredient      `json:"alternatives,omitempty" minItems:"2" maxItems:"100" doc:"Ordered complete authored branches; nested choices are refused"`
	Relation      string            `json:"relation,omitempty" enum:"or,and_or,preferred"`
	ID            string            `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Name          string            `json:"name,omitempty" minLength:"1" maxLength:"1000"`
	Quantity      *Quantity         `json:"quantity,omitempty"`
	Optional      bool              `json:"optional,omitempty" doc:"The author sanctioned leaving this occurrence out. It belongs to the occurrence, never to the ingredient: the same thing may be optional in a garnish section and required by the method"`
	Note          string            `json:"note,omitempty" maxLength:"1000000"`
	SourceText    string            `json:"source_text,omitempty" maxLength:"1000000"`
	Normalization *Normalization    `json:"normalization,omitempty"`
	PackageSize   *SimpleQuantity   `json:"package_size,omitempty"`
	Temperature   *Temperature      `json:"temperature,omitempty"`
	Recipe        *RecipeDependency `json:"recipe,omitempty" doc:"The recipe that makes this ingredient, as the source identified it. Its content is not included"`
}

// Normalization records how an ingredient was normalized and any review state.
type Normalization struct {
	Method   string   `json:"method" enum:"authored,extracted,inferred,unresolved"`
	Review   string   `json:"review,omitempty" enum:"confirmed,corrected"`
	Warnings []string `json:"warnings,omitempty" maxItems:"100"`
}

// InstructionSection groups recipe steps under an optional heading.
type InstructionSection struct {
	ID    string `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Title string `json:"title,omitempty" maxLength:"1000"`
	Steps []Step `json:"steps" minItems:"1" nullable:"false" maxItems:"10000"`
}

// IngredientUse describes an ingredient use in a recipe.
type IngredientUse struct {
	IngredientRef string    `json:"ingredient_ref" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Quantity      *Quantity `json:"quantity,omitempty"`
}

// Step is one authored recipe instruction.
type Step struct {
	ID             string          `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Title          string          `json:"title,omitempty" maxLength:"1000" doc:"Optional authored heading for this instruction"`
	Text           string          `json:"text,omitempty" maxLength:"1000000" doc:"Instruction prose; a step requires a title or text"`
	IngredientUses []IngredientUse `json:"ingredient_uses,omitempty" maxItems:"10000"`
	ImageRefs      []string        `json:"image_refs,omitempty" maxItems:"10000"`
	TimingRefs     []string        `json:"timing_refs,omitempty" maxItems:"50" doc:"Canonical timing assertions this step is associated with"`
	Temperatures   []Temperature   `json:"temperatures,omitempty" maxItems:"100"`
}

// Asset describes a portable file referenced by a recipe.
type Asset struct {
	ID        string        `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Path      string        `json:"path" pattern:"^assets/[A-Za-z0-9][A-Za-z0-9._/-]{0,510}$" maxLength:"512"`
	MediaType string        `json:"media_type" pattern:"^[A-Za-z0-9!#$&^_.+-]+/[A-Za-z0-9!#$&^_.+-]+$" maxLength:"255"`
	SHA256    string        `json:"sha256" pattern:"^[a-f0-9]{64}$"`
	Size      int64         `json:"size" minimum:"0"`
	Role      string        `json:"role,omitempty" enum:"image,source,other"`
	Alt       string        `json:"alt,omitempty" maxLength:"1000"`
	Caption   string        `json:"caption,omitempty" maxLength:"1000000"`
	Creator   string        `json:"creator,omitempty" maxLength:"1000" doc:"Who the source credits with creating the file"`
	Credit    string        `json:"credit,omitempty" maxLength:"1000000" doc:"Authored credit line"`
	Rights    string        `json:"rights,omitempty" maxLength:"1000000" doc:"Authored copyright or rights statement"`
	License   *AssetLicense `json:"license,omitempty" doc:"License the source applies to the file; absent means unknown"`
	SourceURL string        `json:"source_url,omitempty" format:"uri" maxLength:"10000" doc:"Page or file the asset came from"`
}

func toDomain(document RecipeDocument) recipe.Document {
	return recipe.Document{
		SchemaVersion: document.SchemaVersion,
		ID:            recipe.RecipeID(document.ID), Title: document.Title, Description: document.Description,
		Language: document.Language, SourceLocale: document.SourceLocale,
		Authors: toDomainAuthors(document.Authors), Source: toDomainSource(document.Source),
		Yields: toDomainYields(document.Yields), Nutrition: toDomainNutrition(document.Nutrition), Times: toDomainTimes(document.Times),
		DietaryClaims: toDomainDietaryClaims(document.DietaryClaims), AllergenDeclarations: toDomainAllergenDeclarations(document.AllergenDeclarations),
		Categories: append([]string(nil), document.Categories...), Courses: append([]string(nil), document.Courses...),
		Keywords: append([]string(nil), document.Keywords...), Cuisines: append([]string(nil), document.Cuisines...),
		CookingMethods: append([]string(nil), document.CookingMethods...), Published: document.Published, Modified: document.Modified,
		Notes: append([]string(nil), document.Notes...), Variants: toDomainVariants(document.Variants), Equipment: toDomainEquipment(document.Equipment),
		Translations:        toDomainTranslations(document.Translations),
		IngredientSections:  toDomainIngredientSections(document.IngredientSections),
		InstructionSections: toDomainInstructionSections(document.InstructionSections),
		Assets:              toDomainAssets(document.Assets), ImageRefs: append([]string(nil), document.ImageRefs...), PrimaryImage: document.PrimaryImage,
		Extensions: document.Extensions,
	}
}

func fromDomain(document recipe.Document) RecipeDocument {
	return RecipeDocument{
		SchemaVersion: document.SchemaVersion,
		ID:            string(document.ID), Title: document.Title, Description: document.Description,
		Language: document.Language, SourceLocale: document.SourceLocale,
		Authors: fromDomainAuthors(document.Authors), Source: fromDomainSource(document.Source),
		Yields: fromDomainYields(document.Yields), Nutrition: fromDomainNutrition(document.Nutrition), Times: fromDomainTimes(document.Times),
		DietaryClaims: fromDomainDietaryClaims(document.DietaryClaims), AllergenDeclarations: fromDomainAllergenDeclarations(document.AllergenDeclarations),
		Categories: append([]string(nil), document.Categories...), Courses: append([]string(nil), document.Courses...),
		Keywords: append([]string(nil), document.Keywords...), Cuisines: append([]string(nil), document.Cuisines...),
		CookingMethods: append([]string(nil), document.CookingMethods...), Published: document.Published, Modified: document.Modified,
		Notes: append([]string(nil), document.Notes...), Variants: fromDomainVariants(document.Variants), Equipment: fromDomainEquipment(document.Equipment),
		Translations:        fromDomainTranslations(document.Translations),
		IngredientSections:  fromDomainIngredientSections(document.IngredientSections),
		InstructionSections: fromDomainInstructionSections(document.InstructionSections),
		Assets:              fromDomainAssets(document.Assets), ImageRefs: append([]string(nil), document.ImageRefs...), PrimaryImage: document.PrimaryImage,
		Extensions: document.Extensions, SREFOpaque: document.SREFOpaque,
	}
}

func toDomainAuthors(authors []Author) []recipe.Author {
	if authors == nil {
		return nil
	}

	result := make([]recipe.Author, len(authors))
	for index, author := range authors {
		result[index] = recipe.Author{Name: author.Name, Kind: recipe.AuthorKind(author.Kind), KindLabel: author.KindLabel, URL: author.URL}
	}

	return result
}

func fromDomainAuthors(authors []recipe.Author) []Author {
	if authors == nil {
		return nil
	}

	result := make([]Author, len(authors))
	for index, author := range authors {
		result[index] = Author{Name: author.Name, Kind: string(author.Kind), KindLabel: author.KindLabel, URL: author.URL}
	}

	return result
}

func toDomainSource(source *Source) *recipe.Source {
	if source == nil {
		return nil
	}

	return &recipe.Source{Name: source.Name, URL: source.URL, Application: source.Application, SourceID: source.SourceID, RetrievedAt: source.RetrievedAt, Attribution: source.Attribution}
}

func fromDomainSource(source *recipe.Source) *Source {
	if source == nil {
		return nil
	}

	return &Source{Name: source.Name, URL: source.URL, Application: source.Application, SourceID: source.SourceID, RetrievedAt: source.RetrievedAt, Attribution: source.Attribution}
}

func toDomainIngredientSections(sections []IngredientSection) []recipe.IngredientSection {
	result := make([]recipe.IngredientSection, len(sections))
	for index, section := range sections {
		result[index] = recipe.IngredientSection{ID: section.ID, Title: section.Title, Ingredients: make([]recipe.Ingredient, len(section.Ingredients))}
		for ingredientIndex, ingredient := range section.Ingredients {
			result[index].Ingredients[ingredientIndex] = toDomainIngredient(ingredient)
		}
	}

	return result
}

func toDomainIngredient(ingredient Ingredient) recipe.Ingredient {
	return recipe.Ingredient{
		Alternatives: toDomainIngredients(ingredient.Alternatives), Relation: ingredient.Relation, ID: ingredient.ID, Name: ingredient.Name, Quantity: toDomainQuantity(ingredient.Quantity),
		Optional: ingredient.Optional,
		Note:     ingredient.Note, SourceText: ingredient.SourceText, Normalization: toDomainNormalization(ingredient.Normalization),
		PackageSize: toDomainSimpleQuantity(ingredient.PackageSize), Temperature: toDomainTemperature(ingredient.Temperature),
		Recipe: toDomainRecipeReference(ingredient.Recipe),
	}
}

func toDomainIngredients(values []Ingredient) []recipe.Ingredient {
	if values == nil {
		return nil
	}

	result := make([]recipe.Ingredient, len(values))
	for index, value := range values {
		result[index] = toDomainIngredient(value)
	}

	return result
}

func toDomainVariants(values []Variant) []recipe.Variant {
	if values == nil {
		return nil
	}

	result := make([]recipe.Variant, len(values))
	for index, value := range values {
		result[index] = recipe.Variant{ID: value.ID, Title: value.Title, Text: value.Text}
	}

	return result
}

func fromDomainVariants(values []recipe.Variant) []Variant {
	if values == nil {
		return nil
	}

	result := make([]Variant, len(values))
	for index, value := range values {
		result[index] = Variant{ID: value.ID, Title: value.Title, Text: value.Text}
	}

	return result
}

func toDomainTranslations(values []Translation) []recipe.Translation {
	if values == nil {
		return nil
	}

	result := make([]recipe.Translation, len(values))
	for index, value := range values {
		result[index] = recipe.Translation{
			Relation: recipe.TranslationRelation(value.Relation), Language: value.Language,
			Title: value.Title, RecipeID: recipe.RecipeID(value.RecipeID), URL: value.URL,
		}
	}

	return result
}

func fromDomainTranslations(values []recipe.Translation) []Translation {
	if values == nil {
		return nil
	}

	result := make([]Translation, len(values))
	for index, value := range values {
		result[index] = Translation{
			Relation: string(value.Relation), Language: value.Language,
			Title: value.Title, RecipeID: string(value.RecipeID), URL: value.URL,
		}
	}

	return result
}

func toDomainEquipment(values []Equipment) []recipe.Equipment {
	if values == nil {
		return nil
	}

	result := make([]recipe.Equipment, len(values))
	for index, value := range values {
		result[index] = recipe.Equipment{Name: value.Name, Quantity: toDomainQuantity(value.Quantity), Note: value.Note}
	}

	return result
}

func fromDomainEquipment(values []recipe.Equipment) []Equipment {
	if values == nil {
		return nil
	}

	result := make([]Equipment, len(values))
	for index, value := range values {
		result[index] = Equipment{Name: value.Name, Quantity: fromDomainQuantity(value.Quantity), Note: value.Note}
	}

	return result
}

func fromDomainIngredientSections(sections []recipe.IngredientSection) []IngredientSection {
	result := make([]IngredientSection, len(sections))
	for index, section := range sections {
		result[index] = IngredientSection{ID: section.ID, Title: section.Title, Ingredients: make([]Ingredient, len(section.Ingredients))}
		for ingredientIndex, ingredient := range section.Ingredients {
			result[index].Ingredients[ingredientIndex] = fromDomainIngredient(ingredient)
		}
	}

	return result
}

func fromDomainIngredient(ingredient recipe.Ingredient) Ingredient {
	return Ingredient{
		Alternatives: fromDomainIngredients(ingredient.Alternatives), Relation: ingredient.Relation, ID: ingredient.ID, Name: ingredient.Name, Quantity: fromDomainQuantity(ingredient.Quantity),
		Optional: ingredient.Optional,
		Note:     ingredient.Note, SourceText: ingredient.SourceText, Normalization: fromDomainNormalization(ingredient.Normalization),
		PackageSize: fromDomainSimpleQuantity(ingredient.PackageSize), Temperature: fromDomainTemperature(ingredient.Temperature),
		Recipe: fromDomainRecipeReference(ingredient.Recipe),
	}
}

func fromDomainIngredients(values []recipe.Ingredient) []Ingredient {
	if values == nil {
		return nil
	}

	result := make([]Ingredient, len(values))
	for index, value := range values {
		result[index] = fromDomainIngredient(value)
	}

	return result
}

func toDomainInstructionSections(sections []InstructionSection) []recipe.InstructionSection {
	result := make([]recipe.InstructionSection, len(sections))
	for index, section := range sections {
		result[index] = recipe.InstructionSection{ID: section.ID, Title: section.Title, Steps: make([]recipe.Step, len(section.Steps))}
		for stepIndex, step := range section.Steps {
			result[index].Steps[stepIndex] = recipe.Step{ID: step.ID, Title: step.Title, Text: step.Text, IngredientUses: toDomainIngredientUses(step.IngredientUses), ImageRefs: append([]string(nil), step.ImageRefs...), TimingRefs: append([]string(nil), step.TimingRefs...), Temperatures: toDomainTemperatures(step.Temperatures)}
		}
	}

	return result
}

func fromDomainInstructionSections(sections []recipe.InstructionSection) []InstructionSection {
	result := make([]InstructionSection, len(sections))
	for index, section := range sections {
		result[index] = InstructionSection{ID: section.ID, Title: section.Title, Steps: make([]Step, len(section.Steps))}
		for stepIndex, step := range section.Steps {
			result[index].Steps[stepIndex] = Step{ID: step.ID, Title: step.Title, Text: step.Text, IngredientUses: fromDomainIngredientUses(step.IngredientUses), ImageRefs: append([]string(nil), step.ImageRefs...), TimingRefs: append([]string(nil), step.TimingRefs...), Temperatures: fromDomainTemperatures(step.Temperatures)}
		}
	}

	return result
}

func toDomainIngredientUses(values []IngredientUse) []recipe.IngredientUse {
	if values == nil {
		return nil
	}

	result := make([]recipe.IngredientUse, len(values))
	for index, value := range values {
		result[index] = recipe.IngredientUse{IngredientRef: value.IngredientRef, Quantity: toDomainQuantity(value.Quantity)}
	}

	return result
}

func fromDomainIngredientUses(values []recipe.IngredientUse) []IngredientUse {
	if values == nil {
		return nil
	}

	result := make([]IngredientUse, len(values))
	for index, value := range values {
		result[index] = IngredientUse{IngredientRef: value.IngredientRef, Quantity: fromDomainQuantity(value.Quantity)}
	}

	return result
}

func toDomainNormalization(value *Normalization) *recipe.Normalization {
	if value == nil {
		return nil
	}

	return &recipe.Normalization{Method: recipe.NormalizationMethod(value.Method), Review: recipe.ReviewState(value.Review), Warnings: append([]string(nil), value.Warnings...)}
}

func fromDomainNormalization(value *recipe.Normalization) *Normalization {
	if value == nil {
		return nil
	}

	return &Normalization{Method: string(value.Method), Review: string(value.Review), Warnings: append([]string(nil), value.Warnings...)}
}

func toDomainAssets(assets []Asset) []recipe.Asset {
	result := make([]recipe.Asset, len(assets))
	for index, asset := range assets {
		result[index] = recipe.Asset{
			ID: asset.ID, Path: asset.Path, MediaType: asset.MediaType, SHA256: asset.SHA256, Size: asset.Size, Role: recipe.AssetRole(asset.Role), Alt: asset.Alt, Caption: asset.Caption,
			Creator: asset.Creator, Credit: asset.Credit, Rights: asset.Rights, License: toDomainAssetLicense(asset.License), SourceURL: asset.SourceURL,
		}
	}

	return result
}

func fromDomainAssets(assets []recipe.Asset) []Asset {
	result := make([]Asset, len(assets))
	for index, asset := range assets {
		result[index] = Asset{
			ID: asset.ID, Path: asset.Path, MediaType: asset.MediaType, SHA256: asset.SHA256, Size: asset.Size, Role: string(asset.Role), Alt: asset.Alt, Caption: asset.Caption,
			Creator: asset.Creator, Credit: asset.Credit, Rights: asset.Rights, License: fromDomainAssetLicense(asset.License), SourceURL: asset.SourceURL,
		}
	}

	return result
}
