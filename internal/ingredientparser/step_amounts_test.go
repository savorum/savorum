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
				}, {ID: "s2", Text: "2 フライパンに油（小さじ1）を入れる。"}},
			}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)

		if oil := got["s2"]; len(oil) != 1 || oil[0].Quantity.Unit != "volume.teaspoon.metric.culinary" || string([]rune(doc.InstructionSections[0].Steps[1].Text)[oil[0].Start:oil[0].End]) != "小さじ1" {
			t.Errorf("numbered step has wrong measurement: %+v", oil)
		}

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

	t.Run("an amount in words reads when a measured ingredient follows", func(t *testing.T) {
		t.Parallel()

		const (
			cup        = "volume.cup.us.customary"
			tablespoon = "volume.tablespoon.us.customary"
			spoon      = "volume.tablespoon.metric.culinary"
			liter      = "volume.liter"
		)

		for _, test := range []struct {
			locale, name, unit, text string
			span, amount             string
		}{
			{"en-US", "oil", tablespoon, "Add the remaining tablespoon of oil.", "tablespoon", "1"},
			{"ko", "기름", spoon, "기름 한 큰 술과 반을 넣는다.", "한 큰 술과 반", "3/2"},
			{"ja", "油", spoon, "油を大さじ一杯ほど加える。", "大さじ一杯", "1"},
			{"id", "air", liter, "Tambahkan seliter air.", "seliter", "1"},
			{"vi", "dầu", spoon, "Thêm một nửa muỗng canh dầu.", "một nửa muỗng canh", "1/2"},
			{"id", "madu", spoon, "Tambahkan satu setengah sendok makan madu.", "satu setengah sendok makan", "3/2"},
			{"id", "madu", spoon, "Aduk sesendok makan madu ke dalam saus.", "sesendok makan", "1"},
			{"nb", "olje", spoon, "Rør inn halvannen spiseskje olje.", "halvannen spiseskje", "3/2"},
			{"ar", "سكر", spoon, "أضيفي ملعقة كبيرة من السكر.", "ملعقة كبيرة", "1"},
			{"ar", "سكر", "volume.teaspoon.metric.culinary", "ثم تضــاف نصــف ملعقــة صغیــرة من السكر.", "نصــف ملعقــة صغیــرة", "1/2"},
			{"hu", "tej", "volume.deciliter", "Adj hozzá fél deci tejet.", "fél deci", "1/2"},
			{"vi", "dầu", spoon, "Trộn đều,thêm hai muỗng canh dầu.", "hai muỗng canh", "2"},
			{"ko", "당근", "mass.gram", "100 g 당근을 넣는다.", "100 g", "100"},
			{"en-US", "oil", tablespoon, "Heat half a tablespoon of oil.", "half a tablespoon", "1/2"},
			{"en-US", "oil", tablespoon, "Use one tablespoon of oil for every portion.", "", ""},
			{"de", "Öl", spoon, "Gib einen halben Esslöffel Öl hinzu.", "einen halben Esslöffel", "1/2"},
			{"de", "Öl", spoon, "Für jede Portion einen Esslöffel Öl verwenden.", "", ""},
			{"fr", "huile", spoon, "Versez une demi-cuillère à soupe d’huile.", "une demi-cuillère à soupe", "1/2"},
			{"fr", "huile", spoon, "Ajoutez une cuillère à soupe d’huile par assiette.", "", ""},
			{"es", "aceite", spoon, "Añade media cucharada de aceite.", "media cucharada", "1/2"},
			{"es", "aceite", spoon, "Pon una cucharada de aceite en cada plato.", "", ""},
			{"it", "olio", spoon, "Versate mezzo cucchiaio d’olio.", "mezzo cucchiaio", "1/2"},
			{"it", "olio", spoon, "Aggiungete un cucchiaio d’olio per ogni porzione.", "", ""},
			{"pt", "óleo", spoon, "Adicione meia colher de sopa de óleo.", "meia colher de sopa", "1/2"},
			{"pt", "óleo", spoon, "Misture metade de uma colher de sopa de óleo.", "metade de uma colher de sopa", "1/2"},
			{"pt", "óleo", spoon, "Ponha uma colher de sopa de óleo em cada forma.", "", ""},
			{"nl", "olie", spoon, "Voeg een halve eetlepel olie toe.", "een halve eetlepel", "1/2"},
			{"nl", "olie", spoon, "Doe in elk bakje een eetlepel olie.", "", ""},
			{"sv", "olja", spoon, "Tillsätt en halv matsked olja.", "en halv matsked", "1/2"},
			{"sv", "olja", spoon, "Häll en matsked olja i varje form.", "", ""},
			{"da", "olie", spoon, "Brug en halv spiseskefuld olie.", "en halv spiseskefuld", "1/2"},
			{"da", "olie", spoon, "Kom en spiseskefuld olie i hver form.", "", ""},
			{"nb", "olje", spoon, "Tilsett en halv spiseskje olje.", "en halv spiseskje", "1/2"},
			{"nb", "olje", spoon, "Ha en spiseskje olje i hver form.", "", ""},
			{"fi", "öljy", spoon, "Lisää puoli ruokalusikallista öljyä.", "puoli ruokalusikallista", "1/2"},
			{"fi", "öljy", spoon, "Lisää jokaiseen vuokaan yksi ruokalusikallinen öljyä.", "", ""},
			{"pl", "olej", spoon, "Dodaj pół łyżki oleju.", "pół łyżki", "1/2"},
			{"pl", "olej", spoon, "Do każdej miski wlej jedną łyżkę oleju.", "", ""},
			{"cs", "olej", spoon, "Přidejte půl lžíce oleje.", "půl lžíce", "1/2"},
			{"cs", "olej", spoon, "Do každé misky přidejte jednu lžíci oleje.", "", ""},
			{"hu", "olaj", spoon, "Keverj bele fél evőkanál olajat.", "fél evőkanál", "1/2"},
			{"hu", "olaj", spoon, "Minden tálba tegyél egy evőkanál olajat.", "", ""},
			{"ro", "ulei", spoon, "Adaugă o jumătate de lingură de ulei.", "o jumătate de lingură", "1/2"},
			{"ro", "ulei", spoon, "Pune o lingură de ulei în fiecare vas.", "", ""},
			{"ro", "ulei", spoon, "Adăugați doua linguri de ulei.", "doua linguri", "2"},
			{"ro", "ulei", spoon, "Adaugă una, doua linguri de ulei.", "", ""},
			{"tr", "yağ", spoon, "Tavaya yarım yemek kaşığı yağ ekleyin.", "yarım yemek kaşığı", "1/2"},
			{"tr", "yağ", spoon, "Her kaba bir yemek kaşığı yağ koyun.", "", ""},
			{"ru", "масло", spoon, "Добавьте половину столовой ложки масла.", "половину столовой ложки", "1/2"},
			{"ru", "масло", spoon, "В каждую миску влейте одну столовую ложку масла.", "", ""},
			{"ru", "орехи", spoon, "Посыпьте каждую порцию одной столовой ложкой орехов.", "", ""},
			{"de", "Teig", "mass.gram", "Teig in vier Stücke à ~ 90 g teilen.", "", ""},
			{"fi", "juusto", "mass.gram", "Ripottele 25 g juustoa kunkin pizzan päälle.", "", ""},
			{"uk", "олія", spoon, "Додайте половину столової ложки олії.", "половину столової ложки", "1/2"},
			{"uk", "олія", spoon, "У кожну миску влийте одну столову ложку олії.", "", ""},
			{"el", "λάδι", spoon, "Προσθέτουμε μισή κουταλιά της σούπας λάδι.", "μισή κουταλιά της σούπας", "1/2"},
			{"el", "λάδι", spoon, "Βάζουμε μία κουταλιά της σούπας λάδι σε κάθε μπολ.", "", ""},
			{"ar", "زيت", spoon, "نضيف نصف ملعقة كبيرة من الزيت.", "نصف ملعقة كبيرة", "1/2"},
			{"ar", "زيت", spoon, "نضيف ملعقة كبيرة من الزيت في كل وعاء.", "", ""},
			{"he", "שמן", spoon, "מוסיפים חצי כף שמן.", "חצי כף", "1/2"},
			{"he", "שמן", spoon, "מוסיפים כף שמן לכל קערה.", "", ""},
			{"th", "น้ำมัน", spoon, "เติมน้ำมันครึ่งช้อนโต๊ะ", "ครึ่งช้อนโต๊ะ", "1/2"},
			{"th", "น้ำมัน", spoon, "เติมน้ำมันหนึ่งช้อนโต๊ะต่อชาม", "", ""},
			{"vi", "dầu", spoon, "Thêm nửa muỗng canh dầu.", "nửa muỗng canh", "1/2"},
			{"vi", "dầu", spoon, "Cho một muỗng canh dầu vào mỗi bát.", "", ""},
			{"id", "minyak", spoon, "Tambahkan setengah sendok makan minyak.", "setengah sendok makan", "1/2"},
			{"id", "minyak", spoon, "Tuang satu sendok makan minyak ke setiap mangkuk.", "", ""},
			{"ja", "油", spoon, "油を大さじ半分入れる。", "大さじ半分", "1/2"},
			{"ja", "油", spoon, "各皿に油を大さじ一杯入れる。", "", ""},
			{"ko", "기름", spoon, "기름 반 큰술을 넣는다.", "반 큰술", "1/2"},
			{"ko", "기름", spoon, "각 그릇에 기름 한 큰술을 넣는다.", "", ""},
			{"zh", "油", spoon, "加入半汤匙油。", "半汤匙", "1/2"},
			{"zh", "油", spoon, "每碗加入一汤匙油。", "", ""},
			{"en-US", "toasted sesame oil", tablespoon, "Use the remaining tablespoon of sesame oil.", "tablespoon", "1"},
			{"en-US", "peanut oil", tablespoon, "Heat the remaining tablespoon of oil.", "tablespoon", "1"},
			{"en-US", "shredded mozzarella", cup, "Stir in the remaining cup of mozzarella.", "cup", "1"},
			{"en-US", "bread flour", cup, "Fold in the remaining cup of flour.", "cup", "1"},
			{"en-US", "milk", cup, "Heat 1‑1/2 cups milk.", "1‑1/2 cups", "3/2"},
			{"en-US", "milk", cup, "Pour 1-1/4 cups of milk.", "1-1/4 cups", "5/4"},
			{"en-US", "milk", cup, "Add 1 ⅕ cups milk.", "1 ⅕ cups", "6/5"},
			{"fr", "sucre", "mass.gram", "Verser 1 250 g de sucre.", "1 250 g", "1250"},
			{"fr", "sucre", "mass.gram", "Ajouter 1 000 g de sucre.", "1 000 g", "1000"},
			{"ar", "سكر", "mass.gram", "أضف ١٬٠٠٠ غ من السكر.", "١٬٠٠٠ غ", "1000"},
			{"ko", "기름", spoon, "기름 2 tbsp을 넣는다.", "2 tbsp", "2"},
			{"ko", "기름", spoon, "기름 1Ts을 넣는다.", "1Ts", "1"},
			{"ko", "기름", "volume.teaspoon.metric.culinary", "기름 1ts을 넣는다.", "1ts", "1"},
			{"ko", "기름", "volume.teaspoon.metric.culinary", "기름 1tsp을 넣는다.", "1tsp", "1"},
			{"ko", "기름", spoon, "Cook for 4 to 5 minutes.", "", ""},
			{"ko", "기름", spoon, "기름 1tbspExtra.", "", ""},
			{"ja", "油", spoon, "油大さじ１／６を混ぜる。", "大さじ１／６", "1/6"},
			{"ja", "油", spoon, "油を大さじ2 × 3加える。", "", ""},
			{"zh", "油", spoon, "加入2 × 3汤匙油。", "", ""},
			{"ja", "油", spoon, "油を2×3グラム加える。", "", ""},
			{"th", "น้ำมัน", spoon, "ใส่น้ำมัน2 × 3ช้อนโต๊ะ", "", ""},
			{"zh", "油", spoon, "每碗加入1汤匙油、2克盐。", "", ""},
			{"en-US", "milk", cup, "To each glass, add 1 cup milk and 2 tbsp cream.", "", ""},
			{"en-US", "water", cup, "Heat 4 cups water and a teaspoon each of salt and pepper.", "4 cups", "4"},
			{"pt", "açúcar", "mass.gram", "Adicione 500 g de açúcar a cada 2 porções.", "", ""},
			{"nb", "sideflesk", "mass.gram", "Stek 800 g sideflesk i mindre porsjoner av gangen.", "800 g", "800"},
			{"ar", "سكر", "mass.gram", "أضف ٢٠ غ سكر تقريباً لكل طبق.", "", ""},
			{"es", "agua", "volume.milliliter", "Dorar cada lado y luego agregar 80 ml de agua.", "80 ml", "80"},
			{"fi", "öljy", spoon, "Annostele 2 ruokalusikallista öljyä per astia.", "", ""},
			{"en-US", "extra virgin olive oil", tablespoon, "Add the remaining tablespoon of oil.", "tablespoon", "1"},
			{"en-US", "extra virgin olive oil", tablespoon, "Mix in the last tablespoon of olive oil.", "tablespoon", "1"},
			{"en-US", "vegetable oil (divided)", tablespoon, "Reserve one tablespoon of the oil.", "one tablespoon", "1"},
			{"en-US", "peanut butter", tablespoon, "Add the remaining tablespoon of butter.", "", ""},
			{"es", "aceite vegetal", spoon, "Añade la cucharada de aceite restante.", "cucharada", "1"},
			{"pt", "óleo vegetal", spoon, "Use uma colher de sopa de óleo de sésamo.", "", ""},
			{"it", "olio extravergine di oliva", spoon, "Versare un cucchiaio di olio d’oliva.", "un cucchiaio", "1"},
			{"de", "Olivenöl", spoon, "Einen Esslöffel Öl erhitzen.", "Einen Esslöffel", "1"},
			{"pl", "olej roślinny", spoon, "Dodaj jedną łyżkę oleju.", "jedną łyżkę", "1"},
			{"en-US", "milk", cup, "For 2 servings (1 cup, 240 ml).", "", ""},
			{"pt-PT", "cenoura", "mass.gram", "Corte 2 cenouras (200 g).", "", ""},
			{"nl", "rijst", "mass.gram", "Verdeel 100 g curry + 150 g rijst per portie.", "", ""},
			{"en-US", "milk", cup, "Add 1 cup milk, then whisk in 2 eggs (100 g).", "1 cup", "1"},
			{"da", "olie", spoon, "Tilsæt olie [½ spsk | 1 spsk].", "", ""},
			{"en-US", "milk", cup, "Pour 3 cups (1 lb 8 oz) milk into each pan.", "", ""},
			{"de", "Wasser", liter, "Erhitze 1 Liter [1,5 Liter | 2 Liter] Wasser.", "", ""},
			{"fr", "eau", liter, "Choisir un plat de 3 l (20 cm x 30 cm).", "", ""},
			{"it", "acqua", liter, "Usare uno stampo da 1l (18x12 cm).", "", ""},
			{"nb", "vann", liter, "Smør en form på 20 × 30 cm (ca. 2 liter).", "", ""},
			{"el", "γάλα", liter, "180 kcal, C: 22.5g, P: 4g, F: 8g", "", ""},
			{"id", "susu", liter, "Protein: 5,6 gr. Lemak: 2,5 gr.", "", ""},
			{"ro", "lapte", liter, "120 kcal/ 5.5 g proteina/ 10.5 g carbs", "", ""},
			{"en-US", "milk", cup, "Nutrition: 100 kcal, 2 g fat. Stir in 1 cup milk.", "1 cup", "1"},
			{"en-US", "oil", tablespoon, "Add another tablespoon of oil.", "tablespoon", "1"},
			{"en-US", "oil", tablespoon, "Stir in the optional tablespoon of oil.", "tablespoon", "1"},
			{"pt-BR", "leite", spoon, "Junte 2 colheres (sopa) de leite.", "2 colheres (sopa)", "2"},
			{"he", "חלב", "volume.milliliter", "מוסיפים 80 מ\"ל חלב.", "80 מ\"ל", "80"},
			{"he", "חלב", "volume.milliliter", "מוסיפים מים ו50 מ״ל חלב.", "50 מ״ל", "50"},
			{"he", "חלב", "volume.milliliter", "מוסיפים מים ו2 x 50 מ״ל חלב.", "", ""},
			{"ar", "حليب", liter, "نضيف الـ2 x 3 لترات حليب.", "", ""},
			{"he", "חלב", liter, "מערבבים בשלושה ליטר חלב.", "שלושה ליטר", "3"},
			{"ar", "حليب", liter, "أضيفي \u20663\u2069 لترات حليب.", "\u20663\u2069 لترات", "3"},
			{"ar", "حليب", liter, "نضيف من٣ لترات حليب.", "٣ لترات", "3"},
			{"pl", "mleko", spoon, "Wymieszaj z 2 łyżkami mleka.", "2 łyżkami", "2"},
			{"cs", "kakaa", spoon, "Posypeme dvěma lžícemi kakaa.", "dvěma lžícemi", "2"},
			{"cs", "kakaa", spoon, "Posypeme 2 lžícemi kakaa.", "2 lžícemi", "2"},
			{"hu", "tej", liter, "Öntsünk hozzá másfél liter tejet.", "másfél liter", "3/2"},
			{"el", "αλεύρι", "mass.gram", "Προσθέτουμε 30 gr. αλεύρι.", "30 gr.", "30"},
			{"el", "αλεύρι", "mass.gram", "Υδατάνθρακες: 10 γρ.", "", ""},
			{"da", "salt", spoon, "Brug 1 spsk. salt pr. liter.", "", ""},
			{"es", "agua", liter, "Esteriliza un frasco de 1 litro.", "", ""},
			{"ru", "соль", "mass.gram", "2 г на 1 л воды.", "", ""},
			{"ru", "лук", "mass.gram", "2 (120 г) луковицы", "", ""},
			{"ja", "塩", "mass.kilogram", "重しを2kgにする。", "", ""},
			{"zh", "糖", "mass.gram", "分成20克一个。", "", ""},
			{"th", "แป้ง", "mass.gram", "แบ่งเป็นชิ้นละ 15 กรัม", "", ""},
			{"th", "แป้ง", "mass.gram", "ปั้นได้ 12 ก้อน", "", ""},
			{"th", "แป้ง", "mass.gram", "ใช้แป้ง 10 ก.", "10 ก", "10"},
			{"es", "sal", "volume.teaspoon.metric.culinary", "Añadir 1/4 de cucharadita de sal.", "1/4 de cucharadita", "1/4"},
			{"da", "mel", "mass.gram", "Tænd ovnen på 200g varmluft.", "", ""},
			{"nl", "bloem", "mass.gram", "Bak op 180 gr. C.", "", ""},
			{"sv", "vatten", liter, "En skål som rymmer ca. 2 liter.", "", ""},
			{"fi", "sokeri", spoon, "Lisää ruokalusikallinen sokeria.", "ruokalusikallinen", "1"},
			{"uk", "олія", spoon, "Додайте столову ложку олії.", "столову ложку", "1"},
			{"hu", "olaj", spoon, "Tegyünk 1-1 evőkanálnyi olajat.", "", ""},
			{"ja", "水", "volume.milliliter", "水を２５０ｍｌ加える。", "２５０ｍｌ", "250"},
			{"he", "חלב", "volume.milliliter", "מוזגים 30 מ״ל חלב לכל כוס (או 15 מ״ל לכוס קטנה).", "", ""},
			{"en-US", "oil", tablespoon, "Add a tablespoon of oil.", "a tablespoon", "1"},
			{"en-US", "milk", cup, "Whisk in half a cup of milk.", "half a cup", "1/2"},
			{"en-US", "milk", cup, "Whisk in a quarter cup of milk.", "a quarter cup", "1/4"},
			{"en-US", "milk", cup, "Whisk in a half-cup of milk.", "a half-cup", "1/2"},
			{"en-US", "milk", cup, "Whisk in a cup and a half of milk.", "a cup and a half", "3/2"},
			{"en-US", "milk", cup, "Whisk in a cup and a quarter of milk.", "a cup and a quarter", "5/4"},
			{"en-US", "milk", cup, "Whisk in two and three-quarter cups of milk.", "two and three-quarter cups", "11/4"},
			{"en-US", "milk", cup, "Whisk in three quarters of a cup of milk.", "three quarters of a cup", "3/4"},
			{"es", "leche", liter, "Añadir un litro y cuarto de leche.", "un litro y cuarto", "5/4"},
			{"en-US", "milk", cup, "Whisk in two and a half cups of milk.", "two and a half cups", "5/2"},
			{"en-US", "milk", cup, "Whisk in 1 cup and a half of milk.", "1 cup and a half", "3/2"},
			{"de", "Öl", spoon, "Einen Esslöffel Öl zugeben.", "Einen Esslöffel", "1"},
			{"de", "Milch", liter, "Einen halben Liter Milch zugeben.", "Einen halben Liter", "1/2"},
			{"fr", "huile", spoon, "Ajouter une cuillère à soupe et demie d'huile.", "une cuillère à soupe et demie", "3/2"},
			{"fr", "lait", liter, "Ajouter un demi-litre de lait.", "un demi-litre", "1/2"},
			{"es", "leche", liter, "Añadir un litro y medio de leche.", "un litro y medio", "3/2"},
			{"nl", "olie", spoon, "Voeg de resterende eetlepel olie toe.", "eetlepel", "1"},
			{"fr-CA", "huile", spoon, "Ajouter une cuille\u0300re à soupe d’huile.", "une cuille\u0300re à soupe", "1"},
			{"ru", "масло", spoon, "Добавьте одну столовую ложку масла.", "одну столовую ложку", "1"},
			{"uk", "какао", spoon, "Додайте одну столову ложку какао.", "одну столову ложку", "1"},
			{"pl", "olej", spoon, "Dodaj jedną łyżkę oleju.", "jedną łyżkę", "1"},
			{"cs", "kakaa", spoon, "Přidejte jednu lžíci kakaa.", "jednu lžíci", "1"},
			{"fi", "vesi", liter, "Lisää kaksi litraa vettä.", "kaksi litraa", "2"},
			{"hu", "víz", liter, "Adj hozzá két liter vizet.", "két liter", "2"},
			{"sv", "olja", spoon, "Tillsätt en matsked olja.", "en matsked", "1"},
			{"da", "mælk", liter, "Tilsæt to liter mælk.", "to liter", "2"},
			{"nb", "melk", liter, "Tilsett en halv liter melk.", "en halv liter", "1/2"},
			{"ar", "زيت", spoon, "أضيفي ملعقة كبيرة من الزيت.", "ملعقة كبيرة", "1"},
			{"ar", "زيت", spoon, "أضيفي ملاعق كبيرة من الزيت.", "", ""},
			{"he", "שמן", spoon, "מוסיפים כף שמן.", "כף", "1"},
			{"he", "שמן", spoon, "מוסיפים כפות שמן.", "", ""},
			{"ru", "растительное масло", spoon, "Добавьте оставшуюся столовую ложку растительного масла.", "столовую ложку", "1"},
			{"pl", "oliwa z oliwek", spoon, "Dodaj pozostałą łyżkę oliwy z oliwek.", "łyżkę", "1"},
			{"tr", "zeytinyağı", spoon, "Kalan bir yemek kaşığı zeytinyağını ekleyin.", "bir yemek kaşığı", "1"},
			{"vi", "dầu", spoon, "Thêm một muỗng canh dầu còn lại.", "một muỗng canh", "1"},
			{"id", "minyak", spoon, "Tambahkan satu sendok makan minyak yang tersisa.", "satu sendok makan", "1"},
			{"ar", "حليب", liter, "أضف نصف لتر من حليب.", "نصف لتر", "1/2"},
			{"he", "חלב", liter, "להוסיף חצי ליטר חלב.", "חצי ליטר", "1/2"},
			{"ro", "lapte", liter, "Adaugă doi litri de lapte.", "doi litri", "2"},
			{"el", "γάλα", liter, "Προσθέστε δύο λίτρα γάλα.", "δύο λίτρα", "2"},
			{"tr", "süt", liter, "İki litre süt ekleyin.", "İki litre", "2"},
			{"pt-BR", "leite", liter, "Adicione meio litro de leite.", "meio litro", "1/2"},
			{"it", "latte", liter, "Aggiungere mezzo litro di latte.", "mezzo litro", "1/2"},
			{"id", "minyak", spoon, "Tambahkan dua sendok makan minyak.", "dua sendok makan", "2"},
			{"vi", "dầu", spoon, "Thêm hai muỗng canh dầu.", "hai muỗng canh", "2"},
			{"zh-Hans", "油", spoon, "加入剩下的一汤匙油。", "一汤匙", "1"},
			{"zh-Hant", "油", spoon, "加入三分之一湯匙油。", "三分之一湯匙", "1/3"},
			{"zh", "油", spoon, "加入十二汤匙油。", "十二汤匙", "12"},
			{"zh", "油", spoon, "加入麻油一汤匙。", "", ""},
			{"zh", "油", spoon, "加入一汤匙油漆。", "", ""},
			{"zh", "油", spoon, "加入第三汤匙油。", "", ""},
			{"zh", "油", spoon, "加入一或两汤匙油。", "", ""},
			{"zh", "油", spoon, "每两汤匙油加一颗蒜。", "", ""},
			{"ja", "油", spoon, "残りの油を大さじ一杯加える。", "大さじ一杯", "1"},
			{"ja", "油", spoon, "油を大さじ二分の一加える。", "大さじ二分の一", "1/2"},
			{"ja", "油", spoon, "油を大さじ半分にする。", "大さじ半分", "1/2"},
			{"ja", "油", spoon, "油を大さじ一杯半にする。", "大さじ一杯半", "3/2"},
			{"ja", "油", spoon, "油を大さじ一杯ずつ加える。", "", ""},
			{"ko", "기름", spoon, "남은 기름 한 큰술을 넣는다.", "한 큰술", "1"},
			{"ko", "기름", spoon, "기름을 한 큰술 넣는다.", "한 큰술", "1"},
			{"ko", "기름", spoon, "기름 한 큰술 반을 넣는다.", "한 큰술 반", "3/2"},
			{"ko", "기름", spoon, "기름 한 큰술씩 넣는다.", "", ""},
			{"th", "น้ำมัน", spoon, "เติมน้ำมันยี่สิบเอ็ดช้อนโต๊ะ", "ยี่สิบเอ็ดช้อนโต๊ะ", "21"},
			{"th", "น้ำมัน", spoon, "เติมน้ำมันสองช้อนโต๊ะ", "สองช้อนโต๊ะ", "2"},
			{"is", "milk", liter, "Add two liters of milk.", "", ""},
			{"en-US", "milk", cup, "Reserve 1⁄2 cup of milk.", "1⁄2 cup", "1/2"},
			{"en-US", "milk", cup, "Stir in one fourth of a cup of milk.", "one fourth of a cup", "1/4"},
			{"en-US", "milk", cup, "Pour in one and one fourth cups of milk.", "one and one fourth cups", "5/4"},
			{"en-US", "milk", cup, "Heat the oven to 180C (160 c fan).", "", ""},
			{"en-US", "milk", cup, "Use 60C milk.", "", ""},
			{"en-US", "milk", cup, "Measure ½ c cold milk.", "½ c", "1/2"},
			{"en-US", "milk", cup, "Add half of the remaining cup of milk.", "", ""},
			{"en-US", "milk", cup, "Add the remaining half cup of milk.", "half cup", "1/2"},
			{"en-US", "milk", cup, "Measure 2 c milk.", "2 c", "2"},
			{"en-US", "milk", cup, "Add 1 cup and a half onion.", "", ""},
			{"en-US", "milk", cup, "Add 1 cup milk to the measuring cup.", "1 cup", "1"},
			{"en-US", "milk", cup, "Add 1 cup milk and 2 tbsp cream to each bowl.", "", ""},
			{"en-US", "milk", cup, "Fill each bowl with 1 cup milk and 2 tbsp cream.", "", ""},
			{"en-US", "milk", cup, "Use 1 cup milk for every 2 cups water.", "", ""},
			{"en-US", "milk", cup, "Use 1 cup milk (2 cups for 4 servings).", "1 cup", "1"},
			{"nb", "melk", liter, "Beregn mellom 1 og 2 liter melk pr person.", "", ""},
			{"fr", "eau", liter, "Versez 1 litre d’eau chaude par personne.", "", ""},
			{"zh", "面团", "mass.gram", "做成每块约30克的小球。", "", ""},
			{"de", "Fett", "mass.gram", "10 g Eiweiß, 4 g Fett, 200 kcal.", "", ""},
			{"en-US", "milk", cup, "Fill each pan with 2 cups (475 ml) of milk.", "", ""},
			{"en-US", "milk", cup, "Use 2 cups (475 ml) of milk per batch.", "", ""},
			{"en-US", "milk", cup, "Whisk in twenty two cups of milk.", "", ""},
			{"en-US", "flour", "mass.gram", "Add two hundred and five grams of flour.", "", ""},
			{"en-US", "flour", "mass.gram", "Use one hundred grams or two hundred.", "", ""},
			{"es", "leche", "volume.milliliter", "Añade doscientos mililitros de leche.", "doscientos mililitros", "200"},
			{"pl", "mleko", "volume.milliliter", "Wlej dwieście mililitrów mleka.", "dwieście mililitrów", "200"},
			{"pl", "mąka", "mass.gram", "Ze stu gramów mąki zrób zaczyn.", "stu gramów", "100"},
			{"cs", "mouka", "mass.gram", "Ze sta gramů mouky připravte kvásek.", "sta gramů", "100"},
			{"ru", "вода", "volume.milliliter", "Смешайте со ста миллилитрами воды.", "ста миллилитрами", "100"},
			{"ru", "сахар", "mass.gram", "Из ста двух граммов сахара сварите сироп.", "", ""},
			{"uk", "цукор", "mass.gram", "Змішайте зі ста грамами цукру.", "ста грамами", "100"},
			{"ar", "سكر", "mass.gram", "أضف مئة غرامٍ من السكر.", "مئة غرامٍ", "100"},
			{"zh", "糖", "mass.gram", "加入两百克糖。", "两百克", "200"},
			{"zh", "糖", "mass.gram", "加入两百零五克糖。", "", ""},
			{"ja", "砂糖", "mass.gram", "砂糖を百グラム入れる。", "百グラム", "100"},
			{"th", "น้ำตาล", "mass.gram", "เติมน้ำตาลสองร้อยกรัม", "สองร้อยกรัม", "200"},
			{"en-US", "milk", cup, "Add 2 x 3 cups of milk.", "", ""},
			{"en-US", "milk", cup, "Use 1 to 2 to 3 cups of milk.", "", ""},
			{"en-US", "oil", tablespoon, "Add another 2 tablespoons of oil.", "2 tablespoons", "2"},
			{"pt-BR", "leite", liter, "Junte 1 e 1/2 litros de leite.", "1 e 1/2 litros", "3/2"},
			{"ja", "油", spoon, "油を大さじ1と2/3加える。", "大さじ1と2/3", "5/3"},
			{"ja", "油", spoon, "1kg程度の重しをのせる。", "", ""},
			{"ko", "호두", "mass.gram", "호두 50g을 섞는다.", "50g", "50"},
			{"zh", "牛奶", liter, "加入二十多升牛奶。", "", ""},
			{"zh", "牛奶", liter, "加入三分之二升牛奶。", "三分之二升", "2/3"},
			{"en", "milk", liter, "two and a half liters of milk", "two and a half liters", "5/2"},
			{"en", "milk", liter, "two or three liters of milk", "", ""},
			{"en", "milk", liter, "20 g each", "", ""},
			{"de", "Milch", liter, "zweieinhalb Liter Milch", "zweieinhalb Liter", "5/2"},
			{"de", "Milch", liter, "zwei oder drei Liter Milch", "", ""},
			{"de", "Milch", liter, "je ca. 20 g", "", ""},
			{"fr", "lait", liter, "deux litres et demi de lait", "deux litres et demi", "5/2"},
			{"fr", "lait", liter, "deux ou trois litres de lait", "", ""},
			{"fr", "lait", liter, "20 g chacun", "", ""},
			{"es", "leche", liter, "dos litros y medio de leche", "dos litros y medio", "5/2"},
			{"es", "leche", liter, "dos o tres litros de leche", "", ""},
			{"es", "leche", liter, "20 g cada una", "", ""},
			{"it", "latte", liter, "due litri e mezzo di latte", "due litri e mezzo", "5/2"},
			{"it", "latte", liter, "due o tre litri di latte", "", ""},
			{"it", "latte", liter, "20 g ciascuno", "", ""},
			{"pt", "leite", liter, "dois litros e meio de leite", "dois litros e meio", "5/2"},
			{"pt", "leite", liter, "dois ou três litros de leite", "", ""},
			{"pt", "leite", liter, "20 g cada", "", ""},
			{"nl", "melk", liter, "twee en een halve liter melk", "twee en een halve liter", "5/2"},
			{"nl", "melk", liter, "twee of drie liter melk", "", ""},
			{"nl", "melk", liter, "20 g per persoon", "", ""},
			{"sv", "mjölk", liter, "två och en halv liter mjölk", "två och en halv liter", "5/2"},
			{"sv", "mjölk", liter, "två eller tre liter mjölk", "", ""},
			{"sv", "mjölk", liter, "20 g vardera", "", ""},
			{"da", "mælk", liter, "to og en halv liter mælk", "to og en halv liter", "5/2"},
			{"da", "mælk", liter, "to eller tre liter mælk", "", ""},
			{"da", "mælk", liter, "20 g ad gangen", "", ""},
			{"nb", "melk", liter, "to og en halv liter melk", "to og en halv liter", "5/2"},
			{"nb", "melk", liter, "to eller tre liter melk", "", ""},
			{"nb", "melk", liter, "20 g om gangen", "", ""},
			{"fi", "maito", liter, "kaksi ja puoli litraa maitoa", "kaksi ja puoli litraa", "5/2"},
			{"fi", "maito", liter, "kaksi tai kolme litraa maitoa", "", ""},
			{"fi", "maito", liter, "20 g kerrallaan", "", ""},
			{"pl", "mleko", liter, "dwa i pół litra mleka", "dwa i pół litra", "5/2"},
			{"pl", "mleko", liter, "dwa lub trzy litry mleka", "", ""},
			{"pl", "mleko", liter, "20 g na osobę", "", ""},
			{"cs", "mléko", liter, "dva a půl litru mléka", "dva a půl litru", "5/2"},
			{"cs", "mléko", liter, "dva nebo tři litry mléka", "", ""},
			{"cs", "mléko", liter, "20 g na osobu", "", ""},
			{"hu", "tej", liter, "két és fél liter tejet", "két és fél liter", "5/2"},
			{"hu", "tej", liter, "két vagy három liter tejet", "", ""},
			{"hu", "tej", liter, "20 g fejenként", "", ""},
			{"ro", "lapte", liter, "doi litri și jumătate de lapte", "doi litri și jumătate", "5/2"},
			{"ro", "lapte", liter, "doi sau trei litri de lapte", "", ""},
			{"ro", "lapte", liter, "20 g de persoană", "", ""},
			{"tr", "süt", liter, "iki buçuk litre süt", "iki buçuk litre", "5/2"},
			{"tr", "süt", liter, "iki veya üç litre süt", "", ""},
			{"tr", "süt", liter, "kişi başına 20 g", "", ""},
			{"ru", "молоко", liter, "два с половиной литра молока", "два с половиной литра", "5/2"},
			{"ru", "молоко", liter, "два или три литра молока", "", ""},
			{"ru", "молоко", liter, "20 г на порцию", "", ""},
			{"uk", "молоко", liter, "два з половиною літри молока", "два з половиною літри", "5/2"},
			{"uk", "молоко", liter, "два або три літри молока", "", ""},
			{"uk", "молоко", liter, "20 г на порцію", "", ""},
			{"el", "γάλα", liter, "δύο και μισό λίτρα γάλα", "δύο και μισό λίτρα", "5/2"},
			{"el", "γάλα", liter, "δύο ή τρία λίτρα γάλα", "", ""},
			{"el", "γάλα", liter, "20 g ανά άτομο", "", ""},
			{"ar", "حليب", liter, "2 لتر ونصف حليب", "2 لتر ونصف", "5/2"},
			{"ar", "حليب", liter, "2 أو 3 لتر حليب", "", ""},
			{"ar", "حليب", liter, "20 g لكل شخص", "", ""},
			{"he", "חלב", liter, "שני ליטרים וחצי חלב", "שני ליטרים וחצי", "5/2"},
			{"he", "חלב", liter, "שני או שלושה ליטרים חלב", "", ""},
			{"he", "חלב", liter, "20 g בכל פעם", "", ""},
			{"th", "นม", liter, "นมสองลิตรครึ่ง", "สองลิตรครึ่ง", "5/2"},
			{"th", "นม", liter, "นมสองหรือสามลิตร", "", ""},
			{"th", "นม", liter, "ทีละ20กรัม", "", ""},
			{"vi", "sữa", liter, "hai lít rưỡi sữa", "hai lít rưỡi", "5/2"},
			{"vi", "sữa", liter, "hai hoặc ba lít sữa", "", ""},
			{"vi", "sữa", liter, "20 g mỗi lần", "", ""},
			{"id", "susu", liter, "dua setengah liter susu", "dua setengah liter", "5/2"},
			{"id", "susu", liter, "dua atau tiga liter susu", "", ""},
			{"id", "susu", liter, "20 g per orang", "", ""},
			{"ja", "油", spoon, "油を大さじ二杯半加える", "大さじ二杯半", "5/2"},
			{"ja", "油", spoon, "油を大さじ二または三加える", "", ""},
			{"ja", "油", spoon, "大さじ2ずつ", "", ""},
			{"ko", "우유", liter, "우유 두 리터 반을 넣는다.", "두 리터 반", "5/2"},
			{"ko", "우유", liter, "우유 두 또는 세 리터", "", ""},
			{"ko", "우유", liter, "20g씩", "", ""},
			{"zh", "牛奶", liter, "两升半牛奶", "两升半", "5/2"},
			{"zh", "牛奶", liter, "两或三升牛奶", "", ""},
			{"zh", "牛奶", liter, "每人20克", "", ""},
			{"en-US", "milk", cup, "Add 2 cups of milk. Nutrition: 110 kcal, 2 g fat.", "2 cups", "2"},
			{"ko", "우유", liter, "우유 1리터를 붓는다(한 컵 약 90kcal).", "1리터", "1"},
			{"de", "Milch", liter, "Eine Form mit einem Fassungsvermögen von 2 Litern nehmen.", "", ""},
			{"en-US", "milk", cup, "Split into 20 g balls.", "", ""},
			{"uk", "молоко", liter, "Додайте 1, 5 літра молока.", "", ""},
			{"en-US", "milk", cup, "Add 2 cups to one cup of milk.", "", ""},
			{"en-US", "milk", cup, "Add one cup to two cups of milk.", "", ""},
			{"en-US", "milk", cup, "Add 2 cups of milk and reserve 1 tbsp per serving.", "2 cups", "2"},
			{"en-US", "milk", cup, "Add 1 cup to two cups of milk per serving.", "", ""},
			{"fr", "lait", liter, "Un récipient d’une capacité de 2 litres.", "", ""},
			{"es", "leche", liter, "Repartir en porciones de 50 g cada una.", "", ""},
			{"hu", "olaj", spoon, "Add hozzá az utolsó evőkanál olajat.", "evőkanál", "1"},
			{"ar", "حليب", liter, "ضع على كل طبق 2 ملعقة كبيرة من الحليب.", "", ""},
			{"en-US", "oil", tablespoon, "Add the remaining tablespoons of oil.", "", ""},
			{"nl", "olie", spoon, "Voeg de resterende eetlepels olie toe.", "", ""},
			{"en-US", "oil", tablespoon, "Use four to two tablespoons of oil.", "", ""},
			{"en-US", "oil", tablespoon, "Use -2 to 3 tablespoons of oil.", "", ""},
			{"en-US", "oil", tablespoon, "Use 0 to two tablespoons of oil.", "", ""},
			{"en-US", "oil", tablespoon, "Use one or three tablespoons of oil.", "", ""},
			{"en-US", "oil", tablespoon, "Add one to two tablespoons of oil at a time.", "", ""},
			{"es", "aceite", spoon, "Añadir la cucharada de aceite restante.", "cucharada", "1"},
			{"fr", "huile", spoon, "Rincer la cuillère à soupe d’huile.", "", ""},
			{"de", "Öl", spoon, "Mit den restlichen Esslöffeln Öl abmessen.", "", ""},
			{"en-US", "milk", cup, "Whisk in the remaining milk.", "", ""},
			{"en-US", "oil", tablespoon, "Stir with a tablespoon, then add the oil.", "", ""},
			{"en-US", "milk", cup, "Pour the milk into a cup.", "", ""},
			{"en-US", "egg", "count.item", "Beat a cup of egg.", "", ""},
			{"pl", "mąka", spoon, "Zagęścić sos łyżką mąki.", "łyżką", "1"},
			{"pl", "mąka", spoon, "Wsyp po łyżce mąki do misek.", "", ""},
			{"pl", "mąka", spoon, "Dodaj 1 czubatą łyżkę mąki.", "", ""},
			{"cs", "cukr", "volume.teaspoon.metric.culinary", "Vmíchejte lžičku cukru.", "lžičku", "1"},
			{"cs", "olej", spoon, "Do každé misky dejte lžíci oleje.", "", ""},
			{"ru", "сахар", spoon, "В центр каждого круга выложите половину столовой ложки сахара.", "", ""},
			{"fi", "vesi", "volume.deciliter", "Lisää muutama desi vettä.", "", ""},
			{"uk", "цукор", spoon, "Збити з трьома столовими ложками цукру.", "трьома столовими ложками", "3"},
			{"he", "סוכר", "volume.teaspoon.metric.culinary", "הוסיפו כפית אחת סוכר.", "כפית אחת", "1"},
			{"he", "סוכר", "volume.teaspoon.metric.culinary", "מערבבים בכוס כפית סוכר עם מים.", "כפית", "1"},
			{"he", "סוכר", "volume.teaspoon.metric.culinary", "מערבבים בכוס 2 כפיות סוכר.", "2 כפיות", "2"},
			{"he", "מים", liter, "מוסיפים חצי ליטר מים ואת כל התבלינים.", "חצי ליטר", "1/2"},
			{"he", "סוכר", spoon, "מלאו כל כלי בכף סוכר.", "", ""},
			{"he", "שמן", spoon, "מוסיפים כף שמן אחת.", "", ""},
			{"vi", "dầu", spoon, "Cho muỗng canh dầu vào mỗi bát.", "", ""},
			{"ar", "زيت", spoon, "نضيف ثلاثة أرباع ملعقة كبيرة من الزيت.", "ثلاثة أرباع ملعقة كبيرة", "3/4"},
			{"ar", "زيت", spoon, "نضيف الماء و\u20661/2\u2069 ملعقة كبيرة من الزيت.", "\u20661/2\u2069 ملعقة كبيرة", "1/2"},
			{"ar", "زيت", spoon, "نضيف 2 × \u20663\u2069 ملعقة كبيرة من الزيت.", "", ""},
			{"ar", "زيت", spoon, "سخّن ملعقة كبيرة ونصفًا من الزيت.", "ملعقة كبيرة ونصفًا", "3/2"},
			{"ar", "زيت", spoon, "أضيفي ملعقة كبيرة واحدة من الزيت.", "ملعقة كبيرة واحدة", "1"},
			{"th", "น้ำมะนาว", liter, "บีบน้ำมะนาวครึ่งลูกลงไป", "", ""},
			{"th", "น้ำมะนาว", liter, "บีบน้ำมะนาว 1 ลูกลงไป", "", ""},
			{"de", "Öl", spoon, "Mit einem Esslöffel abstechen.", "", ""},
			{"de", "Wasser", spoon, "Mit zwei Esslöffeln Wasser verrühren.", "zwei Esslöffeln", "2"},
			{"de", "Teig", spoon, "Mithilfe von 2 Esslöffeln kleine Klöße formen.", "", ""},
			{"en-US", "butter", tablespoon, "Add the butter a tablespoon at a time.", "", ""},
			{"en-US", "butter", tablespoon, "Add 1 tbsp butter at a time.", "", ""},
			{"en-US", "flour", "mass.gram", "Allow 100 g flour per person.", "", ""},
			{"en-US", "flour", "mass.gram", "Roast for 20 minutes per 500 g flour.", "", ""},
			{"en-US", "butter", tablespoon, "Add 4 tablespoons of butter one tablespoon at a time.", "4 tablespoons", "4"},
		} {
			doc := recipe.Document{
				Language: test.locale,
				IngredientSections: []recipe.IngredientSection{{ID: "main", Ingredients: []recipe.Ingredient{
					{ID: "ingredient", Name: test.name, Quantity: simpleQty("3", test.unit)},
				}}},
				InstructionSections: []recipe.InstructionSection{{ID: "method", Steps: []recipe.Step{{ID: "s1", Text: test.text}}}},
			}

			spans := ingredientparser.ExtractStepAmounts(doc)["s1"]
			if test.span == "" {
				if len(spans) != 0 {
					t.Errorf("%s %q read %+v, want its wording kept", test.locale, test.text, spans)
				}

				continue
			}

			if len(spans) != 1 {
				t.Errorf("%s %q read %+v, want %q", test.locale, test.text, spans, test.span)

				continue
			}

			span := spans[0]
			if got := string([]rune(test.text)[span.Start:span.End]); got != test.span ||
				span.Quantity.Amount.Value == nil || span.Quantity.Amount.Value.String() != test.amount ||
				span.Quantity.Unit != test.unit || span.IngredientRef != "ingredient" {
				t.Errorf("%s %q read %q as %+v, want %q as %s", test.locale, test.text, got, span.Quantity, test.span, test.amount)
			}
		}
	})

	t.Run("a named ingredient can support a written measure without a listed quantity", func(t *testing.T) {
		for _, test := range []struct{ locale, name, text, span string }{
			{"en-US", "oil", "Heat the remaining tablespoon of oil.", "tablespoon"},
			{"hu", "vajjal", "Keverj bele egy evőkanál vajat.", "egy evőkanál"},
			{"pl", "śmietanka 30%", "Wymieszaj z łyżką śmietanki.", "łyżką"},
			{"pl", "oliwy z oliwek extra virgin", "Dodaj łyżkę oliwy.", "łyżkę"},
			{"ru", "оливковое масло", "Смешать со столовой ложкой оливкового масла.", "столовой ложкой"},
			{"it", "olio extra vergine di oliva", "Scaldare un cucchiaio di olio.", "un cucchiaio"},
			{"ru", "рубленые орехи", "Вмешайте столовую ложку рубленых орехов.", "столовую ложку"},
			{"id", "gula", "Tambahkan satu sendok makan gulanya.", "satu sendok makan"},
			{"ja", "しょうゆ", "しょうゆも大さじ一杯加える。", "大さじ一杯"},
			{"ko", "다진 마늘", "마늘도 한 큰술 넣는다.", "한 큰술"},
			{"vi", "tỏi băm nhỏ", "Cho một muỗng canh tỏi vào chảo.", "một muỗng canh"},
			{"de", "Zwiebeln", "Einen Esslöffel gehackte Zwiebeln dazugeben.", "Einen Esslöffel"},
			{"fr", "beurre (doux)", "Incorporer une cuillère à soupe de beurre.", "une cuillère à soupe"},
			{"es", "aceite (de oliva)", "Calienta una cucharada de aceite.", "una cucharada"},
			{"it", "olio (extra vergine)", "Versate un cucchiaio di olio.", "un cucchiaio"},
			{"pt", "azeite + mais para servir", "Aqueça uma colher de sopa de azeite.", "uma colher de sopa"},
			{"nl", "extra vierge kokosolie", "Verhit één eetlepel kokosolie in de pan.", "één eetlepel"},
			{"sv", "ättika (eller vinäger)", "Tillsätt en matsked ättika.", "en matsked"},
			{"da", "løg", "Tilsæt en spiseskefuld hakket løg.", "en spiseskefuld"},
			{"nb", "smør", "Rør inn en spiseskje smeltet smør.", "en spiseskje"},
			{"fi", "voi", "Sulata ruokalusikallinen voita pannulla.", "ruokalusikallinen"},
			{"pl", "masło", "Rozgrzej łyżkę masła na patelni.", "łyżkę"},
			{"cs", "máslo", "V pánvi rozehřejte lžíci másla.", "lžíci"},
			{"hu", "liszt", "Szórj bele egy evőkanál lisztet.", "egy evőkanál"},
			{"ro", "ulei (de măsline)", "Toarnă o lingură de ulei.", "o lingură"},
			{"tr", "yağ (sıvı)", "Bir yemek kaşığı yağ ekleyin.", "Bir yemek kaşığı"},
			{"ru", "масло растительное", "Разогрейте столовую ложку растительного масла.", "столовую ложку"},
			{"uk", "олія рослинна", "Влийте столову ложку рослинної олії.", "столову ложку"},
			{"el", "λάδι (ελαιόλαδο)", "Ρίχνουμε μια κουταλιά της σούπας λάδι.", "μια κουταλιά της σούπας"},
			{"ar", "زيت", "نسخن ملعقة كبيرة من الزيت.", "ملعقة كبيرة"},
			{"he", "שמן", "מטגנים עם כף אחת שמן.", "כף אחת"},
			{"th", "น้ำมัน", "ใส่น้ำมันหนึ่งช้อนโต๊ะ", "หนึ่งช้อนโต๊ะ"},
			{"vi", "dầu ăn", "Cho muỗng canh dầu ăn vào chảo.", "muỗng canh"},
			{"id", "minyak (sayur)", "Masukkan satu sendok makan minyak.", "satu sendok makan"},
			{"ja", "油", "油を大さじ一杯加える。", "大さじ一杯"},
			{"ko", "기름", "기름 한 큰술을 넣는다.", "한 큰술"},
			{"zh", "油", "加入一汤匙油。", "一汤匙"},
		} {
			doc := recipe.Document{
				Language:            test.locale,
				IngredientSections:  []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "item", Name: test.name}}}},
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: test.text}}}},
			}

			want := "volume.tablespoon.metric.culinary"
			if test.locale == "en-US" {
				want = "volume.tablespoon.us.customary"
			}

			got := ingredientparser.ExtractStepAmounts(doc)["mix"]
			if len(got) != 1 || got[0].IngredientRef != "item" || got[0].Quantity.Unit != want ||
				got[0].Quantity.Amount.Value == nil || *got[0].Quantity.Amount.Value != "1" ||
				string([]rune(test.text)[got[0].Start:got[0].End]) != test.span {
				t.Errorf("%s %q: got %+v, want %q as one %s", test.locale, test.text, got, test.span, want)
			}
		}
	})

	t.Run("explicit quantities can stand alone when ingredient data is incomplete", func(t *testing.T) {
		for _, test := range []struct{ locale, text, want, value string }{
			{"en-US", "Reserve one cup of pasta water.", "one cup", "1"},
			{"en-US", "Press with one pound of pressure.", "", ""},
			{"en-US", "Use a pound coin to check the depth.", "", ""},
			{"de", "Erhitze einen Esslöffel Öl.", "einen Esslöffel", "1"},
			{"fr", "Faites fondre une cuillère à soupe de beurre.", "une cuillère à soupe", "1"},
			{"es", "Añade una cucharada de agua.", "una cucharada", "1"},
			{"it", "Scaldate un cucchiaio d'olio.", "un cucchiaio", "1"},
			{"pt-BR", "Reserve uma xícara da água do cozimento.", "uma xícara", "1"},
			{"nl", "Verhit een eetlepel olie.", "een eetlepel", "1"},
			{"sv", "Tillsätt en matsked mjöl.", "en matsked", "1"},
			{"da", "Tilsæt en teskefuld salt.", "en teskefuld", "1"},
			{"nb", "Tilsett en spiseskje olje.", "en spiseskje", "1"},
			{"fi", "Lisää ruokalusikallinen voita.", "ruokalusikallinen", "1"},
			{"pl", "Dodaj łyżkę cukru.", "łyżkę", "1"},
			{"cs", "Přidejte jednu polévkovou lžíci medu.", "jednu polévkovou lžíci", "1"},
			{"hu", "Adj hozzá egy evőkanál lisztet.", "egy evőkanál", "1"},
			{"ro", "Adaugă o lingură de apă.", "o lingură", "1"},
			{"tr", "Bir yemek kaşığı süt ekleyin.", "Bir yemek kaşığı", "1"},
			{"ru", "Добавьте чайную ложку уксуса.", "чайную ложку", "1"},
			{"uk", "Додайте чайну ложку солі.", "чайну ложку", "1"},
			{"el", "Προσθέστε μια κουταλιά λάδι.", "μια κουταλιά", "1"},
			{"ar", "أضيفي ملعقتين صغيرتين من السكر.", "ملعقتين صغيرتين", "2"},
			{"ar", "أضيفي ملعقتين طعام من السكر.", "ملعقتين طعام", "2"},
			{"ar", "صبي كوبين من الماء.", "", ""},
			{"ar", "صبي كوبين أو ثلاثة أكواب من الماء.", "", ""},
			{"en-US", "Add two cups of water.", "two cups", "2"},
			{"he", "מוסיפים כף שמן.", "כף", "1"},
			{"vi", "Cho hai muỗng canh dầu ăn vào chảo.", "hai muỗng canh", "2"},
			{"id", "Tambahkan satu sendok makan gula.", "satu sendok makan", "1"},
			{"th", "เติมน้ำมันหนึ่งช้อนโต๊ะ", "หนึ่งช้อนโต๊ะ", "1"},
			{"ja", "砂糖を大さじ一杯加える。", "大さじ一杯", "1"},
			{"ko", "물 한 큰술을 넣는다.", "한 큰술", "1"},
			{"ko", "물을 한큰술넣어주세요.", "한큰술", "1"},
			{"zh-Hant", "倒入一大匙油。", "一大匙", "1"},
			{"en-US", "Scoop with a tablespoon of wood.", "", ""},
			{"en-US", "Add a tablespoon of oil to each bowl.", "", ""},
			{"en-US", "Add a tablespoon of water at a time.", "", ""},
			{"en-US", "To each bowl, add one cup of rice, four ounces of tofu, two ounces of peas.", "", ""},
			{"en-US", "Serve with a cup of milk.", "", ""},
			{"en-US", "Serve with toast and a cup of milk.", "", ""},
			{"en-US", "Stand the dish in a pan with ice and two cups of water.", "", ""},
			{"es", "Pon en un cazo agua y una cucharada de vinagre.", "una cucharada", "1"},
			{"en-US", "Stand the dish in a pan with two cups of water.", "", ""},
			{"es", "Deja en el horno una bandeja con un litro de agua.", "", ""},
			{"ar", "ضعي مقدار ملعقتين صغيرتين من العجينة على الصينية.", "", ""},
			{"it", "Mescolare con un cucchiaio di legno.", "", ""},
			{"pt-BR", "Adicione meia xícara de café de água.", "", ""},
			{"pt-BR", "Adicione 100 ml (meia xícara de café) de leite.", "", ""},
			{"ar", "أضف ملعقة إلى ملعقتين صغيرتين من السكر.", "", ""},
			{"ar", "أضف ٣ ملعقتين صغيرتين من السكر.", "", ""},
			{"ar", "أضيفي ملعقتين صغيرتين من السكر لكل كوب.", "", ""},
			{"zh", "加入一汤匙油漆。", "", ""},
			{"ko", "물 한 큰술씩 넣는다.", "", ""},
			{"ko", "한 큰술로 잘 섞는다.", "", ""},
			{"ko", "기름 한 큰술 정도씩 넣는다.", "", ""},
			{"he-IL", "מוסיפים את החצי כוס מים.", "", ""},
			{"en-US", "Whisk in half a cup of stock.", "half a cup", "1/2"},
			{"en-US", "Add 1 tsp each of rosemary and thyme.", "1 tsp", "1"},
			{"it", "Mescolare con due cucchiai di burro.", "due cucchiai", "2"},
			{"fi", "Lisää puoli litraa vettä.", "puoli litraa", "1/2"},
			{"ar", "ست ملاعق كبيرة من الدقيق", "ست ملاعق كبيرة", "6"},
			{"zh", "鍋中加入半大匙油。", "半大匙", "1/2"},
			{"ko", "다진 마늘 반큰술을 넣는다.", "반큰술", "1/2"},
			{"th", "ใส่เกลือครึ่งช้อนชา", "ครึ่งช้อนชา", "1/2"},
			{"ko", "찬물 반 컵을 2~3번 반복해서 넣으세요.", "", ""},
			{"sv", "Välj en form som rymmer minst en liter.", "", ""},
			{"cs", "Směs promíchejte lžící.", "", ""},
			{"pl", "Wsypuj cukier łyżka za łyżką (łącznie 200 g).", "200 g", "200"},
			{"en-US", "Divide between two cups.", "", ""},
			{"en-US", "Pour in a cup.", "", ""},
			{"en-US", "Add half a cup to each bowl.", "", ""},
			{"he", "דגם123 מ״ל", "", ""},
			{"ar", "2 × \u20663\u2069 لترات", "", ""},
		} {
			doc := recipe.Document{Language: test.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: test.text}}}}}

			got := ingredientparser.ExtractStepAmounts(doc)["s"]
			if test.want == "" {
				if len(got) != 0 {
					t.Errorf("%q: unexpected measurements %+v", test.text, got)
				}

				continue
			}

			if len(got) != 1 || string([]rune(test.text)[got[0].Start:got[0].End]) != test.want ||
				got[0].IngredientRef != "" || got[0].Quantity.Amount.Value == nil || got[0].Quantity.Amount.Value.String() != test.value {
				t.Errorf("%q: got %+v, want %q = %s", test.text, got, test.want, test.value)
			}
		}
	})

	t.Run("batch evidence does not invent an ingredient link", func(t *testing.T) {
		for _, tc := range []struct{ locale, name, unit, text, want, value, ref string }{
			{"en-US", "sugar", "mass.gram", "Add a tablespoon of water to the sugar.", "a tablespoon", "1", ""},
			{"en-US", "beef stew meat", "mass.pound.avoirdupois", "Pat one pound of stew meat dry.", "one pound", "1", ""},
			{"en-US", "beef stew meat", "mass.pound.avoirdupois", "Press with one pound of pressure.", "", "", ""},
			{"pl", "mąka pszenna", "mass.gram", "Posyp łyżeczką mąki.", "łyżeczką", "1", "listed"},
			{"cs", "mouky plus další na poprášení", "volume.tablespoon.metric.culinary", "Rozšlehejte žloutek se lžící mouky.", "", "", ""},
			{"es", "agua mineral", "volume.milliliter", "Pon la bandeja sobre un litro de agua.", "", "", ""},
			{"en-US", "vegetable broth", "volume.cup.us.customary", "Blend with the remaining cup of broth.", "cup", "1", "listed"},
			{"en-US", "vegetable broth", "volume.cup.us.customary", "Blend with the remaining cup of broth concentrate.", "", "", ""},
			{"en-US", "vegetable broth", "mass.gram", "Blend with the remaining cup of broth.", "", "", ""},
			{"ro", "untură sau ulei", "volume.tablespoon.metric.culinary", "Adaugă a doua lingură de untură.", "lingură", "1", ""},
			{"ro", "untură sau ulei", "volume.liter", "Adaugă a doua lingură de untură.", "", "", ""},
			{"el", "100 g ζάχαρη", "", "Ανακατέψτε με ένα κουταλάκι του γλυκού ζάχαρη.", "ένα κουταλάκι του γλυκού", "1", "listed"},
			{"ar", "دقيق", "volume.cup.metric.culinary", "صبي كوبين من الماء.", "كوبين", "2", ""},
			{"ar", "كوب ماء", "volume.cup.metric.culinary", "يغلى كوب الماء.", "كوب", "1", ""},
			{"ko", "당근", "mass.gram", "100 g 당근즙을 넣는다.", "100 g", "100", ""},
			{"cs", "cukr", "volume.teaspoon.metric.culinary", "Pánev potřete lžičkou másla.", "", "", ""},
			{"ar", "دقيق", "volume.cup.metric.culinary", "صبي كوبين ونصف من الماء.", "كوبين ونصف", "5/2", ""},
			{"he-IL", "3 כוסות מים", "volume.cup.metric.culinary", "יחס המים הוא 1/1 - כוס אורז כוס מים.", "", "", ""},
			{"he-IL", "קמח", "volume.cup.metric.culinary", "מוסיפים את החצי כוס מים.", "חצי כוס", "1/2", ""},
			{"he-IL", "קמח", "volume.cup.metric.culinary", "מוסיפים 1 ו-3/4 כוסות מים.", "1 ו-3/4 כוסות", "7/4", ""},
			{"he-IL", "קמח", "volume.cup.metric.culinary", "מוסיפים 1 ו-3/0 כוסות מים.", "", "", ""},
			{"he-IL", "קמח", "volume.cup.metric.culinary", "הוסיפו חצי הכוס השניה.", "חצי הכוס", "1/2", ""},
			{"he-IL", "קמח", "volume.cup.metric.culinary", "השתמשו בכרבע כוס לטיגון.", "רבע כוס", "1/4", ""},
		} {
			ingredient := recipe.Ingredient{ID: "listed", Name: tc.name}
			if tc.unit != "" {
				ingredient.Quantity = simpleQty("3", tc.unit)
			}

			doc := recipe.Document{
				Language:            tc.locale,
				IngredientSections:  []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{ingredient}}},
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: tc.text}}}},
			}

			got := ingredientparser.ExtractStepAmounts(doc)["mix"]
			if tc.want == "" && len(got) == 0 {
				continue
			}

			if len(got) != 1 || got[0].IngredientRef != tc.ref || string([]rune(tc.text)[got[0].Start:got[0].End]) != tc.want ||
				got[0].Quantity.Amount.Value == nil || got[0].Quantity.Amount.Value.String() != tc.value {
				t.Errorf("%q: got %+v, want ref=%q %q = %s", tc.text, got, tc.ref, tc.want, tc.value)
			}
		}
	})

	t.Run("a shortened name supports a matching spoonful and links unique heads", func(t *testing.T) {
		for _, tc := range []struct {
			locale, name, unit, text, want, ref string
		}{
			{"en-US", "tea leaves", "volume.cup.us.customary", "Serve with a cup of tea.", "", ""},
			{"es", "pimentón dulce", "volume.teaspoon.metric.culinary", "Añade una cucharadita de pimentón.", "una cucharadita", "food"},
			{"cs", "rostlinného oleje", "volume.tablespoon.metric.culinary", "Přidáme jednu lžíci oleje.", "jednu lžíci", ""},
			{"cs", "olej na vymazání pánve", "volume.tablespoon.metric.culinary", "Rozehřejte lžičku oleje.", "", ""},
			{"pl", "oleju kokosowego", "volume.tablespoon.metric.culinary", "Rozgrzej łyżkę oleju w woku.", "łyżkę", ""},
			{"he", "מלח גס", "volume.teaspoon.metric.culinary", "מוסיפים כפית מלח.", "כפית", "food"},
		} {
			doc := recipe.Document{
				Language: tc.locale,
				IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
					{ID: "food", Name: tc.name, Quantity: simpleQty("1", tc.unit)},
				}}},
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}},
			}

			got := ingredientparser.ExtractStepAmounts(doc)["s"]
			if len(got) == 0 && tc.want == "" {
				continue
			}

			if len(got) != 1 || got[0].IngredientRef != tc.ref || string([]rune(tc.text)[got[0].Start:got[0].End]) != tc.want {
				t.Errorf("%q: got %v, want ref=%q %q", tc.text, got, tc.ref, tc.want)
			}
		}
	})

	t.Run("inflected remainder nouns retain their source wording", func(t *testing.T) {
		const spoon = "volume.tablespoon.metric.culinary"

		for _, tc := range []struct{ locale, name, text, noun string }{
			{"nl", "olie", "Voeg de resterende eetlepel olie toe.", "eetlepel"},
			{"hu", "olaj", "Add hozzá az utolsó evőkanál olajat.", "evőkanál"},
			{"da", "olie", "Tilsæt den resterende spiseskefuld olie.", "spiseskefuld"},
			{"nb", "olje", "Tilsett den siste spiseskjeen olje.", "spiseskjeen"},
			{"fi", "öljy", "Lisää viimeinen ruokalusikallinen öljyä.", "ruokalusikallinen"},
			{"el", "λάδι", "Προσθέστε την υπόλοιπη κουταλιά λάδι.", "κουταλιά"},
			{"cs", "olej", "Přidejte poslední lžíci oleje.", "lžíci"},
			{"ro", "ulei", "Adaugă ultima lingură de ulei.", "lingură"},
			{"ro", "ulei", "Adaugă a doua lingură de ulei.", "lingură"},
			{"uk", "олія", "Додайте останню столову ложку олії.", "столову ложку"},
			{"es", "aceite", "Añadir la cucharada de aceite restante.", "cucharada"},
			{"it", "olio", "Aggiungere il cucchiaio di olio rimasto.", "cucchiaio"},
			{"pt", "óleo", "Junte a colher de sopa de óleo restante.", "colher de sopa"},
			{"sv", "olja", "Tillsätt den återstående matskeden olja.", "matskeden"},
			{"pl", "olej", "Dodaj pozostałą łyżkę oleju.", "łyżkę"},
			{"ru", "масло", "Добавьте оставшуюся столовую ложку масла.", "столовую ложку"},
			{"de", "Öl", "Den restlichen Esslöffel Öl zugeben.", "Esslöffel"},
			{"fr", "huile", "Ajouter la cuillère à soupe d'huile restante.", "cuillère à soupe"},
		} {
			doc := recipe.Document{
				Language: tc.locale,
				IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
					{ID: "oil", Name: tc.name, Quantity: simpleQty("3", spoon)},
				}}},
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}},
			}

			got := ingredientparser.ExtractStepAmounts(doc)["s"]
			if len(got) != 1 || !got[0].PreserveWording || got[0].IngredientRef != "oil" ||
				got[0].Quantity.Unit != spoon || got[0].Quantity.Amount.Value == nil || *got[0].Quantity.Amount.Value != "1" ||
				string([]rune(tc.text)[got[0].Start:got[0].End]) != tc.noun {
				t.Errorf("%s %q: want one annotated tablespoon of oil, got %+v", tc.locale, tc.text, got)
			}
		}
	})

	t.Run("a definite measure agrees with the listed amount", func(t *testing.T) {
		const text = "Añade la cucharadita de sal."

		doc := recipe.Document{
			Language: "es",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "salt", Name: "sal", Quantity: simpleQty("1", "volume.teaspoon.metric.culinary")},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: text}}}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)["mix"]
		if len(got) != 1 || !got[0].PreserveWording || got[0].IngredientRef != "salt" ||
			string([]rune(text)[got[0].Start:got[0].End]) != "cucharadita" {
			t.Fatalf("unexpected definite measure: %+v", got)
		}

		doc.IngredientSections[0].Ingredients[0].Quantity.Unit = "volume.tablespoon.metric.culinary"
		if got := ingredientparser.ExtractStepAmounts(doc)["mix"]; len(got) != 0 {
			t.Errorf("mismatched measure: %+v", got)
		}
	})
	t.Run("a shortened ingredient name must be unique", func(t *testing.T) {
		doc := recipe.Document{Language: "en-US", IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
			{ID: "olive", Name: "extra virgin olive oil", Quantity: simpleQty("4", "volume.tablespoon.us.customary")},
			{ID: "chili", Name: "chili oil", Quantity: simpleQty("2", "volume.tablespoon.us.customary")},
		}}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
			{ID: "unclear", Text: "Add the remaining tablespoon of oil."},
			{ID: "ambiguous", Text: "Add a tablespoon of oil."},
			{ID: "authored", Text: "Add a tablespoon of water.", IngredientUses: []recipe.IngredientUse{{IngredientRef: "olive"}}},
			{ID: "clear", Text: "Add the remaining tablespoon of olive oil."},
		}}}}

		got := ingredientparser.ExtractStepAmounts(doc)
		if len(got) != 1 || len(got["clear"]) != 1 || got["clear"][0].IngredientRef != "olive" {
			t.Errorf("unexpected links: %+v", got)
		}
	})
	t.Run("identical measured ingredients need no guessed link", func(t *testing.T) {
		const text = "Add the remaining tablespoon of oil."

		doc := recipe.Document{Language: "en-US", IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
			{ID: "batter", Name: "oil", Quantity: simpleQty("4", "volume.tablespoon.us.customary")},
			{ID: "pan", Name: "oil", Quantity: simpleQty("2", "volume.tablespoon.us.customary")},
		}}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
			{ID: "unlinked", Text: text},
			{ID: "linked", Text: text, IngredientUses: []recipe.IngredientUse{{IngredientRef: "pan"}}},
		}}}}

		got := ingredientparser.ExtractStepAmounts(doc)
		for step, ref := range map[string]string{"unlinked": "", "linked": "pan"} {
			if spans := got[step]; len(spans) != 1 || spans[0].IngredientRef != ref || *spans[0].Quantity.Amount.Value != "1" {
				t.Errorf("%s: unexpected amount %+v", step, spans)
			}
		}

		if links := ingredientparser.ExtractStepIngredients(doc); len(links) != 0 {
			t.Errorf("unexpected inferred links: %+v", links)
		}

		doc.IngredientSections[0].Ingredients[1].Name = "oil (cold)"
		doc.IngredientSections[0].Ingredients[1].Quantity = nil

		got = ingredientparser.ExtractStepAmounts(doc)
		if spans := got["unlinked"]; len(spans) != 1 || spans[0].IngredientRef != "" || *spans[0].Quantity.Amount.Value != "1" {
			t.Errorf("a note must not decide the ingredient link: %+v", spans)
		}
	})

	t.Run("equivalents stay together when a volume convention is missing", func(t *testing.T) {
		for _, text := range []string{"Add 1 cup (240 ml) of milk.", "Add 240 ml (1 cup) of milk.", "Add 240 ml / 1 cup of milk.", "Add milk (240 ml · 1 cup)."} {
			doc := recipe.Document{Language: "en", InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "stir", Text: text}}}}}
			if got := ingredientparser.ExtractStepAmounts(doc)["stir"]; len(got) != 0 {
				t.Errorf("%q: partial measurement %+v", text, got)
			}

			doc.Language = "en-US"

			got := ingredientparser.ExtractStepAmounts(doc)["stir"]
			if len(got) != 2 || got[0].GroupSize != 2 || got[0].Quantity.Unit == got[1].Quantity.Unit {
				t.Errorf("%q: expected both measurements, got %+v", text, got)
			}
		}
	})

	t.Run("an equivalent volume identifies a regional measure", func(t *testing.T) {
		for _, test := range []struct{ locale, text, first, second string }{
			{"el", "400 ml (2 φλ. τσαγιού) γάλα.", "volume.milliliter", "volume.cup.gr"},
			{"he", "כוס שמן (240 מיליליטר)", "volume.cup.us.culinary", "volume.milliliter"},
			{"ar", "كوبان (480 مل) زيت", "volume.cup.us.culinary", "volume.milliliter"},
			{"el", "1 φλιτζ. (200 ml) λάδι", "volume.cup.gr", "volume.milliliter"},
		} {
			doc := recipe.Document{Language: test.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: test.text}}}}}

			got := ingredientparser.ExtractStepAmounts(doc)["mix"]
			if len(got) != 2 || got[0].GroupSize != 2 || got[0].Quantity.Unit != test.first || got[1].Quantity.Unit != test.second {
				t.Errorf("%q: expected both volumes, got %+v", test.text, got)
			}
		}
	})

	t.Run("cup identity needs a unique volume", func(t *testing.T) {
		doc := recipe.Document{
			Language: "el",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "oil", Name: "λάδι", Quantity: simpleQty("2", "volume.tablespoon.metric.culinary")},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
				{ID: "bare", Text: "1 φλιτζάνι λάδι"},
				{ID: "specified", Text: "1 φλιτζάνι λάδι (200 ml)"},
				{ID: "conflicting", Text: "1 φλιτζάνι λάδι (225 ml)"},
			}}},
		}

		got := ingredientparser.ExtractStepAmounts(doc)
		if len(got["bare"]) != 0 || len(got["specified"]) != 2 || got["specified"][0].Quantity.Unit != "volume.cup.gr" || len(got["conflicting"]) != 0 {
			t.Errorf("unexpected regional measures: %+v", got)
		}

		doc.IngredientSections[0].Ingredients[0].Quantity = simpleQty("2", "volume.cup.metric.culinary")

		got = ingredientparser.ExtractStepAmounts(doc)
		if len(got["bare"]) != 1 || got["bare"][0].Quantity.Unit != "volume.cup.metric.culinary" || len(got["specified"]) != 2 || got["specified"][0].Quantity.Unit != "volume.cup.gr" || len(got["conflicting"]) != 0 {
			t.Errorf("unexpected measures with a recipe cup: %+v", got)
		}
	})

	t.Run("an inflected name must identify one ingredient", func(t *testing.T) {
		doc := recipe.Document{
			Language: "pl",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "first", Name: "olej", Quantity: simpleQty("100", "volume.milliliter")},
				{ID: "second", Name: "oleju", Quantity: simpleQty("200", "volume.milliliter")},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: "Dodaj jedną łyżkę oleju."}}}},
		}
		if got := ingredientparser.ExtractStepAmounts(doc)["mix"]; len(got) != 0 {
			t.Errorf("ambiguous amount linked to %+v", got)
		}
	})

	t.Run("a shared unit scales with both range endpoints", func(t *testing.T) {
		for _, test := range []struct{ locale, text, span, ingredient, low, high string }{
			{"it", "tra due e tre litri di latte", "tra due e tre litri", "latte", "2", "3"},
			{"pt", "entre dois e três litros de leite", "entre dois e três litros", "leite", "2", "3"},
			{"sv", "mellan två och tre liter mjölk", "mellan två och tre liter", "mjölk", "2", "3"},
			{"da", "mellem to og tre liter mælk", "mellem to og tre liter", "mælk", "2", "3"},
			{"nb", "mellom to og tre liter melk", "mellom to og tre liter", "melk", "2", "3"},
			{"fi", "kaksi–kolme litraa maitoa", "kaksi–kolme litraa", "maito", "2", "3"},
			{"pl", "od dwóch do trzech litrów mleka", "od dwóch do trzech litrów", "mleko", "2", "3"},
			{"cs", "od dvou do tří litrů mléka", "od dvou do tří litrů", "mléko", "2", "3"},
			{"hu", "két–három liter tejet", "két–három liter", "tej", "2", "3"},
			{"ro", "între doi și trei litri de lapte", "între doi și trei litri", "lapte", "2", "3"},
			{"tr", "iki–üç litre süt", "iki–üç litre", "süt", "2", "3"},
			{"ru", "от двух до трёх литров молока", "от двух до трёх литров", "молоко", "2", "3"},
			{"uk", "від двох до трьох літрів молока", "від двох до трьох літрів", "молоко", "2", "3"},
			{"el", "από δύο έως τρία λίτρα γάλα", "από δύο έως τρία λίτρα", "γάλα", "2", "3"},
			{"ar", "بين 2 و 3 لتر من الحليب", "بين 2 و 3 لتر", "حليب", "2", "3"},
			{"he", "שני עד שלושה ליטרים חלב", "שני עד שלושה ליטרים", "חלב", "2", "3"},
			{"vi", "từ hai đến ba lít sữa", "từ hai đến ba lít", "sữa", "2", "3"},
			{"id", "antara dua dan tiga liter susu", "antara dua dan tiga liter", "susu", "2", "3"},
			{"ja", "牛乳を二〜三リットル加える。", "二〜三リットル", "牛乳", "2", "3"},
			{"ko", "우유 두~세 리터를 넣는다.", "두~세 리터", "우유", "2", "3"},
			{"en", "Add one liter–two liters of milk.", "one liter–two liters", "milk", "1", "2"},
			{"fr", "Ajouter 1 litre–2 litres de lait.", "1 litre–2 litres", "lait", "1", "2"},
			{"zh", "加入一升至两升牛奶。", "一升至两升", "牛奶", "1", "2"},
			{"en", "Add two to three liters of milk.", "two to three liters", "milk", "2", "3"},
			{"en", "Add half to 1½ liters of milk.", "half to 1½ liters", "milk", "1/2", "3/2"},
			{"en", "Add 1–two and a half liters of milk.", "1–two and a half liters", "milk", "1", "5/2"},
			{"en", "Add between one and three liters of milk.", "between one and three liters", "milk", "1", "3"},
			{"fr", "Verser entre un et deux litres de lait.", "entre un et deux litres", "lait", "1", "2"},
			{"de", "Zwei bis drei Liter Milch zugeben.", "Zwei bis drei Liter", "Milch", "2", "3"},
			{"es", "Añadir dos a tres litros de leche.", "dos a tres litros", "leche", "2", "3"},
			{"zh-Hant", "加入一至兩升牛奶。", "一至兩升", "牛奶", "1", "2"},
			{"th", "เติมนมหนึ่งถึงสองลิตร", "หนึ่งถึงสองลิตร", "นม", "1", "2"},
			{"nl", "Voeg twee–drie liter melk toe.", "twee–drie liter", "melk", "2", "3"},
			{"cs", "Zřeďte dvěmi až třemi litry mléka.", "dvěmi až třemi litry", "mléko", "2", "3"},
			{"id", "Tuangkan satu hingga dua liter susu.", "satu hingga dua liter", "susu", "1", "2"},
		} {
			doc := recipe.Document{
				Language:            test.locale,
				IngredientSections:  []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "milk", Name: test.ingredient, Quantity: simpleQty("4", "volume.liter")}}}},
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: test.text}}}},
			}

			spans := ingredientparser.ExtractStepAmounts(doc)["mix"]
			if len(spans) != 1 {
				t.Errorf("%q: got spans %+v", test.text, spans)
				continue
			}

			span := spans[0]

			amount := span.Quantity.Amount
			if string([]rune(test.text)[span.Start:span.End]) != test.span || span.Quantity.Unit != "volume.liter" || span.IngredientRef != "milk" ||
				amount == nil || amount.Min == nil || amount.Min.String() != test.low || amount.Max == nil || amount.Max.String() != test.high {
				t.Errorf("%q: got %+v with amount %+v", test.text, span, amount)
			}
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

