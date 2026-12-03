package units_test

import (
	"encoding/json"
	"math/big"
	"os"
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

type goldenPart struct {
	Amount string `json:"amount"`
	Unit   string `json:"unit"`
}

type goldenPresented struct {
	Amount      string       `json:"amount"`
	Unit        string       `json:"unit"`
	Approximate bool         `json:"approximate"`
	Parts       []goldenPart `json:"parts"`
}

// TestGoldenPresentations reads the corpus the web and native clients also
// run, so every client shows the same measure for the same amount.
func TestGoldenPresentations(t *testing.T) {
	t.Parallel()

	var corpus struct {
		Presentations []struct {
			Amount   string                  `json:"amount"`
			Unit     string                  `json:"unit"`
			System   units.MeasurementSystem `json:"system"`
			Mode     string                  `json:"mode"`
			Expected goldenPresented         `json:"expected"`
		} `json:"presentations"`
	}
	readGolden(t, &corpus)

	catalog := units.DefaultCatalog()

	for _, test := range corpus.Presentations {
		present := catalog.Present
		if test.Mode == "scaled" {
			present = catalog.PresentNormalized
		}

		shown, err := present(recipe.Rational(test.Amount), test.Unit, test.System)
		if err != nil {
			t.Errorf("%s %s in %s, %s: %v", test.Amount, test.Unit, test.System, test.Mode, err)
			continue
		}

		got := goldenPresented{Amount: shown.Amount.RatString(), Unit: shown.Unit, Approximate: shown.Approximate}
		for _, part := range shown.Parts {
			got.Parts = append(got.Parts, goldenPart{Amount: part.Amount.RatString(), Unit: part.Unit})
		}

		if got.Amount != test.Expected.Amount || got.Unit != test.Expected.Unit ||
			got.Approximate != test.Expected.Approximate || !slices.Equal(got.Parts, test.Expected.Parts) {
			t.Errorf("%s %s in %s, %s = %+v, want %+v", test.Amount, test.Unit, test.System, test.Mode, got, test.Expected)
		}
	}
}

func TestGoldenLabels(t *testing.T) {
	t.Parallel()

	var corpus struct {
		Labels []struct {
			Unit     string  `json:"unit"`
			Amount   *string `json:"amount"`
			Expected string  `json:"expected"`
		} `json:"labels"`
	}
	readGolden(t, &corpus)

	for _, test := range corpus.Labels {
		var amount *big.Rat
		if test.Amount != nil {
			amount, _ = new(big.Rat).SetString(*test.Amount)
		}

		if label := units.LabelForLocale(test.Unit, amount, "en"); label != test.Expected {
			t.Errorf("%s × %v = %q, want %q", test.Unit, amount, label, test.Expected)
		}
	}
}

func TestGoldenSeparators(t *testing.T) {
	t.Parallel()

	var corpus struct {
		Separators []struct {
			Locale   string `json:"locale"`
			Expected string `json:"expected"`
		} `json:"separators"`
	}
	readGolden(t, &corpus)

	for _, test := range corpus.Separators {
		if got := units.AmountSeparator(test.Locale); got != test.Expected {
			t.Errorf("%s separator = %q, want %q", test.Locale, got, test.Expected)
		}
	}
}

func readGolden(t *testing.T, corpus any) {
	t.Helper()

	data, err := os.ReadFile("../../testdata/golden/units.json")
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, corpus); err != nil {
		t.Fatal(err)
	}
}
