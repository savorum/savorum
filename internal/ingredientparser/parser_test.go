package ingredientparser_test

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func TestParsePublishesAndAppliesControlledUnitAliasAmbiguity(t *testing.T) {
	t.Parallel()

	result := ingredientparser.ParseDetailed("1 ½ Tbsp olive oil", "i1", "en")
	if result.Ingredient.Quantity != nil || len(result.Ambiguities) != 1 {
		t.Fatalf("result = %#v", result)
	}

	ambiguity := result.Ambiguities[0]
	if ambiguity.Kind != ingredientparser.AmbiguityUnitAlias || ambiguity.AuthoredForm != "Tbsp" ||
		ambiguity.SourceStart != 5 || ambiguity.SourceEnd != 9 ||
		!reflect.DeepEqual(ambiguity.CandidateUnitIDs, []string{"volume.tablespoon.au", "volume.tablespoon.us.customary"}) {
		t.Fatalf("ambiguity = %#v", ambiguity)
	}

	resolved := ingredientparser.ParseWithContext("1 ½ Tbsp olive oil", "i1", "en",
		interpreting(ambiguity, "volume.tablespoon.au"))
	if resolved.Ingredient.Quantity == nil || resolved.Ingredient.Quantity.Unit != "volume.tablespoon.au" ||
		resolved.Ingredient.SourceText != "1 ½ Tbsp olive oil" {
		t.Fatalf("resolved ingredient = %#v", resolved.Ingredient)
	}

	normalization := resolved.Ingredient.Normalization
	if normalization == nil || normalization.Method != "inferred" || normalization.Review != "corrected" || len(normalization.Warnings) != 1 {
		t.Fatalf("normalization = %#v", normalization)
	}
}

func TestParseResolutionRejectsAUnitOutsideTheAliasCandidates(t *testing.T) {
	t.Parallel()

	result := ingredientparser.ParseDetailed("1 Tbsp oil", "i1", "en")

	resolved := ingredientparser.ParseWithContext("1 Tbsp oil", "i1", "en",
		interpreting(result.Ambiguities[0], "mass.gram"))
	if resolved.Ingredient.Quantity != nil || len(resolved.Ambiguities) != 1 {
		t.Fatalf("arbitrary resolution was accepted: %#v", resolved)
	}
}

func TestParseCommonImportedIngredientSpecifications(t *testing.T) {
	tests := []struct {
		line, value, min, max, unit, name, note string
		approximate                             bool
	}{
		{"1 ½ cups flour", "3/2", "", "", "volume.cup.us.customary", "flour", "", false},
		{"¼ – 1/2 tsp red pepper flakes", "", "1/4", "1/2", "volume.teaspoon.us.customary", "red pepper flakes", "", false},
		{"about 50 g butter, softened", "50", "", "", "mass.gram", "butter", "softened", true},
		{"2 cloves garlic, minced", "2", "", "", "count.clove", "garlic", "minced", false},
		{"3 large eggs", "3", "", "", "count.egg", "eggs", "large", false},
		{"2 cans tomatoes", "2", "", "", "container.can", "tomatoes", "", false},
		// CookBook Manager writes a leading 1 from an empty quantity column.
		{"1 170-180 g light brown sugar", "", "170", "180", "mass.gram", "light brown sugar", "", false},
		{"1 110-115 g white sugar", "", "110", "115", "mass.gram", "white sugar", "", false},
		{"1 500 g strong white flour", "500", "", "", "mass.gram", "strong white flour", "", false},
		{"2 x 400 g cans chickpeas", "2", "", "", "container.can", "chickpeas", "", false},
		{"4 x 150g salmon fillets", "4", "", "", "count.item", "salmon fillets", "", false},
		{"2 200g / 7oz salmon fillets", "2", "", "", "count.item", "salmon fillets", "", false},
		{"A pinch of saffron threads", "1", "", "", "count.pinch", "saffron threads", "", false},
	}
	for _, test := range tests {
		t.Run(test.line, func(t *testing.T) {
			got := ingredientparser.Parse(test.line, "i1", "en-US")
			if got.Quantity == nil || got.Quantity.Amount == nil {
				t.Fatalf("quantity = %#v", got)
			}

			amount := got.Quantity.Amount

			value, lower, upper := "", "", ""
			if amount.Value != nil {
				value = amount.Value.String()
			}

			if amount.Min != nil {
				lower = amount.Min.String()
			}

			if amount.Max != nil {
				upper = amount.Max.String()
			}

			if value != test.value || lower != test.min || upper != test.max || got.Quantity.Unit != test.unit || got.Name != test.name || got.Note != test.note || amount.Approximate != test.approximate {
				t.Fatalf("parsed = %#v", got)
			}
		})
	}
}

func TestParseInventsNoAmountForProse(t *testing.T) {
	got := ingredientparser.Parse("Salt to taste", "i1", "en-US")
	if got.Quantity != nil || got.Name != "Salt" || got.Note != "to taste" || got.SourceText != "Salt to taste" {
		t.Fatalf("parsed = %#v", got)
	}
}

func TestParseMarksAnUnresolvedAmountForReview(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		"2 cups all-purpose flour",
		"2.5 cups/320 grams all-purpose flour",
		"1/2 3/4 cup hot sauce",
	} {
		got := ingredientparser.Parse(line, "i1", "en")
		if got.Quantity != nil || got.Name != line || got.SourceText != line {
			t.Errorf("%q parsed = %#v, want the exact line left unresolved", line, got)
			continue
		}

		if got.Normalization == nil || got.Normalization.Method != "unresolved" || len(got.Normalization.Warnings) == 0 {
			t.Errorf("%q normalization = %#v, want a visible unresolved warning", line, got.Normalization)
		}
	}
}

func TestParseUsesLanguageLevelAliasesWithoutInventingARegion(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		line, value, unit string
	}{
		{line: "67g granulated sugar", value: "67", unit: "mass.gram"},
		{line: "1 1/2 metric teaspoons vanilla", value: "3/2", unit: "volume.teaspoon.metric.culinary"},
		{line: "2 pounds chicken", value: "2", unit: "mass.pound.avoirdupois"},
	} {
		got := ingredientparser.Parse(test.line, "i1", "en")
		if got.Quantity == nil || got.Quantity.Amount == nil || got.Quantity.Amount.Value == nil ||
			got.Quantity.Amount.Value.String() != test.value || got.Quantity.Unit != test.unit {
			t.Errorf("%q parsed = %#v", test.line, got)
		}
	}
}

