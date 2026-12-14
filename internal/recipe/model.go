package recipe

import (
	"encoding/json"
	"errors"
	"fmt"
)

// CurrentDocumentSchemaVersion is the stored recipe document version this build
// reads and writes.
const CurrentDocumentSchemaVersion = 1

// RecipeID identifies one logical portable recipe document across libraries,
// exports, imports, and synchronization. It is not a library entry ID.
type RecipeID string

// Document is the complete portable recipe content stored, imported, and exported by Savorum.
type Document struct {
	SchemaVersion  int                  `json:"schema_version"`
	ID             RecipeID             `json:"id"`
	Title          string               `json:"title"`
	Description    string               `json:"description,omitempty"`
	Language       string               `json:"language,omitempty"`
	SourceLocale   string               `json:"source_locale,omitempty"`
	Authors        []Author             `json:"authors,omitempty"`
	Source         *Source              `json:"source,omitempty"`
	Yields         []Yield              `json:"yields,omitempty"`
	Nutrition      []NutritionStatement `json:"nutrition,omitempty"`
	Times          *Times               `json:"times,omitempty"`
	Categories     []string             `json:"categories,omitempty"`
	Courses        []string             `json:"courses,omitempty"`
	Keywords       []string             `json:"keywords,omitempty"`
	Cuisines       []string             `json:"cuisines,omitempty"`
	CookingMethods []string             `json:"cooking_methods,omitempty"`
	Published      string               `json:"published,omitempty"`
	Modified       string               `json:"modified,omitempty"`
	Notes          []string             `json:"notes,omitempty"`
	// Variants are authored modifications of this recipe, in the order the
	// source gave them. They are preserved content, not a machine-applicable
	// delta: a reader must recognize one as a variant and show what it says,
	// and is never required to work out what applying it would mean.
	Variants             []Variant             `json:"variants,omitempty"`
	Equipment            []Equipment           `json:"equipment,omitempty"`
	DietaryClaims        []DietaryClaim        `json:"dietary_claims,omitempty"`
	AllergenDeclarations []AllergenDeclaration `json:"allergen_declarations,omitempty"`
	// Translations declare other renditions of this recipe in other
	// languages. They share no content with this document.
	Translations        []Translation        `json:"translations,omitempty"`
	IngredientSections  []IngredientSection  `json:"ingredient_sections"`
	InstructionSections []InstructionSection `json:"instruction_sections"`
	Assets              []Asset              `json:"assets,omitempty"`
	ImageRefs           []string             `json:"image_refs,omitempty"`
	PrimaryImage        string               `json:"primary_image,omitempty"`
	// Extensions preserves SREF extension members this build does not
	// interpret, keyed by the member name they arrived under: the standard
	// `extensions` object under that name, every other key an `x-` member.
	Extensions map[string]any `json:"extensions_raw,omitempty"`
	// SREFOpaque carries standardized members introduced by a compatible newer
	// SREF release. They are addressed by stable recipe-local identity and are
	// deliberately separate from vendor extensions because they belong to the
	// format even though this build cannot interpret them yet.
	SREFOpaque map[string]any `json:"sref_opaque_raw,omitempty"`
}

// Author is an ordered recipe-level credit distinct from application users,
// library owners, or asset credits. Name alone is required; Kind, KindLabel,
// and URL are preserved when provided by the source.
type Author struct {
	Name      string     `json:"name" minLength:"1" maxLength:"1000"`
	Kind      AuthorKind `json:"kind,omitempty" enum:"person,organization,other" doc:"Absent when the source does not support a defensible classification"`
	KindLabel string     `json:"kind_label,omitempty" maxLength:"1000" doc:"Source-authored classification used only with kind other"`
	URL       string     `json:"url,omitempty" format:"uri" pattern:"^[A-Za-z][A-Za-z0-9+.-]*:" maxLength:"10000"`
}

// AuthorKind classifies a recipe credit without tying it to a Savorum account.
type AuthorKind string

// AuthorPerson and related constants enumerate supported AuthorKind values.
const (
	AuthorPerson       AuthorKind = "person"
	AuthorOrganization AuthorKind = "organization"
	AuthorOther        AuthorKind = "other"
)

// AuthorNames projects structured credits for concise reader, print, search,
// and comparison views without discarding the structured document itself.
func AuthorNames(authors []Author) []string {
	if authors == nil {
		return nil
	}

	names := make([]string, len(authors))
	for index, author := range authors {
		names[index] = author.Name
	}

	return names
}