func TestStepRatiosKeepBothTerms(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, batch, rate string }{
		{"en-US", "Add 500 g of flour and 10 g of salt.", "For every 500 g of flour, add 10 g of salt."},
		{"de", "500 g Mehl und 10 g Salz zugeben.", "Pro 500 g Mehl 10 g Salz zugeben."},
		{"fr", "Ajoutez 500 g de farine et 10 g de sel.", "Pour chaque tranche de 500 g de farine, ajoutez 10 g de sel."},
		{"it", "Aggiungi 500 g di farina e 10 g di sale.", "Per ogni 500 g di farina aggiungi 10 g di sale."},
		{"es", "Añade 500 g de harina y 10 g de sal.", "Por cada 500 g de harina, añade 10 g de sal."},
		{"pt-BR", "Adicione 500 g de farinha e 10 g de sal.", "Para cada 500 g de farinha, adicione 10 g de sal."},
		{"nl", "Voeg 500 g bloem en 10 g zout toe.", "Voeg per 500 g bloem 10 g zout toe."},
		{"da", "Tilsæt 500 g mel og 10 g salt.", "For hver 500 g mel tilsættes 10 g salt."},
		{"nb", "Tilsett 500 g mel og 10 g salt.", "For hver 500 g mel tilsetter du 10 g salt."},
		{"sv", "Tillsätt 500 g mjöl och 10 g salt.", "För varje 500 g mjöl tillsätter du 10 g salt."},
		{"fi", "Lisää 500 g jauhoja ja 10 g suolaa.", "Lisää jokaista 500 g jauhoja kohti 10 g suolaa."},
		{"pl", "Dodaj 500 g mąki i 10 g soli.", "Na każde 500 g mąki dodaj 10 g soli."},
		{"cs", "Přidejte 500 g mouky a 10 g soli.", "Na každých 500 g mouky přidejte 10 g soli."},
		{"ro", "Adaugă 500 g de făină și 10 g de sare.", "La fiecare 500 g de făină, adaugă 10 g de sare."},
		{"hu", "Adj hozzá 500 g lisztet és 10 g sót.", "Minden 500 g liszthez adj 10 g sót."},
		{"tr", "500 g un ve 10 g tuz ekleyin.", "Her 500 g un için 10 g tuz ekleyin."},
		{"el", "Προσθέστε 500 γρ. αλεύρι και 10 γρ. αλάτι.", "Για κάθε 500 γρ. αλεύρι προσθέστε 10 γρ. αλάτι."},
		{"ru", "Добавьте 500 г муки и 10 г соли.", "На каждые 500 г муки добавьте 10 г соли."},
		{"uk", "Додайте 500 г борошна і 10 г солі.", "На кожні 500 г борошна додайте 10 г солі."},
		{"ar", "أضف 500 غ من الدقيق و 10 غ من الملح.", "لكل 500 غ من الدقيق، أضف 10 غ من الملح."},
		{"he", "הוסיפו 500 גרם קמח. הוסיפו 10 גרם מלח.", "לכל 500 גרם קמח הוסיפו 10 גרם מלח."},
		{"th", "เติมแป้ง 500 กรัม และเกลือ 10 กรัม", "สำหรับแป้งทุก 500 กรัม ให้ใส่เกลือ 10 กรัม"},
		{"vi", "Thêm 500 g bột mì và 10 g muối.", "Cứ 500 g bột mì thì thêm 10 g muối."},
		{"id", "Tambahkan 500 g tepung dan 10 g garam.", "Untuk setiap 500 g tepung, tambahkan 10 g garam."},
		{"ja", "小麦粉500gと塩10gを加える。", "小麦粉500gにつき塩10gを加える。"},
		{"ko", "밀가루 500g과 소금 10g을 넣는다.", "밀가루 500g당 소금 10g을 넣는다."},
		{"zh", "加入500克面粉和10克盐。", "每500克面粉加入10克盐。"},
	} {
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "batch", Text: tc.batch}, {ID: "rate", Text: tc.rate}}}}}

		amounts := ingredientparser.ExtractStepAmounts(doc)
		if spans := amounts["batch"]; len(spans) != 2 || spans[0].Quantity.Unit != "mass.gram" || spans[1].Quantity.Unit != "mass.gram" || *spans[0].Quantity.Amount.Value != "500" || *spans[1].Quantity.Amount.Value != "10" {
			t.Errorf("%s %q: batch amounts %v", tc.locale, tc.batch, spans)
		}

		if spans := amounts["rate"]; len(spans) > 0 {
			t.Errorf("%s %q: scaled ratio %v", tc.locale, tc.rate, spans)
		}
	}
}