func TestParseResolvesAliasesFromSourceLocale(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, locale, line, unit string
	}{
		{name: "US exact customary cup", locale: "en-US", line: "1 cup flour", unit: "volume.cup.us.customary"},
		{name: "Australian tablespoon", locale: "en-AU", line: "1 tbsp syrup", unit: "volume.tablespoon.au"},
		{name: "British imperial pint", locale: "en-GB", line: "1 pint milk", unit: "volume.pint.imperial"},
		{name: "qualified culinary teaspoon", locale: "en-CA", line: "1 metric teaspoon cumin", unit: "volume.teaspoon.metric.culinary"},
		{name: "extension fallback", locale: "en-US-u-nu-latn", line: "1 cup flour", unit: "volume.cup.us.customary"},
		{name: "explicit qualifier outranks locale", locale: "en-US", line: "1 imperial pint milk", unit: "volume.pint.imperial"},
		{name: "explicit legal measure", locale: "en-GB", line: "1 legal tablespoon molasses", unit: "volume.tablespoon.us.legal"},
		{name: "explicit metric cup without locale", line: "1 metric cup milk", unit: "volume.cup.metric.culinary"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := ingredientparser.Parse(test.line, "i1", test.locale)
			if got.Quantity == nil || got.Quantity.Unit != test.unit {
				t.Fatalf("parsed = %#v, want %s", got, test.unit)
			}
		})
	}
}

func TestParseLeavesAliasesOpaqueWithoutDefensibleLocaleEvidence(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ locale, line string }{
		{locale: "en", line: "1 cup flour"},
		{locale: "en-CA", line: "1 cup flour"},
		{locale: "", line: "1 tbsp oil"},
	} {
		got := ingredientparser.Parse(test.line, "i1", test.locale)
		if got.Quantity != nil || got.SourceText != test.line {
			t.Errorf("%s under %q parsed = %#v, want opaque source text", test.line, test.locale, got)
		}
	}
}

func TestParseHonorsCaseSensitiveSpoonSymbols(t *testing.T) {
	t.Parallel()

	tablespoon := ingredientparser.Parse("1 T molasses", "i1", "en-US")
	teaspoon := ingredientparser.Parse("1 t salt", "i2", "en-US")

	if tablespoon.Quantity == nil || tablespoon.Quantity.Unit != "volume.tablespoon.us.customary" {
		t.Fatalf("tablespoon = %#v", tablespoon)
	}

	if teaspoon.Quantity == nil || teaspoon.Quantity.Unit != "volume.teaspoon.us.customary" {
		t.Fatalf("teaspoon = %#v", teaspoon)
	}
}

func TestParseMetricAndImperialAlternatives(t *testing.T) {
	for _, line := range []string{
		"40 – 50 g / 1.5 – 1.75 oz dried egg noodles",
		"2 pounds 1 kg boneless chicken breasts",
	} {
		got := ingredientparser.Parse(line, "i1", "en-US")
		if got.Quantity == nil || got.Quantity.Kind != "alternatives" || len(got.Quantity.Options) != 2 {
			t.Fatalf("%q parsed = %#v", line, got)
		}
	}
}

func TestParseCompoundQuantityAlternatives(t *testing.T) {
	for _, line := range []string{
		"2 tbsp + 2 tsp or 40 mL oil",
		"2 tbsp plus 2 tsp / 40 mL oil",
	} {
		got := ingredientparser.Parse(line, "i1", "en-US")
		if got.Name != "oil" || got.Quantity == nil || got.Quantity.Kind != "alternatives" || len(got.Quantity.Options) != 2 {
			t.Fatalf("%q parsed = %#v", line, got)
		}

		compound := got.Quantity.Options[0]
		if compound.Kind != "sum" || len(compound.Terms) != 2 || compound.Terms[0].Unit != "volume.tablespoon.us.customary" || compound.Terms[1].Unit != "volume.teaspoon.us.customary" {
			t.Fatalf("%q compound option = %#v", line, compound)
		}

		simple := got.Quantity.Options[1]
		if simple.Kind != "simple" || simple.Amount == nil || simple.Amount.Value == nil || *simple.Amount.Value != "40" || simple.Unit != "volume.milliliter" {
			t.Fatalf("%q simple option = %#v", line, simple)
		}
	}
}

func TestParseReadsACountOfPackagesAsAPackageSize(t *testing.T) {
	t.Parallel()
	// "2 400 g cans" is two of something a shop sells, not two of a measure.
	// The count and the container are the quantity; the measurement is how big
	// each package is.
	got := ingredientparser.Parse("2 400 g cans chopped tomatoes", "i1", "en-US")
	if got.Name != "chopped tomatoes" {
		t.Errorf("name = %q, want the ingredient without its packaging", got.Name)
	}

	if got.Quantity == nil || got.Quantity.Unit != "container.can" {
		t.Fatalf("quantity = %#v, want a count of cans", got.Quantity)
	}

	if got.Quantity.Amount == nil || got.Quantity.Amount.Value == nil || *got.Quantity.Amount.Value != "2" {
		t.Errorf("count = %#v, want 2", got.Quantity.Amount)
	}

	if got.PackageSize == nil || got.PackageSize.Unit != "mass.gram" {
		t.Fatalf("package size = %#v, want 400 g", got.PackageSize)
	}

	if got.PackageSize.Amount.Value == nil || *got.PackageSize.Amount.Value != "400" {
		t.Errorf("package size = %#v, want 400 g", got.PackageSize.Amount)
	}
}

func TestParseReadsAParenthesizedPackageSize(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("2 (14.5 oz) cans diced tomatoes, drained", "i1", "en")
	if got.Name != "diced tomatoes" || got.Note != "drained" {
		t.Errorf("ingredient = %#v", got)
	}

	if got.Quantity == nil || got.Quantity.Unit != "container.can" || got.Quantity.Amount == nil ||
		got.Quantity.Amount.Value == nil || *got.Quantity.Amount.Value != "2" {
		t.Fatalf("quantity = %#v, want 2 cans", got.Quantity)
	}

	if got.PackageSize == nil || got.PackageSize.Unit != "mass.ounce.avoirdupois" ||
		got.PackageSize.Amount.Value == nil || *got.PackageSize.Amount.Value != "29/2" {
		t.Fatalf("package size = %#v, want 14.5 oz", got.PackageSize)
	}
}

