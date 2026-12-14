package print

import (
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func TestPresentStepsCarriesPhaseRelationships(t *testing.T) {
	document := recipe.Document{
		IngredientSections: []recipe.IngredientSection{{
			Ingredients: []recipe.Ingredient{{ID: "flour", Name: "flour"}, {ID: "water", Name: "water"}},
		}},
		InstructionSections: []recipe.InstructionSection{{
			Steps: []recipe.Step{{ID: "mix", Text: "Mix the dough.", IngredientUses: []recipe.IngredientUse{{IngredientRef: "flour"}, {IngredientRef: "water"}}, TimingRefs: []string{"rest"}}},
		}},
		Times: &recipe.Times{Assertions: []recipe.TimingAssertion{{
			ID: "rest", Kind: recipe.TimingRest, Duration: recipe.DurationExpression{Value: "PT30M"},
		}}},
	}

	steps := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1)).presentSteps(document)
	if got, want := steps[0].Steps[0].Phases, []string{"Rest 30 min"}; !sameStrings(got, want) {
		t.Errorf("phases = %q, want %q", got, want)
	}
}

func TestPresentStepsShowsDistinctTitlesAndSuppressesRedundantOnes(t *testing.T) {
	t.Parallel()

	document := recipe.Document{InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
		{ID: "one", Title: "Make the roux", Text: "Melt the butter and stir in flour."},
		{ID: "two", Title: "Bake", Text: "Bake until golden."},
	}}}}

	steps := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1)).presentSteps(document)[0].Steps
	if steps[0].Title != "Make the roux" || steps[1].Title != "" {
		t.Fatalf("presented titles = %q, %q", steps[0].Title, steps[1].Title)
	}
}

func TestPrintKeepsCourseAndCuisineInTheQuietMetadataLine(t *testing.T) {
	t.Parallel()

	document := recipe.Document{
		Categories:     []string{"Cake"},
		Courses:        []string{"Dessert", "Afternoon tea"},
		Cuisines:       []string{"British"},
		CookingMethods: []string{"Baking"},
		Keywords:       []string{"layered"},
	}
	got := presentClassifications(document)

	want := []string{"Course Dessert, Afternoon tea", "Cuisine British"}
	if !sameStrings(got, want) {
		t.Fatalf("print classifications = %q, want %q", got, want)
	}
}

func TestIngredientUseQuantityUsesTheOrdinaryScalingRules(t *testing.T) {
	t.Parallel()

	value := recipe.Rational("3/2")
	use := recipe.IngredientUse{
		IngredientRef: "sugar",
		Quantity: &recipe.Quantity{
			Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: &value}, Unit: "volume.cup.us.customary",
		},
	}

	shown := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1)).presentQuantity(*use.Quantity)
	if shown.Text != "3\u202fcups" {
		t.Fatalf("scaled ingredient use = %q", shown.Text)
	}
}

func TestPresentStepsSuppressesTextLinkedTimingButPrintsSupplementalTiming(t *testing.T) {
	document := recipe.Document{
		InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "knead", Text: "Knead for 5 minutes, then cover the bowl.", TimingRefs: []string{"t1", "t2"}}}}},
		Times: &recipe.Times{Assertions: []recipe.TimingAssertion{
			{ID: "t1", Duration: recipe.DurationExpression{Value: "PT5M", SourceText: "for 5 minutes"}, Provenance: recipe.TimingDerived},
			{ID: "t2", Kind: recipe.TimingRest, Duration: recipe.DurationExpression{Value: "PT30M"}, Provenance: recipe.TimingSupplemental},
		}},
	}
	steps := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1)).presentSteps(document)

	printed := steps[0].Steps[0]
	if got, want := printed.Phases, []string{"Rest 30 min"}; !sameStrings(got, want) {
		t.Fatalf("phases = %q, want %q", got, want)
	}
}