func TestStepExpressions(t *testing.T) {
	t.Parallel()

	type measure struct {
		text  string
		value recipe.Rational
		unit  string
	}

	const (
		cup     = "volume.cup.us.customary"
		usSpoon = "volume.tablespoon.us.customary"
		krCup   = "volume.cup.kr"
		jpCup   = "volume.cup.jp"
		tsp     = "volume.teaspoon.metric.culinary"
		spoon   = "volume.tablespoon.metric.culinary"
		g       = "mass.gram"
		kg      = "mass.kilogram"
		oz      = "mass.ounce.avoirdupois"
		ml      = "volume.milliliter"
		cl      = "volume.centiliter"
		dl      = "volume.deciliter"
		l       = "volume.liter"
	)

	for _, tc := range []struct {
		locale, text string
		want         []measure
		groupSize    int
	}{
		{"en-US", "Add 1 cup plus one tablespoon of sugar.", []measure{{"1 cup", "1", cup}, {"one tablespoon", "1", usSpoon}}, 2},
		{"en-US", "Add 1 + 1/2 cups of sugar.", []measure{{"1 + 1/2 cups", "3/2", cup}}, 0},
		{"en-US", "Add 1 + 1/0 cups of sugar.", nil, 0},
		{"ro", "Puneți 200 de mililitri de apă și 100 de grame de mălai.", []measure{{"200 de mililitri", "200", ml}, {"100 de grame", "100", g}}, 0},
		{"ja", "米2合に対して塩小さじ1、砂糖大さじ2、酢大さじ4。", nil, 0},
		{"ja", "バター15gと塩小さじ1/3を入れる。", []measure{{"15g", "15", g}, {"小さじ1/3", "1/3", tsp}}, 0},
		{"he", "כוס שמן (225 מיליליטר)", nil, 0},
		{"ru", "Налить полтора стакана воды (300 мл).", nil, 0},
		{"en-US", "Add one cup plus 1 tablespoon of sugar.", []measure{{"one cup", "1", cup}, {"1 tablespoon", "1", usSpoon}}, 2},
		{"en-US", "Add 1 cup (8 oz / 225 g) of sugar.", []measure{{"1 cup", "1", cup}, {"8 oz", "8", oz}, {"225 g", "225", g}}, 3},
		{"en-US", "Add 1 cup (about 200 g) of sugar.", []measure{{"1 cup", "1", cup}, {"200 g", "200", g}}, 2},
		{"ko", "물 1컵(약 200 ml)을 넣으세요.", []measure{{"1컵", "1", krCup}, {"200 ml", "200", ml}}, 2},
		{"ko", "용기 5개에 밥을 각각 120~140g(1/2공기~2/3공기)씩 담습니다.", nil, 0},
		{"ja", "水カップ1+1/2を鍋に入れる。", []measure{{"カップ1+1/2", "3/2", jpCup}}, 0},
		{"ja", "水カップ1+1/0を鍋に入れる。", nil, 0},
		{"ja", "メープルシロップ 250グラム (x 1)", nil, 0},
		{"id", "Olesi loyang roti 900g (sekitar 23 x 13 cm) dengan minyak.", nil, 0},
		{"id", "Bagi adonan menjadi bola-bola kecil seberat sekitar 15 gram (sekitar 20 bola).", nil, 0},
		{"pt-BR", "Em uma panela grande (4L ou mais), derreta 25g de manteiga.", []measure{{"25g", "25", g}}, 0},
		{"nl", "Snipper ca. 1 el (bij 4p) heel fijn.", nil, 0},
		{"fr", "Ajoutez 50 g (soit 5 cl) d’eau.", []measure{{"50 g", "50", g}, {"5 cl", "5", cl}}, 2},
		{"pl", "Dodaj 80 ml (czyli 1/3 szklanki) wody.", nil, 0},
		{"pt-PT", "Adicione a cerveja e 2 colheres de sopa de vinagre.", []measure{{"2 colheres de sopa", "2", spoon}}, 0},
		{"en-US", "Add 1 cup or 125 g of sugar.", []measure{{"1 cup", "1", cup}, {"125 g", "125", g}}, 2},
		{"en-US", "Add 1 cup plus 1/0 tbsp sugar, then add 10 g of salt.", []measure{{"10 g", "10", g}}, 0},
		{"en", "Add 1 cup plus 15 ml of milk, then add 10 g of salt.", []measure{{"10 g", "10", g}}, 0},
		{"en", "Add 1 cup or 125 g of sugar.", nil, 0},
		{"en", "Add 125 g or 1 cup of sugar.", nil, 0},
		{"en-US", "Add 1 kg × 2 g of seasoning.", nil, 0},
		{"en-US", "Add 1 cup plus 2 glugs of milk.", nil, 0},
		{"en-US", "Add 2 glugs plus 1 cup of milk.", nil, 0},
		{"en-US", "Use enough for 2 servings (3⅓ cups, 500 g).", nil, 0},
		{"en-US", "Use 1 tbsp of filling in the very center of each wrapper.", nil, 0},
		{"es", "Pon 1 cucharada de relleno justo en el centro de cada empanadilla.", nil, 0},
		{"en-US", "Add 10 g salt per 500 g flour, then add 30 g oil.", []measure{{"30 g", "30", g}}, 0},
		{"en-US", "To each bowl, add 1 cup rice, 2 oz beans. Reserve 3 tbsp sauce.", []measure{{"3 tbsp", "3", usSpoon}}, 0},
		{"en-US", "Mix in 5 cups of flour, 1 cup at a time.", []measure{{"5 cups", "5", cup}}, 0},
		{"en-US", "Mix in 5 cups of flour, 1 cup at a time. Dust with sugar per serving.", []measure{{"5 cups", "5", cup}}, 0},
		{"en-US", "Mix in 5 cups of flour, one cup of flour at a time.", []measure{{"5 cups", "5", cup}}, 0},
		{"en-US", "The bowl holds 1 L 250 ml. Pour in 300 ml milk.", []measure{{"300 ml", "300", ml}}, 0},
		{"en-US", "Reserve 30 g salt, 10 g per 500 g flour.", []measure{{"30 g", "30", g}}, 0},
		{"fi", "Sekoita suolaa 1 rkl / 2 l vettä. Lisää 100 g voita.", []measure{{"100 g", "100", g}}, 0},
		{"en-US", "Stir in 1 tbsp / 15 ml of oil.", []measure{{"1 tbsp", "1", usSpoon}, {"15 ml", "15", ml}}, 2},
		{"en-US", "Mix 1 tbsp / 20 ml of oil and 100 g flour.", []measure{{"100 g", "100", g}}, 0},
		{"ja", "型に油大さじ1を薄く塗る。生地に油大さじ2を加える。", []measure{{"大さじ2", "2", spoon}}, 0},
		{"ko", "팬에 버터 20g을 바른다. 버터 30g을 넣는다.", []measure{{"30g", "30", g}}, 0},
		{"ar", "يحتوي كل كوب على حوالي 15 غ من السكر.", nil, 0},
		{"en-US", "Mix the flour with water (about ⅔ cup / 100 ml).", []measure{{"⅔ cup", "2/3", cup}, {"100 ml", "100", ml}}, 2},
		{"en-US", "Grease the pan with 20 g butter, 10 g flour and 5 g cocoa. Mix in 30 g sugar.", []measure{{"30 g", "30", g}}, 0},
		{"en-US", "Grease the pan with 20 g butter, then dust with 10 g flour.", nil, 0},
		{"en-US", "Brush the sides of the loaf pan with 10 g butter and add 20 g sugar to the batter.", []measure{{"20 g", "20", g}}, 0},
		{"en-US", "Grease the bottom and sides of the springform pan with 10 g butter.", nil, 0},
		{"sv", "Smörj kakformen med 15 g smör. Rör ner 25 g smör.", []measure{{"25 g", "25", g}}, 0},
		{"ru", "Возьмите банку на поллитра. Добавьте поллитра молока.", []measure{{"поллитра", "1/2", l}}, 0},
		{"ar", "أضف كل من 100 غ من السكر و200 غ من الدقيق.", []measure{{"100 غ", "100", g}, {"200 غ", "200", g}}, 0},
		{"ru", "Запекайте по часу на полкило мяса. Добавьте полкилограмма томатов.", []measure{{"полкилограмма", "1/2", kg}}, 0},
		{"uk", "Запікайте 45 хвилин на 1 кг. Додайте 2 столових ложки олії.", []measure{{"2 столових ложки", "2", spoon}}, 0},
		{"hu", "Keverj hozzá 2 evőkanálnyit és 3 decilitert a tejből.", []measure{{"2 evőkanálnyit", "2", spoon}, {"3 decilitert", "3", dl}}, 0},
		{"he", "מוסיפים 10 ג׳ חמאה ו-15 גר' סוכר. מוסיפים 2 ג׳ינג׳ר.", []measure{{"10 ג׳", "10", g}, {"15 גר'", "15", g}}, 0},
		{"ar", "ضعي في كل كوب 15 غ من الزبدة، ثم أضيفي 100 غ من السكر إلى العجين.", []measure{{"100 غ", "100", g}}, 0},
		{"fi", "Proteiinia 12 g / 100 g. Lisää 30 g voita.", []measure{{"30 g", "30", g}}, 0},
		{"pt-BR", "Use 20 g de sal por litro de água. Misture 5 g de açúcar.", []measure{{"5 g", "5", g}}, 0},
		{"ru", "На один слой нужно 20 г крема. Добавьте 50 г сахара.", []measure{{"50 г", "50", g}}, 0},
		{"ja", "500ml容量の瓶に牛乳を200ml注ぐ。", []measure{{"200ml", "200", ml}}, 0},
		{"en-US", "Add 15 ml (one tablespoon) of neutral oil.", []measure{{"15 ml", "15", ml}, {"one tablespoon", "1", usSpoon}}, 2},
		{"es", "Añade dos más 3 cucharadas de aceite.", nil, 0},
		{"es", "Añade 2 cucharadas de aceite más 3 cucharadas de vinagre.", []measure{{"2 cucharadas", "2", spoon}, {"3 cucharadas", "3", spoon}}, 0},
		{"da", "Brug en halv spsk pr klump.", nil, 0},
		{"he", "תקבלו 2 צנצנות של חצי ליטר.", nil, 0},
		{"ar", "من كل طبقة: كوب خس، نصف كوب من الفاصوليا.", nil, 0},
		{"zh", "每一面大约半茶匙盐。", nil, 0},
		{"ru", "Оставить 1 ч. л. сахара для посыпки при подаче.", []measure{{"1 ч. л.", "1", tsp}}, 0},
		{"ru", "При подаче добавьте столовую ложку сметаны.", nil, 0},
		{"es", "Añade 40 g de harina y divide la masa en 4 barras de 200 g.", []measure{{"40 g", "40", g}}, 0},
		{"uk", "На 2 літри води додайте 20 г солі. Залиште 100 мл відвару.", []measure{{"100 мл", "100", ml}}, 0},
		{"uk", "Влийте 2 літри води, додайте 20 г солі.", []measure{{"2 літри", "2", l}, {"20 г", "20", g}}, 0},
		{"ja", "生地が500gなら塩は5g。牛乳100mlを加える。", []measure{{"100ml", "100", ml}}, 0},
		{"fi", "Tee noin 30 g:n kokoisia palloja. Lisää n.1 tl suolaa.", []measure{{"1 tl", "1", tsp}}, 0},
		{"fi", "Kuullota sipuli 2 teelusikallisessa öljyä. Lisää 2 tl hunajaa.", []measure{{"2 teelusikallisessa", "2", tsp}, {"2 tl", "2", tsp}}, 0},
		{"it", "Aggiungere 10 g di sale e quattro cucchiaiate d'olio.", []measure{{"10 g", "10", g}, {"quattro cucchiaiate", "4", spoon}}, 0},
		{"cs", "Vmíchejte obě lžičky soli a 20 g cukru.", []measure{{"obě lžičky", "2", tsp}, {"20 g", "20", g}}, 0},
		{"sv", "Häll i en smord form (ca 1,5 liter). Tillsätt 2 dl vatten.", []measure{{"2 dl", "2", dl}}, 0},
		{"nl", "Breng in een pan 1 liter azijn en 500 ml water aan de kook.", []measure{{"1 liter", "1", l}, {"500 ml", "500", ml}}, 0},
		{"en-US", "Reserve 3 tbsp of oil, then add 1 tbsp to each pan.", []measure{{"3 tbsp", "3", usSpoon}}, 0},
		{"en-US", "For the 1:1 syrup, dissolve 100 g sugar in 100 ml water.", []measure{{"100 g", "100", g}, {"100 ml", "100", ml}}, 0},
		{"en-US", "Reserve 1 tbsp of oil and add 1 tsp to each bowl.", []measure{{"1 tbsp", "1", usSpoon}}, 0},
		{"en-US", "Use 2 tbsp for every 500 g flour. Stir in 5 g sugar.", []measure{{"5 g", "5", g}}, 0},
		{"en-US", "For every 500 g flour, add 10 g salt and 2 g yeast.", nil, 0},
		{"en-US", "For every 500 g flour, add 10 g salt, 15 g sugar and 2 g yeast. Reserve 40 g butter.", []measure{{"40 g", "40", g}}, 0},
		{"ja", "小麦粉500gにつき塩10gと砂糖15gを加える。", nil, 0},
		{"zh", "每500克面粉加入10克盐和15克糖。", nil, 0},
		{"ru", "Соль: 2 ч. л. (на 1 л). Добавьте 200 мл воды.", []measure{{"200 мл", "200", ml}}, 0},
		{"fr", "Par personne : ½ cc de cumin, ¼ de cube de bouillon et 20 ml d'eau.", nil, 0},
		{"nl", "Verdeel 1 el pasta (pistache of chocolade) per koekje.", nil, 0},
		{"el", "Βάλτε σε κάθε πιάτο 1/3 φλιτζανιού ρύζι και 1 κουταλιά της σούπας λάδι.", nil, 0},
		{"ar", "املأ كل قالب صغير بحوالي 50 غ من الحشوة. أضف كل الدقيق مع 100 غ من السكر.", []measure{{"100 غ", "100", g}}, 0},
		{"en-US", "Mix 1 tbsp of salt plus 2 g of pepper per portion.", nil, 0},
		{"en-US", "Add two tablespoons of sugar.", []measure{{"two tablespoons", "2", usSpoon}}, 0},
		{"pt-BR", "Junte duas colheres de sopa de açúcar e uma de vinagre.", []measure{{"duas colheres de sopa", "2", spoon}, {"uma", "1", spoon}}, 2},
	} {
		doc := recipe.Document{Language: tc.locale, IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "sugar", Name: "sugar", Quantity: simpleQty("300", "mass.gram")}}}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "step", Text: tc.text}}}}}

		spans := ingredientparser.ExtractStepAmounts(doc)["step"]
		if len(spans) != len(tc.want) {
			t.Errorf("%s %q: got %v, want %v", tc.locale, tc.text, spans, tc.want)
			continue
		}

		for i, span := range spans {
			want := tc.want[i]

			got := string([]rune(tc.text)[span.Start:span.End])
			if got != want.text || span.Quantity.Unit != want.unit || span.Quantity.Amount.Value == nil ||
				*span.Quantity.Amount.Value != want.value || (i == 0 && span.GroupSize != tc.groupSize) || (i > 0 && span.GroupSize != 0) {
				t.Errorf("%s %q: got %q %+v, want %+v in group of %d", tc.locale, tc.text, got, span, want, tc.groupSize)
			}
		}
	}
}