// A count followed by a measurement and a name is items of a stated size, as
// "3 (400 g) chocolate" is; the measurement must never stay in the name.
func TestParseReadsACountedMeasureAsItemsOfAStatedSize(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		line, name, count, size, unit string
	}{
		{"3 400 g chocolate", "chocolate", "3", "400", "mass.gram"},
		{"2 8 oz chicken breasts", "chicken breasts", "2", "8", "mass.ounce.avoirdupois"},
		{"2 8-oz chicken breasts", "chicken breasts", "2", "8", "mass.ounce.avoirdupois"},
		{"4 6 oz salmon fillets", "salmon fillets", "4", "6", "mass.ounce.avoirdupois"},
	} {
		got := ingredientparser.Parse(test.line, "i1", "en-US")
		if got.Name != test.name {
			t.Errorf("%q name = %q, want %q", test.line, got.Name, test.name)
		}

		if got.SourceText != test.line {
			t.Errorf("%q source text = %q, want the line preserved exactly", test.line, got.SourceText)
		}

		if got.Quantity == nil || got.Quantity.Unit != "count.item" ||
			got.Quantity.Amount == nil || got.Quantity.Amount.Value == nil ||
			string(*got.Quantity.Amount.Value) != test.count {
			t.Fatalf("%q quantity = %#v, want %s items", test.line, got.Quantity, test.count)
		}

		if got.PackageSize == nil || got.PackageSize.Unit != test.unit ||
			got.PackageSize.Amount.Value == nil ||
			string(*got.PackageSize.Amount.Value) != test.size {
			t.Errorf("%q package size = %#v, want %s %s", test.line, got.PackageSize, test.size, test.unit)
		}
	}
}

// The count of a thing is a whole number. A fractional leading amount in front
// of a measure is a mangled line, not half an item, and stays as written.
func TestParseLeavesAFractionalCountedMeasureAlone(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("1/2 3/4 cup hot sauce", "i1", "en-US")
	if got.Quantity != nil {
		t.Errorf("quantity = %#v, want the line left unparsed", got.Quantity)
	}

	if got.SourceText != "1/2 3/4 cup hot sauce" {
		t.Errorf("source text = %q, want the line preserved exactly", got.SourceText)
	}
}

// The word joining a measure to what it measures belongs to neither.
func TestParseDoesNotLeaveAConnectiveInTheIngredientName(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ line, name string }{
		{"8 oz of chicken", "chicken"},
		{"2 cups of all-purpose flour", "all-purpose flour"},
		{"1 can of tomatoes", "tomatoes"},
		{"2 8 oz of chicken breasts", "chicken breasts"},
		{"3 sprigs of thyme", "thyme"},
		// A word that merely starts with those letters is not the connective,
		// and a line with no measure in front of it is not touched at all.
		{"1 cup offal", "offal"},
		{"salt of the sea", "salt of the sea"},
	} {
		if got := ingredientparser.Parse(test.line, "i1", "en-US"); got.Name != test.name {
			t.Errorf("%q name = %q, want %q", test.line, got.Name, test.name)
		}
	}
}

// Trimming the name does not reach into a note, which answers a different
// question and keeps the words the source wrote.
func TestParseKeepsAConnectiveInsideANote(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("2 tbsp of olive oil, of good quality", "i1", "en-US")
	if got.Name != "olive oil" || got.Note != "of good quality" {
		t.Errorf("parsed = %#v, want the note left as written", got)
	}
}

// A hyphen joining an amount to a unit is the compound-adjective spelling of
// the same measure. A hyphen between two numbers is still a range.
func TestParseReadsAHyphenatedMeasureAndKeepsRangesIntact(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("1 14-ounce can coconut milk", "i1", "en-US")
	if got.Name != "coconut milk" || got.Quantity == nil || got.Quantity.Unit != "container.can" {
		t.Fatalf("parsed = %#v, want one can of coconut milk", got)
	}

	if got.PackageSize == nil || got.PackageSize.Unit != "mass.ounce.avoirdupois" {
		t.Errorf("package size = %#v, want 14 oz", got.PackageSize)
	}

	ginger := ingredientparser.Parse("3-inch piece of ginger", "i1", "en-US")
	if ginger.Name != "piece of ginger" || ginger.Quantity == nil ||
		ginger.Quantity.Unit != "length.inch.international" {
		t.Errorf("parsed = %#v, want a 3 inch piece of ginger", ginger)
	}

	stock := ingredientparser.Parse("2-3 cups stock", "i1", "en-US")
	if stock.Quantity == nil || stock.Quantity.Amount == nil ||
		stock.Quantity.Amount.Min == nil || stock.Quantity.Amount.Max == nil {
		t.Errorf("parsed = %#v, want a 2 to 3 cup range", stock)
	}
}

// Authored optionality is a typed member, not prose, and neighbouring phrases
// such as "to taste" must not be swept in.
func TestAuthoredOptionalityIsLiftedOutOfTheLineWithoutLosingIt(t *testing.T) {
	for _, testCase := range []struct {
		line     string
		optional bool
		name     string
	}{
		{"60 g bell pepper, diced, optional", true, "bell pepper"},
		{"½ teaspoon baking powder, optional", true, "baking powder"},
		{"1 tablespoon chopped parsley (optional)", true, "chopped parsley"},
		{"Optional: 2 tablespoons cream", true, "cream"},
		{"2 tablespoons cream - optional", true, "cream"},
		// Not optionality. Each of these says something else, and reading any
		// of them as a sanctioned omission asserts what the source did not.
		{"1 teaspoon salt, or to taste", false, "salt"},
		{"lemon wedges, for serving", false, "lemon wedges"},
		{"2 tablespoons parsley, preferably fresh", false, "parsley"},
		{"1 onion, optionally sliced thin", false, "onion"},
	} {
		parsed := ingredientparser.Parse(testCase.line, "i1", "en-US")
		if parsed.Optional != testCase.optional {
			t.Errorf("%q optional = %v, want %v", testCase.line, parsed.Optional, testCase.optional)
		}

		if parsed.SourceText != testCase.line {
			t.Errorf("%q lost its source text: %q", testCase.line, parsed.SourceText)
		}

		if testCase.optional && parsed.Name != testCase.name {
			t.Errorf("%q name = %q, want %q", testCase.line, parsed.Name, testCase.name)
		}
	}
}

// A line that says nothing but "optional" has no ingredient to attach it to.
func TestABareOptionalMarkerIsNotAnOptionalIngredient(t *testing.T) {
	parsed := ingredientparser.Parse("optional", "i1", "en-US")
	if parsed.Optional || parsed.Name != "optional" {
		t.Fatalf("parsed = %#v", parsed)
	}
}

