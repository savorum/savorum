package webrecipe

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestJSONLDLiteralWhitespaceKeepsAuthoredStrings(t *testing.T) {
	body := "{\"@type\":\"Recipe\",\"name\":\"Draft\",\"name\":\"Invented soup\",\"recipeIngredient\":[\"2 carrots\",null,\"salt\"],\"recipeInstructions\":[\"Mix the carrots.\nKeep stirring.\r\nServe\twarm.\"]}"
	for _, source := range []string{body, htmlWith(body), htmlWith("<!--" + body + "-->")} {
		result := mustExtract(t, source, "https://example.test/soup")
		if ingredients := allIngredients(result.IngredientGroups); result.Name != "Invented soup" || !slices.Equal(ingredients, []string{"2 carrots", "salt"}) {
			t.Fatalf("name = %q, ingredients = %v", result.Name, ingredients)
		}

		if steps := allSteps(result.Sections); len(steps) != 3 || steps[1].Text != "Keep stirring." || steps[2].Text != "Serve warm." {
			t.Fatalf("steps = %#v", steps)
		}
	}

	fixed, err := escapeJSONWhitespace(t.Context(), newWorkBudget(t.Context()), body)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := decodeStructuredValue(t.Context(), fixed)
	if err != nil {
		t.Fatal(err)
	}

	steps, ok := decoded.Members["recipeInstructions"].AsArray()
	if !ok || len(steps) != 1 {
		t.Fatalf("authored steps = %v", steps)
	}

	got, _ := steps[0].AsString()
	if got != "Mix the carrots.\nKeep stirring.\r\nServe\twarm." {
		t.Fatalf("authored text = %q", got)
	}
}

func TestJSONLDWhitespaceRepairKeepsLimitsAndInvalidSyntax(t *testing.T) {
	for _, body := range []string{`{"@type":"Recipe","name":"Overflow","unused":1e400}`, `{"@type":"Recipe", "name":"Bad" "recipeIngredient":["water"]}`, `{"@type":"Recipe","name":'Bad',"recipeIngredient":["water"]}`} {
		if code := extractFailure(t, htmlWith(body), "https://example.test/r"); code != MalformedStructuredData {
			t.Fatalf("invalid syntax = %s", code)
		}
	}

	if _, err := escapeJSONWhitespace(context.Background(), &workBudget{ctx: context.Background(), remaining: 1}, `{"a":"b`+"\n"+`"}`); err == nil {
		t.Fatal("work limit was ignored")
	}

	body := `{"a":"` + strings.Repeat("\n", maximumStructuredBytes/2) + `"}`
	if _, err := escapeJSONWhitespace(t.Context(), newWorkBudget(t.Context()), body); err == nil {
		t.Fatal("expanded JSON limit was ignored")
	}
}

func TestSemanticLegacyPostAndInlineSectionLabels(t *testing.T) {
	body := `<html lang="en"><body><div class="hentry"><h1>Invented soup</h1><div class="post-body"><p><b>Ingredients</b><br>2 carrots<br>1 litre water<br>3 g salt</p><p><b>Instructions</b><br>1. Combine the ingredients in a pan.<br>2. Cook the soup and serve warm.</p></div><div itemprop="comment"><p>Ingredients</p><ul><li>99 unrelated berries</li></ul></div></div></body></html>`

	result := mustExtract(t, body, "https://example.test/soup")
	if result.ReviewText != "" || len(allIngredients(result.IngredientGroups)) != 3 || len(allSteps(result.Sections)) != 2 {
		t.Fatalf("recipe = %#v", result)
	}
}

func TestSemanticMainDoesNotLoseRecipeToRelatedArticles(t *testing.T) {
	body := `<main><h1>Invented soup</h1><h2>Ingredients</h2><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li></ul><h2>Instructions</h2><ol><li>Combine the ingredients in a pan.</li><li>Cook the soup and serve warm.</li></ol><article><h2>Related soup</h2><p>Read another recipe.</p></article></main>`

	result := mustExtract(t, body, "https://example.test/soup")
	if result.Name != "Invented soup" || len(allIngredients(result.IngredientGroups)) != 3 || len(allSteps(result.Sections)) != 2 {
		t.Fatalf("recipe = %#v", result)
	}
}

func TestSemanticRejectsNumericMetadataAndRecipeLinks(t *testing.T) {
	fixtures := []string{
		`<main><h1>Privacy policy</h1><p>1.1. We describe how we process information.</p><p>1.2. We describe how we store information.</p><p>2.1. We describe the applicable retention terms.</p><p>1. Read all of the terms carefully.</p><p>2. Contact us with any questions.</p></main>`,
		`<main><h1>Recipe index</h1><div><a href="/a">15 easy recipes</a><hr><a href="/b">20 quick dinners</a><hr><a href="/c">30 summer meals</a><hr><a href="/d">40 winter meals</a><hr><a href="/e">50 party recipes</a></div><p>Mix and cook recipes from our collection.</p></main>`,
		`<main><h1>Cooking news</h1><div>11 Nov 2026, 10:52 WIB</div><div>11 Nov 2026, 11:00 WIB</div><ul><li>05 / 11 / 2026 17:00 WIB</li><li>10 / 11 / 2026 12:00 WIB</li><li>06 / 11 / 2026 09:00 WIB</li></ul><p>Mix and cook ingredients over a low heat.</p></main>`,
		`<main><h1>Members' soup</h1><p>Subscribe to read the ingredients and method.</p><ul><li>178kcal</li><li>24.1g</li><li>6g</li><li>7.8g</li><li>1.8g</li></ul><p>Mix and cook with our exclusive recipes.</p></main>`,
	}
	for _, body := range fixtures {
		if code := extractFailure(t, body, "https://example.test/page"); code != NoRecipeStructuredData {
			t.Fatalf("non-recipe = %s", code)
		}
	}
}