func TestSharedMeasuresAndServingScope(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, first, second, heading, text, measure string }{
		{"en-US", "salt", "pepper", "Per serving", "Add one teaspoon each of salt and pepper.", "one teaspoon"},
		{"de", "Salz", "Pfeffer", "Pro Person", "Je einen Teelöffel Salz und Pfeffer dazugeben.", "einen Teelöffel"},
		{"fr", "sel", "sucre", "Par portion", "Ajoutez une cuillère à café de chacun des ingrédients, le sel et le sucre.", "une cuillère à café"},
		{"es", "sal", "azúcar", "Por persona", "Añade una cucharadita de cada ingrediente, sal y azúcar.", "una cucharadita"},
		{"it", "sale", "zucchero", "Per porzione", "Unire un cucchiaino di ciascun ingrediente, sale e zucchero.", "un cucchiaino"},
		{"pt-BR", "sal", "açúcar", "Por pessoa", "Junte uma colher de chá de cada ingrediente, sal e açúcar.", "uma colher de chá"},
		{"nl", "zout", "suiker", "Per persoon", "Voeg van zout en suiker elk een theelepel toe.", "een theelepel"},
		{"sv", "salt", "socker", "Per person", "Tillsätt en tesked vardera av salt och socker.", "en tesked"},
		{"da", "salt", "sukker", "Pr. portion", "Tilsæt en teskefuld af hver af ingredienserne, salt og sukker.", "en teskefuld"},
		{"nb", "salt", "sukker", "Pr. person", "Tilsett en teskje av hver av ingrediensene, salt og sukker.", "en teskje"},
		{"fi", "suola", "sokeri", "Per annos", "Lisää suolaa ja sokeria, kumpaakin yksi teelusikallinen.", "yksi teelusikallinen"},
		{"pl", "sól", "cukier", "Na osobę", "Dodaj po jednej łyżeczce soli i cukru.", "jednej łyżeczce"},
		{"cs", "sůl", "cukr", "Na porci", "Přidejte po jedné lžičce soli a cukru.", "jedné lžičce"},
		{"hu", "ecet", "olaj", "Adagonként", "Ecetből és olajból is egy evőkanál szükséges.", "egy evőkanál"},
		{"ro", "sare", "zahăr", "Pe porție", "Se adaugă câte o linguriță de sare și zahăr.", "o linguriță"},
		{"tr", "tuz", "şeker", "Kişi başına", "Tuz ve şekerin her birinden bir çay kaşığı ekleyin.", "bir çay kaşığı"},
		{"el", "αλάτι", "ζάχαρη", "Ανά άτομο", "Προσθέστε από ένα κουταλάκι του γλυκού αλάτι και ζάχαρη.", "ένα κουταλάκι του γλυκού"},
		{"ru", "соль", "сахар", "На человека", "Добавьте по одной чайной ложке соли и сахара.", "одной чайной ложке"},
		{"uk", "сіль", "цукор", "На особу", "Додайте по одній чайній ложці солі й цукру.", "одній чайній ложці"},
		{"ar", "ملح", "سكر", "لكل شخص", "أضف ملعقة صغيرة من كل من الملح والسكر.", "ملعقة صغيرة"},
		{"he", "מלח", "סוכר", "למנה", "מוסיפים כפית מכל אחד מהמרכיבים, מלח וסוכר.", "כפית"},
		{"th", "เกลือ", "น้ำตาล", "ต่อคน", "ใส่เกลือและน้ำตาลอย่างละหนึ่งช้อนชา", "หนึ่งช้อนชา"},
		{"vi", "muối", "đường", "Mỗi phần", "Thêm muối và đường, mỗi loại một muỗng cà phê.", "một muỗng cà phê"},
		{"id", "garam", "gula", "Per orang", "Masukkan garam dan gula masing-masing satu sendok makan.", "satu sendok makan"},
		{"ja", "塩", "砂糖", "1人分", "塩と砂糖を各小さじ一杯入れる。", "小さじ一杯"},
		{"ko", "소금", "설탕", "1인분", "소금과 설탕을 각각 한 작은술씩 넣는다.", "한 작은술"},
		{"zh", "盐", "糖", "每份", "盐和糖各一茶匙。", "一茶匙"},
	} {
		doc := recipe.Document{
			Language:           tc.locale,
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "first", Name: tc.first}, {ID: "second", Name: tc.second}}}},
			InstructionSections: []recipe.InstructionSection{
				{Steps: []recipe.Step{{ID: "portion", Title: tc.heading, Text: tc.text}, {ID: "batch", Text: tc.text}}},
				{Title: tc.heading, Steps: []recipe.Step{{ID: "section", Text: tc.text}}},
			},
		}
		got := ingredientparser.ExtractStepAmounts(doc)

		spans := got["batch"]
		unit := "volume.teaspoon.metric.culinary"

		switch tc.locale {
		case "en-US":
			unit = "volume.teaspoon.us.customary"
		case "hu", "id":
			unit = "volume.tablespoon.metric.culinary"
		}

		if len(got) != 1 || len(spans) != 1 || spans[0].Quantity.Unit != unit || spans[0].IngredientRef != "" || spans[0].Quantity.Amount.Value == nil || *spans[0].Quantity.Amount.Value != "1" || string([]rune(tc.text)[spans[0].Start:spans[0].End]) != tc.measure {
			t.Errorf("%s %q: want only the whole-batch %q without a single ingredient link, got %+v", tc.locale, tc.text, tc.measure, got)
		}
	}
}