func TestNoteSplitsAtACommaOutsideBrackets(t *testing.T) {
	// A comma inside a bracket belongs to the aside it is part of. Cutting
	// there leaves an ingredient named after half a parenthesis.
	result := ingredientparser.ParseDetailed(
		"1 1/2 tsp cooking salt / kosher salt (half for table salt, 50% extra for flakes)", "i1", "en-US")

	if result.Ingredient.Name != "cooking salt / kosher salt (half for table salt, 50% extra for flakes)" {
		t.Fatalf("name = %q", result.Ingredient.Name)
	}

	if result.Ingredient.Note != "" {
		t.Fatalf("note = %q", result.Ingredient.Note)
	}

	separated := ingredientparser.ParseDetailed("2 apples (peeled), thinly sliced", "i2", "en-US")
	if separated.Ingredient.Name != "apples (peeled)" || separated.Ingredient.Note != "thinly sliced" {
		t.Fatalf("ingredient = %#v", separated.Ingredient)
	}
}

// interpreting addresses one measure, which is what an occurrence
// interpretation is: it names the occurrence, never the alias.
func interpreting(ambiguity ingredientparser.Ambiguity, unitID string) ingredientparser.ResolutionContext {
	return ingredientparser.ResolutionContext{
		Interpretations: map[string]string{ambiguity.OccurrenceKey: unitID},
	}
}

func usingConvention(convention units.Convention) ingredientparser.ResolutionContext {
	profile, found := units.DefaultCatalog().ConventionProfileFor(convention)
	if !found {
		panic("no profile for " + string(convention))
	}

	return ingredientparser.ResolutionContext{Convention: &profile}
}

func TestEveryMeasureOfACompoundAmountIsOfferedForReview(t *testing.T) {
	t.Parallel()

	// Every measure of a compound amount is reported, not just the first.
	result := ingredientparser.ParseDetailed("1 tablespoon plus 2 teaspoons neutral oil", "i1", "en")
	if len(result.Ambiguities) != 2 {
		t.Fatalf("ambiguities = %#v", result.Ambiguities)
	}

	if result.Ambiguities[0].AuthoredForm != "tablespoon" || result.Ambiguities[1].AuthoredForm != "teaspoons" {
		t.Fatalf("ambiguities are out of source order: %#v", result.Ambiguities)
	}

	if result.Ambiguities[0].SourceStart >= result.Ambiguities[1].SourceStart {
		t.Fatalf("source offsets are out of order: %#v", result.Ambiguities)
	}
}

func TestOneRepeatedAliasIsAddressedTwice(t *testing.T) {
	t.Parallel()

	// An alias string cannot address an occurrence: one ingredient can say
	// `cup` twice, and an answer given for one must not settle the other.
	result := ingredientparser.ParseDetailed("1/2 cup plus 1/4 cup whole milk", "i1", "en")
	if len(result.Ambiguities) != 2 {
		t.Fatalf("ambiguities = %#v", result.Ambiguities)
	}

	first, second := result.Ambiguities[0], result.Ambiguities[1]
	if first.ResolutionKey != second.ResolutionKey {
		t.Fatalf("two spellings of one measure grouped apart: %q and %q", first.ResolutionKey, second.ResolutionKey)
	}

	if first.OccurrenceKey == second.OccurrenceKey || first.SourceStart == second.SourceStart {
		t.Fatalf("two occurrences share an address: %#v", result.Ambiguities)
	}
}

func TestAnIngredientConventionSettlesEveryTermOfACompoundAmount(t *testing.T) {
	t.Parallel()

	// SREF section 9.5: an ingredient convention reaches every applicable
	// measure of the ingredient's quantity expression, including a measure the
	// person was never asked about.
	cases := []struct {
		name  string
		line  string
		units []string
	}{
		{
			name:  "a sum of a cup and a tablespoon",
			line:  "¼ cup plus 1 tablespoon olive oil",
			units: []string{"volume.cup.us.customary", "volume.tablespoon.us.customary"},
		},
		{
			// The teaspoon must follow the convention, not the language-level
			// metric spoon.
			name:  "a sum whose second measure is a teaspoon",
			line:  "1 tablespoon plus 2 teaspoons neutral oil",
			units: []string{"volume.tablespoon.us.customary", "volume.teaspoon.us.customary"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			resolved := ingredientparser.ParseWithContext(testCase.line, "i1", "en", usingConvention(units.ConventionUS))

			quantity := resolved.Ingredient.Quantity
			if quantity == nil || quantity.Kind != recipe.QuantitySum || len(quantity.Terms) != len(testCase.units) {
				t.Fatalf("quantity = %#v", quantity)
			}

			for index, term := range quantity.Terms {
				if term.Unit != testCase.units[index] {
					t.Fatalf("term %d = %q, want %q", index, term.Unit, testCase.units[index])
				}
			}
		})
	}
}

func TestAnOccurrenceInterpretationReachesOnlyItsOwnMeasure(t *testing.T) {
	t.Parallel()

	// Answering the tablespoon says nothing about the teaspoons. The
	// ingredient stays unresolved and keeps offering the measure nobody has
	// answered, rather than acquiring a convention the person never named.
	first := ingredientparser.ParseDetailed("1 tablespoon plus 2 teaspoons neutral oil", "i1", "en")

	resolved := ingredientparser.ParseWithContext("1 tablespoon plus 2 teaspoons neutral oil", "i1", "en",
		interpreting(first.Ambiguities[0], "volume.tablespoon.us.customary"))

	if resolved.Ingredient.Quantity != nil {
		t.Fatalf("an unanswered measure was resolved anyway: %#v", resolved.Ingredient.Quantity)
	}

	// One question left, not two.
	if len(resolved.Ambiguities) != 1 || resolved.Ambiguities[0].AuthoredForm != "teaspoons" {
		t.Fatalf("the outstanding measures = %#v", resolved.Ambiguities)
	}
}

func TestAnExplicitQualifierSurvivesAnIngredientConvention(t *testing.T) {
	t.Parallel()

	// A decision never overrides meaning the source itself stated.
	resolved := ingredientparser.ParseWithContext(
		"1 tablespoon plus 2 metric teaspoons neutral oil", "i1", "en", usingConvention(units.ConventionUS))

	quantity := resolved.Ingredient.Quantity
	if quantity == nil || len(quantity.Terms) != 2 {
		t.Fatalf("quantity = %#v", quantity)
	}

	if quantity.Terms[0].Unit != "volume.tablespoon.us.customary" ||
		quantity.Terms[1].Unit != "volume.teaspoon.metric.culinary" {
		t.Fatalf("terms = %#v", quantity.Terms)
	}
}

