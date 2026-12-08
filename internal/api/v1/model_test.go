package v1

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/recipe"
)

func TestCompoundAlternativeThroughRecipeAPI(t *testing.T) {
	t.Parallel()
	handler, _, _ := testAPI(t)
	document := testfixture.Document()
	ingredient := &document.IngredientSections[0].Ingredients[0]
	ingredient.Quantity = &recipe.Quantity{Kind: recipe.QuantityAlternatives, Options: []recipe.AlternativeOption{
		{Kind: recipe.QuantitySum, Terms: []recipe.SimpleQuantity{
			{Kind: recipe.QuantitySimple, Amount: recipe.Amount{Value: testfixture.Rational("2")}, Unit: "volume.tablespoon.us.customary"},
			{Kind: recipe.QuantitySimple, Amount: recipe.Amount{Value: testfixture.Rational("2")}, Unit: "volume.teaspoon.us.customary"},
		}},
		{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: testfixture.Rational("40")}, Unit: "volume.milliliter"},
	}}

	created := createRecipe(t, handler, document)
	if got := created.Recipe.IngredientSections[0].Ingredients[0].Quantity; !reflect.DeepEqual(got, ingredient.Quantity) {
		t.Fatalf("compound quantity = %#v", got)
	}
}

func TestRecipeAPISignedAmounts(t *testing.T) {
	t.Parallel()
	handler, _, _ := testAPI(t)
	document := testfixture.Document()
	step := &document.InstructionSections[0].Steps[0]
	temperature := recipe.Temperature{
		Amount: recipe.Amount{Value: testfixture.Rational("-18")}, Unit: "temperature.celsius",
		Purpose: &recipe.TemperaturePurpose{Kind: recipe.TemperaturePurposeInternal, Label: "ice cream"},
	}
	step.Temperatures = []recipe.Temperature{temperature}
	created := createRecipe(t, handler, document)

	got := created.Recipe.InstructionSections[0].Steps[0].Temperatures[0]
	if got.Amount.Value == nil || *got.Amount.Value != "-18" || !reflect.DeepEqual(got.Purpose, temperature.Purpose) {
		t.Fatalf("returned temperature = %#v", got)
	}

	document.IngredientSections[0].Ingredients[0].Quantity.Terms[0].Amount.Value = testfixture.Rational("-1")

	data, err := json.Marshal(fromDomain(document))
	if err != nil {
		t.Fatal(err)
	}

	response := request(t, handler, http.MethodPost, "/api/v1/recipes", data)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "ingredient_sections[0].ingredients[0].quantity.terms[0].amount.value") {
		t.Fatalf("negative ingredient amount: %d %s", response.Code, response.Body)
	}
}

func TestOpaqueTemperatureMapsThroughAPIModel(t *testing.T) {
	wire := Temperature{Text: "very slow oven", Purpose: &recipe.TemperaturePurpose{Kind: "oven"}}

	domain := toDomainTemperature(wire)
	if domain.Text != wire.Text || domain.Unit != "" || domain.Amount.Value != nil {
		t.Fatalf("domain opaque temperature = %#v", domain)
	}

	if roundTrip := fromDomainTemperature(domain); !reflect.DeepEqual(roundTrip, wire) {
		t.Fatalf("API opaque temperature = %#v, want %#v", roundTrip, wire)
	}
}

func TestIngredientChoiceMapsAllBranchesThroughAPI(t *testing.T) {
	wire := []IngredientSection{{ID: "i", Ingredients: []Ingredient{{ID: "fat", Relation: "or", Optional: true, Alternatives: []Ingredient{
		{ID: "butter", Name: "butter", Quantity: &recipe.Quantity{Kind: "simple", Amount: &recipe.Amount{Value: testfixture.Rational("1")}}},
		{ID: "oil", Name: "oil", Note: "neutral", Quantity: &recipe.Quantity{Kind: "simple", Amount: &recipe.Amount{Value: testfixture.Rational("3/4")}}},
	}}}}}
	domain := toDomainIngredientSections(wire)
	roundTrip := fromDomainIngredientSections(domain)

	got, err := json.Marshal(roundTrip)
	if err != nil {
		t.Fatal(err)
	}

	want, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(want) {
		t.Fatalf("choice API roundtrip = %s, want %s", got, want)
	}
}

func TestOpaqueTemperatureAPIJSONOmitsEmptyNumericAmount(t *testing.T) {
	encoded, err := json.Marshal(fromDomainTemperature(recipe.Temperature{Text: "moderate oven"}))
	if err != nil {
		t.Fatal(err)
	}

	if string(encoded) != `{"text":"moderate oven"}` {
		t.Fatalf("opaque API JSON = %s", encoded)
	}

	numeric, err := json.Marshal(fromDomainTemperature(recipe.Temperature{Amount: recipe.Amount{Value: testfixture.Rational("0")}, Unit: "temperature.celsius"}))
	if err != nil {
		t.Fatal(err)
	}

	if string(numeric) != `{"amount":{"value":"0"},"unit":"temperature.celsius"}` {
		t.Fatalf("zero temperature API JSON = %s", numeric)
	}
}

func TestUnrelatedRecipeEditPreservesImportedMeasurementInference(t *testing.T) {
	amount := &recipe.Amount{Value: new(recipe.Rational("1/2"))}
	for name, quantity := range map[string]*recipe.Quantity{
		"simple": {Kind: recipe.QuantitySimple, Amount: amount, Unit: "volume.cup.us.customary"},
		"sum": {Kind: recipe.QuantitySum, Terms: []recipe.SimpleQuantity{
			{Kind: recipe.QuantitySimple, Amount: *amount, Unit: "volume.cup.us.customary"},
			{Kind: recipe.QuantitySimple, Amount: *amount, Unit: "volume.tablespoon.us.customary"},
		}},
		"alternatives": {Kind: recipe.QuantityAlternatives, Options: []recipe.AlternativeOption{
			{Kind: recipe.QuantitySimple, Amount: amount, Unit: "volume.cup.us.customary"},
			{Kind: recipe.QuantitySimple, Amount: amount, Unit: "mass.gram"},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			inference := &recipe.Normalization{
				Method: recipe.NormalizationInferred, Review: recipe.ReviewCorrected,
				Warnings: []string{recipe.ImportReviewUnitPrefix + " US measures were selected during import."},
			}
			current := recipe.Document{Title: "Imported recipe", IngredientSections: []recipe.IngredientSection{{
				ID: "ingredients", Ingredients: []recipe.Ingredient{{
					ID: "flour", Name: "flour", SourceText: "1/2 cup flour", Quantity: quantity, Normalization: inference,
				}},
			}}}

			encoded, err := json.Marshal(fromDomain(current))
			if err != nil {
				t.Fatal(err)
			}

			var body RecipeDocument
			if err := json.Unmarshal(encoded, &body); err != nil {
				t.Fatal(err)
			}

			edited := body.IngredientSections[0].Ingredients[0].Quantity
			if edited.Terms == nil {
				edited.Terms = []recipe.SimpleQuantity{}
			}

			if edited.Options == nil {
				edited.Options = []recipe.AlternativeOption{}
			}

			body.Title = "Cleaned title"
			replacement := recipe.ReconcileIngredientDiagnostics(current, toDomain(body))

			got := replacement.IngredientSections[0].Ingredients[0].Normalization
			if !reflect.DeepEqual(got, inference) {
				t.Fatalf("unrelated edit rewrote import inference: got %#v, want %#v", got, inference)
			}
		})
	}
}
