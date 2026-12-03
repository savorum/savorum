package print

import (
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func readGolden(t *testing.T, name string, value any) {
	t.Helper()

	data, err := os.ReadFile("../../testdata/golden/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, value); err != nil {
		t.Fatal(err)
	}
}

// TestGoldenNumbersAndQuantities reads the corpus the web and native clients
// also run, so a printed amount reads the way the screen shows it.
func TestGoldenNumbersAndQuantities(t *testing.T) {
	t.Parallel()

	var corpus struct {
		Numbers []struct {
			Amount   string `json:"amount"`
			Expected string `json:"expected"`
		} `json:"numbers"`
		Quantities []struct {
			Amount   recipe.Amount           `json:"amount"`
			Unit     string                  `json:"unit"`
			Scale    string                  `json:"scale"`
			System   units.MeasurementSystem `json:"system"`
			Expected struct {
				Text        string `json:"text"`
				Approximate bool   `json:"approximate"`
			} `json:"expected"`
		} `json:"quantities"`
	}
	readGolden(t, "units", &corpus)

	for _, test := range corpus.Numbers {
		value, _ := new(big.Rat).SetString(test.Amount)
		if got := cookNumber(value); got != test.Expected {
			t.Errorf("%s reads %q, want %q", test.Amount, got, test.Expected)
		}
	}

	for _, test := range corpus.Quantities {
		scale, _ := new(big.Rat).SetString(test.Scale)

		shown := newPresenter(units.DefaultCatalog(), test.System, scale, "en").presentAmount(test.Amount, test.Unit)
		if shown.Text != test.Expected.Text || shown.Approximate != test.Expected.Approximate {
			t.Errorf("%+v %s ×%s in %s = %q (approximate %t), want %+v", test.Amount, test.Unit, test.Scale, test.System, shown.Text, shown.Approximate, test.Expected)
		}
	}
}

// TestGoldenStepTiming checks that a printed step adds a timing phase exactly
// when the screen would.
func TestGoldenStepTiming(t *testing.T) {
	t.Parallel()

	var corpus struct {
		Annotations []struct {
			Text     string                 `json:"text"`
			Timing   recipe.TimingAssertion `json:"timing"`
			Expected struct {
				AddsInformation bool `json:"adds_information"`
			} `json:"expected"`
		} `json:"annotations"`
	}
	readGolden(t, "step-timing", &corpus)

	for _, test := range corpus.Annotations {
		if got := phaseAddsInformation(recipe.Step{Text: test.Text}, test.Timing); got != test.Expected.AddsInformation {
			t.Errorf("%q with %+v adds information = %t, want %t", test.Text, test.Timing, got, test.Expected.AddsInformation)
		}
	}
}
