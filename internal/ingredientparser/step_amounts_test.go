package ingredientparser_test

import (
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
)

func TestExtractStepAmountsAcrossLanguages(t *testing.T) {
	t.Parallel()

	t.Run("english with US convention resolves mass and volume and skips non-scalable", func(t *testing.T) {
		t.Parallel()

		doc := recipe.Document{
			Language: "en-US",
			IngredientSections: []recipe.IngredientSection{{
				ID: "main",
				Ingredients: []recipe.Ingredient{
					{ID: "flour", Name: "flour", Quantity: simpleQty("2", "volume.cup.us.customary")},
					{ID: "butter", Name: "butter", Quantity: simpleQty("4", "volume.tablespoon.us.customary")},
				},
			}},
			InstructionSections: []recipe.InstructionSection{{
				ID: "method",
				Steps: []recipe.Step{{
					ID:   "s1",
					Text: "Preheat oven to 350°F. Bake in a 9-inch pan for 25 minutes. Melt 2 tbsp butter, stir in 1/2 cup flour, and add a 14-oz can and 14 oz can of tomatoes. Divide into 2 bowls and reserve half.",
				}},
			}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)

		spans := got["s1"]
		if len(spans) != 2 {
			t.Fatalf("got %d spans (%+v), want 2", len(spans), spans)
		}

		runes := []rune(doc.InstructionSections[0].Steps[0].Text)
		if slice := string(runes[spans[0].Start:spans[0].End]); slice != "2 tbsp" {
			t.Errorf("span 0 text = %q, want %q", slice, "2 tbsp")
		}

		if spans[0].Quantity.Unit != "volume.tablespoon.us.customary" || spans[0].Quantity.Amount.Value == nil || *spans[0].Quantity.Amount.Value != "2" {
			t.Errorf("span 0 quantity = %+v", spans[0].Quantity)
		}

		if spans[0].IngredientRef != "butter" {
			t.Errorf("span 0 ingredient_ref = %q, want butter", spans[0].IngredientRef)
		}

		if slice := string(runes[spans[1].Start:spans[1].End]); slice != "1/2 cup" {
			t.Errorf("span 1 text = %q, want %q", slice, "1/2 cup")
		}

		if spans[1].Quantity.Unit != "volume.cup.us.customary" || spans[1].Quantity.Amount.Value == nil || *spans[1].Quantity.Amount.Value != "1/2" {
			t.Errorf("span 1 quantity = %+v", spans[1].Quantity)
		}

		if spans[1].IngredientRef != "flour" {
			t.Errorf("span 1 ingredient_ref = %q, want flour", spans[1].IngredientRef)
		}
	})

	t.Run("german decimal comma, range, and container guard", func(t *testing.T) {
		t.Parallel()

		doc := recipe.Document{
			Language: "de",
			IngredientSections: []recipe.IngredientSection{{
				ID: "main",
				Ingredients: []recipe.Ingredient{
					{ID: "milch", Name: "Milch", Quantity: simpleQty("500", "volume.milliliter")},
					{ID: "mehl", Name: "Mehl", Quantity: simpleQty("250", "mass.gram")},
				},
			}},
			InstructionSections: []recipe.InstructionSection{{
				ID: "method",
				Steps: []recipe.Step{{
					ID:   "s1",
					Text: "100 g Mehl mit 1,5 l Milch und 1–2 EL Öl verrühren. Eine 400 g Dose Tomaten zugeben.",
				}},
			}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)

		spans := got["s1"]
		if len(spans) != 3 {
			t.Fatalf("got %d spans (%+v), want 3", len(spans), spans)
		}

		runes := []rune(doc.InstructionSections[0].Steps[0].Text)
		wantTexts := []string{"100 g", "1,5 l", "1–2 EL"}
		wantUnits := []string{"mass.gram", "volume.liter", "volume.tablespoon.metric.culinary"}

		for i, want := range wantTexts {
			if slice := string(runes[spans[i].Start:spans[i].End]); slice != want {
				t.Errorf("span %d text = %q, want %q", i, slice, want)
			}

			if spans[i].Quantity.Unit != wantUnits[i] {
				t.Errorf("span %d unit = %q, want %q", i, spans[i].Quantity.Unit, wantUnits[i])
			}
		}

		if spans[2].Quantity.Amount.Min == nil || *spans[2].Quantity.Amount.Min != "1" || spans[2].Quantity.Amount.Max == nil || *spans[2].Quantity.Amount.Max != "2" {
			t.Errorf("span 2 range = %+v", spans[2].Quantity.Amount)
		}
	})

	t.Run("French range keeps both spaced fractions and ignores a package size", func(t *testing.T) {
		doc := recipe.Document{Language: "fr", InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: "Ajouter 1 / 2 à 3 / 4 g de sel et ouvrir une barquette de tomates (250 g barquette)."}}}}}

		spans := ingredientparser.ExtractStepAmounts(doc)["mix"]
		if len(spans) != 1 {
			t.Fatalf("step amounts = %+v", spans)
		}

		a := spans[0].Quantity.Amount
		if a == nil || a.Min == nil || *a.Min != "1/2" || a.Max == nil || *a.Max != "3/4" {
			t.Fatalf("amount = %+v", a)
		}
	})

	t.Run("japanese prefix units and metric suffix units", func(t *testing.T) {
		t.Parallel()

		doc := recipe.Document{
			Language: "ja",
			IngredientSections: []recipe.IngredientSection{{
				ID: "main",
				Ingredients: []recipe.Ingredient{
					{ID: "shoyu", Name: "醤油", Quantity: simpleQty("2", "volume.tablespoon.metric.culinary")},
				},
			}},
			InstructionSections: []recipe.InstructionSection{{
				ID: "method",
				Steps: []recipe.Step{{
					ID:   "s1",
					Text: "醤油を大さじ1と水100mlを加えて3分煮る。",
				}},
			}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)

		spans := got["s1"]
		if len(spans) != 2 {
			t.Fatalf("got %d spans (%+v), want 2", len(spans), spans)
		}

		runes := []rune(doc.InstructionSections[0].Steps[0].Text)
		if slice := string(runes[spans[0].Start:spans[0].End]); slice != "大さじ1" {
			t.Errorf("span 0 text = %q, want %q", slice, "大さじ1")
		}

		if spans[0].IngredientRef != "shoyu" {
			t.Errorf("span 0 ingredient_ref = %q, want shoyu", spans[0].IngredientRef)
		}

		if slice := string(runes[spans[1].Start:spans[1].End]); slice != "100ml" {
			t.Errorf("span 1 text = %q, want %q", slice, "100ml")
		}
	})

	t.Run("abstains when language is unknown or unit is ambiguous without convention", func(t *testing.T) {
		t.Parallel()

		unknownLang := recipe.Document{
			InstructionSections: []recipe.InstructionSection{{
				ID:    "method",
				Steps: []recipe.Step{{ID: "s1", Text: "Add 100 g flour."}},
			}},
		}
		if got := ingredientparser.ExtractStepAmounts(unknownLang); len(got) != 0 {
			t.Errorf("expected nil for unknown language, got %+v", got)
		}

		ambiguousEn := recipe.Document{
			Language: "en",
			InstructionSections: []recipe.InstructionSection{{
				ID:    "method",
				Steps: []recipe.Step{{ID: "s1", Text: "Add 1 cup flour and 100 g sugar."}},
			}},
		}
		got := ingredientparser.ExtractStepAmounts(ambiguousEn)
		// "1 cup" is ambiguous under bare "en" without a declared convention, while "100 g" is metric mass.
		if len(got["s1"]) != 1 || got["s1"][0].Quantity.Unit != "mass.gram" {
			t.Errorf("expected only unambiguous metric gram, got %+v", got["s1"])
		}
	})

	t.Run("english metric recipe resolves culinary teaspoons and tablespoons in steps", func(t *testing.T) {
		t.Parallel()

		doc := recipe.Document{
			Language: "en",
			IngredientSections: []recipe.IngredientSection{{
				ID: "main",
				Ingredients: []recipe.Ingredient{
					{ID: "beef", Name: "beef chuck", Quantity: simpleQty("1000", "mass.gram")},
					{ID: "oil", Name: "olive oil", Quantity: simpleQty("3", "volume.tablespoon.metric.culinary")},
					{ID: "salt", Name: "kosher salt", Quantity: simpleQty("2", "volume.teaspoon.metric.culinary")},
				},
			}},
			InstructionSections: []recipe.InstructionSection{{
				ID: "method",
				Steps: []recipe.Step{{
					ID:   "s1",
					Text: "Season with 1½ teaspoons salt, sear in 2 tablespoons of hot olive oil, then finish with ½ teaspoon salt.",
				}},
			}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)
		if len(got["s1"]) != 3 {
			t.Fatalf("got %d spans (%+v), want 3", len(got["s1"]), got["s1"])
		}
	})

	t.Run("preserves sentence ending period", func(t *testing.T) {
		t.Parallel()

		doc := recipe.Document{
			Language: "en-US",
			InstructionSections: []recipe.InstructionSection{{
				ID:    "method",
				Steps: []recipe.Step{{ID: "s1", Text: "Stir in 2 tbsp."}},
			}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)
		if len(got["s1"]) != 1 {
			t.Fatalf("got %+v, want 1 span", got["s1"])
		}

		runes := []rune(doc.InstructionSections[0].Steps[0].Text)
		if slice := string(runes[got["s1"][0].Start:got["s1"][0].End]); slice != "2 tbsp" {
			t.Errorf("span = %q, want %q (without sentence period)", slice, "2 tbsp")
		}
	})
}

func TestExtractStepIngredients(t *testing.T) {
	t.Parallel()

	doc := recipe.Document{
		Language: "en-US",
		IngredientSections: []recipe.IngredientSection{{
			ID: "main",
			Ingredients: []recipe.Ingredient{
				{ID: "brown_sugar", Name: "brown sugar"},
				{ID: "sugar", Name: "sugar"},
				{ID: "butter", Name: "butter"},
				{ID: "salt1", Name: "salt"},
				{ID: "salt2", Name: "salt"},
			},
		}},
		InstructionSections: []recipe.InstructionSection{{
			ID: "method",
			Steps: []recipe.Step{
				{ID: "s1", Text: "Cream the butter with the brown sugar and a pinch of salt."},
				{ID: "s2", Text: "Already authored.", IngredientUses: []recipe.IngredientUse{{IngredientRef: "butter"}}},
			},
		}},
	}

	got := ingredientparser.ExtractStepIngredients(doc)
	if !slices.Equal(got["s1"], []string{"butter", "brown_sugar"}) {
		t.Errorf("s1 refs = %v, want [butter brown_sugar] (salt is ambiguous; brown sugar claims over sugar)", got["s1"])
	}

	if _, exists := got["s2"]; exists {
		t.Errorf("s2 has authored ingredient_uses and must be skipped, got %v", got["s2"])
	}
}

func simpleQty(val, unit string) *recipe.Quantity {
	r := recipe.Rational(val)

	return &recipe.Quantity{
		Kind:   recipe.QuantitySimple,
		Amount: &recipe.Amount{Value: &r},
		Unit:   unit,
	}
}