func TestSemanticLegacyLabelsAndOrphanListItems(t *testing.T) {
	body := `<div class="hentry"><h1>Invented soup</h1><div class="post-body"><a href="/photo"><img src="/photo.jpg"></a><a href="/photo2"><img src="/photo2.jpg"><br><span>Ingredients:</span></a><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li><b>Instructions:</b><br>Mix everything in the pan and simmer gently.</div></div>`

	result := mustExtract(t, body, "https://example.test/soup")
	if result.ReviewText == "" || !strings.Contains(result.ReviewText, "2 carrots") || !strings.Contains(result.ReviewText, "simmer") {
		t.Fatalf("legacy recipe = %#v", result)
	}
}

func TestStructuredRecipeSurvivesOversizedInlineSources(t *testing.T) {
	markup, err := os.ReadFile("testdata/card-notes/mediavine-create.html")
	if err != nil {
		t.Fatal(err)
	}

	image := `<img src="data:image/jpeg;base64,` + strings.Repeat("a", 300<<10) + `">`
	script := `<script src="data:text/javascript;base64,` + strings.Repeat("a", 70<<10) + `"></script>`
	body := string(markup) + image + script

	result := mustExtract(t, body, "https://example.test/soup")
	if result.Name != "Dinner rolls" || len(allIngredients(result.IngredientGroups)) != 1 {
		t.Fatalf("structured recovery = %#v", result)
	}

	if want := []string{"Cool on a wire rack.", "Serve the rolls warm."}; !slices.Equal(result.Notes, want) {
		t.Errorf("notes = %q, want %q", result.Notes, want)
	}

	layout := `<div data-settings="` + strings.Repeat("x", 300<<10) + `"></div>`
	bodyWithLayout := strings.Replace(string(markup), "application/ld+json", "application/ld+json; charset=utf-8", 1) + layout

	recovered := mustExtract(t, bodyWithLayout, "https://example.test/rolls")
	if recovered.Name != "Dinner rolls" || !hasWarning(recovered, "structured-data-only") || len(recovered.Notes) != 0 {
		t.Fatalf("structured-only recovery = %+v", recovered)
	}

	if code := extractFailure(t, htmlWith(`{"@type":"Recipe","name":"Metadata only"}`)+image, "https://example.test/soup"); code != RecipeIncomplete {
		t.Fatalf("metadata-only recovery = %s", code)
	}

	if code := extractFailure(t, body+`<p>`+strings.Repeat("x", maximumHTMLTokenBytes+1)+`</p>`, "https://example.test/soup"); code != ExtractionLimited {
		t.Fatalf("token budget = %s", code)
	}
}

func TestSemanticEntryProtocols(t *testing.T) {
	for _, attributes := range []string{`class="hentry"`, `class="h-entry"`, `itemprop="articleBody"`} {
		body := `<div ` + attributes + `><h1>Invented soup</h1><h2>Ingredients</h2><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li></ul><h2>Instructions</h2><ol><li>Mix everything in the pan.</li><li>Cook the soup and serve warm.</li></ol></div>`

		result := mustExtract(t, body, "https://example.test/soup")
		if result.ReviewText != "" || len(allIngredients(result.IngredientGroups)) != 3 {
			t.Fatalf("entry %s = %#v", attributes, result)
		}
	}
}

func TestSemanticInlineTextPreservesAuthoredBoundaries(t *testing.T) {
	body := `<main><h1>Invented soup</h1><div><b>Ingredients:</b><br>1<span>0</span><!-- note --><sup>0</sup><script>ignored()</script>0 g carrots<br>2 g ל<em>י</em>מון<br>3 g cafe<span>́</span></div><h2>Instructions</h2><ol><li>Combine everything in a pan.</li><li>Cook the soup and serve warm.</li></ol></main>`
	result := mustExtract(t, body, "https://example.test/soup")

	ingredients := allIngredients(result.IngredientGroups)
	if len(ingredients) != 3 || ingredients[0] != "1000 g carrots" || ingredients[1] != "2 g לימון" || ingredients[2] != "3 g café" {
		t.Fatalf("inline text = %#v", ingredients)
	}
}

func TestSemanticRequiresExplicitRecipeStructure(t *testing.T) {
	for _, body := range []string{
		`<main><h1>Invented soup</h1><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li><li>1 onion</li><li>2 tsp oil</li></ul><p>Mix everything in the pan and simmer gently.</p></main>`,
		`<div class="layout"><h1>Invented soup</h1><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li></ul><ol><li>Mix everything in the pan.</li><li>Cook the soup and serve warm.</li></ol></div>`,
		`<div class="layout"><h1>Invented soup</h1><h2>Ingredients</h2><ul><li>2 carrots</li></ul><h2>Instructions</h2><p>Serve.</p></div>`,
	} {
		if code := extractFailure(t, body, "https://example.test/soup"); code != NoRecipeStructuredData {
			t.Fatalf("unscoped or unlabelled text = %s", code)
		}
	}
}