// Source is portable recipe provenance. It travels through SREF independently
// of the Savorum library record, its publication relationships, and import
// history.
type Source struct {
	Name        string `json:"name,omitempty" maxLength:"1000" doc:"Portable source name credited by the recipe"`
	URL         string `json:"url,omitempty" format:"uri" maxLength:"10000" doc:"Portable canonical source URL"`
	Application string `json:"application,omitempty" maxLength:"1000" doc:"Portable source application or format identity; namespaces source_id"`
	SourceID    string `json:"source_id,omitempty" maxLength:"1000" doc:"Identifier within application; never a Savorum library or publication ID"`
	RetrievedAt string `json:"retrieved_at,omitempty" format:"date-time" doc:"Supplementary retrieval time; does not identify a source"`
	Attribution string `json:"attribution,omitempty" maxLength:"1000000" doc:"Portable source credit or attribution"`
}

// Yield is one authored statement of what the recipe makes.
type Yield struct {
	Text     string    `json:"text,omitempty" maxLength:"1000"`
	Quantity *Quantity `json:"quantity,omitempty"`
	Label    string    `json:"label,omitempty" maxLength:"1000"`
}

// NutritionStatement is authored nutrition on one basis; Savorum never calculates it.
type NutritionStatement struct {
	Basis     NutritionBasis `json:"basis"`
	Nutrients []Nutrient     `json:"nutrients" minItems:"1" nullable:"false" maxItems:"200"`
	Note      string         `json:"note,omitempty" maxLength:"1000000" doc:"Authored qualification of the whole statement"`
}

// NutritionBasis says what a statement's values describe.
type NutritionBasis struct {
	Kind     NutritionBasisKind `json:"kind" enum:"recipe,serving,quantity,unspecified" doc:"recipe: the whole recipe as written; serving: one serving; quantity: a stated amount such as 100 g; unspecified: the source did not say"`
	Text     string             `json:"text,omitempty" maxLength:"1000" doc:"Authored basis wording such as 1 slice"`
	Quantity *Quantity          `json:"quantity,omitempty" doc:"Serving size or reference amount; required for a quantity basis and absent for an unspecified one"`
}

// NutritionBasisKind enumerates SREF nutrition bases.
type NutritionBasisKind string

// NutritionBasisRecipe and related constants enumerate NutritionBasisKind values.
const (
	NutritionBasisRecipe      NutritionBasisKind = "recipe"
	NutritionBasisServing     NutritionBasisKind = "serving"
	NutritionBasisQuantity    NutritionBasisKind = "quantity"
	NutritionBasisUnspecified NutritionBasisKind = "unspecified"
)

// Nutrient is one authored value; an unmentioned nutrient is absent, never zero.
type Nutrient struct {
	Nutrient   NutrientKind `json:"nutrient" enum:"energy,fat,saturated_fat,trans_fat,unsaturated_fat,cholesterol,carbohydrate,sugars,fiber,protein,sodium,salt,other"`
	Label      string       `json:"label,omitempty" maxLength:"1000" doc:"The source's own name; required for other"`
	Amount     *Amount      `json:"amount,omitempty" doc:"An authored zero is a value; an unmentioned nutrient is absent"`
	Unit       NutrientUnit `json:"unit,omitempty" enum:"kcal,kJ,g,mg,mcg" doc:"Absent when the source stated no unit"`
	SourceText string       `json:"source_text,omitempty" maxLength:"1000"`
	Text       string       `json:"text,omitempty" maxLength:"1000" doc:"Wording that is not a precise value; excludes amount and unit"`
}

// NutrientKind enumerates SREF nutrients.
type NutrientKind string

// NutrientEnergy and related constants enumerate NutrientKind values.
const (
	NutrientEnergy         NutrientKind = "energy"
	NutrientFat            NutrientKind = "fat"
	NutrientSaturatedFat   NutrientKind = "saturated_fat"
	NutrientTransFat       NutrientKind = "trans_fat"
	NutrientUnsaturatedFat NutrientKind = "unsaturated_fat"
	NutrientCholesterol    NutrientKind = "cholesterol"
	NutrientCarbohydrate   NutrientKind = "carbohydrate"
	NutrientSugars         NutrientKind = "sugars"
	NutrientFiber          NutrientKind = "fiber"
	NutrientProtein        NutrientKind = "protein"
	NutrientSodium         NutrientKind = "sodium"
	NutrientSalt           NutrientKind = "salt"
	NutrientOther          NutrientKind = "other"
)

