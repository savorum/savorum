package ingredientparser

import (
	"math/big"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/recipe"
)

func FuzzIngredientLine(f *testing.F) {
	for _, line := range []string{
		"2 cups flour, plus 1 tbsp for dusting",
		"1½ kg potatoes, peeled",
		"⅓ cup water or 80 ml milk",
		"999999999999999999999999999999999999 cups flour",
		strings.Repeat("1/", 256) + " flour",
		"olive oil, to taste, optional",
		"İncir\u00a0large",
		"İ\u00a0bit of 1 cup flour",
	} {
		f.Add(line)
	}

	f.Fuzz(func(t *testing.T, line string) {
		if len(line) > 16<<10 {
			return
		}

		parsed := ParseDetailed(line, "ingredient", "en-US").Ingredient
		if parsed.ID != "ingredient" || parsed.SourceText != strings.TrimSpace(line) {
			t.Fatalf("ingredient identity or source wording changed")
		}
	})
}

func TestHugeRationalAndSeparatorInputKeepsSource(t *testing.T) {
	for _, line := range []string{
		strings.Repeat("9", 4096) + "/" + strings.Repeat("9", 4096) + " cups flour",
		strings.Repeat("1/", 8192) + " flour",
	} {
		parsed := ParseDetailed(line, "ingredient", "en-US").Ingredient
		if parsed.SourceText != line || parsed.Quantity != nil {
			t.Fatal("hostile quantity was interpreted or changed source text")
		}

		doc := recipe.Document{Language: "en-US", InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: line}}}}}
		if spans := ExtractStepAmounts(doc)["s"]; len(spans) != 0 {
			t.Fatalf("partial hostile quantity: %+v", spans)
		}
	}
}

func FuzzExtractStepAmounts(f *testing.F) {
	for _, seed := range []struct{ locale, text string }{
		{"en-US", "Mix 1 lb 8 oz flour with 1/2 cup water. Add 10 g salt."},
		{"en", "Mix 1 cup oil and 25 g sugar."},
		{"en", "1 tsp oil.\xff"},
		{"fr", "🥣 Ajouter 1\u202f200 g de ble\u0301 et 1/2 l de lait."},
		{"de", "1.000,250 g Mehl und 1 bis 2 EL Öl."},
		{"AR-SA", "أضف ـ٥٠ غـرامـ سكر."},
		{"tr_TR", "Bir lİtre süt ve 30 g tuz."},
		{"ja", "みりん大さじ１／２と塩２ｇを加える。"},
		{"zh", "倒入一杯牛奶，加入10克糖。"},
		{"zh", "加入半 茶 匙盐和５０ g糖。"},
		{"en", "Add 2 heaped teaspoons of cocoa and 50 g sugar. Stir in 1 cup milk."},
		{"th", "เติมน้ำมันหนึ่งช้อนโต๊ะ"},
		{"en-US", "2 tsp K and 1 g Ⱥ. 2 tsp \u00adoil."},
	} {
		f.Add(seed.locale, seed.text)
	}

	f.Fuzz(func(t *testing.T, locale, text string) {
		if len(locale) > 80 || len(text) > 32<<10 {
			return
		}

		val := recipe.Rational("100")
		two := recipe.Rational("2")
		doc := recipe.Document{
			SourceLocale: locale,
			Language:     "en-US",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "flour", Name: "all-purpose flour", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: &val}, Unit: "mass.gram"}},
				{ID: "oil", Name: "extra-virgin olive oil", Quantity: &recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &recipe.Amount{Value: &two}, Unit: "volume.tablespoon.us.customary"}},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "prior", Text: "Boil 1 L water."}, {ID: "s", Text: text}}}},
		}
		got := AnalyzeStepAmounts(doc)
		spans := got.Scalable["s"]
		length := utf8.RuneCountInString(text)
		previous, groupEnd := 0, 0

		for i, span := range spans {
			if span.Start < previous || span.Start >= span.End || span.End > length {
				t.Fatalf("invalid offsets for %q: %+v", text, spans)
			}

			previous = span.End
			if span.GroupSize != 0 {
				if i < groupEnd || span.GroupSize < 2 || i+span.GroupSize > len(spans) {
					t.Fatalf("overlapping or incomplete group: %+v", spans)
				}

				groupEnd = i + span.GroupSize
			}

			q := span.Quantity

			unit, known := catalog.Lookup(q.Unit)
			if !known || (unit.Dimension != recipe.DimensionMass && unit.Dimension != recipe.DimensionVolume) || q.Kind != recipe.QuantitySimple || q.Amount == nil {
				t.Fatalf("unscalable quantity: %+v", q)
			}

			if _, err := q.Scaled(big.NewRat(3, 2)); err != nil {
				t.Fatalf("invalid amount %+v: %v", q.Amount, err)
			}
		}

		previous = 0
		for _, review := range got.AsWritten["s"] {
			if review.Start < previous || review.Start >= review.End || review.End > length {
				t.Fatalf("invalid original measures: %+v", got.AsWritten["s"])
			}

			previous = review.End

			for _, span := range spans {
				if span.Start < review.End && review.Start < span.End {
					t.Fatalf("both scaled and as written: %+v, %+v", span, review)
				}
			}
		}
	})
}

func BenchmarkExtractStepAmounts(b *testing.B) {
	for _, tc := range []struct{ name, locale, text string }{
		{"batch", "en-US", "Mix 1 lb 8 oz flour with 1/2 cup water. Add 10 g salt."},
		{"grouped", "de", "1.000,250 g Mehl und 1 bis 2 EL Öl."},
		{"unspaced", "ja", "みりん大さじ１／２と塩２ｇを加える。"},
		{"large fraction", "en-US", strings.Repeat("9", 4096) + "/" + strings.Repeat("9", 4096) + " g flour"},
		{"many measures", "en-US", strings.Repeat("Add 1 g salt. ", 500)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}

			b.ReportAllocs()

			for b.Loop() {
				ExtractStepAmounts(doc)
			}
		})
	}
}