func TestPresentStepsScalesStatedStepAmounts(t *testing.T) {
	three := recipe.Rational("3")
	document := recipe.Document{
		Language: "en-US",
		IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{
			ID: "oil", Name: "oil",
			Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: &three}, Unit: "volume.tablespoon.us.customary"},
		}}}},
		InstructionSections: []recipe.InstructionSection{{
			Steps: []recipe.Step{
				{ID: "s1", Text: "Melt 2 tbsp butter in a 9-inch pan and bake for 10 minutes."},
				{ID: "s2", Text: "Add the remaining tablespoon of oil."},
				{ID: "s3", Text: "Add one to two teaspoons of oil."},
				{ID: "s4", Text: "Use 1–2 tbsp oil."},
				{ID: "s5", Text: "🥣 10 g + 5 g, 3 g"},
				{ID: "s6", Text: "For every 500 g flour, add 10 g salt."},
				{ID: "s7", Text: "Add 1 cup (about 200 g) of sugar."},
			},
		}},
	}

	atOne := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1)).presentSteps(document)
	if got, want := atOne[0].Steps[0].Text, "Melt 2 tbsp butter in a 9-inch pan and bake for 10 minutes."; got != want {
		t.Fatalf("at 1x = %q, want %q", got, want)
	}

	atTwo := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1)).presentSteps(document)
	if got, want := atTwo[0].Steps[0].Text, "Melt ¼\u202fcup butter in a 9-inch pan and bake for 10 minutes."; got != want {
		t.Fatalf("at 2x = %q, want %q", got, want)
	}

	if got, want := atTwo[0].Steps[1].Text, "Add the remaining tablespoon (2\u202ftbsp) of oil."; got != want {
		t.Fatalf("at 2x = %q, want %q", got, want)
	}

	if got, want := atTwo[0].Steps[2].Text, "Add 2–4\u202ftsp of oil."; got != want {
		t.Fatalf("range at 2x = %q, want %q", got, want)
	}

	for index, want := range []string{"Use 2–4\u202ftbsp oil.", "🥣 20\u202fg + 10\u202fg, 6\u202fg", "For every 500 g flour, add 10 g salt."} {
		if got := atTwo[0].Steps[index+3].Text; got != want {
			t.Errorf("at 2x got %q, want %q", got, want)
		}
	}

	for system, want := range map[units.MeasurementSystem]string{
		units.MeasureUS:     "Add 1\u202fcup (about 7\u202foz) of sugar.",
		units.MeasureMetric: "Add ≈ 240\u202fml (about 200\u202fg) of sugar.",
	} {
		shown := newPresenter(units.DefaultCatalog(), system, big.NewRat(1, 1)).presentSteps(document)
		if got := shown[0].Steps[6].Text; got != want {
			t.Errorf("%s approximation = %q, want %q", system, got, want)
		}
	}

	for _, tc := range []struct{ locale, oil, step, doubled string }{
		{"de", "Öl", "Den restlichen Esslöffel Öl zugeben.", "Den restlichen Esslöffel (2\u202fEL) Öl zugeben."},
		{"fr", "huile", "Ajouter la cuillère à soupe d’huile restante.", "Ajouter la cuillère à soupe (2\u202fc. à s.) d’huile restante."},
	} {
		document.Language = tc.locale
		document.IngredientSections[0].Ingredients[0].Name = tc.oil
		document.IngredientSections[0].Ingredients[0].Quantity.Unit = "volume.tablespoon.metric.culinary"

		document.InstructionSections[0].Steps = []recipe.Step{{ID: "finish", Text: tc.step}}
		for scale, want := range map[int64]string{1: tc.step, 2: tc.doubled} {
			p := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(scale, 1), tc.locale)
			if got := p.presentSteps(document)[0].Steps[0].Text; got != want {
				t.Errorf("%s at %dx: got %q, want %q", tc.locale, scale, got, want)
			}
		}
	}

	for _, tc := range []struct {
		locale, heading, text, half, double string
	}{
		{
			"pl", "", "Do każdego słoika o pojemności 500 ml dodaj 70 g cukru. Łącznie użyj 280 g cukru.",
			"Do każdego słoika o pojemności 500 ml dodaj 70 g cukru. Łącznie użyj 140\u202fg cukru.",
			"Do każdego słoika o pojemności 500 ml dodaj 70 g cukru. Łącznie użyj 560\u202fg cukru.",
		},
		{"en-US", "", "Add the remaining tablespoon of avocado oil.", "Add the remaining tablespoon (1½\u202ftsp) of avocado oil.", "Add the remaining tablespoon (2\u202ftbsp) of avocado oil."},
		{"he-IL", "", "מוסיפים כפית מלח.", "מוסיפים ½\u202fכפית מלח.", "מוסיפים 2\u202fכפיות מלח."},
		{"en-US", "", "Add 2 tbsp of oil and 1–2 of vinegar.", "Add 1\u202ftbsp of oil and ½–1\u202ftbsp of vinegar.", "Add ¼\u202fcup of oil and 2–4\u202ftbsp of vinegar."},
		{"en-US", "Per serving", "Add 1 tbsp of oil.", "Add 1 tbsp of oil.", "Add 1 tbsp of oil."},
		{"ar", "", "أضف 20 غ من السكر.", "أضف 10\u202fg من السكر.", "أضف 40\u202fg من السكر."},
		{"ar-EG", "", "أضف 20 غ من السكر.", "أضف ١٠\u202fg من السكر.", "أضف ٤٠\u202fg من السكر."},
		{"ar-EG-u-nu-latn", "", "أضف 20 غ من السكر.", "أضف 10\u202fg من السكر.", "أضف 40\u202fg من السكر."},
		{"ru", "Пищевая ценность на 100 г", "15 г", "15 г", "15 г"},
	} {
		doc := recipe.Document{
			Language:            tc.locale,
			IngredientSections:  []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "oil", Name: "oil"}}}},
			InstructionSections: []recipe.InstructionSection{{Title: tc.heading, Steps: []recipe.Step{{ID: "mix", Text: tc.text}}}},
		}
		for _, test := range []struct {
			factor *big.Rat
			want   string
		}{{big.NewRat(1, 2), tc.half}, {big.NewRat(1, 1), tc.text}, {big.NewRat(2, 1), tc.double}} {
			shown := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, test.factor, tc.locale).presentSteps(doc)
			if got := shown[0].Steps[0].Text; got != test.want {
				t.Errorf("%s at %s: got %q, want %q", tc.locale, test.factor, got, test.want)
			}
		}
	}
}