// NutrientKinds lists every nutrient in SREF order.
var NutrientKinds = []NutrientKind{
	NutrientEnergy, NutrientFat, NutrientSaturatedFat, NutrientTransFat, NutrientUnsaturatedFat,
	NutrientCholesterol, NutrientCarbohydrate, NutrientSugars, NutrientFiber, NutrientProtein,
	NutrientSodium, NutrientSalt, NutrientOther,
}

// NutrientUnit enumerates SREF nutrient units.
type NutrientUnit string

// NutrientUnitKilocalorie and related constants enumerate NutrientUnit values.
const (
	NutrientUnitKilocalorie NutrientUnit = "kcal"
	NutrientUnitKilojoule   NutrientUnit = "kJ"
	NutrientUnitGram        NutrientUnit = "g"
	NutrientUnitMilligram   NutrientUnit = "mg"
	NutrientUnitMicrogram   NutrientUnit = "mcg"
)

// DietaryClaim is an authored dietary suitability statement.
type DietaryClaim struct {
	Text        string      `json:"text" minLength:"1" maxLength:"1000000" doc:"The complete authored statement"`
	Suitability Suitability `json:"suitability" enum:"suitable,unsuitable"`
	Diet        Diet        `json:"diet,omitempty" enum:"diabetic,gluten_free,halal,hindu,kosher,low_calorie,low_fat,low_lactose,low_salt,vegan,vegetarian" doc:"Normalized subject; absent when the diet has none"`
	Condition   string      `json:"condition,omitempty" maxLength:"1000000" doc:"Authored limit on the claim; a conditional claim is never shown or filtered as unconditional"`
	VariantRef  string      `json:"variant_ref,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"The variant the claim describes, which it does not extend to the recipe as written"`
}

// Suitability is whether a dietary claim affirms or denies suitability.
type Suitability string

// SuitabilitySuitable and related constants enumerate Suitability values.
const (
	SuitabilitySuitable   Suitability = "suitable"
	SuitabilityUnsuitable Suitability = "unsuitable"
)

// Diet is SREF's normalized dietary subject.
type Diet string

// DietDiabetic and related constants enumerate Diet values.
const (
	DietDiabetic   Diet = "diabetic"
	DietGlutenFree Diet = "gluten_free"
	DietHalal      Diet = "halal"
	DietHindu      Diet = "hindu"
	DietKosher     Diet = "kosher"
	DietLowCalorie Diet = "low_calorie"
	DietLowFat     Diet = "low_fat"
	DietLowLactose Diet = "low_lactose"
	DietLowSalt    Diet = "low_salt"
	DietVegan      Diet = "vegan"
	DietVegetarian Diet = "vegetarian"
)

// Diets lists every normalized diet.
var Diets = []Diet{
	DietDiabetic, DietGlutenFree, DietHalal, DietHindu, DietKosher, DietLowCalorie,
	DietLowFat, DietLowLactose, DietLowSalt, DietVegan, DietVegetarian,
}

// AllergenDeclaration is an authored statement about one substance.
type AllergenDeclaration struct {
	Text       string           `json:"text" minLength:"1" maxLength:"1000000" doc:"The complete authored statement"`
	Substance  string           `json:"substance" minLength:"1" maxLength:"1000" doc:"The substance as the source names it"`
	Presence   AllergenPresence `json:"presence" enum:"contains,may_contain,free_from" doc:"contains: present; may_contain: precautionary or cross-contact warning; free_from: explicit absence claim"`
	Condition  string           `json:"condition,omitempty" maxLength:"1000000"`
	VariantRef string           `json:"variant_ref,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
}

// AllergenPresence keeps presence, precaution, and absence distinct.
type AllergenPresence string

// AllergenContains and related constants enumerate AllergenPresence values.
const (
	AllergenContains   AllergenPresence = "contains"
	AllergenMayContain AllergenPresence = "may_contain"
	AllergenFreeFrom   AllergenPresence = "free_from"
)

// RecipeReference identifies another recipe without carrying its content.
type RecipeReference struct {
	Title    string   `json:"title,omitempty" maxLength:"1000" doc:"The other recipe's title as authored"`
	RecipeID RecipeID `json:"recipe_id,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"The other recipe's portable document ID, not a library entry ID"`
	URL      string   `json:"url,omitempty" format:"uri" maxLength:"10000" doc:"Where the other recipe is published"`
}