func TestStepMeasureBindings(t *testing.T) {
	t.Parallel()

	const (
		gram       = "mass.gram"
		ml         = "volume.milliliter"
		dl         = "volume.deciliter"
		liter      = "volume.liter"
		usCup      = "volume.cup.us.customary"
		cup240     = "volume.cup.us.culinary"
		usTbsp     = "volume.tablespoon.us.customary"
		usTsp      = "volume.teaspoon.us.customary"
		metricTbsp = "volume.tablespoon.metric.culinary"
		metricTsp  = "volume.teaspoon.metric.culinary"
	)

	type binding struct {
		source, value, unit, ref string
		groupSize                int
	}

	for _, tc := range []struct {
		locale      string
		ingredients []string
		text        string
		want        []binding
	}{
		{"ko", []string{"사과", "와인"}, "와인 50ml와 사과 100g을 넣는다.", []binding{{"50ml", "50", ml, "와인", 0}, {"100g", "100", gram, "사과", 0}}},
		{"en-US", nil, "Stir in two tablespoons of bamboo shoots.", []binding{{"two tablespoons", "2", usTbsp, "", 0}}},
		{"en-US", nil, "Add one cup of steel-cut oats.", []binding{{"one cup", "1", usCup, "", 0}}},
		{"en-US", nil, "Add one cup of wood ear mushrooms.", []binding{{"one cup", "1", usCup, "", 0}}},
		{"fi", nil, "Lisää yksi ruokalusikallinen puuroa.", []binding{{"yksi ruokalusikallinen", "1", metricTbsp, "", 0}}},
		{"zh", nil, "加入一大匙木薯粉。", []binding{{"一大匙", "1", metricTbsp, "", 0}}},
		{"he", nil, "מוסיפים כף בצל.", []binding{{"כף", "1", metricTbsp, "", 0}}},
		{"he", nil, "מוסיפים כפית לימון.", []binding{{"כפית", "1", metricTsp, "", 0}}},
		{"en-US", []string{"sugar"}, "Add an extra tablespoon of sugar.", nil},
		{"nl", []string{"olie"}, "Voeg een tweede eetlepel olie toe.", nil},
		{"en-US", nil, "Pour 1 cup of stock into a 2 L pot. Stir in 40 g butter.", []binding{{"1 cup", "1", usCup, "", 0}, {"40 g", "40", gram, "", 0}}},
		{"en-US", nil, "Mix 40 g flour and divide into 4 balls.", []binding{{"40 g", "40", gram, "", 0}}},
		{"pt", nil, "Em uma panela com água abundante, adicione 1 colher de sopa de sal. Quando ferver, cozinhe o macarrão.", nil},
		{"ar", nil, "في وقت التحضير أضف 25 غ من السكر قبل وقت الطهي.", []binding{{"25 غ", "25", gram, "", 0}}},
		{"cs", nil, "Smíchejte 200 ml vývaru, špetku šafránu, lžíci kukuřičného škrobu.", []binding{{"200 ml", "200", ml, "", 0}, {"lžíci", "1", metricTbsp, "", 0}}},
		{"he", nil, "מערבבים 2 כפות סויה, כף מיץ לימון/ליים, כפית ג׳ינג׳ר.", []binding{
			{"2 כפות", "2", metricTbsp, "", 0},
			{"כף", "1", metricTbsp, "", 0},
			{"כפית", "1", metricTsp, "", 0},
		}},
		{"ro", []string{"unt"}, "Unge cu 10 g de unt o formă. Adaugă 30 g de unt.", []binding{{"30 g", "30", gram, "unt", 0}}},
		{"en-US", []string{"oil"}, "Grease the pan with the remaining tablespoon of oil. Add a tablespoon of oil to the batter.", []binding{{"a tablespoon", "1", usTbsp, "oil", 0}}},
		{"en-US", []string{"oil"}, "Use 1 tbsp (15 ml) of oil to grease the pan.", nil},
		{"en-US", []string{"butter", "flour"}, "Grease a baking sheet with 20 g butter and 10 g flour. Stir in 50 g flour.", []binding{{"50 g", "50", gram, "flour", 0}}},
		{"en-US", []string{"butter", "flour"}, "Grease a baking dish with 20 g butter and dust with 10 g flour.", nil},
		{"en-US", []string{"butter", "flour"}, "Brush the bread on the tray with 20 g butter and add 10 g flour.", []binding{{"20 g", "20", gram, "butter", 0}, {"10 g", "10", gram, "flour", 0}}},
		{"en-US", []string{"butter"}, "Brush the contents of the pan with 20 g butter.", []binding{{"20 g", "20", gram, "butter", 0}}},
		{"en-US", []string{"butter"}, "Brush the pastry sheet with 20 g butter.", []binding{{"20 g", "20", gram, "butter", 0}}},
		{"it", []string{"burro"}, "Ungi il fondo dello stampo con 20 g di burro.", nil},
		{"ja", []string{"油"}, "型に油を大さじ1塗る。", nil},
		{"ko", []string{"버터"}, "팬에 버터를 20g 바른다.", nil},
		{"vi", []string{"dầu ăn"}, "Cho 2 thìa cà phê dầu ăn tráng đều chảo.", nil},
		{"vi", []string{"dầu ăn"}, "Cho 2 thìa cà phê dầu ăn vào chảo.", []binding{{"2 thìa cà phê", "2", metricTsp, "dầu ăn", 0}}},
		{"cs", []string{"olej na vymazání pánve"}, "Rozehřejte lžičku oleje.", nil},
		{"de", []string{"Butter"}, "Die Form mit 1 EL Butter einfetten. Dann 20 g Butter schmelzen.", []binding{{"20 g", "20", gram, "Butter", 0}}},
		{"it", []string{"olio"}, "Ungi lo stampo con un cucchiaio di olio e aggiungi 30 ml di olio.", []binding{{"30 ml", "30", ml, "olio", 0}}},
		{"he", []string{"חמאה"}, "שמנו את התבנית ב־20 גרם חמאה.", nil},
		{"ja", []string{"油"}, "型に油大さじ1を塗る。生地に油大さじ2を加える。", []binding{{"大さじ2", "2", metricTbsp, "油", 0}}},
		{"zh-Hans", []string{"油"}, "用1大勺油涂抹模具内壁。将2大勺油拌入面糊中。", []binding{{"2大勺", "2", metricTbsp, "油", 0}}},
		{"en-US", []string{"oil"}, "Add 1 tablespoon of avocado oil, then add the remaining tablespoon of avocado oil.", []binding{{"1 tablespoon", "1", usTbsp, "oil", 0}, {"tablespoon", "1", usTbsp, "oil", 0}}},
		{"en-US", []string{"vegetable oil", "sesame oil"}, "Add the remaining tablespoon of oil.", []binding{{"tablespoon", "1", usTbsp, "", 0}}},
		{"en-US", []string{"sugar"}, "Add 20 g to the saucepan, then stir in the sugar.", []binding{{"20 g", "20", gram, "", 0}}},
		{"en-US", []string{"salt", "pepper"}, "Season with salt and pepper (about ¼ tsp each).", []binding{{"¼ tsp", "1/4", usTsp, "", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "For each bowl, add one teaspoon each of oil and vinegar.", nil},
		{"en-US", []string{"oil", "vinegar"}, "Add 1 tsp each of oil and vinegar to each bowl.", nil},
		{"en-US", []string{"oil", "vinegar"}, "Add 1 tsp each of oil and vinegar, one teaspoon at a time.", []binding{{"1 tsp", "1", usTsp, "", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Mix one tablespoon each of oil and vinegar. 1 tbsp oil, 1 tbsp vinegar. Add 20 g sugar.", []binding{
			{"one tablespoon", "1", usTbsp, "", 3},
			{"1 tbsp", "1", usTbsp, "oil", 0},
			{"1 tbsp", "1", usTbsp, "vinegar", 0},
			{"20 g", "20", gram, "", 0},
		}},
		{"en-US", []string{"oil", "vinegar"}, "Mix 1 tsp each of oil and vinegar. Add 1 tsp oil, 1 tsp vinegar to each bowl.", []binding{{"1 tsp", "1", usTsp, "", 0}}},
		{"en-US", []string{"oil"}, "Add 1 tsp or two.", nil},
		{"es", []string{"sal"}, "Añade una cucharada de café de sal y 2 g de pimienta.", []binding{{"2 g", "2", gram, "", 0}}},
		{"ru", []string{"соль"}, "Добавьте 1 чайную ложку с горкой соли.", []binding{{"1 чайную ложку", "1", metricTsp, "", 0}}},
		{"he", []string{"מלח", "פלפל"}, "מוסיפים כפית מלח וכפית שטוחה פלפל.", []binding{{"כפית", "1", metricTsp, "מלח", 0}}},
		{"fr", []string{"sel"}, "Ajoutez une cuillère à café rase de sel.", nil},
		{"hu", []string{"olívaolaj"}, "Egy evőkanál olívaolajon pirítsuk meg.", []binding{{"Egy evőkanál", "1", metricTbsp, "olívaolaj", 0}}},
		{"ro", []string{"- ghimbir"}, "Adaugă o lingură de ghimbir tocat.", []binding{{"o lingură", "1", metricTbsp, "- ghimbir", 0}}},
		{"en-US", nil, "Add 1 tsp oil, 2 tbsp vinegar per serving.", nil},
		{"en-US", nil, "Combine 1 tsp oil, one tablespoon vinegar per serving.", nil},
		{"en-US", nil, "Add 1 tsp oil, reserve 2 tbsp vinegar per serving.", []binding{{"1 tsp", "1", usTsp, "", 0}}},
		{"en-US", nil, "Cover with one litre (about 4 cups) of water.", []binding{{"one litre", "1", liter, "", 2}, {"4 cups", "4", usCup, "", 0}}},
		{"es", []string{"queso"}, "Añade una lata de 400 g de tomate y 50 g de queso.", []binding{{"50 g", "50", gram, "queso", 0}}},
		{"hu", []string{"cukor"}, "Poharanként 10 g cukor kell.", nil},
		{"hu", nil, "Kilónként 20 dkg sót adok hozzá (1 kg paprikához 20 dkg sót).", nil},
		{"hu", nil, "20 dkg sót mérünk (1 kg esetén 20 dkg só, így 1,2 kg lesz).", nil},
		{"en-US", nil, "Use 10 g per serving (10 g for one serving, 40 g in total).", []binding{{"40 g", "40", gram, "", 0}}},
		{"en-US", nil, "Use 10 g per serving. Add 10 g sugar (10 g brown sugar) to the dough.", []binding{{"10 g", "10", gram, "", 0}, {"10 g", "10", gram, "", 0}}},
		{"es", []string{"1 cucharada de pesto"}, "Añade una cucharada de pesto.", []binding{{"una cucharada", "1", metricTbsp, "1 cucharada de pesto", 0}}},
		{"es", []string{"1 cucharada de pesto rojo"}, "Añade una cucharada de pesto.", nil},
		{"tr", []string{"peynir"}, "Her yufkanın ortasına 30 g peynir koyun.", nil},
		{"ja", nil, "炊飯器の２合の目盛りまで水を注ぐ。", nil},
		{"en-US", []string{"oil"}, "Use 1 tbsp per jar and 4 tbsp in total.", []binding{{"4 tbsp", "4", usTbsp, "", 0}}},
		{"en-US", []string{"sugar"}, "Add 70 g sugar to each jar (280 g sugar in total).", []binding{{"280 g", "280", gram, "sugar", 0}}},
		{"en-US", []string{"oil"}, "Add 1 tsp each of the three times you stir.", nil},
		{"en-US", []string{"milk"}, "Cut each peach into 4 pieces and add to the bowl with 200 ml milk.", []binding{{"200 ml", "200", ml, "milk", 0}}},
		{"da", []string{"sukker", "vand"}, "Bland sukker og en spiseskefuld vand eller to.", nil},
		{"pl", []string{"cukier"}, "Do każdego słoika o pojemności 500 ml dodaj 70 g cukru. Łącznie użyj 280 g cukru.", []binding{{"280 g", "280", gram, "cukier", 0}}},
		{"pl", []string{"sól", "pieprz"}, "Do każdej miski dodaj po jednej łyżeczce soli i pieprzu.", nil},
		{"ja", []string{"油"}, "油を小さじ1ぐらいずつ加える。", nil},
		{"ko", []string{"설탕", "미림", "간장"}, "설탕, 미림, 간장을 각각 1큰술씩 넣는다. 1 큰술 설탕 1 큰술 미림 1 큰술 간장", []binding{
			{"1큰술", "1", metricTbsp, "", 4},
			{"1 큰술", "1", metricTbsp, "설탕", 0},
			{"1 큰술", "1", metricTbsp, "미림", 0},
			{"1 큰술", "1", metricTbsp, "간장", 0},
		}},
		{"ko", []string{"소금", "설탕"}, "각 그릇에 소금과 설탕을 각각 한 작은술씩 넣는다.", nil},
		{"zh-TW", []string{"水", "太白粉"}, "一大匙水＋半茶匙太白粉攪拌均勻。", []binding{{"一大匙", "1", metricTbsp, "水", 0}, {"半茶匙", "1/2", metricTsp, "太白粉", 0}}},
		{"zh-TW", []string{"花椒油"}, "可再加一湯匙花椒油及少許花椒粉。", []binding{{"一湯匙", "1", metricTbsp, "花椒油", 0}}},
		{"he", []string{"שמן זית"}, "כוס שמן זית (240 מיליליטר)", []binding{{"כוס", "1", cup240, "שמן זית", 2}, {"240 מיליליטר", "240", ml, "שמן זית", 0}}},
		{"he", []string{"מלח"}, "מתחילים מחצי כפית מלח.", []binding{{"חצי כפית", "1/2", metricTsp, "מלח", 0}}},
		{"fi", nil, "Lisää kaksi teelusikallista vaahterasiirappia.", []binding{{"kaksi teelusikallista", "2", metricTsp, "", 0}}},
		{"en-US", nil, "Add one tablespoon of hoisin sauce and one tablespoon of soy sauce.", []binding{{"one tablespoon", "1", usTbsp, "", 0}, {"one tablespoon", "1", usTbsp, "", 0}}},
		{"en-US", []string{"vinegar"}, "Add one tablespoon of vinegar and one tablespoon of ponzu.", []binding{{"one tablespoon", "1", usTbsp, "vinegar", 0}, {"one tablespoon", "1", usTbsp, "", 0}}},
		{"en-US", []string{"vinegar"}, "Combine 20 ml vinegar and a tablespoon of ponzu.", []binding{{"20 ml", "20", ml, "vinegar", 0}, {"a tablespoon", "1", usTbsp, "", 0}}},
		{"en-US", []string{"stock"}, "In a 5 quart slow cooker, mix 2 cups stock and a teaspoon of miso.", []binding{{"2 cups", "2", usCup, "stock", 0}, {"a teaspoon", "1", usTsp, "", 0}}},
		{"en-US", nil, "Add one tablespoon of hoisin sauce, one tablespoon of soy sauce per serving.", nil},
		{"fr", nil, "Ajoutez, par personne, ½ cs de beurre et ½ cs d’huile.", nil},
		{"fr", nil, "Par personne : ½ gousse d’ail, du poivre, 1 cs de vinaigre. Incorporez 150 g de farine.", []binding{{"150 g", "150", gram, "", 0}}},
		{"cs", []string{"cukr", "voda"}, "Polévkovou lžíci cukru rozmíchejte v 1 dcl vody.", []binding{{"Polévkovou lžíci", "1", metricTbsp, "cukr", 0}, {"1 dcl", "1", dl, "voda", 0}}},
		{"pl", nil, "Wlej 100 ml wody, łyżką zgarnij masę.", []binding{{"100 ml", "100", ml, "", 0}}},
		{"ru", nil, "Влейте 100 мл воды, столовой ложкой перемешайте тесто.", []binding{{"100 мл", "100", ml, "", 0}}},
		{"cs", nil, "Přilijte 200 ml vody, lžičkou naberte směs.", []binding{{"200 ml", "200", ml, "", 0}}},
		{"cs", nil, "Zalijte 500 ml vroucí vody a lžící odškrábněte přípečky.", []binding{{"500 ml", "500", ml, "", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Mix one teaspoon oil+two teaspoons vinegar.", []binding{{"one teaspoon", "1", usTsp, "oil", 0}, {"two teaspoons", "2", usTsp, "vinegar", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Mix 1 tbsp oil+2 tbsp vinegar per serving.", nil},
		{"en-US", []string{"oil"}, "Add one＋two tablespoons of oil.", nil},
		{"fr", nil, "Gros sel 1 c. à c.Poivre noir ½ c. à c.Origan séché 1 c. à c.", []binding{
			{"1 c. à c", "1", metricTsp, "", 0},
			{"½ c. à c", "1/2", metricTsp, "", 0},
			{"1 c. à c", "1", metricTsp, "", 0},
		}},
		{"uk", nil, "1 ст.Л. Пажитника розмішайте у воді.", []binding{{"1 ст.Л", "1", metricTbsp, "", 0}}},
		{"el", nil, "Στο πακέτο των 500γρ.Κόβουμε το φύλλο.", nil},
		{"ar", []string{"حليب"}, "عصير 50 ml1.7 oz5 cl حليب 30 ml1 oz3 cl", nil},
		{"hu", nil, "Főzd lassan, hogy a folyadék kb. 400 ml-re sűrűsödjön.", []binding{{"400 ml", "400", ml, "", 0}}},
		{"hu", nil, "A recepthez használt bögre 250 ml-es.", nil},
		{"tr", nil, "Malzemeler: 2 kapya biber1 yemek kaşığı biber salçası1 su bardağı ceviz", []binding{{"1 yemek kaşığı", "1", metricTbsp, "", 0}}},
		{"en-US", nil, "fat20g saturates7.7g", nil},
		{"en-US", nil, "fat20 g saturates7.7 g", nil},
		{"en-US", nil, "fat20 g carbs10 g protein7 g salt1 g", nil},
		{"ja", nil, "オリーブ油⼤さじ1と塩⼩さじ2を加える。", []binding{{"⼤さじ1", "1", metricTbsp, "", 0}, {"⼩さじ2", "2", metricTsp, "", 0}}},
		{"ru", nil, "Смешайте 1 ч. лож\u00adку соли и 20 г муки.", []binding{{"1 ч. лож\u00adку", "1", metricTsp, "", 0}, {"20 г", "20", gram, "", 0}}},
		{"en-US", []string{"flour"}, "Use 1kg500 g flour.", nil},
		{"en-US", []string{"sugar", "salt"}, "100 g sugar½ tsp salt", []binding{{"100 g", "100", gram, "sugar", 0}, {"½ tsp", "1/2", usTsp, "salt", 0}}},
		{"en-US", nil, "100 g flour1 tsp baking powder10 g salt", []binding{
			{"100 g", "100", gram, "", 0},
			{"1 tsp", "1", usTsp, "", 0},
			{"10 g", "10", gram, "", 0},
		}},
		{"en-US", []string{"milk"}, "Use 4 x50 ml milk.", nil},
		{"en-US", []string{"salt"}, "Dissolve 1e3 g of salt.", nil},
		{"hu", nil, "20 g-ot fejenként.", nil},
		{"hu", nil, "Adjunk hozzá 100 ml-t vagy 200 ml-t.", []binding{{"100 ml", "100", ml, "", 2}, {"200 ml", "200", ml, "", 0}}},
		{"hu", nil, "100 g-onként 10 g cukor.", nil},
		{"hu", nil, "Válaszd a 250 ml-eset.", nil},
		{"hu", nil, "A pohár 100 ml-200 ml-es.", nil},
		{"hu", nil, "Tegyünk félre 1–2 dl-t, majd adjunk hozzá 20 g-ot.", []binding{{"1–2 dl", "1–2", dl, "", 0}, {"20 g", "20", gram, "", 0}}},
		{"ru", nil, "Разложите порции 4х50 мл по стаканам.", nil},
		{"pt-BR", []string{"açúcar", "vinagre"}, "Misture duas colheres de sopa de açúcar e uma de vinagre.", []binding{{"duas colheres de sopa", "2", metricTbsp, "açúcar", 2}, {"uma", "1", metricTbsp, "vinagre", 0}}},
		{"es", []string{"azúcar", "agua", "sal"}, "Añade 2 cucharadas de azúcar y una de agua, luego 5 g de sal.", []binding{
			{"2 cucharadas", "2", metricTbsp, "azúcar", 2},
			{"una", "1", metricTbsp, "agua", 0},
			{"5 g", "5", gram, "sal", 0},
		}},
		{"en-US", []string{"oil", "eggs"}, "Add 2 tbsp of oil and one of the eggs.", []binding{{"2 tbsp", "2", usTbsp, "oil", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Add 2 tbsp of oil and 1 of vinegar per serving.", nil},
		{"en-US", []string{"oil", "vinegar"}, "Add 2 tbsp of oil and one of vinegar or two.", nil},
		{"en-US", []string{"oil", "vinegar"}, "Add 2 tbsp of oil and 1–2 of vinegar.", []binding{{"2 tbsp", "2", usTbsp, "oil", 2}, {"1–2", "1–2", usTbsp, "vinegar", 0}}},
		{"es", []string{"agua", "leche"}, "Mezcla dos litros de agua y uno de leche.", []binding{{"dos litros", "2", liter, "agua", 2}, {"uno", "1", liter, "leche", 0}}},
		{"ro", []string{"ulei", "oțet"}, "Amestecă două linguri de ulei și una de oțet.", []binding{{"două linguri", "2", metricTbsp, "ulei", 2}, {"una", "1", metricTbsp, "oțet", 0}}},
		{"ar", []string{"الزيت", "الخل"}, "اخلطي ملعقتين كبيرتين من الزيت وواحدة من الخل.", []binding{{"ملعقتين كبيرتين", "2", metricTbsp, "الزيت", 2}, {"واحدة", "1", metricTbsp, "الخل", 0}}},
		{"he", []string{"שמן", "חומץ"}, "מערבבים שתי כפות של שמן ואחת של חומץ.", []binding{{"שתי כפות", "2", metricTbsp, "שמן", 2}, {"אחת", "1", metricTbsp, "חומץ", 0}}},
		{"fr", []string{"lait", "eau"}, "Ajoutez 2 cuillères à soupe de lait et une d’eau.", []binding{{"2 cuillères à soupe", "2", metricTbsp, "lait", 2}, {"une", "1", metricTbsp, "eau", 0}}},
		{"it", []string{"latte", "olio"}, "Mescola 2 cucchiai di latte e uno d’olio.", []binding{{"2 cucchiai", "2", metricTbsp, "latte", 2}, {"uno", "1", metricTbsp, "olio", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Add 2 tbsp of oil and 1 of vinegar, per 2 cups of lettuce.", nil},
		{"en-US", []string{"oil", "vinegar"}, "Mix 2 tbsp of oil and 1 of vinegar (or 2).", nil},
		{"pt-PT", []string{"azeite", "manteiga"}, "Use duas colheres de sopa de azeite e uma de manteiga, em cada frigideira.", nil},
		{"en-US", []string{"oil", "vinegar"}, "Mix 2 tbsp of oil and 1 1/2 of vinegar.", []binding{{"2 tbsp", "2", usTbsp, "oil", 2}, {"1 1/2", "3/2", usTbsp, "vinegar", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Mix 2 tbsp of oil and half of vinegar.", nil},
		{"en-US", []string{"oil", "eggs"}, "Mix 2 tbsp of oil and half of the eggs.", []binding{{"2 tbsp", "2", usTbsp, "oil", 0}}},
		{"en-US", []string{"oil", "vinegar"}, "Add 2 tbsp of oil or one of vinegar.", []binding{{"2 tbsp", "2", usTbsp, "oil", 2}, {"one", "1", usTbsp, "vinegar", 0}}},
		{"pt-BR", []string{"açúcar", "vinagre"}, "Misture duas colheres de sopa de açúcar e uma ou duas de vinagre.", nil},
		{"en-US", nil, "Combine 4 tbsp flour, two tsp water, and 1 tsp oil per serving.", nil},
		{"it", []string{"acqua", "aceto", "miele"}, "Mescola 2 cucchiai di acqua, 1 di aceto e uno di miele.", []binding{
			{"2 cucchiai", "2", metricTbsp, "acqua", 3},
			{"1", "1", metricTbsp, "aceto", 0},
			{"uno", "1", metricTbsp, "miele", 0},
		}},
		{"it", []string{"latte", "cacao o farina"}, "Usa 3 cucchiai di latte, 2 di cacao (o farina).", []binding{{"3 cucchiai", "3", metricTbsp, "latte", 2}, {"2", "2", metricTbsp, "cacao o farina", 0}}},
		{"es", []string{"azúcar", "manzanas"}, "Añade 2 cucharadas de azúcar y una de las manzanas.", nil},
		{"en-US", []string{"oil", "salt"}, "Add 2 tbsp of oil and 1 of dressing. Stir in 3 g of salt.", []binding{{"3 g", "3", gram, "salt", 0}}},
		{"en-US", nil, "Place 1 tbsp of filling in the center of each wrapper and fold.", nil},
		{"en-US", nil, "Add 100 g salt then fill each wrapper with 1 tsp of filling.", []binding{{"100 g", "100", gram, "", 0}}},
		{"en-US", nil, "Fold the batter, add 30 g sugar.", []binding{{"30 g", "30", gram, "", 0}}},
		{"en-US", nil, "Pour 1/4 cup of batter onto the hot griddle.", nil},
		{"he", nil, "מניחים כף מהמילוי ומגלגלים.", nil},
		{"fr", nil, "Déposez une cuillère à soupe de farce au centre et repliez.", nil},
		{"es", nil, "Añade 10 g de sal, 50 g de masa madre y 50 g de agua.", []binding{
			{"10 g", "10", gram, "", 0},
			{"50 g", "50", gram, "", 0},
			{"50 g", "50", gram, "", 0},
		}},
		{"nl", nil, "Maak een gat in het midden van het meel en doe hierin een theelepel suiker.", []binding{{"een theelepel", "1", metricTsp, "", 0}}},
		{"en-US", nil, "Bring 4 quarts water to a boil in a large pot, add 1 tbsp salt, and cook pasta. Reserve 1 cup pasta water before draining.", []binding{{"1 cup", "1", usCup, "", 0}}},
		{"en-US", nil, "In a large pot, add 4 cups of water and rice and bring to a boil.", []binding{{"4 cups", "4", usCup, "", 0}}},
		{"en-US", nil, "Heat oil in a 5 qt Dutch oven and add 2 cups broth.", []binding{{"2 cups", "2", usCup, "", 0}}},
		{"en-US", nil, "Add tomatoes along with water from the jar (about 1/4 cup).", []binding{{"1/4 cup", "1/4", usCup, "", 0}}},
		{"fi", nil, "Sekoita yrtit paketilliseen (200 g) tuorejuustoa ja lisää 2 dl kermaa.", []binding{{"2 dl", "2", dl, "", 0}}},
		{"ro", []string{"unt"}, "Între timp, ungeţi o tavă (cu diametrul de 24 cm) cu o lingură de unt.", nil},
		{"tr", []string{"zeytinyağı"}, "Fırın kabını 2 yemek kaşığı zeytinyağıyla iyice yağlayın.", nil},
		{"ja", []string{"サラダ油"}, "フライパンにサラダ油小さじ1をひき、強火で熱する。", nil},
		{"ja", nil, "鍋に水2L（分量外）を沸かし、塩小さじ1を加える。", []binding{{"小さじ1", "1", metricTsp, "", 0}}},
		{"en-US", nil, "Whisk in a tablespoon of tomato paste.", []binding{{"a tablespoon", "1", usTbsp, "", 0}}},
		{"cs", nil, "Přidejte lžičku hořčice.", []binding{{"lžičku", "1", metricTsp, "", 0}}},
		{"cs", nil, "Pomocí lžíce tvořte malé kuličky.", nil},
		{"he", nil, "בעזרת כף יוצקים מהרוטב.", nil},
		{"ar", nil, "أضيفي خمسون غراماً من اللوز.", []binding{{"خمسون غراماً", "50", gram, "", 0}}},
		{"fr", nil, "Coupez chaque tranche en gros cubes et arrosez de 2 cuillères à soupe d'huile d'olive.", []binding{{"2 cuillères à soupe", "2", metricTbsp, "", 0}}},
		{"ro", nil, "Adaugă 2 de g × 3 de g de zahăr.", nil},
		{"ro", nil, "Adaugă 1/0 de g + 2 de g de zahăr.", nil},
	} {
		var items []recipe.Ingredient
		for _, name := range tc.ingredients {
			items = append(items, recipe.Ingredient{ID: name, Name: name})
		}

		doc := recipe.Document{Language: tc.locale, IngredientSections: []recipe.IngredientSection{{Ingredients: items}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "mix", Text: tc.text}}}}}
		got := ingredientparser.ExtractStepAmounts(doc)["mix"]

		runes := []rune(tc.text)
		cursor := 0

		var bindings []binding

		for i, span := range got {
			if span.Start < cursor || span.Start >= span.End || span.End > len(runes) {
				t.Errorf("%s %q: span %d has invalid bounds [%d:%d]", tc.locale, tc.text, i, span.Start, span.End)
				break
			}

			source := string(runes[span.Start:span.End])
			cursor = span.End
			amount := span.Quantity.Amount

			var value string

			switch {
			case amount == nil || span.Quantity.Kind != recipe.QuantitySimple:
				t.Errorf("%s %q: expected a simple measure for %q, got %+v", tc.locale, tc.text, source, span.Quantity)
			case amount.Value != nil && amount.Min == nil && amount.Max == nil:
				value = string(*amount.Value)
			case amount.Value == nil && amount.Min != nil && amount.Max != nil:
				value = string(*amount.Min) + "–" + string(*amount.Max)
			default:
				t.Errorf("%s %q: invalid amount for %q", tc.locale, tc.text, source)
			}

			bindings = append(bindings, binding{source, value, span.Quantity.Unit, span.IngredientRef, span.GroupSize})
		}

		if !slices.Equal(bindings, tc.want) {
			t.Errorf("%s %q: got %+v, want %+v", tc.locale, tc.text, bindings, tc.want)
		}
	}
}

func TestServingHeadingCounts(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, one, many, text string }{
		{"en-US", "For 1 serving", "For 11 servings", "Add 1 tbsp oil."},
		{"de", "Für 1 Portion", "Für 11 Portionen", "1 EL Öl hinzufügen."},
		{"ja", "1人分", "11人分", "油大さじ1を加える。"},
		{"ja", "一人分", "十一人分", "油大さじ1を加える。"},
		{"ko", "1인분", "11인분", "기름 1큰술을 넣는다."},
	} {
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
			{ID: "single", Title: tc.one, Text: tc.text},
			{ID: "batch", Title: tc.many, Text: tc.text},
		}}}}
		if amounts := ingredientparser.ExtractStepAmounts(doc); len(amounts["single"]) != 0 || len(amounts["batch"]) != 1 {
			t.Errorf("%s %q and %q: want only the batch amount, got %v", tc.locale, tc.one, tc.many, amounts)
		}
	}
}

func TestVesselCapacityAndContents(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, text string }{
		{"en-US", "In a 2 L bowl, mix in 300 ml milk."},
		{"en-US", "Use a 2 L glass bowl. Stir in 300 ml milk."},
		{"en-US", "Use a 2 L stainless steel bowl. Stir in 300 ml milk."},
		{"de", "In einer 2 L großen Schüssel 300 ml Milch verrühren."},
		{"de", "Eine Schüssel mit 2 L Fassungsvermögen nehmen. 300 ml Milch einfüllen."},
		{"fr", "Dans un bol de 2 L, verser 300 ml de lait."},
		{"it", "In una ciotola da 2 L versare 300 ml di latte."},
		{"es", "En un recipiente de 2 L vierte 300 ml de leche."},
		{"pt-BR", "Numa tigela de 2 L, coloque 300 ml de leite."},
		{"nl", "Giet in een kom van 2 L eerst 300 ml melk."},
		{"da", "Hæld 300 ml mælk i en skål på 2 L."},
		{"nb", "Hell 300 ml melk i en bolle på 2 L."},
		{"sv", "Häll 300 ml mjölk i en skål på 2 L."},
		{"fi", "Ota kulho (2 L). Kaada siihen 300 ml maitoa."},
		{"pl", "Do miski o pojemności 2 L wlej 300 ml mleka."},
		{"cs", "Do mísy o objemu 2 L nalijte 300 ml mléka."},
		{"hu", "Egy tál (2 L) kell. Önts bele 300 ml tejet."},
		{"ro", "Într-un bol de 2 L pune 300 ml de lapte."},
		{"tr", "Bir kase (2 L) hazırlayın. 300 ml süt ekleyin."},
		{"el", "Σε ένα μπολ των 2 L προσθέστε 300 ml γάλα."},
		{"ru", "В миску на 2 л влейте 300 мл молока."},
		{"uk", "У миску на 2 л влийте 300 мл молока."},
		{"ar", "في وعاء سعته 2 لتر أضف 300 مل من الحليب."},
		{"he", "בקערה בנפח 2 ליטר מוסיפים 300 מ״ל חלב."},
		{"th", "ใส่นม 300 มล. ลงในชามขนาด 2 ลิตร"},
		{"vi", "Cho 300 ml sữa vào nồi dung tích 2 lít."},
		{"id", "Tuang 300 ml susu ke dalam wadah berkapasitas 2 liter."},
		{"ja", "2Lのボウルに牛乳300mlを入れる。"},
		{"ko", "2L짜리 그릇에 우유 300ml를 넣는다."},
		{"zh", "将300毫升牛奶倒入容量为2升的容器。"},
	} {
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}
		got := ingredientparser.AnalyzeStepAmounts(doc)

		spans := got.Scalable["s"]
		if len(spans) != 1 || spans[0].Quantity.Unit != "volume.milliliter" || spans[0].Quantity.Amount.Value == nil || *spans[0].Quantity.Amount.Value != "300" || len(got.AsWritten) != 0 {
			t.Errorf("%s %s: got %+v", tc.locale, tc.text, got)
		}
	}
}

func TestInstructionContext(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, previous, current, next, ingredient, expected string }{
		{"en-US", "", "Bring 1 L water to a boil.", "Add the noodles and drain.", "water", ""},
		{"fr", "", "Cuire les pâtes dans 1 L d’eau, puis égoutter.", "", "eau", ""},
		{"de", "", "Die Nudeln in 1 L Wasser kochen und abgießen.", "", "Wasser", ""},
		{"es", "", "Cocina la pasta en 1 L de agua y escurre.", "", "agua", ""},
		{"en-US", "", "Rinse and drain the rice. Bring water to a boil with 10 g salt. Simmer until absorbed.", "", "salt", "10 g"},
		{"de", "", "Eine Schüssel mit 300 ml Milch füllen.", "", "Milch", "300 ml"},
		{"en-US", "", "Bring 1 L water to a boil.", "Add the rice and simmer until absorbed.", "water", "1 L"},
		{"en-US", "Bring water to a boil.", "Add 10 g salt.", "Cook pasta until tender, then drain.", "salt", ""},
		{"en-US", "", "Place 12 g cheese in the center of a wrapper and seal.", "", "cheese", ""},
		{"en-US", "", "Fold the wrapper and seal it, then stir 12 g cheese into the sauce.", "", "cheese", "12 g"},
		{"en-US", "", "Mix 12 g cheese with the wrapper dough.", "", "cheese", "12 g"},
		{"en-US", "", "Add 12 g cheese to the filling. Serve when warm.", "", "cheese", "12 g"},
		{"en-US", "Drain the pasta.", "Reserve 150 ml cooking water.", "Add the reserved water.", "cooking water", "150 ml"},
		{"de", "", "1 Liter Wasser zum Kochen bringen.", "Nudeln kochen und abgießen.", "Wasser", ""},
		{"es", "", "Lleva 1 litro de agua a ebullición.", "Cuece la pasta y escúrrela.", "agua", ""},
		{"en-US", "Divide the dough into 8 balls.", "Add 1 tsp of filling.", "Seal and repeat with the remaining dough.", "filling", ""},
		{"en-US", "Divide the dough into 8 balls.", "Add 1 tsp of salt to the sauce.", "Mix until smooth.", "salt", "1 tsp"},
		{"en-US", "Make the sauce.", "Add 1 tsp of filling.", "Stir until smooth.", "filling", "1 tsp"},
		{"en-US", "", "Cook 2 minutes on each side before pouring 1 cup of broth.", "", "broth", "1 cup"},
		{"fr", "", "Cuire de chaque côté avant de verser 100 ml de lait.", "", "lait", "100 ml"},
		{"hu", "", "Lassanként adj hozzá 200 ml tejet.", "", "tejet", "200 ml"},
		{"hu", "", "Időnként önts hozzá 100 ml vizet.", "", "vizet", "100 ml"},
	} {
		doc := recipe.Document{Language: tc.locale, IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "food", Name: tc.ingredient}}}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "first", Text: tc.previous}, {ID: "middle", Text: tc.current}, {ID: "last", Text: tc.next}}}}}

		got := ingredientparser.ExtractStepAmounts(doc)["middle"]
		if tc.expected == "" {
			if len(got) != 0 {
				t.Errorf("%s: changed fixed amount in %q: %v", tc.locale, tc.current, got)
			}
		} else if len(got) != 1 || string([]rune(tc.current)[got[0].Start:got[0].End]) != tc.expected || got[0].IngredientRef != "food" {
			t.Errorf("%s %q: got %v, want %q linked to ingredient", tc.locale, tc.current, got, tc.expected)
		}

		if tc.next != "" && tc.expected == "" {
			doc.InstructionSections = []recipe.InstructionSection{{Steps: doc.InstructionSections[0].Steps[1:2]}, {Steps: doc.InstructionSections[0].Steps[2:]}}
			if len(ingredientparser.ExtractStepAmounts(doc)["middle"]) != 1 {
				t.Errorf("%s: context crossed section for %q", tc.locale, tc.current)
			}
		}
	}
}

