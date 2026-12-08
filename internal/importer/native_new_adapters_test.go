package importer_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/savorum/savorum/internal/importer"
	"github.com/savorum/savorum/internal/importer/webrecipe/boundedhtml"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func tinyPNG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 120, G: 80, B: 40, A: 255})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func TestMelaSingleAndArchiveImport(t *testing.T) {
	t.Parallel()

	photo := base64.StdEncoding.EncodeToString(tinyPNG(t))
	raw := []byte(`{
		"id": "mela-1",
		"title": "Lemon Pasta",
		"text": "Bright weeknight pasta.",
		"yield": "4 servings",
		"prepTime": "10 minutes",
		"cookTime": "15 minutes",
		"ingredients": "# Pasta\n400 g spaghetti\n# Sauce\n2 tbsp olive oil\n1 lemon",
		"instructions": "# Pasta\nBoil salted water.\n# Sauce\nToss with oil and zest.",
		"notes": "Save pasta water.",
		"link": "https://example.com/lemon-pasta",
		"categories": ["Weeknight", "Italian"],
		"favorite": true,
		"images": ["` + photo + `"]
	}`)

	reg := importer.DefaultRegistry()

	batch, err := reg.Decode(raw, "lemon-pasta.melarecipe")
	if err != nil {
		t.Fatalf("Decode Mela single: %v", err)
	}

	if batch.Source.Format.ID != "mela" || len(batch.Recipes) != 1 {
		t.Fatalf("batch = %+v", batch.Source)
	}

	rec := batch.Recipes[0]
	if rec.Document.Title != "Lemon Pasta" || len(rec.Document.IngredientSections) != 2 || len(rec.Document.InstructionSections) != 2 {
		t.Fatalf("Mela sections = %+v", rec.Document)
	}

	if rec.LibraryMetadata.Favorite == nil || !*rec.LibraryMetadata.Favorite {
		t.Fatal("Mela favorite not preserved")
	}

	if len(rec.EmbeddedAssets) != 1 || rec.Document.PrimaryImage == "" {
		t.Fatalf("Mela embedded photo missing: %+v", rec.EmbeddedAssets)
	}

	archive := makeZip(t, map[string][]byte{"lemon-pasta.melarecipe": raw})

	batch2, err := reg.Decode(archive, "export.melarecipes")
	if err != nil || batch2.Source.Format.ID != "mela" || len(batch2.Recipes) != 1 {
		t.Fatalf("Decode Mela archive: %v %+v", err, batch2.Source)
	}
}

func TestCooklangSingleAndArchiveImport(t *testing.T) {
	t.Parallel()

	raw := []byte(`---
title: Garlic Butter Mushrooms
servings: 2
prep time: 5 minutes
cook time: 10 minutes
tags: quick, vegetarian
source: https://example.com/mushrooms
---
-- Wash before slicing
== Prep ==
Melt @unsalted butter{30%g} in a #skillet{} over medium heat.

== Cook ==
Add @cremini mushrooms{250%g} and @garlic{2%cloves} and cook for ~{6%minutes}. [- stir occasionally -]
> Finish with chopped parsley.
`)

	reg := importer.DefaultRegistry()

	batch, err := reg.Decode(raw, "mushrooms.cook")
	if err != nil {
		t.Fatalf("Decode Cooklang: %v", err)
	}

	if batch.Source.Format.ID != "cooklang" || len(batch.Recipes) != 1 {
		t.Fatalf("batch = %+v", batch.Source)
	}

	rec := batch.Recipes[0]
	if rec.Document.Title != "Garlic Butter Mushrooms" || len(rec.Document.IngredientSections) != 2 || len(rec.Document.InstructionSections) != 2 {
		t.Fatalf("Cooklang doc = %+v", rec.Document)
	}

	if len(rec.Document.Equipment) != 1 || rec.Document.Equipment[0].Name != "skillet" {
		t.Fatalf("Cooklang equipment = %+v", rec.Document.Equipment)
	}

	if len(rec.Document.Notes) != 1 || rec.Document.Notes[0] != "Finish with chopped parsley." {
		t.Fatalf("Cooklang notes = %+v", rec.Document.Notes)
	}

	if len(rec.Document.InstructionSections[1].Steps[0].IngredientUses) != 2 {
		t.Fatalf("Cooklang step ingredient_uses = %+v", rec.Document.InstructionSections[1].Steps[0].IngredientUses)
	}

	archive := makeZip(t, map[string][]byte{"mushrooms.cook": raw})

	batch2, err := reg.Decode(archive, "recipes.zip")
	if err != nil || batch2.Source.Format.ID != "cooklang" || len(batch2.Recipes) != 1 {
		t.Fatalf("Decode Cooklang zip: %v %+v", err, batch2.Source)
	}
}