// DurationExpression is one authored length of time. It has exactly one shape:
// an exact Value, a Min/Max range, or opaque Text such as "overnight" that has
// no numeric reading at all. Approximate qualifies a value or a range and is
// meaningless on opaque text. SourceText keeps the authored wording of a value
// that was normalized.
//
// Summary times and timing assertions use the same expression, because a
// recipe is as entitled to say "additional: overnight" as it is to say it
// about one phase.
type DurationExpression struct {
	Value       string `json:"value,omitempty" pattern:"^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+S)?)?$" maxLength:"100"`
	Min         string `json:"min,omitempty" pattern:"^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+S)?)?$" maxLength:"100"`
	Max         string `json:"max,omitempty" pattern:"^P(?:[0-9]+Y)?(?:[0-9]+M)?(?:[0-9]+W)?(?:[0-9]+D)?(?:T(?:[0-9]+H)?(?:[0-9]+M)?(?:[0-9]+S)?)?$" maxLength:"100"`
	Approximate bool   `json:"approximate,omitempty"`
	Text        string `json:"text,omitempty" maxLength:"1000" doc:"Opaque wording such as overnight; excludes a value or a range"`
	SourceText  string `json:"source_text,omitempty" maxLength:"1000"`
}

// IsOpaque reports whether the expression carries only unparsed wording.
func (d DurationExpression) IsOpaque() bool { return d.Text != "" }

// IsRange reports whether the expression is bounded rather than exact.
func (d DurationExpression) IsRange() bool { return d.Min != "" || d.Max != "" }

// IsZero reports whether the expression says nothing at all.
func (d DurationExpression) IsZero() bool {
	return d.Value == "" && d.Min == "" && d.Max == "" && d.Text == ""
}

// Times is the recipe's authored clock. The summary expressions preserve values
// a source stated, while Assertions preserves any named workflow detail. They
// remain independent because assertions may overlap or be partial, and a
// summary is never derived by adding them up.
type Times struct {
	Prep       *DurationExpression `json:"prep,omitempty"`
	Cook       *DurationExpression `json:"cook,omitempty"`
	Additional *DurationExpression `json:"additional,omitempty"`
	Total      *DurationExpression `json:"total,omitempty"`
	Assertions []TimingAssertion   `json:"assertions,omitempty" maxItems:"50"`
}

// TimingKind names what one timing assertion is for. The set is SREF's closed
// vocabulary, so an exported recipe needs no private extension to carry it. An
// absent kind is valid and means the source supported a duration but not a
// defensible classification; TimingOther is itself a classification and is not
// a substitute for saying nothing.
type TimingKind string

// TimingPrep and related constants enumerate supported TimingKind values.
const (
	TimingPrep     TimingKind = "prep"
	TimingSoak     TimingKind = "soak"
	TimingBrine    TimingKind = "brine"
	TimingMarinate TimingKind = "marinate"
	TimingCure     TimingKind = "cure"
	TimingProof    TimingKind = "proof"
	TimingFerment  TimingKind = "ferment"
	TimingChill    TimingKind = "chill"
	TimingFreeze   TimingKind = "freeze"
	TimingDrain    TimingKind = "drain"
	TimingCook     TimingKind = "cook"
	TimingRest     TimingKind = "rest"
	TimingCool     TimingKind = "cool"
	TimingOther    TimingKind = "other"
)

// Attention is authored recipe semantics: whether the cook is working during
// this time. It is not a display default and not a timer policy. An empty
// value means the recipe did not say, and Savorum MUST NOT write one merely
// because its own presentation treats a kind one way or the other.
type Attention string

// AttentionActive and related constants enumerate supported Attention values.
const (
	AttentionActive  Attention = "active"
	AttentionPassive Attention = "passive"
)

// TimingProvenance records how Savorum came to hold a timing, so a timing
// derived from wording the instruction already shows is not restated back at
// the cook. It is Savorum's own metadata and deliberately absent from SREF.
type TimingProvenance string

// TimingDerived and related constants enumerate supported TimingProvenance values.
const (
	TimingDerived      TimingProvenance = "derived"
	TimingSupplemental TimingProvenance = "supplemental"
)