func TestUnresolvedStepMeasures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, text, unresolved string }{
		{"en", "Mix 1 cup milk and 50 g sugar. Bake at 180 C for 25 minutes.", "1 cup"},
		{"en-US", "🥣 With a slotted spoon, stir 50 g sugar into the fruit.", ""},
		{"en-US", "Mix 50 g sugar with an extra tablespoon of oil.", "tablespoon"},
		{"en-US", "Add 50 g sugar and 2 generous teaspoons of cocoa.", "2 generous teaspoons"},
		{"en-US", "Add 50 g sugar and 2 slightly heaped teaspoons of cocoa.", "2 slightly heaped teaspoons"},
		{"fr", "Ingrédients: farine 15 gCitron ½, sucre 50 g.", "15 g"},
		{"en-US", "Grease a 2 L pan with 1 tsp oil. Mix 50 g sugar.", ""},
		{"en-US", "Grease a 2 L round pan with 1 tsp butter. Add 50 g sugar.", ""},
		{"fr", "Graissez un moule de 2 L avec 1 c. à café d’huile. Ajoutez 50 g de sucre.", ""},
		{"es", "Engrasa un molde de 2 L con 1 cucharadita de aceite. Mezcla 50 g de azúcar.", ""},
		{"de", "Fette eine 2 L Form mit 1 TL Öl ein. Mische 50 g Zucker.", ""},
		{"es", "Añade 50 g de azúcar y 2 o 3 cucharadas de leche.", "2 o 3 cucharadas"},
		{"id", "Tambahkan 1 cup air dan 50 g gula.", "1 cup"},
		{"pt-BR", "Adicione 1 colher (de sopa) de óleo e 50 g de açúcar.", "1 colher (de sopa)"},
		{"en-US", "Mix 50 g sugar with ½ stick (¼ cup) butter.", "¼ cup"},
		{"en-US", "Stir 50 g sugar into the batter. If too dry, add 1 tsp water.", "1 tsp"},
		{"en-US", "Wash the berries in 1 L water. Add 50 g sugar.", "1 L"},
		{"en-US", "Melt 1 tbsp butter in a hot skillet. Add 50 g sugar.", "1 tbsp"},
		{"fr", "Faites fondre 1 c. à soupe de beurre dans une poêle chaude. Ajoutez 50 g de sucre.", "1 c. à soupe"},
		{"fr", "Ajoutez 50 g de sucre avec 2 petites cuillères à café de cacao.", "2 petites cuillères à café"},
		{"de", "Je 3 g in Creme und Glasur geben. Dann 50 g Zucker einrühren.", "3 g"},
		{"nl", "Roer 50 g suiker en 2 volle tl cacao door elkaar.", "2 volle tl"},
		{"pl", "Dodaj 50 g cukru i małą łyżeczkę kakao.", "małą łyżeczkę"},
		{"ja", "塩＆こしょう各小さじ2ずつ、砂糖50 gを混ぜる。", "小さじ2"},
		{"zh", "加入半 茶 匙盐和50 g糖。", "半 茶 匙"},
		{"ko", "버터 한 스푼과 설탕 50 g을 섞는다.", "한 스푼"},
		{"es", "Disuelve 50 g de azúcar en un vaso de leche.", "un vaso"},
		{"en-US", "Add a 14 oz can of tomatoes and 50 g sugar. Bake at 180C.", ""},
		{"de", "Ein 200 g Becher Sahne und 50 g Zucker.", ""},
		{"en-US", "Open a can of beans (420 g). Add 50 g sugar.", ""},
		{"fr", "Dans un bol moyen, mélanger 50 g de sucre.", ""},
		{"vi", "Thêm 1 cup nước và 50 g đường.", "1 cup"},
		{"vi", "Thêm 1 + 1/2 cup nước và 50 g đường.", "1 + 1/2 cup"},
		{"tr", "Yarım su bardağı süt ve 50 g şeker ekleyin.", "Yarım su bardağı"},
		{"zh", "加入半匙盐和50 g糖。", "半匙"},
		{"tr", "1 su bardağı süt ve 50 g şeker ekleyin.", "1 su bardağı"},
		{"sv", "Tillsätt 1 krm salt och 50 g socker.", "1 krm"},
	} {
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}
		got := ingredientparser.AnalyzeStepAmounts(doc)

		spans := got.Scalable["s"]
		if len(spans) != 1 || spans[0].Quantity.Unit != "mass.gram" || string([]rune(tc.text)[spans[0].Start:spans[0].End]) != "50 g" {
			t.Errorf("%s: want only sugar scaled, got %+v", tc.text, got)
		}

		ranges := got.AsWritten["s"]
		if tc.unresolved == "" && len(ranges) != 0 || tc.unresolved != "" && (len(ranges) != 1 || string([]rune(tc.text)[ranges[0].Start:ranges[0].End]) != tc.unresolved) {
			t.Errorf("%s: want %q for review, got %+v", tc.text, tc.unresolved, got)
		}
	}
}