func TestSemanticLabelsBoundARecipeOnAPageWithoutAnArticle(t *testing.T) {
	recipe := `<h1>Invented soup</h1><div class="row"><div class="ingredients"><h2>Ingredients</h2><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li></ul></div>` +
		`<div class="method"><h2>Instructions</h2><ol><li>Mix everything in the pan.</li><li>Cook the soup and serve warm.</li></ol></div></div>`
	body := `<div class="menu"><h4>Ingredients</h4><ul><li><a href="/rice">Rice</a></li></ul></div><div class="layout">` + recipe + `</div>` +
		`<div class="related"><p>More soups</p><ul><li><a href="/other">Other soup</a></li></ul></div>`

	result := mustExtract(t, body, "https://example.test/soup")
	if result.Name != "Invented soup" || len(allIngredients(result.IngredientGroups)) != 3 || len(allSteps(result.Sections)) != 2 {
		t.Fatalf("bounded recipe = %+v", result)
	}
}

func TestSemanticLabelsInOneParagraphBoundItsSiblings(t *testing.T) {
	body := `<html><head><title>Madeleines</title></head><body><div class="detail"><p><strong>Madeleines</strong><br><br>Ingredients<br>130 g flour<br>2 eggs<br>155 g sugar<br>Equipment<br>A madeleine tray<br>Method</p>` +
		`<p>1. Sift the flour into a bowl.<br>2. Whisk the eggs with the sugar.<br><strong>Recipe by the bakery</strong></p></div></body></html>`

	result := mustExtract(t, body, "https://example.test/madeleines")
	if ingredients := allIngredients(result.IngredientGroups); len(ingredients) != 3 {
		t.Fatalf("ingredients = %#v", ingredients)
	}

	if steps := allSteps(result.Sections); len(steps) != 2 {
		t.Fatalf("steps = %+v", steps)
	}
}

func TestSemanticLabelsKeepTheRecipeInThePageLanguage(t *testing.T) {
	tab := func(ingredients, method string) string {
		return `<section><div><h3>` + ingredients + `</h3><hr><ul><li><p>Beer<span>250 ml</span></p></li><li><p>Flour<span>100 g</span></p></li><li><p>Sugar<span>1 tsp</span></p></li></ul><p>Share Recipe</p></div>` +
			`<div><h3>` + method + `</h3><hr><p><span>1.</span>Mix the flour, sugar, and beer.</p><p><span>2.</span>Fry the batter until golden.</p><hr><div><a href="/tag/batter">Batter</a></div></div></section>`
	}
	body := `<html lang="en"><head><title>Beer batter</title></head><body><div class="tabs"><div id="thai">` + tab("ส่วนประกอบ", "วิธีทำ") + `</div><div id="english">` + tab("Ingredients", "How to cook") + `</div></div></body></html>`

	result := mustExtract(t, body, "https://example.test/batter")
	if ingredients := allIngredients(result.IngredientGroups); len(ingredients) != 3 || ingredients[0] != "Beer 250 ml" {
		t.Fatalf("ingredients = %#v", ingredients)
	}

	if steps := allSteps(result.Sections); len(steps) != 2 || steps[0].Text != "Mix the flour, sugar, and beer." {
		t.Fatalf("steps = %+v", steps)
	}

	body = strings.Replace(body, `lang="en"`, `lang="fr"`, 1)
	if code := extractFailure(t, body, "https://example.test/batter"); code != NoRecipeStructuredData {
		t.Fatalf("two recipes in other languages = %s", code)
	}
}

func TestSemanticNestedArticlesDoNotConsumeRecipeCandidateCapacity(t *testing.T) {
	body := `<main><h1>Invented soup</h1><h2>Ingredients</h2><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li></ul><h2>Instructions</h2><ol><li>Mix everything in the pan.</li><li>Cook the soup and serve warm.</li></ol>` + strings.Repeat(`<article><h2><a href="/other">Other story</a></h2></article>`, maximumSemanticCandidates+1) + `</main>`

	result := mustExtract(t, body, "https://example.test/soup")
	if result.ReviewText != "" || len(allIngredients(result.IngredientGroups)) != 3 {
		t.Fatalf("nested articles = %#v", result)
	}
}

func TestIncompleteStructuredRecipeDoesNotBorrowAnotherRecipe(t *testing.T) {
	body := `<script type="application/ld+json">{"@type":"Recipe","name":"First soup"}</script><main><h1>Second soup</h1><h2>Ingredients</h2><ul><li>2 carrots</li><li>1 litre water</li><li>3 g salt</li></ul><h2>Instructions</h2><ol><li>Mix everything in the pan.</li><li>Cook the soup and serve warm.</li></ol></main>`
	if code := extractFailure(t, body, "https://example.test/soup"); code != RecipeIncomplete {
		t.Fatalf("unrelated body = %s", code)
	}

	body = `<script type="application/ld+json">{"@type":"Recipe","name":"First soup"}</script><main><article><h1>First soup</h1><h2>Ingredients</h2><p>2 carrots</p></article><article><h1>Second soup</h1><h2>Ingredients</h2><p>3 onions</p></article></main>`
	if code := extractFailure(t, body, "https://example.test/soup"); code != RecipeIncomplete {
		t.Fatalf("competing bodies = %s", code)
	}

	body = `<script type="application/ld+json">{"@type":"Recipe","name":"First soup","recipeIngredient":["beans"]}</script>` +
		`<main><article><h1>First soup</h1></article><article><h1>Second soup</h1><h2>Ingredients</h2><ul><li>2 onions</li></ul><h2>Method</h2><ol class="instructions"><li>Chop the onions.</li><li>Fry the onions in a pan.</li></ol></article></main>`

	result := mustExtract(t, body, "https://example.test/soup")
	if steps := allSteps(result.Sections); len(steps) != 0 {
		t.Fatalf("method from another article = %#v", steps)
	}

	const (
		schema    = `<script type="application/ld+json">{"@type":"Recipe","name":"First soup","recipeIngredient":["beans","salt"],"recipeInstructions":"Simmer the beans."}</script>`
		otherList = `<ul><li>4 cups beans</li><li>2 tsp salt</li></ul>`
	)
	for _, content := range []string{
		`<article><h2>Second soup</h2>` + otherList + `</article>`,
		`<h1>Second soup</h1>` + otherList,
	} {
		result := mustExtract(t, schema+"<main><h1>First soup</h1>"+content+"</main>", "https://example.test/soup")
		if lines := allIngredients(result.IngredientGroups); !slices.Equal(lines, []string{"beans", "salt"}) {
			t.Fatalf("amounts from another recipe = %q", lines)
		}
	}
}