// TimingAssertion is one authored timing event, stored exactly once however
// many places show it. ID is recipe-local and stable; steps point at it
// through Step.TimingRefs rather than the assertion listing its steps, so one
// event referenced from several steps stays one event.
type TimingAssertion struct {
	ID   string     `json:"id" maxLength:"255"`
	Kind TimingKind `json:"kind,omitempty" enum:"prep,soak,brine,marinate,cure,proof,ferment,chill,freeze,drain,cook,rest,cool,other" doc:"Absent when the source supports a duration but no defensible classification"`
	// Label names a TimingOther assertion and may retitle a named one.
	Label      string               `json:"label,omitempty" maxLength:"100" doc:"Required when kind is other; may retitle a named one"`
	Duration   DurationExpression   `json:"duration"`
	Attention  Attention            `json:"attention,omitempty" enum:"active,passive" doc:"Authored semantics; absent means the recipe does not say"`
	Note       string               `json:"note,omitempty" maxLength:"1000"`
	Microwave  *MicrowaveConditions `json:"microwave,omitempty"`
	Provenance TimingProvenance     `json:"provenance,omitempty" enum:"derived,supplemental" doc:"How Savorum came to hold this timing; not part of the portable recipe"`
}

// MicrowaveConditions preserves the cooking conditions the recipe associates
// with one timing event. It is authored recipe content, never the reader's
// appliance preference or a calculated duration.
type MicrowaveConditions struct {
	RatedOutputWatts int               `json:"rated_output_watts,omitempty" minimum:"1" maximum:"1000000"`
	Power            *MicrowavePower   `json:"power,omitempty"`
	ModeText         string            `json:"mode_text,omitempty" maxLength:"1000"`
	SourceText       string            `json:"source_text" minLength:"1" maxLength:"1000"`
	Restrictions     []string          `json:"restrictions,omitempty" maxItems:"100"`
	Choices          []MicrowaveChoice `json:"choices,omitempty" maxItems:"100"`
}

// MicrowavePower keeps selected watts, a relative percentage, and opaque
// authored wording distinct. Exactly one member is present.
type MicrowavePower struct {
	Watts   int    `json:"watts,omitempty" minimum:"1" maximum:"1000000"`
	Percent string `json:"percent,omitempty" pattern:"^([1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	Text    string `json:"text,omitempty" maxLength:"1000"`
}

// MicrowaveChoice is one authored power/time alternative for the same event.
type MicrowaveChoice struct {
	Duration         DurationExpression `json:"duration"`
	RatedOutputWatts int                `json:"rated_output_watts,omitempty" minimum:"1" maximum:"1000000"`
	Power            *MicrowavePower    `json:"power,omitempty"`
	SourceText       string             `json:"source_text" minLength:"1" maxLength:"1000"`
}

// IngredientSection is an ordered group of ingredients under an optional heading.
type IngredientSection struct {
	ID          string       `json:"id"`
	Title       string       `json:"title,omitempty"`
	Ingredients []Ingredient `json:"ingredients"`
}

// Ingredient preserves an authored ingredient line alongside its structured interpretation.
type Ingredient struct {
	// Alternatives is a shallow authored choice; branch IDs share the ingredient namespace.
	Alternatives []Ingredient `json:"alternatives,omitempty"`
	Relation     string       `json:"relation,omitempty"`
	ID           string       `json:"id"`
	Name         string       `json:"name,omitempty"`
	Quantity     *Quantity    `json:"quantity,omitempty"`
	// Optional says the author sanctioned leaving this occurrence out. It
	// belongs to the occurrence, never propagated to another naming the same
	// thing, and does not cover "to taste", "for serving", or "preferably".
	Optional      bool             `json:"optional,omitempty"`
	Note          string           `json:"note,omitempty"`
	SourceText    string           `json:"source_text,omitempty"`
	Normalization *Normalization   `json:"normalization,omitempty"`
	PackageSize   *SimpleQuantity  `json:"package_size,omitempty"`
	Temperature   *Temperature     `json:"temperature,omitempty"`
	Recipe        *RecipeReference `json:"recipe,omitempty"`
}

// ScopedExtensionsMember carries SREF extensions addressed to objects inside the recipe.
const ScopedExtensionsMember = "x-app.savorum.scoped-extensions"

// Variant is one authored alternate realization of the recipe, such as "for a
// richer version, add 100 ml cream with the stock".
//
// Text is what the author wrote and is required; Title is the source's own
// name for it when there was one. Savorum keeps both and interprets neither.
// A variant does not nest and never restructures the recipe: content a source
// presents as a modification of this recipe is a variant however many fields
// it would touch, and content presented as a separately structured recipe is a
// recipe whatever the prose calls it.
type Variant struct {
	ID    string `json:"id,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"Recipe-local identifier that claims use to scope themselves to this variant"`
	Title string `json:"title,omitempty" maxLength:"1000"`
	Text  string `json:"text" minLength:"1" maxLength:"1000000"`
}