func TestPresentIngredientsUsesFriendlyScaledVolumes(t *testing.T) {
	value := recipe.Rational("1/2")
	document := recipe.Document{IngredientSections: []recipe.IngredientSection{{
		Ingredients: []recipe.Ingredient{{
			ID:   "oil",
			Name: "neutral oil",
			Quantity: &recipe.Quantity{
				Kind:   recipe.QuantitySimple,
				Amount: &recipe.Amount{Value: &value},
				Unit:   "volume.teaspoon.us.customary",
			},
		}},
	}}}

	printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(15, 8)).presentIngredients(document)

	amount := printed[0].Ingredients[0].Amount
	if amount.Text != "1\u202ftsp" {
		t.Errorf("amount = %q, want %q", amount.Text, "1\u202ftsp")
	}

	if !amount.Approximate {
		t.Error("rounded amount is not marked approximate")
	}
}

func TestPresentEquipmentDoesNotScaleWithRecipeBatch(t *testing.T) {
	t.Parallel()

	document := recipe.Document{Equipment: []recipe.Equipment{{
		Name: "baking sheets", Note: "lined", Quantity: &recipe.Quantity{
			Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rationalPointer("2")},
		},
	}}}

	printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(3, 1)).presentEquipment(document)
	if len(printed) != 1 || printed[0].Amount.Text != "2" || printed[0].Text != "baking sheets, lined" {
		t.Fatalf("printed equipment = %#v", printed)
	}
}

