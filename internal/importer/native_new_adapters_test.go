package importer_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/savorum/savorum/internal/importer"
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
}