// Equipment is one authored recipe-level requirement. Name and Note preserve
// what the recipe says; the optional quantity uses the ordinary SREF quantity
// model but does not scale automatically with recipe yield.
type Equipment struct {
	Name     string    `json:"name" minLength:"1" maxLength:"1000" doc:"Authored equipment description; not a normalized registry identity"`
	Quantity *Quantity `json:"quantity,omitempty" doc:"Authored equipment count or measure; does not automatically scale with recipe yield"`
	Note     string    `json:"note,omitempty" maxLength:"1000000"`
}

// Translation is one declared relationship between this recipe and another
// rendition of it. Title, RecipeID, and URL identify the counterpart; at least
// one is present. RecipeID names a portable recipe document, never a library
// entry.
type Translation struct {
	Relation TranslationRelation `json:"relation" enum:"original,translation,alternate" doc:"original: this recipe was translated from the counterpart; translation: the counterpart was translated from this recipe; alternate: the same recipe in another language with no stated direction"`
	Language string              `json:"language" minLength:"2" maxLength:"255" doc:"The counterpart's primary language as a BCP 47 tag"`
	Title    string              `json:"title,omitempty" maxLength:"1000" doc:"The counterpart's title as authored"`
	RecipeID RecipeID            `json:"recipe_id,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$" doc:"The counterpart's portable recipe document ID, not a library entry ID"`
	URL      string              `json:"url,omitempty" format:"uri" maxLength:"10000" doc:"Where the counterpart is published"`
}

// TranslationRelation says how a counterpart relates to the declaring recipe.
type TranslationRelation string

// TranslationOriginal and related constants enumerate TranslationRelation values.
const (
	// TranslationOriginal: this recipe was translated from the counterpart.
	TranslationOriginal TranslationRelation = "original"
	// TranslationOf: the counterpart was translated from this recipe.
	TranslationOf TranslationRelation = "translation"
	// TranslationAlternate: the same recipe in another language, with no
	// stated direction.
	TranslationAlternate TranslationRelation = "alternate"
)

// Normalization records how an ingredient interpretation was produced and reviewed.
type Normalization struct {
	Method   NormalizationMethod `json:"method" enum:"authored,extracted,inferred,unresolved"`
	Review   ReviewState         `json:"review,omitempty" enum:"confirmed,corrected"`
	Warnings []string            `json:"warnings,omitempty" maxItems:"100"`
}

// NormalizationMethod identifies the source of a structured ingredient interpretation.
type NormalizationMethod string

// NormalizationAuthored and related constants enumerate supported NormalizationMethod values.
const (
	NormalizationAuthored   NormalizationMethod = "authored"
	NormalizationExtracted  NormalizationMethod = "extracted"
	NormalizationInferred   NormalizationMethod = "inferred"
	NormalizationUnresolved NormalizationMethod = "unresolved"
)

// ReviewState records whether a person has confirmed an inferred interpretation.
type ReviewState string

// ReviewConfirmed and related constants enumerate supported ReviewState values.
const (
	ReviewConfirmed ReviewState = "confirmed"
	ReviewCorrected ReviewState = "corrected"
)

// QuantityKind selects the single, compound, or alternative shape carried by Quantity.
type QuantityKind string

// QuantitySimple and related constants enumerate supported QuantityKind values.
const (
	QuantitySimple       QuantityKind = "simple"
	QuantitySum          QuantityKind = "sum"
	QuantityAlternatives QuantityKind = "alternatives"
	QuantityOpaque       QuantityKind = "opaque"
)