func TestVisibleIngredientsCompleteMatchingRows(t *testing.T) {
	schema := `<script type="application/ld+json">{"@type":"Recipe","name":"Bean soup","recipeIngredient":["beans","1 tsp salt"],"recipeInstructions":["Simmer until tender."]}</script>`
	for _, tt := range []struct {
		seasoning string
		wantLines []string
		titles    []string
	}{
		{"1 tsp (5 mL) salt", []string{"2 cups beans", "1 tsp (5 mL) salt"}, []string{"Soup", "Seasoning"}},
		{"1 tsp sugar", []string{"beans", "1 tsp salt"}, []string{""}},
		{"½ to 1 tsp salt", []string{"beans", "1 tsp salt"}, []string{""}},
		{`10 tsp <span data-ingredient-name>salt</span>`, []string{"2 cups beans", "1 tsp salt"}, []string{"Soup", "Seasoning"}},
		{`1 tbsp <span data-ingredient-name>salt</span>`, []string{"2 cups beans", "1 tsp salt"}, []string{"Soup", "Seasoning"}},
	} {
		body := schema + `<main><h1>Bean soup</h1><h2>Soup</h2><ul><li>2 cups beans</li></ul><h2>Seasoning</h2><ul><li>` + tt.seasoning + `</li></ul></main>`

		result := mustExtract(t, body, "https://example.test/soup")
		if lines := allIngredients(result.IngredientGroups); !slices.Equal(lines, tt.wantLines) {
			t.Fatalf("ingredients beside %q = %q", tt.seasoning, lines)
		}

		var titles []string
		for _, group := range result.IngredientGroups {
			titles = append(titles, group.Title)
		}

		if !slices.Equal(titles, tt.titles) {
			t.Fatalf("group titles beside %q = %q", tt.seasoning, titles)
		}
	}
}

func TestVisibleMethodRetainsStructuredStepDetails(t *testing.T) {
	const source = `<script type="application/ld+json">{"@type":"Recipe","name":"Bean soup","recipeIngredient":["beans"],
		"recipeInstructions":[{"@type":"HowToStep","text":"Soak overnight.","tool":"Bowl","url":"https://example.test/soup#soak"}]}</script>`
	for _, method := range []string{
		`<ol class="instructions"><li><span>Step 1</span><p>Soak overnight.</p></li><li>Drain. <p>Simmer until tender.</p></li></ol>`,
		`<div class="tasty-recipes"><div class="tasty-recipes-instructions"><ol><li>Soak overnight.</li><li>Drain. Simmer until tender.</li></ol></div></div>`,
		`<h2>Instructions</h2><div>Cook: 60 min.</div><ol><li>Soak overnight.</li><li>Drain. Simmer until tender.</li></ol>`,
	} {
		result := mustExtract(t, source+"<main><h1>Bean soup</h1>"+method+"</main>", "https://example.test/soup")

		steps := allSteps(result.Sections)
		if len(steps) != 2 || steps[0].URL != "https://example.test/soup#soak" || !slices.Equal(steps[0].Tools, []string{"Bowl"}) || steps[1].Text != "Drain. Simmer until tender." {
			t.Fatalf("steps = %#v", steps)
		}
	}

	method := `<main><h1>Bean soup</h1><div class="instructions"><div class="step"><h2>Soak overnight.</h2><p>Cover the beans with cold water.</p></div></div></main>`
	result := mustExtract(t, source+method, "https://example.test/soup")

	steps := allSteps(result.Sections)
	if len(steps) != 1 || !strings.Contains(steps[0].Text, "Cover the beans with cold water.") || !slices.Equal(steps[0].Tools, []string{"Bowl"}) || steps[0].URL != "https://example.test/soup#soak" {
		t.Fatalf("expanded step = %#v", steps)
	}
}

func TestVisibleMeasuresStayWithTheirIngredient(t *testing.T) {
	const schema = `<script type="application/ld+json">{"@type":"Recipe","name":"Bean soup","recipeIngredient":["250 g beans","1 onion"],"recipeInstructions":"Simmer until tender."}</script>`
	for _, tc := range []struct{ alternative, want string }{
		{"beans", "250 g (9 oz) beans"},
		{"lentils", "250 g beans"},
	} {
		page := schema + `<main><h1>Bean soup</h1><ul data-unit="metric"><li><span>250 g</span> beans</li><li>1 onion</li></ul><ul data-unit="imperial"><li><span>9 oz</span> ` + tc.alternative + `</li><li>1 onion</li></ul></main>`

		result := mustExtract(t, page, "https://example.test/soup")
		if got := allIngredients(result.IngredientGroups); !slices.Equal(got, []string{tc.want, "1 onion"}) {
			t.Errorf("imperial row for %s: ingredients = %q", tc.alternative, got)
		}
	}
}