func TestAConventionThatCoversNoFamilyResolvesNothing(t *testing.T) {
	t.Parallel()

	// The British imperial convention answers fluid volumes and no household
	// spoon, so a bare tablespoon stays unresolved instead of borrowing another
	// convention's identity.
	resolved := ingredientparser.ParseWithContext("2 tablespoons oil", "i1", "en", usingConvention(units.ConventionImperial))
	if resolved.Ingredient.Quantity != nil {
		t.Fatalf("a convention borrowed an answer it does not hold: %#v", resolved.Ingredient.Quantity)
	}
}

func TestAMetricConventionResolvesABareTablespoonToTheFifteenMillilitreSpoon(t *testing.T) {
	t.Parallel()

	resolved := ingredientparser.ParseWithContext("2 tablespoons oil", "i1", "en", usingConvention(units.ConventionMetric))

	quantity := resolved.Ingredient.Quantity
	if quantity == nil || quantity.Unit != "volume.tablespoon.metric.culinary" {
		t.Fatalf("quantity = %#v", quantity)
	}

	// The Australian spoon is reached only by asking for it.
	australian := ingredientparser.ParseWithContext("2 tablespoons oil", "i1", "en", usingConvention(units.ConventionAU))
	if australian.Ingredient.Quantity == nil || australian.Ingredient.Quantity.Unit != "volume.tablespoon.au" {
		t.Fatalf("Australian quantity = %#v", australian.Ingredient.Quantity)
	}
}

func TestAnAnswerDoesNotReachAnIngredientWithNothingToAnswer(t *testing.T) {
	t.Parallel()

	// The measure is already unambiguous, so the decision changes nothing
	// about it: a convention settles what the source leaves open, and never
	// re-decides what the source already said.
	parsed := ingredientparser.ParseWithContext("2 grams salt", "i1", "en", usingConvention(units.ConventionUS))
	if parsed.Ingredient.Quantity == nil || parsed.Ingredient.Quantity.Unit != "mass.gram" {
		t.Fatalf("quantity = %#v", parsed.Ingredient.Quantity)
	}
}

// A list marker is not an optional marker.
func TestABulletedIngredientIsNotOptional(t *testing.T) {
	for _, line := range []string{"- 2 carrots", "• 2 carrots", "– 2 carrots"} {
		parsed := ingredientparser.Parse(line, "i1", "en-US")
		if parsed.Optional || parsed.Name != "carrots" || parsed.Quantity == nil || parsed.SourceText != line {
			t.Errorf("%q parsed = %#v", line, parsed)
		}
	}
}

// Without unit aliases in the reading language, a bare number is not read as a
// count, because the words after it may be a measure. Swahili has none.
func TestABareNumberIsNotACountWithoutAliasesInTheReadingLanguage(t *testing.T) {
	for _, line := range []string{"2 vijiko vya mafuta", "2 mayai"} {
		parsed := ingredientparser.Parse(line, "i1", "sw")
		if parsed.Quantity != nil || parsed.Name != line ||
			parsed.Normalization == nil || parsed.Normalization.Method != "unresolved" {
			t.Errorf("%q parsed = %#v, want it left unresolved", line, parsed)
		}
	}
}

// Digits of another script are read as the numbers they write.
func TestAmountsInOtherScriptsAreReadAsNumbers(t *testing.T) {
	parsed := ingredientparser.Parse("٢٠٠ g طحين", "i1", "ar")
	if parsed.Quantity == nil || parsed.Quantity.Amount.Value.String() != "200" || parsed.Name != "طحين" {
		t.Fatalf("parsed = %#v", parsed)
	}
}

func TestParseReadsADecimalCommaButNotAThousandsSeparator(t *testing.T) {
	parsed := ingredientparser.Parse("1,5 kg flour", "i1", "en")
	if parsed.Quantity == nil || parsed.Quantity.Amount.Value.String() != "3/2" ||
		parsed.Quantity.Unit != "mass.kilogram" || parsed.Name != "flour" {
		t.Fatalf("parsed = %#v", parsed)
	}

	thousands := ingredientparser.Parse("1,500 g flour", "i1", "en")
	if thousands.Quantity != nil || thousands.Normalization == nil || thousands.Normalization.Method != "unresolved" {
		t.Fatalf("parsed = %#v, want it left unresolved", thousands)
	}
}

// A qualified English name identifies its unit from any English locale, and a
// convention chosen for the ingredient does not override it.
func TestQualifiedEnglishSpoonAndCupNamesSurviveLocaleAndConvention(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ line, want string }{
		{"1 Australian cup flour", "volume.cup.au"},
		{"1 Australian tablespoon oil", "volume.tablespoon.au"},
		{"1 Australian teaspoon salt", "volume.teaspoon.au"},
		{"1 metric cup flour", "volume.cup.metric.culinary"},
		{"1 metric tablespoon oil", "volume.tablespoon.metric.culinary"},
		{"1 metric teaspoon salt", "volume.teaspoon.metric.culinary"},
	} {
		for _, locale := range []string{"", "en", "en-US", "en-AU", "en-GB"} {
			for _, context := range []struct {
				name    string
				context ingredientparser.ResolutionContext
			}{
				{"no convention", ingredientparser.ResolutionContext{}},
				{"US", usingConvention(units.ConventionUS)},
				{"Australian", usingConvention(units.ConventionAU)},
				{"Metric", usingConvention(units.ConventionMetric)},
			} {
				resolved := ingredientparser.ParseWithContext(test.line, "i1", locale, context.context)

				quantity := resolved.Ingredient.Quantity
				if quantity == nil || quantity.Unit != test.want {
					t.Errorf("%q under %q with %s = %#v, want %s", test.line, locale, context.name, quantity, test.want)
				}
			}
		}
	}
}

func TestParseReadsBothSizesOfOneItem(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("1 x 2kg / 4lb chicken", "i1", "en-US")
	if got.Name != "chicken" || got.Quantity == nil || got.Quantity.Kind != recipe.QuantityAlternatives ||
		len(got.Quantity.Options) != 2 || got.Quantity.Options[0].Unit != "mass.kilogram" ||
		got.Quantity.Options[1].Unit != "mass.pound.avoirdupois" {
		t.Fatalf("parsed = %#v", got)
	}
}