// Quantity represents one exact amount, a sum of amounts, or a set of alternatives.
type Quantity struct {
	Kind    QuantityKind        `json:"kind" enum:"simple,sum,alternatives,opaque"`
	Amount  *Amount             `json:"amount,omitempty"`
	Unit    string              `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
	Terms   []SimpleQuantity    `json:"terms,omitempty" maxItems:"100"`
	Options []AlternativeOption `json:"options,omitempty" maxItems:"100"`
	Text    string              `json:"text,omitempty" maxLength:"1000"`
}

// SimpleQuantity pairs a rational amount with one unit identifier.
type SimpleQuantity struct {
	Kind   QuantityKind `json:"kind" enum:"simple"`
	Amount Amount       `json:"amount"`
	Unit   string       `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
}

// AlternativeOption is deliberately shallower than Quantity. An authored
// alternative may be one simple quantity or one sum of simple quantities, but
// cannot contain another alternative or an opaque expression.
type AlternativeOption struct {
	Kind   QuantityKind     `json:"kind" enum:"simple,sum"`
	Amount *Amount          `json:"amount,omitempty"`
	Unit   string           `json:"unit,omitempty" pattern:"^[a-z][a-z0-9]*(\\.[a-z][a-z0-9]*)+$" maxLength:"255"`
	Terms  []SimpleQuantity `json:"terms,omitempty" maxItems:"100"`
}

// Amount holds an exact rational value or inclusive rational bounds.
type Amount struct {
	Value       *Rational `json:"value,omitempty"`
	Min         *Rational `json:"min,omitempty"`
	Max         *Rational `json:"max,omitempty"`
	Approximate bool      `json:"approximate,omitempty"`
}

// Temperature preserves either a structured amount and unit or opaque authored text.
type Temperature struct {
	Amount Amount `json:"amount,omitzero"`
	Unit   string `json:"unit,omitempty"`
	// Text is an opaque authored temperature expression. It is mutually
	// exclusive with Amount and Unit, which prevents a derived numeric reading
	// from being presented as source-authored data.
	Text       string              `json:"text,omitempty"`
	Purpose    *TemperaturePurpose `json:"purpose,omitempty"`
	Note       string              `json:"note,omitempty"`
	SourceText string              `json:"source_text,omitempty"`
}

// MarshalJSON writes exactly one temperature value form. Amount is a value
// struct in the domain so numeric temperatures remain convenient to construct;
// a pointer in the interchange shape keeps an opaque temperature from gaining
// an empty numeric object on the wire.
func (value Temperature) MarshalJSON() ([]byte, error) {
	type temperatureJSON struct {
		Amount     *Amount             `json:"amount,omitempty"`
		Unit       string              `json:"unit,omitempty"`
		Text       string              `json:"text,omitempty"`
		Purpose    *TemperaturePurpose `json:"purpose,omitempty"`
		Note       string              `json:"note,omitempty"`
		SourceText string              `json:"source_text,omitempty"`
	}

	encoded := temperatureJSON{
		Unit:       value.Unit,
		Text:       value.Text,
		Purpose:    value.Purpose,
		Note:       value.Note,
		SourceText: value.SourceText,
	}
	if value.Text == "" {
		encoded.Amount = &value.Amount
	}

	marshaled, err := json.Marshal(encoded)
	if err != nil {
		return nil, fmt.Errorf("encode temperature: %w", err)
	}

	return marshaled, nil
}

// TemperaturePurpose identifies what should reach a temperature, with an optional custom label.
type TemperaturePurpose struct {
	Kind  TemperaturePurposeKind `json:"kind" enum:"oven,internal,oil,water,surface,other"`
	Label string                 `json:"label,omitempty" maxLength:"1000"`
}

// TemperaturePurposeKind classifies the target of a cooking temperature.
type TemperaturePurposeKind string

// TemperaturePurposeOven and related constants enumerate supported TemperaturePurposeKind values.
const (
	TemperaturePurposeOven     TemperaturePurposeKind = "oven"
	TemperaturePurposeInternal TemperaturePurposeKind = "internal"
	TemperaturePurposeOil      TemperaturePurposeKind = "oil"
	TemperaturePurposeWater    TemperaturePurposeKind = "water"
	TemperaturePurposeSurface  TemperaturePurposeKind = "surface"
	TemperaturePurposeOther    TemperaturePurposeKind = "other"
)

// InstructionSection is an ordered group of recipe steps under an optional heading.
type InstructionSection struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Steps []Step `json:"steps"`
}