func TestCooklangSpecificationSyntax(t *testing.T) {
	t.Parallel()

	raw := []byte(`---
title: Baked Potato
locale: en_US
time:
  prep: 10m
source:
  name: Mum
  url: https://example.com/potato
tags:
  - dinner
  - comfort food
---
Poke holes in @potato{2}. Season with @salt
and @?chilli flakes{1%pinch}.

Rub with @olive oil{2%tbsp}(extra virgin), then add more @&salt.
Bake in the #oven{} for ~{25%minutes}.

Serve with @./sauces/Chive Sauce{} and @-water.
> Don't burn
> the potatoes.
`)

	batch, err := importer.DefaultRegistry().Decode(raw, "Baked Potato.cook")
	if err != nil {
		t.Fatal(err)
	}

	rec := batch.Recipes[0]
	doc := rec.Document

	if err := recipe.ValidateForWrite(doc, units.DefaultCatalog()); err != nil {
		t.Fatalf("imported recipe cannot be stored: %v", err)
	}

	if doc.Language != "en-US" || doc.Times == nil || doc.Times.Prep == nil || doc.Times.Prep.Value != "PT10M" ||
		doc.Source.URL != "https://example.com/potato" || doc.Source.Attribution != "Mum" || len(rec.OrganizationMemberships) != 2 {
		t.Fatalf("metadata = %+v %+v %+v", doc, doc.Source, rec.OrganizationMemberships)
	}

	var texts []string
	for _, step := range doc.InstructionSections[0].Steps {
		texts = append(texts, step.Text)
	}

	if want := []string{
		"Poke holes in potato. Season with salt and chilli flakes.",
		"Rub with olive oil, then add more salt. Bake in the oven for 25 minutes.",
		"Serve with Chive Sauce and water.",
	}; !slices.Equal(texts, want) {
		t.Fatalf("steps = %q, want %q", texts, want)
	}

	ingredients := doc.IngredientSections[0].Ingredients
	if len(ingredients) != 5 || !ingredients[2].Optional || ingredients[3].Note != "extra virgin" ||
		ingredients[4].Recipe == nil || ingredients[4].Recipe.Title != "Chive Sauce" {
		t.Fatalf("ingredients = %+v", ingredients)
	}

	if uses := doc.InstructionSections[0].Steps[1].IngredientUses; len(uses) != 2 || uses[1].IngredientRef != ingredients[1].ID {
		t.Fatalf("a reference to salt is not the earlier salt: %+v", uses)
	}

	if !slices.Equal(doc.Notes, []string{"Don't burn the potatoes."}) {
		t.Fatalf("notes = %q", doc.Notes)
	}
}

func TestCooklangArchiveFoldersAndPhotos(t *testing.T) {
	t.Parallel()

	archive := makeZip(t, map[string][]byte{
		"Breakfast/Pancakes.cook":            []byte("Whisk @flour{200%g} with @milk{300%ml}.\n"),
		"Breakfast/Pancakes.jpg":             tinyPNG(t),
		"Dessert/Pancakes.cook":              []byte("Fill the crepes with @jam{2%tbsp}.\n"),
		"__MACOSX/Breakfast/._Pancakes.cook": {0, 5, 22, 7},
	})

	batch, err := importer.DefaultRegistry().Decode(archive, "recipes.zip")
	if err != nil {
		t.Fatal(err)
	}

	if len(batch.Recipes) != 2 || batch.Recipes[0].Document.ID == batch.Recipes[1].Document.ID {
		t.Fatalf("recipes = %+v", batch.Recipes)
	}

	for _, rec := range batch.Recipes {
		if photographed := len(rec.EmbeddedAssets) == 1 && rec.Document.PrimaryImage != ""; photographed != (rec.SourceKey == "Breakfast/Pancakes.cook") {
			t.Fatalf("%s photographs = %+v", rec.SourceKey, rec.EmbeddedAssets)
		}
	}
}