func TestParseLeavesContradictoryPackageSizesForReview(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("2 x 400 g / 2 lb cans tomatoes", "i1", "en-US")
	if got.Quantity != nil || got.Normalization == nil || got.Normalization.Method != recipe.NormalizationUnresolved {
		t.Fatalf("parsed = %#v", got)
	}
}

func TestParseReadsEveryEquivalentWrittenInParentheses(t *testing.T) {
	t.Parallel()

	got := ingredientparser.Parse("1/2 cup (1 stick / 113g) unsalted butter, melted", "i1", "en-US")
	if got.Quantity == nil || got.Quantity.Kind != recipe.QuantityAlternatives {
		t.Fatalf("quantity = %#v", got.Quantity)
	}

	var units []string
	for _, option := range got.Quantity.Options {
		units = append(units, option.Unit)
	}

	if !slices.Equal(units, []string{"volume.cup.us.customary", "count.stick", "mass.gram"}) || got.Name != "unsalted butter" || got.Note != "melted" {
		t.Errorf("read %v, %q / %q", units, got.Name, got.Note)
	}
}

func TestParseSeparatesTheNoteOfALineWithNoAmount(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ line, name, note string }{
		{"Oil, for frying", "Oil", "for frying"},
		{"Salt, pepper, and paprika", "Salt, pepper, and paprika", ""},
	} {
		got := ingredientparser.Parse(test.line, "i1", "en-US")
		if got.Quantity != nil || got.Name != test.name || got.Note != test.note || got.SourceText != test.line {
			t.Errorf("%q = %#v", test.line, got)
		}
	}
}

func TestParseReadsALineWithoutAUsableLocaleAsAliasLanguage(t *testing.T) {
	t.Parallel()

	for _, locale := range []string{"", "und"} {
		ingredient := ingredientparser.Parse("300 gram flour", "i1", locale)
		if ingredient.Quantity == nil || ingredient.Quantity.Unit != "mass.gram" || ingredient.Name != "flour" {
			t.Fatalf("%q: ingredient = %#v", locale, ingredient)
		}
	}
}

func TestParseReadsNorwegianWithTheBokmalGrammar(t *testing.T) {
	t.Parallel()

	ingredient := ingredientparser.Parse("1 gul løk, finhakket", "i1", "no")
	if ingredient.Quantity == nil || ingredient.Quantity.Unit != "count.item" || ingredient.Name != "gul løk" || ingredient.Note != "finhakket" {
		t.Fatalf("ingredient = %#v", ingredient)
	}
}

func TestParseHandlesHyphenatedMixedNumbersAndInvalidRangesOrPackageSizes(t *testing.T) {
	t.Parallel()

	mixed := ingredientparser.Parse("1-1/2 cups flour", "i1", "en-US")
	if mixed.Quantity == nil || mixed.Quantity.Amount == nil || mixed.Quantity.Amount.Value == nil || *mixed.Quantity.Amount.Value != "3/2" || mixed.Quantity.Unit != "volume.cup.us.customary" {
		t.Fatalf("mixed = %#v", mixed)
	}

	reversed := ingredientparser.Parse("2-1 cups flour", "i2", "en-US")
	if reversed.Quantity != nil || reversed.Name != "2-1 cups flour" {
		t.Fatalf("reversed range = %#v", reversed)
	}

	unclearPackage := ingredientparser.Parse("4 or 5 sprigs mint", "i3", "en-US")
	if unclearPackage.PackageSize != nil || unclearPackage.Normalization == nil || unclearPackage.Normalization.Method != recipe.NormalizationUnresolved {
		t.Fatalf("unclear package = %#v", unclearPackage)
	}

	if !ingredientparser.MeasureOnly("200 g", "en-US") {
		t.Fatal("MeasureOnly should normalize regional locales")
	}
}

func TestNumericMeasuresInLinesAndSteps(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		locale, measure, name string
		value                 recipe.Rational
	}{
		{"de", "1.000 g", "Mangofruchtfleisch", "1000"},
		{"de", "1.000,250 g", "Mehl", "4001/4"},
		{"de", "0,125 l", "Milch", "1/8"},
		{"de", "0,250 kg", "Zucker", "1/4"},
		{"fr", "1,125 l", "lait", "9/8"},
		{"fr", "1 000,125 g", "sucre", "8001/8"},
		{"en-US", "1,000.250 g", "flour", "4001/4"},
		{"en", "1,000.250 g", "flour", "4001/4"},
		{"en-US", "1-0/2 g", "salt", ""},
		{"en-US", "1 3/2 g", "salt", ""},
		{"en-US", "1 1/0 g", "salt", ""},
		{"en-US", "1,000,12 g", "salt", ""},
		{"en-US", "0.0625 g", "salt", "1/16"},
		{"zh-Hant-TW", "1,600 毫升", "水", "1600"},
		{"en-US", "1,500 g", "flour", "1500"},
		{"en", "1,500 g", "flour", ""},
		{"en-US", "0.125 g", "salt", "1/8"},
		{"fr", "1 250 g", "sucre", "1250"},
		{"ar", "١٬٥٠٠ غ", "سكر", "1500"},
		{"ja", "１／２ g", "塩", "1/2"},
		{"en-US", "1⅚ g", "salt", "11/6"},
	} {
		line := tc.measure + " " + tc.name
		parsed := ingredientparser.Parse(line, "i", tc.locale)
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: "🥣 " + line + "."}}}}}

		spans := ingredientparser.ExtractStepAmounts(doc)["s"]
		if tc.value == "" {
			if len(spans) != 0 || parsed.Quantity != nil {
				t.Errorf("%s %s: ambiguous number was read", tc.locale, line)
			}

			continue
		}

		if parsed.Quantity == nil || parsed.Quantity.Amount == nil || parsed.Quantity.Amount.Value == nil || *parsed.Quantity.Amount.Value != tc.value {
			t.Errorf("%s %s: ingredient %+v", tc.locale, line, parsed.Quantity)
		}

		if len(spans) != 1 || *spans[0].Quantity.Amount.Value != tc.value || spans[0].Start != 2 || spans[0].End != 2+len([]rune(tc.measure)) {
			t.Errorf("%s %s: spans %+v", tc.locale, line, spans)
		}
	}
}