func TestVisibleRecipeFieldsFollowSourceLabels(t *testing.T) {
	const (
		list   = `<ul><li>2 carrots</li><li>1 onion</li><li>3 cups water</li></ul>`
		method = `<ol><li>Chop the vegetables.</li><li>Simmer until tender.</li></ol>`
	)
	for _, fields := range []string{
		`<p>Ingredients</p>` + list + `<h2>Method</h2>` + method,
		`<div class="header_ingredients__button">More recipes</div><div class="recipe_card__ingredients">` + list + `</div><div class="recipe_card__instructions">` + method + `</div>`,
		`<h2>Ingredients</h2>` + list + `<h2>Aan de slag met carrot soup</h2>` + method,
	} {
		r := mustExtract(t, `<article><h1>Carrot soup with herbs</h1>`+fields+`</article>`, "https://example.test/soup")
		if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"2 carrots", "1 onion", "3 cups water"}) {
			t.Fatalf("ingredients = %q", got)
		}

		if steps := allSteps(r.Sections); len(steps) != 2 || steps[1].Text != "Simmer until tender." {
			t.Fatalf("method = %+v", steps)
		}
	}
}

func TestVisibleMethodRetainsBoldStepsWithLinks(t *testing.T) {
	const (
		article = `<article><h1>Oat bread</h1><p>Ingredients</p><ul><li>50 g oats</li><li>1 cup flour</li><li>2 g yeast</li></ul><h2>Method</h2>`
		footer  = `<br><a href="/other">More bread recipes</a></p></article>`
	)

	for _, method := range []string{
		`<p>Mix the ingredients.<br><strong>Roll out the <a href="/dough">dough</a>.</strong><br>Bake until golden.`,
		`<p>1. Mix the ingredients.<br><strong>2. Roll out the <a href="/dough">dough</a>.</strong><br>3. Bake until golden.`,
	} {
		r := mustExtract(t, article+method+footer, "https://example.test/oats")
		if steps := allSteps(r.Sections); len(r.Sections) != 1 || len(steps) != 3 || !strings.Contains(steps[1].Text, "Roll out the dough") || !strings.Contains(steps[2].Text, "Bake until golden.") {
			t.Fatalf("method = %+v", r.Sections)
		}
	}
}

func TestBannerTitleIdentifiesOneArticle(t *testing.T) {
	const schema = `<script type="application/ld+json">{"@type":"Recipe","name":"Seed loaf","recipeIngredient":["oats","seeds"],"recipeInstructions":["Bake until golden."]}</script>`

	markup := `<article><h2>Seed loaf recipe</h2><div class="ingredients"><ul><li>2 cups oats</li><li>1 tbsp seeds</li></ul></div></article>`

	r := mustExtract(t, schema+`<header><h1>From the bakery</h1></header>`+markup, "https://example.test/loaf")
	if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"2 cups oats", "1 tbsp seeds"}) {
		t.Fatalf("ingredients = %q", got)
	}
}

func TestNamedArticleSuppliesItsCookingParagraphs(t *testing.T) {
	body := `<main><h1>Oat loaf</h1><h2>Ingredients</h2><ul><li>100 g oats</li><li>2 g salt</li><li>1 cup water</li></ul>
		<article><h3>Cooking the oat loaf</h3><p>Mix the oats, salt and water together until the dough holds its shape.</p>
		<p>Bake the loaf in a hot oven until the crust is golden.</p><figure>Other breads</figure></article></main>`

	r := mustExtract(t, body, "https://example.test/loaf")
	if steps := allSteps(r.Sections); len(steps) != 2 || steps[1].Text != "Bake the loaf in a hot oven until the crust is golden." {
		t.Fatalf("method = %+v", steps)
	}

	other := strings.Replace(body, "Cooking the oat loaf", "Baking rye buns", 1)

	r = mustExtract(t, other, "https://example.test/loaf")
	if steps := allSteps(r.Sections); len(steps) > 0 {
		t.Fatalf("method from a different article = %+v", steps)
	}
}

func TestNumberedArticleSectionsCompleteARecipe(t *testing.T) {
	body := htmlWith(`{"@type":"Recipe","name":"Oat bowl","recipeIngredient":["50 g oats","200 ml milk"]}`) +
		`<article><h1>Oat bowl</h1><h2>Cook the oats</h2><p>1- Warm the milk.</p><p>2- Stir in the oats.</p>
		<h2>Serve</h2><p>1- Divide between two bowls.</p><p>2- Top with berries.</p>
		<h2>Reviews</h2><p>10- A reader's comment.</p><p>21- Another reader's comment.</p></article>`
	r := mustExtract(t, body, "https://example.test/oats")

	steps := allSteps(r.Sections)
	if len(r.Sections) != 2 || r.Sections[0].Title != "Cook the oats" || r.Sections[1].Title != "Serve" ||
		len(steps) != 4 || steps[0].Text != "Warm the milk." || steps[3].Text != "Top with berries." {
		t.Fatalf("numbered sections = %+v", r.Sections)
	}
}