func TestCooklangPreservesReferenceNotesYAMLSequencesAndIndentedDashes(t *testing.T) {
	t.Parallel()

	raw := []byte("---\ntitle: Spiced Salt\nauthor: [Ann, Jo]\nyield: 2026-12-08T10:15:30-07:00\ndescription: |\n  First line\n  ---\n  Second line\ncuisine:\n  - \"Indian, Kerala\"\n---\nSeason with @salt{1%tsp}(coarse).\n\nFinish with @&salt{}(finely ground).\n")

	batch, err := importer.DefaultRegistry().Decode(raw, "spiced-salt.cook")
	if err != nil {
		t.Fatalf("Decode Cooklang: %v", err)
	}

	rec := batch.Recipes[0]
	if len(rec.Document.Authors) != 2 || rec.Document.Authors[1].Name != "Jo" || len(rec.Document.Yields) != 1 || rec.Document.Yields[0].Text != "2026-12-08T10:15:30-07:00" {
		t.Fatalf("authors=%+v yields=%+v", rec.Document.Authors, rec.Document.Yields)
	}

	if !strings.Contains(rec.Document.Description, "---") || !strings.Contains(rec.Document.Description, "Second line") {
		t.Fatalf("description = %q", rec.Document.Description)
	}

	if !slices.Equal(rec.Document.Cuisines, []string{"Indian, Kerala"}) {
		t.Fatalf("cuisines = %v", rec.Document.Cuisines)
	}

	steps := rec.Document.InstructionSections[0].Steps
	if len(steps) != 2 || !strings.Contains(steps[1].Text, "finely ground") {
		t.Fatalf("steps = %+v", steps)
	}

	if rec.Document.IngredientSections[0].Ingredients[0].Note != "coarse" {
		t.Fatalf("original ingredient note mutated: %q", rec.Document.IngredientSections[0].Ingredients[0].Note)
	}
}

func TestCroutonSingleAndArchiveImport(t *testing.T) {
	t.Parallel()

	raw := []byte(`{
		"uuid": "crouton-42",
		"name": "Tomato Toast",
		"serves": 2,
		"duration": 5,
		"cookingDuration": 5,
		"webLink": "https://example.com/toast",
		"notes": "Use ripe heirloom tomatoes.",
		"tags": ["Breakfast"],
		"ingredients": [
			{"order": 0, "isSection": true, "ingredient": {"name": "Base"}},
			{"order": 1, "isSection": false, "ingredient": {"name": "sourdough bread"}, "quantity": {"amount": 2, "quantityType": "ITEM"}},
			{"order": 2, "isSection": false, "ingredient": {"name": "olive oil"}, "quantity": {"amount": 15, "quantityType": "MILLILITER"}}
		],
		"steps": [
			{"order": 0, "isSection": false, "step": "Toast the bread until golden."},
			{"order": 1, "isSection": false, "step": "Drizzle with olive oil and top with tomatoes."}
		]
	}`)

	reg := importer.DefaultRegistry()

	batch, err := reg.Decode(raw, "toast.crumb")
	if err != nil {
		t.Fatalf("Decode Crouton: %v", err)
	}

	if batch.Source.Format.ID != "crouton" || len(batch.Recipes) != 1 {
		t.Fatalf("batch = %+v", batch.Source)
	}

	rec := batch.Recipes[0]
	if rec.Document.Title != "Tomato Toast" || len(rec.Document.IngredientSections) != 1 || len(rec.Document.IngredientSections[0].Ingredients) != 2 {
		t.Fatalf("Crouton doc = %+v", rec.Document)
	}

	archive := makeZip(t, map[string][]byte{"toast.crumb": raw})

	batch2, err := reg.Decode(archive, "crouton-backup.zip")
	if err != nil || batch2.Source.Format.ID != "crouton" || len(batch2.Recipes) != 1 {
		t.Fatalf("Decode Crouton zip: %v %+v", err, batch2.Source)
	}
}