func TestStepScannerKeepsSourceBoundaries(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		locale, text, span, unit string
		value                    recipe.Rational
	}{
		{"de_DE", "🥣 1.000,250 g Mehl dazugeben.", "1.000,250 g", "mass.gram", "4001/4"},
		{"en_AU", "Stir in 1 tbsp oil.", "1 tbsp", "volume.tablespoon.au", "1"},
		{"AR-SA", "أضف ـ٥٠ غـرامـ سكر.", "٥٠ غـرام", "mass.gram", "50"},
		{"tr_TR", "200 MİLİLİTRE süt ekleyin.", "200 MİLİLİTRE", "volume.milliliter", "200"},
		{"en-US", "🥛 Cafe\u0301 \u00ad100 m\u00adl\u00ad.", "100 m\u00adl", "volume.milliliter", "100"},
		{"en-US", "Add 100 g to 2 eggs.", "100 g", "mass.gram", "100"},
		{"en-US", "Add 100 g — 2 eggs remain.", "100 g", "mass.gram", "100"},
		{"hu", "Öntsünk hozzá 20 ml-t.", "20 ml", "volume.milliliter", "20"},
		{"zh", "加入50克本地蜂蜜。", "50克", "mass.gram", "50"},
		{"ja", "30ml本みりんを加える。", "30ml", "volume.milliliter", "30"},
		{"ja", "500mlボトルを用意する。", "", "", ""},
		{"ca", "500 ml.", "500 ml", "volume.milliliter", "500"},
		{"hr", "(500 ml)", "500 ml", "volume.milliliter", "500"},
		{"en-US", "Add 100 g to 200 g of butter.", "", "", ""},
	} {
		doc := recipe.Document{SourceLocale: tc.locale, Language: "en-US", InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}

		spans := ingredientparser.ExtractStepAmounts(doc)["s"]
		if tc.span == "" && len(spans) == 0 {
			continue
		}

		if len(spans) != 1 || spans[0].Quantity.Unit != tc.unit || spans[0].Quantity.Amount.Value == nil ||
			*spans[0].Quantity.Amount.Value != tc.value || string([]rune(tc.text)[spans[0].Start:spans[0].End]) != tc.span {
			t.Errorf("%s %q: spans %+v", tc.locale, tc.text, spans)
		}
	}
}

func TestMixedNumbersAndLowerBoundZero(t *testing.T) {
	t.Parallel()

	line := ingredientparser.Parse("about 1 cup and a half flour", "i", "en-US")
	if line.Quantity == nil || line.Quantity.Amount.Value == nil || *line.Quantity.Amount.Value != "3/2" || !line.Quantity.Amount.Approximate {
		t.Fatalf("ingredient = %+v", line.Quantity)
	}

	text := "Add about 0-1/2 tsp salt."
	doc := recipe.Document{Language: "en-US", InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: text}}}}}

	spans := ingredientparser.ExtractStepAmounts(doc)["s"]
	if len(spans) != 1 || string([]rune(text)[spans[0].Start:spans[0].End]) != "0-1/2 tsp" || spans[0].Quantity.Unit != "volume.teaspoon.us.customary" {
		t.Fatalf("spans = %+v", spans)
	}

	a := spans[0].Quantity.Amount
	if a.Min == nil || *a.Min != "0" || a.Max == nil || *a.Max != "1/2" || !a.Approximate {
		t.Errorf("range = %+v", a)
	}
}

func TestStepAbbreviationKeepsTheIngredient(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, text, span, name, unit string }{
		{"de", "1 EL. Wasser einrühren.", "1 EL.", "Wasser", "volume.tablespoon.metric.culinary"},
		{"de", "1 TL. Öl erhitzen.", "1 TL.", "Öl", "volume.teaspoon.metric.culinary"},
		{"ar", "أضف ٢ م. ك. زيت.", "٢ م. ك.", "زيت", "volume.tablespoon.metric.culinary"},
		{"ar", "أضف ١ م.ص. ملح.", "١ م.ص.", "ملح", "volume.teaspoon.metric.culinary"},
	} {
		doc := recipe.Document{
			Language:            tc.locale,
			IngredientSections:  []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "food", Name: tc.name, Quantity: simpleQty("2", tc.unit)}}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}},
		}

		spans := ingredientparser.ExtractStepAmounts(doc)["s"]
		if len(spans) != 1 || string([]rune(tc.text)[spans[0].Start:spans[0].End]) != tc.span ||
			spans[0].Quantity.Unit != tc.unit || spans[0].IngredientRef != "food" {
			t.Errorf("%s %q: %+v", tc.locale, tc.text, spans)
		}
	}
}