func TestPresentIngredientsPrefersEditoriallySimpleScaledVolumes(t *testing.T) {
	value := recipe.Rational("1/2")
	document := recipe.Document{IngredientSections: []recipe.IngredientSection{{
		Ingredients: []recipe.Ingredient{{
			ID:   "oil",
			Name: "neutral oil",
			Quantity: &recipe.Quantity{
				Kind:   recipe.QuantitySimple,
				Amount: &recipe.Amount{Value: &value},
				Unit:   "volume.teaspoon.us.customary",
			},
		}},
	}}}

	printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(19, 1)).presentIngredients(document)

	amount := printed[0].Ingredients[0].Amount
	if amount.Text != "3\u202ftbsp + ½\u202ftsp" {
		t.Errorf("amount = %q, want %q", amount.Text, "3\u202ftbsp + ½\u202ftsp")
	}

	if amount.Approximate {
		t.Error("exact measurement plan is marked approximate")
	}
}

func TestCompoundAlternativesScaleAndChooseTheRequestedSystem(t *testing.T) {
	value := func(text string) *recipe.Rational {
		parsed := recipe.Rational(text)
		return &parsed
	}
	document := recipe.Document{IngredientSections: []recipe.IngredientSection{{
		Ingredients: []recipe.Ingredient{{
			ID: "oil", Name: "oil",
			Quantity: &recipe.Quantity{Kind: recipe.QuantityAlternatives, Options: []recipe.AlternativeOption{
				{Kind: recipe.QuantitySum, Terms: []recipe.SimpleQuantity{
					{Kind: recipe.QuantitySimple, Amount: recipe.Amount{Value: value("2")}, Unit: "volume.tablespoon.us.customary"},
					{Kind: recipe.QuantitySimple, Amount: recipe.Amount{Value: value("2")}, Unit: "volume.teaspoon.us.customary"},
				}},
				{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: value("40")}, Unit: "volume.milliliter"},
			}},
		}},
	}}}

	asWritten := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1)).presentIngredients(document)[0].Ingredients[0].Amount.Text
	if !strings.Contains(asWritten, " or ") || !strings.Contains(asWritten, "80\u202fml") {
		t.Fatalf("scaled as-written alternative = %q", asWritten)
	}

	metric := newPresenter(units.DefaultCatalog(), units.MeasureMetric, big.NewRat(1, 1)).presentIngredients(document)[0].Ingredients[0].Amount.Text
	if metric != "40\u202fml" {
		t.Errorf("metric alternative = %q, want %q", metric, "40\u202fml")
	}

	us := newPresenter(units.DefaultCatalog(), units.MeasureUS, big.NewRat(1, 1)).presentIngredients(document)[0].Ingredients[0].Amount.Text
	if us != "2\u202ftbsp plus 2\u202ftsp" {
		t.Errorf("US alternative = %q, want authored compound option", us)
	}
}

func sameStrings(got, want []string) bool {
	return slices.Equal(got, want)
}

func rationalPointer(value string) *recipe.Rational {
	parsed := recipe.Rational(value)
	return &parsed
}

