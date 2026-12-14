package print

import (
	"math/big"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func rational(value string) *recipe.Rational {
	amount := recipe.Rational(value)

	return &amount
}

// SREF requires an amount that cannot be recalculated to be reported as
// unscaled, on paper as on screen.
func TestPrintedBatchReportsTheAmountsItCouldNotRecalculate(t *testing.T) {
	t.Parallel()

	document := recipe.Document{
		Title: "Cookies",
		IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
			{
				ID:       "butter",
				Name:     "unsalted butter",
				Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rational("1")}, Unit: "cup"},
				Note:     "227 grams, 2 sticks",
			},
			{
				ID:       "oats",
				Name:     "rolled oats",
				Quantity: &recipe.Quantity{Kind: recipe.QuantityOpaque, Text: "a good handful"},
			},
			{ID: "source", SourceText: "1 1/2 cups raisins"},
			{ID: "salt", Name: "salt and pepper"},
		}}},
	}

	doubled := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1), "en").
		present(RecipeSnapshot{Recipe: document}, Content{})

	rows := doubled.IngredientGroups[0].Ingredients
	for index, want := range []string{"wording as written", "amount as written", "amount as written", ""} {
		if rows[index].AsWritten != want {
			t.Errorf("row %d (%q) marked %q, want %q", index, rows[index].Text, rows[index].AsWritten, want)
		}
	}

	if doubled.KeptAsWritten == "" {
		t.Error("a batch with retained amounts printed no report that it had any")
	}
	// Nothing was multiplied at the recipe's own batch, so there is nothing to
	// reconcile and no row is singled out.
	own := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1), "en").
		present(RecipeSnapshot{Recipe: document}, Content{})
	if own.KeptAsWritten != "" {
		t.Errorf("the recipe's own batch reported %q", own.KeptAsWritten)
	}

	for _, row := range own.IngredientGroups[0].Ingredients {
		if row.AsWritten != "" {
			t.Errorf("%q was marked at the recipe's own batch", row.Text)
		}
	}
}

func TestPrintedBatchMarksOnlyWordingThatStatesAnAmount(t *testing.T) {
	t.Parallel()

	ounce := func(value string) *recipe.Quantity {
		return &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rational(value)}, Unit: "mass.ounce.avoirdupois"}
	}
	ingredients := []recipe.Ingredient{
		{ID: "ginger", Name: "ginger", Quantity: ounce("2"), Note: "cut into 1-inch pieces"},
		{ID: "tomatoes", Name: "tomatoes", Quantity: ounce("1"), PackageSize: &recipe.SimpleQuantity{Amount: recipe.Amount{Value: rational("14")}, Unit: "mass.ounce.avoirdupois"}},
		{ID: "onion", Name: "onion", Quantity: ounce("4"), Note: "about 1 cup"},
	}
	doubled := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1), "en").
		present(RecipeSnapshot{Recipe: recipe.Document{Title: "Stew", IngredientSections: []recipe.IngredientSection{{Ingredients: ingredients}}}}, Content{})

	for index, want := range []string{"", "", "wording as written"} {
		if row := doubled.IngredientGroups[0].Ingredients[index]; row.AsWritten != want {
			t.Errorf("%q marked %q, want %q", row.Text, row.AsWritten, want)
		}
	}
}

func TestPrintedStepIdentifiesUnresolvedBatchAmounts(t *testing.T) {
	t.Parallel()

	source := "🥣 Add 1 cup flour and 100 g sugar. Stir in 2 heaped teaspoons of cocoa."
	compound := "10 g + 18446744073709551615 g, 3 g"
	document := recipe.Document{
		Language: "en",
		InstructionSections: []recipe.InstructionSection{{
			Steps: []recipe.Step{{ID: "mix", Text: source}, {ID: "sum", Text: compound}},
		}},
	}

	for _, scale := range []int64{1, 2} {
		p := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(scale, 1), "en")
		printed := p.present(RecipeSnapshot{Recipe: document}, Content{})
		step := printed.StepGroups[0].Steps[0]
		want := source

		var notes []string

		if scale == 2 {
			want = "🥣 Add 1 cup flour and 200\u202fg sugar. Stir in 2 heaped teaspoons of cocoa."
			notes = []string{"1 cup (amount as written)", "2 heaped teaspoons (amount as written)"}
		}

		if step.Text != want || !sameStrings(step.AsWritten, notes) || (printed.KeptAsWritten != "") != (scale == 2) {
			t.Errorf("at %d× got %q, %v with report %q, want %q, %v", scale, step.Text, step.AsWritten, printed.KeptAsWritten, want, notes)
		}

		sum := printed.StepGroups[0].Steps[1]

		want = compound
		if scale == 2 {
			want = "10 g + 18446744073709551615 g, 6\u202fg"
			notes = []string{"10 g (amount as written)", "18446744073709551615 g (amount as written)"}
		}

		if sum.Text != want || !sameStrings(sum.AsWritten, notes) {
			t.Errorf("at %d× got %q, %v, want %q, %v", scale, sum.Text, sum.AsWritten, want, notes)
		}
	}
}

func TestPrintedOptionalIngredientsSayTheyAreOptional(t *testing.T) {
	t.Parallel()

	ingredients := []recipe.Ingredient{
		{ID: "chives", Name: "chives", Note: "for garnish", Optional: true, SourceText: "Chives, for garnish (optional)"},
		{ID: "nuts", Name: "pine nuts", Optional: true, Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rational("30")}, Unit: "mass.gram"}},
	}
	printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1), "en").
		present(RecipeSnapshot{Recipe: recipe.Document{Title: "Salad", IngredientSections: []recipe.IngredientSection{{Ingredients: ingredients}}}}, Content{})

	for index, want := range []string{"chives, for garnish (optional)", "pine nuts (optional)"} {
		if got := printed.IngredientGroups[0].Ingredients[index].Text; got != want {
			t.Errorf("row %d = %q, want %q", index, got, want)
		}
	}
}