func TestArticlePanelColumns(t *testing.T) {
	const (
		header = `<div>Ingredient</div><div>kg</div><div>%</div>`
		flour  = `<div>Flour</div><div>0.400</div><div>80</div>`
		seeds  = `<div>Sunflower seeds</div><div>0.100</div><div>20</div>`
	)
	for _, tc := range []struct {
		name, grid string
		assigned   bool
	}{
		{"measured", header + flour + seeds, true},
		{"incomplete row", header + flour + `<div>Sunflower seeds</div><div>0.100</div>`, false},
		{"unlabelled", `<div>Flour</div><div>400 g</div><div>Sunflower seeds</div><div>50 g</div>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `<h1>Seed loaf</h1><div id="supplies">Ingredients</div><section aria-labelledby="supplies">` + tc.grid +
				`</section><div id="directions">Method</div><section aria-labelledby="directions">
				<p>Mix the dough until it comes together.</p><p>Bake the loaf until golden.</p></section><aside>Other breads</aside>`
			r := mustExtract(t, body, "https://example.test/loaf")

			ingredients, steps := allIngredients(r.IngredientGroups), allSteps(r.Sections)
			if !tc.assigned {
				if len(ingredients)+len(steps) != 0 || !strings.Contains(r.ReviewText, "Sunflower seeds") || !strings.Contains(r.ReviewText, "Bake the loaf") || strings.Contains(r.ReviewText, "Other breads") {
					t.Fatalf("ambiguous grid produced %q, %v, review %q", ingredients, steps, r.ReviewText)
				}

				return
			}

			if !slices.Equal(ingredients, []string{"0.400 kg Flour (80%)", "0.100 kg Sunflower seeds (20%)"}) || len(steps) != 2 || steps[1].Text != "Bake the loaf until golden." || r.ReviewText != "" {
				t.Fatalf("measured grid produced %q, %v, review %q", ingredients, steps, r.ReviewText)
			}
		})
	}
}

func TestArticleKeepsAlternateMeasuresAndPageControlsOutOfRecipeFields(t *testing.T) {
	body := `<main><h1>Roasted carrots</h1><p>Serves 2</p><section><h2>Ingredients</h2>
		<select><option>Metric</option><option>Imperial</option></select>
		<ul><li>500 g carrots</li><li>30 ml oil</li><li>5 g salt</li><li>Equipment: roasting pan</li></ul>
		<ul class="visually-hidden"><li>1 lb carrots</li><li>2 tbsp oil</li><li>1 tsp salt</li></ul></section>
		<section><h2>How to make roasted carrots</h2><ol><li>Coat the carrots with oil and salt.</li><li>Roast until tender.</li></ol>
		<p>Read our guide to root vegetables.</p></section></main>`

	r := mustExtract(t, body, "https://example.test/carrots")
	if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"500 g carrots", "30 ml oil", "5 g salt"}) {
		t.Fatalf("ingredients = %q", got)
	}

	if !slices.Equal(r.Equipment, []string{"roasting pan"}) {
		t.Fatalf("equipment = %q", r.Equipment)
	}

	if len(r.Yields) != 1 || !strings.Contains(r.Yields[0].Text, "2") {
		t.Fatalf("yield = %v", r.Yields)
	}

	if got := allSteps(r.Sections); len(got) != 2 || got[0].Text != "Coat the carrots with oil and salt." || got[1].Text != "Roast until tender." {
		t.Fatalf("steps = %v", got)
	}
}

func TestIngredientTabAndMethodSection(t *testing.T) {
	body := `<header><h1>Potato soup</h1></header><section><div role="tablist"><button role="tab" id="food" aria-controls="items">Ingredients</button>
		<button role="tab" id="tools" aria-controls="utensils">Equipment</button></div>
		<div role="tabpanel" id="items" aria-labelledby="food"><ul><li>2 potatoes</li><li>1 cup stock</li><li>1 onion</li></ul></div>
		<div role="tabpanel" id="utensils" aria-labelledby="tools"><ul><li>Saucepan</li></ul></div></section>
		<section><h2>Step by step</h2><div><p>Step 1</p><ul><li>Peel the potatoes.</li><li>Simmer in stock until tender.</li></ul>
		<button>Show recipe</button></div></section>`

	r := mustExtract(t, body, "https://example.test/soup")
	if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"2 potatoes", "1 cup stock", "1 onion"}) {
		t.Fatalf("ingredients = %q", got)
	}

	if got := allSteps(r.Sections); len(got) != 2 || got[0].Text != "Peel the potatoes." || got[1].Text != "Simmer in stock until tender." {
		t.Fatalf("steps = %v", got)
	}
}

func TestStructuredRecipeDoesNotDependOnArticleCandidates(t *testing.T) {
	body := htmlWith(`{"@type":"Recipe","name":"First soup","recipeIngredient":["1 carrot"]}`) + `<main>` + strings.Repeat(`<article><h1>Other soup</h1><h2>Ingredients</h2><p>2 onions</p></article>`, maximumSemanticCandidates+1) + `</main>`

	result := mustExtract(t, body, "https://example.test/soup")
	if ingredients := allIngredients(result.IngredientGroups); len(ingredients) != 1 || ingredients[0] != "1 carrot" || result.ReviewText != "" {
		t.Fatalf("structured recipe = %#v", result)
	}
}

func TestMetaJSONLDAndDoubleEscapedSteps(t *testing.T) {
	meta := `<meta name="application/ld+json" content="{&quot;@type&quot;:&quot;Recipe&quot;,&quot;name&quot;:&quot;Herb broth&quot;,&quot;recipeIngredient&quot;:[&quot;2 carrots&quot;,&quot;1 litre water&quot;],&quot;recipeInstructions&quot;:[&quot;Heat to 200&amp;amp;deg;C and simmer.&quot;,&quot;Stir &amp;amp;amp; serve.&quot;]}">`
	body := `<html><head>` + meta + `</head><body><main><h1>Herb broth</h1><p>Heat to 200°C and simmer. Keep salt and pepper nearby.</p></main></body></html>`

	result := mustExtract(t, body, "https://example.test/broth")
	if result.Name != "Herb broth" || len(allIngredients(result.IngredientGroups)) != 2 {
		t.Fatalf("meta json-ld = %#v", result)
	}

	steps := allSteps(result.Sections)
	if len(steps) != 2 || steps[0].Text != "Heat to 200°C and simmer." || steps[1].Text != "Stir &amp; serve." {
		t.Fatalf("confirmed entity steps = %#v", steps)
	}
}

func TestCheckboxIngredientsAndSplitAsideArticle(t *testing.T) {
	checkboxPage := `<main><h1>Avocado eggs</h1><div class="ingredients"><h2>Ingredients</h2>` +
		`<div><input type="checkbox" id="i1"><label for="i1"><span>2 </span><p>ripe avocados</p></label></div>` +
		`<div><input type="checkbox" id="i2"><label for="i2"><span>4 </span><p>large eggs</p></label></div>` +
		`<div><input type="checkbox" id="i3"><label for="i3"><span>1 tsp</span><p>sea salt</p></label></div></div>` +
		`<h2>Method</h2><ol><li>Halve the avocados and remove the pits.</li><li>Crack the eggs in and bake until set.</li></ol></main>`

	r := mustExtract(t, checkboxPage, "https://example.test/avocado")
	if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"2 ripe avocados", "4 large eggs", "1 tsp sea salt"}) || r.ReviewText != "" {
		t.Fatalf("checkbox ingredients = %q (review %q)", got, r.ReviewText)
	}

	splitPage := `<html><body><h1>Cheese toastie</h1><div class="layout"><article><p><b>Method</b></p><ol><li>Preheat a sandwich press.</li><li>Layer the fillings and grill until golden.</li></ol></article>` +
		`<aside><h2>Ingredients</h2><ul><li>2 slices bread</li><li>1 tbsp pesto</li><li>50 g cheddar</li></ul></aside></div></body></html>`

	r = mustExtract(t, splitPage, "https://example.test/toastie")
	if got := allIngredients(r.IngredientGroups); len(got) != 3 || len(allSteps(r.Sections)) != 2 || r.ReviewText != "" {
		t.Fatalf("split article = %q, %v (review %q)", got, r.Sections, r.ReviewText)
	}
}

func TestVisibleReconciliationCoversTitleOnlyPluralScaledAndNestedNotes(t *testing.T) {
	titleOnly := htmlWith(`{"@type":"Recipe","name":"Layered cake","recipeIngredient":["Sponge","Glaze"],"recipeInstructions":["Bake and glaze."]}`) +
		`<main><h1>Layered cake</h1><div><h2>Sponge</h2><div><p>200 g flour</p><p>3 eggs</p></div></div><div><h2>Glaze</h2><div><p>100 g sugar</p><p>2 tbsp lemon juice</p></div></div></main>`

	r := mustExtract(t, titleOnly, "https://example.test/cake")
	if len(r.IngredientGroups) != 2 || r.IngredientGroups[0].Title != "Sponge" || r.IngredientGroups[1].Title != "Glaze" || len(allIngredients(r.IngredientGroups)) != 4 {
		t.Fatalf("title-only recovery = %+v", r.IngredientGroups)
	}

	scaled := htmlWith(`{"@type":"Recipe","name":"Tofu wraps","recipeIngredient":["15.873 oz firm tofu","⅓ cup oil","5 soft tortilla","⅛ tsp salt","garlic"],"recipeInstructions":["Mix and wrap."]}`) +
		`<main><h1>Tofu wraps</h1><ul><li>16 oz (450g) firm tofu, pressed</li><li>⅓ cups (80ml) oil</li><li>5 soft tortillas</li><li>½ tsp salt</li><li>pinch garlic</li></ul></main>`

	r = mustExtract(t, scaled, "https://example.test/wraps")
	if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"16 oz (450g) firm tofu, pressed", "⅓ cups (80ml) oil", "5 soft tortillas", "⅛ tsp salt", "pinch garlic"}) {
		t.Fatalf("scaled reconciliation = %q", got)
	}

	nestedNote := `<main><h1>Bean stew</h1><h2>Ingredients</h2><ul><li>1 lb beans</li><li>150 g onion<ul><li>roughly 1 large onion</li></ul></li><li>2 tsp salt</li></ul>` +
		`<h2>Method</h2><ol><li>Saute the onion in oil.</li><li>Simmer the beans with salt until tender.</li></ol></main>`

	r = mustExtract(t, nestedNote, "https://example.test/stew")
	if got := allIngredients(r.IngredientGroups); !slices.Equal(got, []string{"1 lb beans", "150 g onion (roughly 1 large onion)", "2 tsp salt"}) {
		t.Fatalf("nested note ingredients = %q", got)
	}
}

func TestStructuredSubgroupsMultiPartAndHeadinglessRecipes(t *testing.T) {
	subgroups := `<main><h1>Spiced buns</h1><h2>Ingredients</h2><ul><li>4 cups flour</li><li>1 tsp cinnamon</li><li>2 eggs</li></ul>` +
		`<h2>Glaze</h2><ul><ul><li>1/3 cup sugar</li><li>1/2 cup hot water</li></ul></ul>` +
		`<h2>Method</h2><ol><li>Mix the dough and shape into buns.</li><li>Bake until golden and brush with glaze.</li></ol></main>`

	r := mustExtract(t, subgroups, "https://example.test/buns")
	if got := allIngredients(r.IngredientGroups); len(got) != 5 || len(r.IngredientGroups) != 2 || r.IngredientGroups[1].Title != "Glaze" {
		t.Fatalf("subgroups = %+v", r.IngredientGroups)
	}

	multiPart := `<main><h1>Savory pancake</h1>` +
		`<dl class="ingredients"><h3>Batter</h3><dt>160 g flour</dt><dt>250 ml water</dt></dl><ul class="instructions"><li>Whisk the batter until smooth.</li><li>Cook the pancake in a hot pan.</li></ul>` +
		`<dl class="ingredients"><h3>Sauce</h3><dt>60 ml soy sauce</dt><dt>15 g sugar</dt></dl><ul class="instructions"><li>Stir the sauce over medium heat until thick.</li></ul></main>`

	r = mustExtract(t, multiPart, "https://example.test/pancake")
	if len(allIngredients(r.IngredientGroups)) != 4 || len(allSteps(r.Sections)) != 3 || r.ReviewText != "" {
		t.Fatalf("multi-part = %+v, %+v", r.IngredientGroups, r.Sections)
	}

	headingless := `<html><head><title>Bento Filler: Orange Carrots | Site</title></head><body>` +
		`<h1>Bento Filler: Orange Carrots</h1><h3>Recipe: Orange Carrots</h3>` +
		`<ul><li>3 large carrots</li><li>1/4 tsp salt</li><li>1 tbsp soy sauce</li></ul>` +
		`<p>Peel the carrots and slice into thick rounds.</p><p>Simmer the carrots with salt and soy sauce until tender.</p></body></html>`

	r = mustExtract(t, headingless, "https://example.test/carrots")
	if len(allIngredients(r.IngredientGroups)) != 3 || len(allSteps(r.Sections)) != 2 || r.ReviewText != "" {
		t.Fatalf("headingless = %+v, %+v", r.IngredientGroups, r.Sections)
	}

	unheadedIngs := `<main><h1>Roasted fruit</h1><ul><li>200 g rhubarb</li><li>200 g strawberries</li></ul><h3>Custard</h3><ul><li>4 egg yolks</li><li>600 ml cream</li></ul>` +
		`<div>Method</div><ol><li>Roast the fruit in a hot oven.</li><li>Whisk the custard until thick and serve warm.</li></ol></main>`

	r = mustExtract(t, unheadedIngs, "https://example.test/fruit")
	if len(allIngredients(r.IngredientGroups)) != 4 || len(r.IngredientGroups) != 2 || r.IngredientGroups[1].Title != "Custard" || r.ReviewText != "" {
		t.Fatalf("unheaded ingredients = %+v (review %q)", r.IngredientGroups, r.ReviewText)
	}
}

func TestHardNegativeNonRecipePagesStayRejected(t *testing.T) {
	nonRecipes := []struct {
		name, html string
	}{
		{
			"roundup with two headingless recipes",
			`<html><head><title>Summer Salads</title></head><body><h1>Summer Salads</h1>` +
				`<h2>Summer Salads</h2><ul><li>2 cups greens</li><li>1 cup berries</li><li>2 tbsp oil</li></ul><p>Toss everything together in a bowl.</p><p>Chill before serving.</p>` +
				`<h2>Summer Salads</h2><ul><li>3 tomatoes</li><li>1 cucumber</li><li>1 tbsp vinegar</li></ul><p>Slice the vegetables thinly.</p><p>Season with salt and serve.</p></body></html>`,
		},
		{
			"product comparison with dimensions and prose",
			`<html><head><title>Cast Iron Skillet Review</title></head><body><main><h1>Cast Iron Skillet Review</h1>` +
				`<ul><li>12 inch diameter</li><li>8 lb weight</li><li>3 mm wall thickness</li></ul>` +
				`<p>We tested this skillet on gas and induction ranges for six weeks.</p><p>Our reviewers measured heat distribution across the cooking surface.</p></main></body></html>`,
		},
		{
			"unrelated aside does not turn article into recipe",
			`<html><body><article><h1>Kitchen Tips</h1><p>Keep your knives sharp for safer prep work.</p></article>` +
				`<aside><h2>Ingredients</h2><ul><li>2 cups flour</li><li>1 cup milk</li><li>1 tsp salt</li></ul></aside></body></html>`,
		},
		{
			"hardware spec sheet with numbered bullets and prose",
			`<html><head><title>Laptop Specs</title></head><body><main><h1>Laptop Specs</h1>` +
				`<ul><li>16 GB memory</li><li>512 GB storage</li><li>3 USB ports</li></ul>` +
				`<p>This laptop handles daily office workloads without fan noise.</p><p>Battery endurance lasted through two flights during our testing.</p></main></body></html>`,
		},
	}

	for _, tc := range nonRecipes {
		t.Run(tc.name, func(t *testing.T) {
			if code := extractFailure(t, tc.html, "https://example.test/non-recipe"); code != NoRecipeStructuredData {
				t.Fatalf("hard negative %q = %s, want %s", tc.name, code, NoRecipeStructuredData)
			}
		})
	}
}
