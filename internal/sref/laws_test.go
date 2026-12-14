package sref_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref"
	"pgregory.net/rapid"
)

func TestLaw32And33RoundTripPreservesExtensionDefaults(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		val := rapid.SampledFrom([]any{false, true, json.Number("0"), "text", nil}).Draw(t, "val")
		extPayload := map[string]any{"approximate": val, "optional": val}

		doc := recipe.Document{
			SchemaVersion: 1,
			ID:            "law-roundtrip",
			Title:         "Round Trip Law",
			IngredientSections: []recipe.IngredientSection{{
				ID: "main",
				Ingredients: []recipe.Ingredient{{
					ID:         "salt",
					Name:       "salt",
					SourceText: "1 g salt",
				}},
			}},
			InstructionSections: []recipe.InstructionSection{{
				ID:    "steps",
				Steps: []recipe.Step{{ID: "s1", Text: "Season."}},
			}},
			Extensions: map[string]any{
				"x-org.savorum.law-check": extPayload,
			},
		}

		encoded, err := sref.Encode(doc)
		if err != nil {
			t.Fatalf("Encode failed: %v", err)
		}

		decoded, err := sref.Decode(encoded)
		if err != nil {
			t.Fatalf("Decode failed: %v", err)
		}

		gotMap, ok := decoded.Extensions["x-org.savorum.law-check"].(map[string]any)
		if !ok {
			t.Fatalf("decoded extension type = %T", decoded.Extensions["x-org.savorum.law-check"])
		}

		if len(gotMap) != len(extPayload) {
			t.Fatalf("extension keys lost: got %#v, want %#v", gotMap, extPayload)
		}

		for k, want := range extPayload {
			if gotMap[k] != want {
				t.Fatalf("extension[%q] = %#v (%T), want %#v (%T)", k, gotMap[k], gotMap[k], want, want)
			}
		}
	})
}

func TestLaw35ArchivePathContainmentAndCasefoldCollisions(t *testing.T) {
	t.Parallel()

	unsafePaths := []struct {
		path    string
		wantReq string
	}{
		{"../escape.txt", "unsafe-archive-path"},
		{"/etc/passwd", "absolute-archive-path"},
		{`assets\hero.jpg`, "backslash-archive-path"},
		{"C:assets/hero.jpg", "drive-letter-archive-path"},
		{"assets//hero.jpg", "empty-archive-path-segment"},
		{"assets/./hero.jpg", "unsafe-archive-path"},
		{"assets/../recipe.json", "unsafe-archive-path"},
		{"assets/bad\x00name.jpg", "control-character-archive-path"},
		{"other/outside.txt", "undeclared-archive-entry"},
	}

	for _, tc := range unsafePaths {
		var buf bytes.Buffer

		zw := zip.NewWriter(&buf)

		w, err := zw.Create(tc.path)
		if err != nil {
			t.Fatal(err)
		}

		_, _ = w.Write([]byte("x"))
		_ = zw.Close()

		_, err = sref.ReadPackage(buf.Bytes(), sref.DefaultLimits())
		if err == nil {
			t.Fatalf("ReadPackage accepted unsafe archive path %q", tc.path)
		}

		if req := sref.RequirementID(err); req != tc.wantReq {
			t.Fatalf("requirement for %q = %q, want %q (err: %v)", tc.path, req, tc.wantReq, err)
		}
	}

	// Case-insensitive duplicate archive paths must be rejected.
	var dup bytes.Buffer

	zw := zip.NewWriter(&dup)
	for _, name := range []string{"assets/Hero.jpg", "assets/hero.jpg"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}

		_, _ = w.Write([]byte("img"))
	}

	_ = zw.Close()

	_, err := sref.ReadPackage(dup.Bytes(), sref.DefaultLimits())
	if err == nil {
		t.Fatal("ReadPackage accepted case-colliding archive paths")
	}

	if req := sref.RequirementID(err); req != "duplicate-archive-entry" {
		t.Fatalf("collision requirement = %q, want %q (err: %v)", req, "duplicate-archive-entry", err)
	}
}