func TestAuthoredIdentityChoicesScaleEveryBranch(t *testing.T) {
	choice := recipe.Ingredient{ID: "fat", Relation: "preferred", Optional: true, Note: "If butter is unavailable", Alternatives: []recipe.Ingredient{
		{ID: "butter", Name: "butter", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: printChoiceValue("1")}, Unit: "volume.cup.us.customary"}},
		{ID: "oil", Name: "oil", Note: "neutral", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: printChoiceValue("3/4")}, Unit: "volume.cup.us.customary"}},
	}}

	printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1)).presentIngredient(choice)
	for _, expected := range []string{"2\u202fcups butter", "1½\u202fcups oil", "neutral", "If butter is unavailable", "optional"} {
		if !strings.Contains(printed.Text, expected) {
			t.Fatalf("print %q lacks %q", printed.Text, expected)
		}
	}

	if printed.Choice == nil || len(printed.Choice.Branches) != 2 || !printed.Choice.Preferred || printed.Choice.Branches[0].Amount.Text != "2\u202fcups" || printed.Choice.Branches[1].Amount.Text != "1½\u202fcups" {
		t.Fatalf("branch layout = %#v", printed.Choice)
	}

	if *choice.Alternatives[1].Quantity.Amount.Value != "3/4" {
		t.Fatal("scaling mutated the authored amount")
	}

	choice.Note = ""

	printed = newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1)).presentIngredient(choice)
	if printed.Choice.Note != "(optional)" {
		t.Fatalf("standalone choice note = %q", printed.Choice.Note)
	}
}

func printChoiceValue(value string) *recipe.Rational {
	parsed := recipe.Rational(value)
	return &parsed
}

func TestSharedAlternativeAmountOccupiesAmountLane(t *testing.T) {
	for _, test := range []struct{ relation, amount, text string }{
		{"or", "2", "lemon or lime"},
		{"and_or", "2", "lemon and/or lime"},
		{"preferred", "2", "lemon or lime"},
	} {
		t.Run(test.relation, func(t *testing.T) {
			choice := recipe.Ingredient{Relation: test.relation, Alternatives: []recipe.Ingredient{
				{Name: "lemon", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rationalPointer("1")}, Unit: "count.item"}},
				{Name: "lime", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rationalPointer("1")}, Unit: "count.item"}},
			}}

			got := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(2, 1)).presentIngredient(choice)
			if got.Choice == nil || !got.Choice.SharedAmount {
				t.Fatalf("shared amount layout lost: %#v", got.Choice)
			}

			if got.Amount.Text != test.amount || got.Text != test.text {
				t.Fatalf("got amount %q and text %q; want %q and %q", got.Amount.Text, got.Text, test.amount, test.text)
			}
		})
	}
}

func TestAlternativeAmountsKeepTheirBranchMeaning(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*recipe.Ingredient)
	}{
		{"unequal", func(i *recipe.Ingredient) { i.Quantity.Amount.Value = rationalPointer("2") }},
		{"unit", func(i *recipe.Ingredient) { i.Quantity.Unit = "mass.gram" }},
		{"approximate", func(i *recipe.Ingredient) { i.Quantity.Amount.Approximate = true }},
		{"range", func(i *recipe.Ingredient) {
			i.Quantity.Amount = &recipe.Amount{Min: rationalPointer("1"), Max: rationalPointer("2")}
		}},
		{"opaque", func(i *recipe.Ingredient) {
			i.Quantity = &recipe.Quantity{Kind: recipe.QuantityOpaque, Text: "a little"}
		}},
		{"package", func(i *recipe.Ingredient) {
			i.PackageSize = &recipe.SimpleQuantity{Kind: recipe.QuantitySimple, Amount: recipe.Amount{Value: rationalPointer("400")}, Unit: "mass.gram"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			choice := recipe.Ingredient{Relation: "or", Alternatives: []recipe.Ingredient{
				{Name: "lemon", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rationalPointer("1")}, Unit: "count.item"}},
				{Name: "lime", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: rationalPointer("1")}, Unit: "count.item"}},
			}}
			test.change(&choice.Alternatives[1])

			p := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1))
			got := p.presentIngredient(choice)

			if got.Choice == nil || len(got.Choice.Branches) != 2 || got.Choice.Joiner != "or" {
				t.Fatalf("separate branch layout lost: %#v", got.Choice)
			}

			second := p.presentIngredient(choice.Alternatives[1])
			if !got.Amount.Empty() || !strings.Contains(got.Text, second.Amount.Text+" "+second.Text) || !strings.Contains(got.Text, "1 lemon") {
				t.Fatalf("branch meaning lost: %#v", got)
			}
		})
	}
}