func TestWrittenMeasureReview(t *testing.T) {
	t.Parallel()

	for _, suffix := range []string{".", ". Stir for 1 minute."} {
		const source = "two heaped teaspoons"

		text := "Add " + source + " of cocoa" + suffix
		got := ingredientparser.AnalyzeStepAmounts(recipe.Document{Language: "en-US", InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: text}}}}})

		kept := got.AsWritten["s"]
		if len(got.Scalable) != 0 || len(kept) != 1 || text[kept[0].Start:kept[0].End] != source {
			t.Errorf("%s: expected the original written measure for review, got %+v", text, got)
		}
	}
}

func TestStepApproximation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		locale, text, measure, ingredient string
		approximate                       bool
	}{
		{"ja", "水を100mlほど加える。", "100ml", "水", true},
		{"ko", "물 100ml 정도 넣는다.", "100ml", "물", true},
		{"ar", "أضف 100 مل تقريباً من الماء.", "100 مل", "الماء", true},
		{"ar", "أضف حوالي 100 مل من الماء.", "100 مل", "الماء", true},
		{"de", "Etwa 100 ml Wasser zugießen.", "100 ml", "Wasser", true},
		{"en-US", "Add 100 ml milk.", "100 ml", "milk", false},
	} {
		doc := recipe.Document{Language: tc.locale, IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{{ID: "liquid", Name: tc.ingredient}}}}, InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}}}

		spans := ingredientparser.ExtractStepAmounts(doc)["s"]
		if len(spans) != 1 || spans[0].Quantity.Unit != "volume.milliliter" || spans[0].Quantity.Amount.Approximate != tc.approximate || string([]rune(tc.text)[spans[0].Start:spans[0].End]) != tc.measure {
			t.Errorf("%s %s: %+v", tc.locale, tc.text, spans)
		}
	}
}

