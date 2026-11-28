package importer

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func TestDocumentOCRSeamTwoColumnCardAndLowConfidenceWarning(t *testing.T) {
	highJSON := `[` +
		`{"text":"— 42 —","box":[40,10,120,32],"score":0.95},` +
		`{"text":"Lemon Olive Oil Cake","box":[40,60,420,92],"score":0.97},` +
		`{"text":"Ingredients","box":[40,140,200,168],"score":0.96},` +
		`{"text":"1½/2 cups flour","box":[40,174,260,200],"score":0.92},` +
		`{"text":"1 cup sugar","box":[40,206,220,232],"score":0.95},` +
		`{"text":"2 eggs","box":[40,238,160,264],"score":0.94},` +
		`{"text":"Instructions","box":[360,140,540,168],"score":0.96},` +
		`{"text":"1. Whisk the dry ingredients together.","box":[360,174,760,200],"score":0.93},` +
		`{"text":"2. Fold in eggs and bake at 350F for 35 minutes.","box":[360,206,780,232],"score":0.91}` +
		`]`

	dir := toolPath(t, map[string]string{
		"savorum-ocr": `if [ "$1" = "-list-langs" ]; then printf 'eng\nkor\n'; exit 0; fi; printf '%s\n' '` + highJSON + `'`,
	})
	withTools(t, dir)

	scan := readDocumentFixture(t, "document-scan.png")

	batch, err := (documentAdapter{}).Import(t.Context(), Input{Name: "card.png", Data: scan}, Options{OCRLanguage: "en"})
	if err != nil {
		t.Fatalf("Import(high-conf): %v", err)
	}

	if len(batch.Recipes) != 1 {
		t.Fatalf("recipes = %d, want 1", len(batch.Recipes))
	}

	rec := batch.Recipes[0]
	if rec.Document.Title != "Lemon Olive Oil Cake" {
		t.Fatalf("Title = %q, want Lemon Olive Oil Cake", rec.Document.Title)
	}

	if len(rec.Document.IngredientSections) == 0 || len(rec.Document.IngredientSections[0].Ingredients) != 3 {
		t.Fatalf("ingredients = %+v, want 3", rec.Document.IngredientSections)
	}

	if got := rec.Document.IngredientSections[0].Ingredients[0].SourceText; !strings.Contains(got, "1½ cups flour") {
		t.Fatalf("first ingredient = %q, want normalized fraction", got)
	}

	if len(rec.Document.InstructionSections) == 0 || len(rec.Document.InstructionSections[0].Steps) != 2 {
		t.Fatalf("instructions = %+v, want 2 steps", rec.Document.InstructionSections)
	}

	for _, d := range rec.Diagnostics {
		if d.Code == "ocr_low_confidence" {
			t.Fatalf("unexpected low-confidence warning on high-confidence scan: %+v", d)
		}
	}

	lowJSON := `[{"text":"x?1!","box":[40,40,120,70],"score":0.42},{"text":"m@9","box":[40,80,120,110],"score":0.48}]`
	lowDir := toolPath(t, map[string]string{
		"savorum-ocr": `if [ "$1" = "-list-langs" ]; then printf 'eng\n'; exit 0; fi; printf '%s\n' '` + lowJSON + `'`,
	})
	withTools(t, lowDir)

	lowBatch, err := (documentAdapter{}).Import(t.Context(), Input{Name: "mismatched.png", Data: scan}, Options{OCRLanguage: "en"})
	if err != nil {
		t.Fatalf("Import(low-conf): %v", err)
	}

	hasWarning := slices.ContainsFunc(lowBatch.Recipes[0].Diagnostics, func(d Diagnostic) bool {
		return d.Code == "ocr_low_confidence" && d.Severity == SeverityWarning
	})
	if !hasWarning {
		t.Fatalf("missing ocr_low_confidence warning in diagnostics: %+v", lowBatch.Recipes[0].Diagnostics)
	}
}

func TestPrepareDocumentImageInvertsDarkModeScreenshotsOnly(t *testing.T) {
	t.Parallel()

	encodePNG := func(bg, fg uint8) []byte {
		img := image.NewGray(image.Rect(0, 0, 200, 120))

		for y := range 120 {
			for x := range 200 {
				img.SetGray(x, y, color.Gray{Y: bg})
			}
		}

		for y := 40; y < 56; y++ {
			for x := 20; x < 180; x++ {
				img.SetGray(x, y, color.Gray{Y: fg})
			}
		}

		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}

		return buf.Bytes()
	}

	light := encodePNG(245, 20)
	if out, name, err := prepareDocumentImage(light, "light.png"); err != nil || name != "light.png" || !bytes.Equal(out, light) {
		t.Fatalf("light screenshot was modified: name=%s err=%v", name, err)
	}

	dark := encodePNG(18, 240)

	out, name, err := prepareDocumentImage(dark, "dark.png")
	if err != nil || name != "scaled.png" {
		t.Fatalf("dark screenshot was not inverted: name=%s err=%v", name, err)
	}

	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode inverted PNG: %v", err)
	}

	bgY, _, _, _ := decoded.At(5, 5).RGBA()
	fgY, _, _, _ := decoded.At(50, 48).RGBA()

	if bgY>>8 < 200 || fgY>>8 > 50 {
		t.Fatalf("inverted pixels bg=%d fg=%d, want light background with dark text", bgY>>8, fgY>>8)
	}
}

func TestDocumentOCRSeamRTLRecipeViaTesseractTSV(t *testing.T) {
	tsv := strings.Join([]string{
		"level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext",
		"5\t1\t1\t1\t1\t1\t200\t20\t120\t20\t88\tشوربة",
		"5\t1\t1\t1\t1\t2\t100\t20\t90\t20\t0\tعدس",
		"5\t1\t1\t2\t1\t1\t200\t70\t120\t20\t90\tالمكونات:",
		"5\t1\t1\t2\t2\t1\t200\t100\t80\t20\t0\t2",
		"5\t1\t1\t2\t2\t2\t110\t100\t80\t20\t0\tكوب",
		"5\t1\t1\t2\t2\t3\t20\t100\t80\t20\t0\tعدس",
		"5\t1\t1\t3\t1\t1\t200\t150\t120\t20\t92\tالطريقة:",
		"5\t1\t1\t3\t2\t1\t100\t180\t220\t20\t80\tاطبخ العدس حتى ينضج.",
	}, "\n")

	dir := toolPath(t, map[string]string{
		"tesseract": `if [ "$1" = "--list-langs" ]; then printf 'List of available languages (1):\nara\n'; exit 0; fi; printf '` + shellFormat(tsv) + `'`,
	})
	withTools(t, dir)

	scan := readDocumentFixture(t, "document-scan.png")

	batch, err := (documentAdapter{}).Import(t.Context(), Input{Name: "ar.png", Data: scan}, Options{OCRLanguage: "ar"})
	if err != nil {
		t.Fatalf("Import(ar): %v", err)
	}

	rec := batch.Recipes[0].Document
	if rec.Title != "شوربة عدس" {
		t.Fatalf("Title = %q, want شوربة عدس", rec.Title)
	}

	if len(rec.IngredientSections) == 0 || !strings.Contains(rec.IngredientSections[0].Ingredients[0].SourceText, "2 كوب عدس") {
		t.Fatalf("ingredients = %+v", rec.IngredientSections)
	}
}