func TestScaledYieldStatesWhatTheBatchMakes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		text  string
		scale *big.Rat
		want  string
	}{
		{name: "a counted yield is recalculated", text: "24 rolls", scale: big.NewRat(2, 1), want: "48 rolls"},
		{name: "a range keeps both ends", text: "4 - 5 people", scale: big.NewRat(2, 1), want: "8 - 10 people"},
		{name: "a written range keeps its wording", text: "4 to 5 people", scale: big.NewRat(3, 1), want: "12 to 15 people"},
		{name: "halving reads as a cook writes it", text: "makes 3 loaves", scale: big.NewRat(1, 2), want: "makes 1½ loaves"},
		// Two numbers that are not a range could be a tin size and a count, and
		// multiplying the wrong one is worse than not multiplying at all.
		{name: "unrelated numbers keep the batch factor", text: "two 9 inch tins, 16 slices", scale: big.NewRat(2, 1), want: "two 9 inch tins, 16 slices × 2"},
		// The 9 describes the tin rather than counting what comes out of it.
		{name: "a number describing the vessel keeps the batch factor", text: "Makes one 9-inch tart", scale: big.NewRat(2, 1), want: "Makes one 9-inch tart × 2"},
		{name: "wording with no number keeps the batch factor", text: "a big bowl", scale: big.NewRat(2, 1), want: "a big bowl × 2"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			document := recipe.Document{Yields: []recipe.Yield{{Text: testCase.text}}}
			printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, testCase.scale).presentYield(document.FirstYield())

			if printed == nil || printed.Text != testCase.want {
				t.Fatalf("yield = %#v, want %q", printed, testCase.want)
			}
		})
	}
}

func TestPrintedDurationsCarryMinutesIntoHours(t *testing.T) {
	for value, want := range map[string]string{
		"PT375M": "6 hr 15 min",
		"PT90S":  "1 min 30 sec",
		"PT48H":  "48 hr",
		"P1DT2H": "1 day 2 hr",
	} {
		if got := durationWords(value); got != want {
			t.Errorf("durationWords(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestIngredientNoteInBracketsTakesNoComma(t *testing.T) {
	document := recipe.Document{IngredientSections: []recipe.IngredientSection{{
		Ingredients: []recipe.Ingredient{
			{ID: "legs", Name: "chicken drumsticks", Note: "(Note 1)"},
			{ID: "onion", Name: "onion", Note: "chopped"},
		},
	}}}

	printed := newPresenter(units.DefaultCatalog(), units.MeasureAsWritten, big.NewRat(1, 1)).presentIngredients(document)
	if got, want := printed[0].Ingredients[0].Text, "chicken drumsticks (Note 1)"; got != want {
		t.Errorf("bracketed note = %q, want %q", got, want)
	}

	if got, want := printed[0].Ingredients[1].Text, "onion, chopped"; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

func TestPresentStepsDoesNotRestateARangeTheProseGivesInFigures(t *testing.T) {
	t.Parallel()

	phase := recipe.TimingAssertion{
		ID: "cook", Kind: recipe.TimingCook, Provenance: recipe.TimingSupplemental,
		Duration: recipe.DurationExpression{Min: "PT15M", Max: "PT20M"},
	}
	for text, want := range map[string]bool{
		"يُطهى الخليط لمدة 15–20 دقيقة.": false,
		"يُطهى الخليط لمدة ١٥–٢٠ دقيقة.": false,
		"Cook until thick.":      true,
		"Cook about 20 minutes.": true,
	} {
		step := recipe.Step{ID: "s", Text: text, TimingRefs: []string{"cook"}}
		if got := phaseAddsInformation(step, phase); got != want {
			t.Errorf("%q: adds information %v, want %v", text, got, want)
		}
	}
}