func TestCookingWaterContext(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, boil, drain, absorb string }{
		{"en", "Bring 1 L of water to a boil.", "Cook the vegetables, then drain.", "Drain the soaked grains and simmer them in the water until absorbed."},
		{"de", "1 L Wasser aufkochen.", "Gemüse kochen und abgießen.", "Die eingeweichten Körner abgießen und kochen, bis das Wasser aufgesogen ist."},
		{"fr", "Porter 1 L d’eau à ébullition.", "Cuire les légumes puis égoutter sur du papier absorbant.", "Égoutter les céréales et les cuire jusqu’à absorption de l’eau."},
		{"es", "Pon a hervir 1 L de agua.", "Cocina las verduras y escurre sobre papel absorbente.", "Escurre los granos y cocina hasta que absorban el agua."},
		{"it", "Porta a bollore 1 L di acqua.", "Cuoci le verdure e scola su carta assorbente.", "Scola i cereali e cuocili fino ad assorbimento dell’acqua."},
		{"pt", "Ferva 1 L de água.", "Cozinhe os legumes e escorra sobre papel absorvente.", "Escorra os grãos e cozinhe até que a água seja absorvida."},
		{"nl", "Breng 1 L water aan de kook.", "Kook de groenten en giet af.", "Giet het water af en kook de geweekte granen in het kokende water tot het is opgenomen."},
		{"sv", "Koka upp 1 L vatten.", "Koka grönsakerna och häll av vattnet.", "Häll av blötläggningsvattnet och koka grynen tills vattnet har sugits upp."},
		{"da", "Bring 1 L vand i kog.", "Kog grøntsagerne og hæld vandet fra.", "Hæld vandet fra de udblødte kerner og kog dem, til vandet er opsuget."},
		{"nb", "Kok opp 1 L vann.", "Kok grønnsakene og hell av vannet.", "Hell av bløtleggingsvannet og kok kornene til vannet er absorbert."},
		{"fi", "Kiehauta 1 L vettä.", "Keitä kasvikset ja valuta.", "Valuta liotetut jyvät ja keitä, kunnes vesi on imeytynyt."},
		{"pl", "Zagotuj 1 L wody.", "Ugotuj warzywa i odcedź.", "Odcedź kaszę i gotuj, aż wchłonie wodę."},
		{"cs", "Přiveďte 1 L vody k varu.", "Uvařte zeleninu a slijte vodu.", "Slijte vodu z namočených krup a vařte je, dokud se voda nevstřebá."},
		{"hu", "Forralj fel 1 L vizet.", "Főzd meg a zöldségeket, majd szűrd le.", "Szűrd le a kölest, és főzd, amíg felszívja a vizet."},
		{"ro", "Pune la fiert 1 L de apă.", "Fierbe legumele și scurge apa.", "Scurge cerealele și fierbe-le până când apa este absorbită."},
		{"tr", "1 L su kaynatın.", "Sebzeleri haşlayıp süzün.", "Tahılları süzün ve suyunu çekene kadar pişirin."},
		{"ru", "Доведите 1 л воды до кипения.", "Сварите овощи и слейте воду.", "Слейте воду с крупы и варите её, пока вода не впитается."},
		{"uk", "Доведіть 1 л води до кипіння.", "Зваріть овочі та злийте воду.", "Злийте воду з крупи й варіть її, доки вода не вбереться."},
		{"el", "Βράστε 1 L νερό.", "Μαγειρέψτε τα λαχανικά και στραγγίστε.", "Στραγγίστε το πλιγούρι και μαγειρέψτε μέχρι να απορροφηθεί το νερό."},
		{"ar", "اغلِ 1 لتر من الماء.", "اسلق الخضار ثم صفها.", "صف الحبوب واطبخها حتى تمتص الماء."},
		{"he", "מרתיחים 1 ליטר מים.", "מבשלים את הירקות ומסננים.", "מסננים את הגרגרים ומבשלים עד שכל המים נספגים."},
		{"th", "ต้มน้ำ 1 ลิตรให้เดือด", "ต้มผักแล้วตักขึ้นให้สะเด็ดน้ำ", "พักข้าวให้สะเด็ดน้ำแล้วหุงจนน้ำซึมหมด"},
		{"vi", "Đun sôi 1 lít nước.", "Luộc rau rồi vớt ra.", "Vớt ra để ráo rồi nấu đến khi hạt hút hết nước."},
		{"id", "Didihkan 1 liter air.", "Rebus sayuran lalu tiriskan.", "Tiriskan biji-bijian lalu masak hingga air terserap."},
		{"ja", "水1Lを沸かす。", "野菜をゆでて湯を切る。", "穀物の水気を切り、水分を吸うまで煮る。"},
		{"ko", "물 1L를 끓인다.", "채소를 삶아 물기를 뺀다.", "곡물의 물기를 뺀 뒤 물이 흡수될 때까지 익힌다."},
		{"zh", "将1升水烧开。", "煮熟蔬菜，捞出沥干。", "将谷物捞出沥干，煮至水分被吸收。"},
	} {
		steps := []recipe.Step{{ID: "water", Text: tc.boil}, {ID: "use", Text: tc.drain}}
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: steps}}}

		got := ingredientparser.AnalyzeStepAmounts(doc)
		if len(got.Scalable["water"]) != 0 || len(got.AsWritten["water"]) != 0 {
			t.Errorf("%s: water drained after cooking: %+v", tc.locale, got)
		}

		steps[1].Text = tc.absorb
		got = ingredientparser.AnalyzeStepAmounts(doc)

		spans := got.Scalable["water"]
		if len(spans) != 1 || spans[0].Quantity.Unit != "volume.liter" || spans[0].Quantity.Amount.Value == nil || *spans[0].Quantity.Amount.Value != "1" || len(got.AsWritten["water"]) != 0 {
			t.Errorf("%s: water absorbed during cooking: %+v", tc.locale, got)
		}
	}
}

func TestInterveningSteps(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		steps    []string
		expected []string
	}{
		{[]string{"Bring 1 L water to a boil.", "Add 10 g salt.", "Cook pasta, then drain."}, nil},
		{[]string{"Divide the dough into 8 balls.", "Add 10 g cheese. In another bowl mix 100 g flour and 30 ml milk.", "Seal and repeat."}, []string{"100 g", "30 ml"}},
		{[]string{"Divide the dough into 8 balls. Add 10 g cheese. Repeat."}, nil},
		{[]string{"Cook pasta in 1 L water and drain. Add 10 g butter."}, []string{"10 g"}},
		{[]string{"Bring 1 L water to a boil. Drain the pasta. Add the sauce."}, nil},
		{[]string{"Bring 1 L water to a boil.", "Drain the pasta. Stir in 1 tsp sugar."}, []string{"1 tsp"}},
		{[]string{"Pour 1 L water into a bowl. Add 10 g salt."}, []string{"1 L", "10 g"}},
		{[]string{"Bring 1 L water to a boil.", "Add 10 g salt.", "Cook rice until the water is absorbed."}, []string{"1 L", "10 g"}},
		{[]string{"Divide the dough into 8 balls.", "Add 10 g cheese.", "Seal the edges.", "Repeat with the remaining dough."}, nil},
		{[]string{"Divide the dough into 8 balls.", "Add 10 g cheese.", "Stir the sauce.", "Repeat with the remaining dough."}, []string{"10 g"}},
	} {
		var steps []recipe.Step
		for _, text := range tc.steps {
			steps = append(steps, recipe.Step{ID: text, Text: text})
		}

		doc := recipe.Document{Language: "en-US", InstructionSections: []recipe.InstructionSection{{Steps: steps}}}
		got := ingredientparser.AnalyzeStepAmounts(doc)

		var edits []string

		for _, step := range steps {
			for _, m := range got.Scalable[step.ID] {
				edits = append(edits, string([]rune(step.Text)[m.Start:m.End]))
			}
		}

		if !slices.Equal(edits, tc.expected) || len(got.AsWritten) > 0 {
			t.Errorf("%v: scaled %v, retained %v, want %v", tc.steps, edits, got.AsWritten, tc.expected)
		}
	}
}

func TestRepeatedAssemblyAcrossSteps(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ locale, divide, portion, repeat string }{
		{"en-US", "Divide the dough into 8 balls.", "Add 10 g cheese.", "Fold and repeat."},
		{"de", "Den Teig in 8 Stücke teilen.", "10 g Käse dazugeben.", "Zusammenklappen und wiederholen."},
		{"fr", "Divisez la pâte en 8 parts.", "Ajoutez 10 g de fromage.", "Repliez et répétez."},
		{"es", "Divide la masa en 8 partes.", "Añade 10 g de queso.", "Cierra y repite."},
		{"it", "Dividi l'impasto in 8 palline.", "Aggiungi 10 g di formaggio.", "Chiudi e ripeti."},
		{"pt-BR", "Divida a massa em 8 partes.", "Adicione 10 g de queijo.", "Feche e repita."},
		{"nl", "Verdeel het deeg in 8 stukken.", "Voeg 10 g kaas toe.", "Vouw dicht en herhaal."},
		{"sv", "Dela degen i 8 bitar.", "Lägg på 10 g ost.", "Vik ihop och upprepa."},
		{"da", "Del dejen i 8 stykker.", "Læg 10 g ost på.", "Fold og gentag."},
		{"nb", "Del deigen i 8 deler.", "Legg på 10 g ost.", "Brett og gjenta."},
		{"fi", "Jaa taikina 8 osaan.", "Lisää 10 g juustoa.", "Taita ja toista."},
		{"pl", "Podziel ciasto na 8 części.", "Dodaj 10 g sera.", "Złóż i powtórz."},
		{"cs", "Rozdělte těsto na 8 dílů.", "Přidejte 10 g sýra.", "Přeložte a opakujte."},
		{"hu", "Oszd a tésztát 8 részre.", "Tegyél rá 10 g sajtot.", "Hajtsd össze és ismételd meg."},
		{"ro", "Împarte aluatul în 8 părți.", "Adaugă 10 g de brânză.", "Îndoaie și repetă."},
		{"tr", "Hamuru 8 parçaya bölün.", "10 g peynir ekleyin.", "Katlayın ve tekrarlayın."},
		{"el", "Χωρίστε τη ζύμη σε 8 μέρη.", "Προσθέστε 10 g τυρί.", "Διπλώστε και επαναλάβετε."},
		{"ru", "Разделите тесто на 8 частей.", "Добавьте 10 г сыра.", "Сложите и повторите."},
		{"uk", "Розділіть тісто на 8 частин.", "Додайте 10 г сиру.", "Складіть і повторіть."},
		{"ar", "قسّم العجين إلى 8 قطع.", "أضف 10 غ من الجبن.", "اطو العجين وكرر."},
		{"he", "מחלקים את הבצק ל-8 חלקים.", "מוסיפים 10 גרם גבינה.", "מקפלים וחוזרים על הפעולה."},
		{"th", "แบ่งแป้งเป็น 8 ส่วน", "ใส่ชีส 10 กรัม", "พับแล้วทำซ้ำ"},
		{"vi", "Chia bột thành 8 phần.", "Thêm 10 g phô mai.", "Gấp lại và lặp lại."},
		{"id", "Bagi adonan menjadi 8 bagian.", "Tambahkan 10 g keju.", "Lipat dan ulangi."},
		{"ja", "生地を8等分する。", "チーズを10g加える。", "折りたたんで繰り返す。"},
		{"ko", "반죽을 8등분한다.", "치즈 10g을 넣는다.", "접고 반복한다."},
		{"zh", "把面团分成8份。", "加入10克奶酪。", "折叠后重复。"},
	} {
		steps := []recipe.Step{{ID: "divide", Text: tc.divide}, {ID: "add", Text: tc.portion}, {ID: "repeat", Text: tc.repeat}}
		doc := recipe.Document{Language: tc.locale, InstructionSections: []recipe.InstructionSection{{Steps: steps}}}

		got := ingredientparser.AnalyzeStepAmounts(doc)
		if len(got.Scalable) != 0 || len(got.AsWritten) != 0 {
			t.Errorf("%s: expected a fixed filling for one piece, got %+v", tc.locale, got)
		}

		for _, part := range [][]recipe.Step{steps[:2], steps[1:]} {
			doc.InstructionSections[0].Steps = part

			scaled := ingredientparser.ExtractStepAmounts(doc)["add"]
			if len(scaled) != 1 || scaled[0].Quantity.Unit != "mass.gram" || scaled[0].Quantity.Amount.Value == nil || *scaled[0].Quantity.Amount.Value != "10" {
				t.Errorf("%s: an isolated cue in %v suppressed a batch ingredient: %+v", tc.locale, part, scaled)
			}
		}
	}
}

func TestGroundedStepScalingAndCleanReview(t *testing.T) {
	t.Parallel()

	t.Run("grounded batch scales while ungrounded prose routes to review", func(t *testing.T) {
		doc := recipe.Document{
			Language: "en-US",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "flour", Name: "all-purpose flour", Quantity: simpleQty("200", "mass.gram")},
				{ID: "lemon", Name: "lemon juice", Quantity: simpleQty("2", "volume.tablespoon.us.customary")},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
				{ID: "linked", Text: "Whisk in 2 tbsp freshly squeezed lemon juice and 100 g flour."},
				{ID: "ungrounded", Text: "Transfer to a 2 L terracotta amphora."},
				{ID: "separate", Text: "Add 100 g to 200 ml of milk."},
			}}},
		}

		got := ingredientparser.AnalyzeStepAmounts(doc)
		if spans := got.Scalable["linked"]; len(spans) != 2 || spans[0].IngredientRef != "lemon" || spans[1].IngredientRef != "flour" {
			t.Fatalf("linked = %+v", spans)
		}

		if len(got.Scalable["ungrounded"]) != 0 || len(got.AsWritten["ungrounded"]) != 1 {
			t.Fatalf("ungrounded should stay as written: scalable=%+v review=%+v", got.Scalable["ungrounded"], got.AsWritten["ungrounded"])
		}

		// Both 100 g and 200 ml are preserved cleanly (not dropped by repeatedMeasure).
		if got.Scalable["separate"] != nil || len(got.AsWritten["separate"]) != 2 {
			t.Fatalf("separate = scalable:%+v review:%+v", got.Scalable["separate"], got.AsWritten["separate"])
		}
	})

	t.Run("closed-world morphological linking across inflected languages", func(t *testing.T) {
		for _, tc := range []struct{ locale, ing, unit, step, wantRef string }{
			{"ru", "молоко", "volume.milliliter", "Влейте 200 мл молока.", "ing1"},
			{"nb", "olje", "volume.tablespoon.metric.culinary", "Tilsett 2 ss oljen.", "ing1"},
			{"ro", "ulei", "volume.tablespoon.metric.culinary", "Adaugă 2 linguri de uleiului.", "ing1"},
			{"fi", "maito", "volume.deciliter", "Lisää 2 dl maitoa.", "ing1"},
			{"tr", "süt", "volume.milliliter", "200 ml sütü ekleyin.", "ing1"},
			{"he", "רבע כוס שמן זית", "volume.cup.metric.culinary", "מערבבים את רבע כוס השמן.", "ing1"},
		} {
			doc := recipe.Document{
				Language: tc.locale,
				IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
					{ID: "ing1", Name: tc.ing, Quantity: simpleQty("200", tc.unit)},
					{ID: "ing2", Name: "salt", Quantity: simpleQty("1", "mass.gram")},
				}}},
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.step}}}},
			}

			spans := ingredientparser.ExtractStepAmounts(doc)["s"]
			if len(spans) != 1 || spans[0].IngredientRef != tc.wantRef {
				t.Errorf("%s %q: got %+v, want ref %q", tc.locale, tc.step, spans, tc.wantRef)
			}
		}
	})

	t.Run("review ignores ordinary utensils, vessels, products, and counted produce", func(t *testing.T) {
		for _, tc := range []struct{ locale, text string }{
			{"it", "Mescolare bene con un cucchiaio."},
			{"es", "Servir frío en un vaso."},
			{"en-US", "Pour into a measuring cup."},
			{"en-US", "Use 2 x 100 ml tins."},
			{"en-US", "Add 1 tsp salt and 1/2 lemon."},
		} {
			doc := recipe.Document{
				Language:            tc.locale,
				InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: tc.text}}}},
			}

			got := ingredientparser.AnalyzeStepAmounts(doc)
			if len(got.AsWritten["s"]) != 0 {
				t.Errorf("%s %q: unexpected review ranges %+v", tc.locale, tc.text, got.AsWritten["s"])
			}
		}
	})

	t.Run("multibyte punctuation and two-sentence cross-step draining", func(t *testing.T) {
		doc := recipe.Document{
			Language: "en-US",
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
				{ID: "boil", Text: "Bring 3 L water to a boil. Add 2 tbsp salt."},
				{ID: "drain", Text: "Cook pasta 8 minutes and drain."},
			}}},
		}

		got := ingredientparser.AnalyzeStepAmounts(doc)
		if len(got.Scalable["boil"]) != 0 {
			t.Errorf("boil+salt before draining step should stay fixed, got %+v", got.Scalable["boil"])
		}

		jaDoc := recipe.Document{
			Language:            "ja",
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{{ID: "s", Text: "混ぜて、生地50gを丸める。"}}}},
		}
		_ = ingredientparser.AnalyzeStepAmounts(jaDoc)
	})

	t.Run("grounding guards and authored step ingredient_uses disambiguation", func(t *testing.T) {
		doc := recipe.Document{
			Language: "en-US",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "sugar", Name: "sugar", Quantity: simpleQty("1", "volume.tablespoon.us.customary")},
				{ID: "milk", Name: "whole milk", Quantity: simpleQty("400", "volume.milliliter")},
				{ID: "broth", Name: "chicken broth", Quantity: simpleQty("4", "volume.cup.us.customary")},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
				// Unlisted food ("oil") must not ground against "1 tbsp sugar".
				{ID: "mismatch", Text: "You can add a tablespoon of oil if you want."},
				// Parenthetical piece weight stays fixed even when another amount scales.
				{ID: "piece", Text: "Bring 4 cups chicken broth to a boil. Add 1 medium boneless chicken breast (about 8 oz.)."},
				// "sauce pan" is a pot, not an absorbed sauce.
				{ID: "saucepan", Text: "Boil a litre of water in a sauce pan. Add salt and pasta."},
				// Authored step.ingredient_uses disambiguates an anonymous step measure.
				{ID: "anon", Text: "Pour in 200 ml and whisk until smooth.", IngredientUses: []recipe.IngredientUse{{IngredientRef: "milk"}}},
			}}},
		}

		got := ingredientparser.AnalyzeStepAmounts(doc)
		if len(got.Scalable["mismatch"]) != 0 {
			t.Errorf("unlisted oil should not ground via sugar quantity: %+v", got.Scalable["mismatch"])
		}

		if spans := got.Scalable["piece"]; len(spans) != 1 || spans[0].IngredientRef != "broth" {
			t.Errorf("piece weight should stay fixed while broth scales: %+v", spans)
		}

		if len(got.Scalable["saucepan"]) != 0 {
			t.Errorf("pasta water in sauce pan should stay fixed: %+v", got.Scalable["saucepan"])
		}

		if spans := got.Scalable["anon"]; len(spans) != 1 || spans[0].IngredientRef != "milk" {
			t.Errorf("authored ingredient_uses should ground anonymous measure to milk: %+v", spans)
		}

		ruDoc := recipe.Document{
			Language: "ru",
			IngredientSections: []recipe.IngredientSection{{Ingredients: []recipe.Ingredient{
				{ID: "water", Name: "вода", Quantity: simpleQty("2", "volume.liter")},
				{ID: "salt", Name: "соль", Quantity: simpleQty("1", "volume.teaspoon.metric.culinary")},
			}}},
			InstructionSections: []recipe.InstructionSection{{Steps: []recipe.Step{
				{ID: "pasta", Text: "Сварить пасту до готовности в 2 л кипящей воды."},
			}}},
		}
		if got := ingredientparser.AnalyzeStepAmounts(ruDoc); len(got.Scalable["pasta"]) != 0 {
			t.Errorf("Russian pasta boiling water should stay fixed: %+v", got.Scalable["pasta"])
		}
	})
}