func TestRecipeKeeperArchiveImport(t *testing.T) {
	t.Parallel()

	htmlDoc := []byte(`<!DOCTYPE html><html><body>
	<div class="recipe-details">
		<h2 itemprop="name">Roasted Carrots</h2>
		<img class="recipe-photo" src="images/carrots.png" />
		<span itemprop="recipeCourse">Side Dish</span>
		<span itemprop="recipeCategory">Autumn</span>
		<span itemprop="recipeYield">4 servings</span>
		<meta itemprop="prepTime" content="PT10M" />
		<meta itemprop="cookTime" content="PT25M" />
		<meta itemprop="recipeRating" content="5" />
		<meta itemprop="recipeIsFavourite" content="true" />
		<span itemprop="recipeSource"><a href="https://example.com/carrots">Farm Kitchen</a></span>
		<div itemprop="recipeIngredients"><p>500 g carrots</p><p>2 tbsp olive oil</p></div>
		<div itemprop="recipeDirections"><p>Toss carrots with oil.</p><p>Roast at 200 C until tender.</p></div>
		<div itemprop="recipeNotes"><p>Great with cumin.</p></div>
	</div>
	</body></html>`)

	archive := makeZip(t, map[string][]byte{
		"recipes.html":       htmlDoc,
		"images/carrots.png": tinyPNG(t),
	})

	reg := importer.DefaultRegistry()

	batch, err := reg.Decode(archive, "recipekeeper-export.zip")
	if err != nil {
		t.Fatalf("Decode RecipeKeeper: %v", err)
	}

	if batch.Source.Format.ID != "recipekeeper" || len(batch.Recipes) != 1 {
		t.Fatalf("batch = %+v", batch.Source)
	}

	rec := batch.Recipes[0]
	if rec.Document.Title != "Roasted Carrots" || len(rec.Document.IngredientSections) != 1 || len(rec.Document.InstructionSections) != 1 {
		t.Fatalf("RecipeKeeper doc = %+v", rec.Document)
	}

	if rec.LibraryMetadata.Rating == nil || *rec.LibraryMetadata.Rating != 5 || rec.LibraryMetadata.Favorite == nil || !*rec.LibraryMetadata.Favorite {
		t.Fatalf("RecipeKeeper metadata = %+v", rec.LibraryMetadata)
	}

	if len(rec.EmbeddedAssets) != 1 || rec.Document.PrimaryImage == "" {
		t.Fatalf("RecipeKeeper image missing: %+v", rec.EmbeddedAssets)
	}

	// A later export that lists another recipe first keeps this recipe's
	// identity, and a zero time states no time.
	later := bytes.Replace(htmlDoc, []byte(`<div class="recipe-details">`), []byte(`<div class="recipe-details">
		<h2 itemprop="name">Plain Rice</h2>
		<meta itemprop="prepTime" content="PT0S" />
		<meta itemprop="cookTime" content="PT0S" />
	</div>
	<div class="recipe-details">`), 1)

	batch, err = reg.Decode(makeZip(t, map[string][]byte{"recipes.html": later}), "recipekeeper-export.zip")
	if err != nil || len(batch.Recipes) != 2 {
		t.Fatalf("Decode later RecipeKeeper export: %v %+v", err, batch.Recipes)
	}

	if batch.Recipes[0].Document.Times != nil || batch.Recipes[1].Document.ID != rec.Document.ID {
		t.Fatalf("later export = %+v, %s", batch.Recipes[0].Document.Times, batch.Recipes[1].Document.ID)
	}
}

func TestRecipeKeeperImportRejectsHTMLBeyondTheNestingLimit(t *testing.T) {
	t.Parallel()

	htmlDoc := strings.Repeat("<section>", 256) +
		`<div class="recipe-details"><h2 itemprop="name">Roasted Carrots</h2></div>` +
		strings.Repeat("</section>", 256)
	archive := makeZip(t, map[string][]byte{"recipes.html": []byte(htmlDoc)})

	_, err := importer.DefaultRegistry().Decode(archive, "recipekeeper-export.zip")
	if !errors.Is(err, boundedhtml.ErrLimit) {
		t.Fatalf("RecipeKeeper import error = %v, want HTML resource limit", err)
	}
}

func TestCroutonPartialOrderKeepsSourceOrder(t *testing.T) {
	raw := []byte(`{"uuid":"test","name":"Soup","ingredients":[{"ingredient":"flour","quantity":{"amount":"1/2","quantityType":"CUP"}}],"steps":[{"order":2,"step":"First"},"Second",{"order":"unknown","step":"Third"}]}`)

	batch, err := importer.DefaultRegistry().Decode(raw, "soup.crumb")
	if err != nil {
		t.Fatal(err)
	}

	rec := batch.Recipes[0]

	var steps []string

	for _, section := range rec.Document.InstructionSections {
		for _, step := range section.Steps {
			steps = append(steps, step.Text)
		}
	}

	if !slices.Equal(steps, []string{"First", "Second", "Third"}) {
		t.Fatalf("steps = %q", steps)
	}

	if line := rec.Document.IngredientSections[0].Ingredients[0].SourceText; line != "1/2 cup flour" {
		t.Fatalf("ingredient = %q", line)
	}

	for _, d := range rec.Diagnostics {
		if d.Area == "order" && d.Code == "unsupported_field" {
			return
		}
	}

	t.Fatalf("missing order diagnostic in %+v", rec.Diagnostics)
}