func TestStepPortionClauses(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, text string }{
		{"en-US", "Put 1 tsp each of salt and pepper into each cup, then add 40 g butter to the sauce."},
		{"en-US", "Add 1 tsp each of salt and pepper and 10 g butter per bowl. Mix 40 g flour into the dough."},
		{"en-US", "Per tartlet, spoon in 5 g jam then whisk 40 g sugar into the custard."},
		{"de", "Pro Praline 5 g Schokolade abwiegen, danach 40 g Schokolade schmelzen."},
		{"fr", "Dorer chaque face avant d’ajouter 40 g de beurre."},
		{"en-US", "Measure 40 g sugar then stir 5 g sugar into each glass."},
		{"en-US", "Taste each sauce, then add 5 g sugar to each bowl before reserving 40 g sugar."},
		{"en-US", "Mix 40 g sugar into the dough. Sprinkle 5 g flour on top after each fold."},
		{"en-US", "Put 5 g sugar in each cup then reserve 40 g sugar for the cake."},
		{"de", "In jedes Glas 5 g Zucker geben und anschließend 40 g Zucker für den Kuchen abwiegen."},
		{"fr", "Verser 5 g de sucre dans chaque verre puis ajouter 40 g de sucre au mélange."},
		{"es", "Pon 5 g de azúcar en cada vaso y a continuación añade 40 g de azúcar a la mezcla."},
		{"it", "Mettere 5 g di zucchero in ogni bicchiere e quindi unire 40 g di zucchero al composto."},
		{"pt-BR", "Coloque 5 g de açúcar em cada copo e em seguida acrescente 40 g de açúcar à massa."},
		{"nl", "Doe 5 g suiker in elk glas en voeg vervolgens 40 g suiker toe aan het beslag."},
		{"sv", "Lägg 5 g socker i varje glas och rör därefter ner 40 g socker i smeten."},
		{"da", "Kom 5 g sukker i hvert glas og tilsæt derefter 40 g sukker til dejen."},
		{"nb", "Ha 5 g sukker i hvert glass og tilsett deretter 40 g sukker i røren."},
		{"fi", "Lisää jokaiseen lasiin 5 g sokeria ja sekoita sitten taikinaan 40 g sokeria."},
		{"pl", "Do każdej szklanki wsyp 5 g cukru i potem dodaj 40 g cukru do ciasta."},
		{"cs", "Do každé sklenice dejte 5 g cukru a poté vmíchejte 40 g cukru do těsta."},
		{"hu", "Tegyél minden pohárba 5 g cukrot, majd keverj a tésztába 40 g cukrot."},
		{"ro", "Pune în fiecare pahar 5 g de zahăr și apoi adaugă 40 g de zahăr în aluat."},
		{"tr", "Her bardağa 5 g şeker koyduktan sonra hamura 40 g şeker ekleyin."},
		{"ru", "В каждый стакан насыпьте 5 г сахара и потом добавьте 40 г сахара в тесто."},
		{"uk", "У кожну склянку насипте 5 г цукру й далі додайте 40 г цукру в тісто."},
		{"el", "Βάλτε σε κάθε ποτήρι 5 γρ. ζάχαρη και έπειτα προσθέστε 40 γρ. ζάχαρη στο μείγμα."},
		{"ar", "ضعي في كل كوب 5 غ من السكر وبعد ذلك أضيفي 40 غ من السكر إلى العجين."},
		{"he", "שימו בכל כוס 5 גרם סוכר ואז הוסיפו 40 גרם סוכר לבלילה."},
		{"th", "ใส่น้ำตาล 5 กรัมต่อแก้วจากนั้นใส่น้ำตาล 40 กรัมลงในแป้ง"},
		{"vi", "Cho 5 g đường vào mỗi cốc rồi trộn 40 g đường vào bột."},
		{"id", "Masukkan 5 g gula ke setiap gelas lalu tambahkan 40 g gula ke adonan."},
		{"ja", "各グラスに砂糖を5g入れてから次に生地に砂糖を40g加える。"},
		{"ja", "十一人分の生地には砂糖を40g加える。"},
		{"ko", "각 컵에 설탕을 5g 넣고 이어서 반죽에 설탕 40g을 넣는다."},
		{"ko", "11인분 반죽에 설탕 40g을 넣는다."},
		{"zh", "每杯放5克糖然后在面糊里加40克糖。"},
	} {
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}
		got := ingredientparser.AnalyzeStepAmounts(doc)

		spans := got.Scalable["s"]
		if len(spans) != 1 || spans[0].Quantity.Unit != "mass.gram" || spans[0].Quantity.Amount.Value == nil || *spans[0].Quantity.Amount.Value != "40" || len(got.AsWritten["s"]) != 0 {
			t.Errorf("%s %q: want only the 40 g batch amount scaled, got %+v", tc.locale, tc.text, got)
		}
	}
}

func TestSharedMeasureFollowedByIndependentIngredient(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		locale, text, measure string
		ingredients           []string
	}{
		{"en-US", "Mix 1 tsp each of oil and vinegar and 40 g sugar.", "1 tsp", []string{"oil", "vinegar", "sugar"}},
		{"en-US", "Add 1 tsp each of salt and pepper then stir in 40 g butter.", "1 tsp", nil},
		{"sv", "Tillsätt 1 tsk vardera av salt och socker och 40 g mjöl.", "1 tsk", []string{"salt", "socker", "mjöl"}},
		{"es", "Añade 1 cucharadita de cada ingrediente, sal y azúcar, y 40 g de harina.", "1 cucharadita", []string{"sal", "azúcar", "harina"}},
		{"fr", "Ajoutez 1 c. à café de chacun des ingrédients, le sel et le sucre, et 40 g de farine.", "1 c. à café", []string{"sel", "sucre", "farine"}},
	} {
		var ingredients []recipe.Ingredient
		for i, name := range tc.ingredients {
			ingredients = append(ingredients, recipe.Ingredient{ID: strconv.Itoa(i + 1), Name: name})
		}

		doc := recipe.Document{Language: tc.locale, IngredientSections: []recipe.IngredientSection{{Ingredients: ingredients}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}
		got := ingredientparser.AnalyzeStepAmounts(doc)

		spans := got.Scalable["s"]
		if len(spans) != 2 || len(got.AsWritten) > 0 {
			t.Errorf("%s: want two scalable measures, got %+v", tc.text, got)
			continue
		}

		spoon := "volume.teaspoon.metric.culinary"
		if tc.locale == "en-US" {
			spoon = "volume.teaspoon.us.customary"
		}

		ref := ""
		if len(ingredients) > 0 {
			ref = ingredients[2].ID
		}

		for i, want := range []struct {
			text, unit, ref string
			value           recipe.Rational
		}{{tc.measure, spoon, "", "1"}, {"40 g", "mass.gram", ref, "40"}} {
			span := spans[i]

			q := span.Quantity
			if string([]rune(tc.text)[span.Start:span.End]) != want.text || q.Unit != want.unit || q.Amount == nil || q.Amount.Value == nil || *q.Amount.Value != want.value || span.IngredientRef != want.ref || span.GroupSize != 0 {
				t.Errorf("%s: got %+v, want %+v", tc.text, span, want)
			}
		}
	}
}

func TestStepParticlesAndFinalActions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, text, measure string }{
		{"ja", "だしを大さじ一杯ほど加えます。", "大さじ一杯"},
		{"ja", "だしを大さじ一杯入れて混ぜる。", "大さじ一杯"},
		{"ja", "大さじ一杯入れ物を用意する。", ""},
		{"ko", "와인 한 큰술을 넣어주세요.", "한 큰술"},
		{"ko", "와인 한 큰술을넣으면 된다.", "한 큰술"},
		{"ko", "와인 한 큰술 정도씩 넣으세요.", ""},
	} {
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}

		spans := ingredientparser.ExtractStepAmounts(doc)["s"]
		if tc.measure == "" && len(spans) == 0 {
			continue
		}

		if len(spans) != 1 || spans[0].Quantity.Unit != "volume.tablespoon.metric.culinary" || spans[0].Quantity.Amount.Value == nil || *spans[0].Quantity.Amount.Value != "1" || string([]rune(tc.text)[spans[0].Start:spans[0].End]) != tc.measure {
			t.Errorf("%s %q: want %q, got %+v", tc.locale, tc.text, tc.measure, spans)
		}
	}
}