// IngredientUse associates an ingredient with one instruction step. Quantity
// is an independent authored assertion; nil means only that the ingredient
// participates and does not imply the ingredient's entire declared amount.
type IngredientUse struct {
	IngredientRef string    `json:"ingredient_ref" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Quantity      *Quantity `json:"quantity,omitempty"`
}

// Step contains one authored instruction and its structured timing and temperature references.
type Step struct {
	ID             string          `json:"id"`
	Title          string          `json:"title,omitempty"`
	Text           string          `json:"text,omitempty"`
	IngredientUses []IngredientUse `json:"ingredient_uses,omitempty"`
	ImageRefs      []string        `json:"image_refs,omitempty"`
	// TimingRefs points at canonical timing assertions in Times.Assertions.
	// The step refers to the event; the event is not duplicated here.
	TimingRefs   []string      `json:"timing_refs,omitempty"`
	Temperatures []Temperature `json:"temperatures,omitempty"`
}

// Asset identifies media attached to a recipe by logical ID and content hash.
type Asset struct {
	ID        string    `json:"id" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
	Path      string    `json:"path" pattern:"^assets/[A-Za-z0-9][A-Za-z0-9._/-]{0,510}$" maxLength:"512"`
	MediaType string    `json:"media_type" pattern:"^[A-Za-z0-9!#$&^_.+-]+/[A-Za-z0-9!#$&^_.+-]+$" maxLength:"255"`
	SHA256    string    `json:"sha256" pattern:"^[a-f0-9]{64}$"`
	Size      int64     `json:"size" minimum:"0"`
	Role      AssetRole `json:"role,omitempty" enum:"image,source,other"`
	Alt       string    `json:"alt,omitempty" maxLength:"1000"`
	Caption   string    `json:"caption,omitempty" maxLength:"1000000"`
	// An absent License means the license is unknown.
	Creator   string        `json:"creator,omitempty" maxLength:"1000" doc:"Who the source credits with creating the file"`
	Credit    string        `json:"credit,omitempty" maxLength:"1000000" doc:"Authored credit line"`
	Rights    string        `json:"rights,omitempty" maxLength:"1000000" doc:"Authored copyright or rights statement"`
	License   *AssetLicense `json:"license,omitempty" doc:"License the source applies to the file; absent means unknown"`
	SourceURL string        `json:"source_url,omitempty" format:"uri" maxLength:"10000" doc:"Page or file the asset came from"`
}

// AssetLicense is the license a source applies to one asset.
type AssetLicense struct {
	Name string `json:"name,omitempty" maxLength:"1000"`
	URL  string `json:"url,omitempty" format:"uri" maxLength:"10000"`
}

// HasProvenance reports whether the asset carries any provenance.
func (a Asset) HasProvenance() bool {
	return a.Creator != "" || a.Credit != "" || a.Rights != "" || a.License != nil || a.SourceURL != ""
}

// AssetRole identifies how attached media should be presented with a recipe.
type AssetRole string

// AssetRoleImage and related constants enumerate supported AssetRole values.
const (
	AssetRoleImage  AssetRole = "image"
	AssetRoleSource AssetRole = "source"
	AssetRoleOther  AssetRole = "other"
)

// IngredientUnits returns every non-empty unit referenced by the document's
// ingredient quantities, including alternatives, sum terms, and choice options.
func (d Document) IngredientUnits() []string {
	var out []string

	for _, section := range d.IngredientSections {
		entries := append([]Ingredient(nil), section.Ingredients...)
		for _, ingredient := range section.Ingredients {
			entries = append(entries, ingredient.Alternatives...)
		}

		for _, ingredient := range entries {
			if ingredient.Quantity != nil {
				out = append(out, ingredient.Quantity.Units()...)
			}
		}
	}

	return out
}

// Units returns the non-empty units of the quantity, its sum terms, and its
// options.
func (q Quantity) Units() []string {
	var out []string

	add := func(unit string) {
		if unit != "" {
			out = append(out, unit)
		}
	}

	add(q.Unit)

	for _, term := range q.Terms {
		add(term.Unit)
	}

	for _, option := range q.Options {
		add(option.Unit)

		for _, term := range option.Terms {
			add(term.Unit)
		}
	}

	return out
}

// ErrUnsupportedSchemaVersion reports an unreadable document version.
var ErrUnsupportedSchemaVersion = errors.New("unsupported recipe document schema version")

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
