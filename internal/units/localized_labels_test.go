package units_test

import (
	"math/big"
	"testing"

	"github.com/savorum/savorum/internal/units"
)

func TestLegalSpoonsAndNonLatinImperialUnitsAreLocalized(t *testing.T) {
	t.Parallel()

	two := big.NewRat(2, 1)
	catalogs := units.LocalizedLabelCatalogs()

	for locale := range catalogs {
		if got := units.LabelForLocale("volume.tablespoon.us.legal", two, locale); got == "legal tbsp" {
			t.Errorf("%s volume.tablespoon.us.legal leaked raw English %q", locale, got)
		}

		if got := units.LabelForLocale("volume.teaspoon.us.legal", two, locale); got == "legal tsp" {
			t.Errorf("%s volume.teaspoon.us.legal leaked raw English %q", locale, got)
		}
	}

	nonLatin := []string{"ar", "el", "he", "ja", "ko", "ru", "th", "uk", "zh-Hans", "zh-Hant"}
	imperial := map[string]string{
		"length.inch.international": "in",
		"mass.ounce.avoirdupois":    "oz",
		"mass.pound.avoirdupois":    "lb",
	}

	for _, locale := range nonLatin {
		for id, raw := range imperial {
			if got := units.LabelForLocale(id, two, locale); got == raw {
				t.Errorf("%s %s leaked raw English %q", locale, id, got)
			}
		}
	}
}

func TestMetricSymbolsRemainUnchangedAcrossLocales(t *testing.T) {
	t.Parallel()

	four := big.NewRat(4, 1)
	symbols := map[string]string{
		"mass.gram":              "g",
		"mass.kilogram":          "kg",
		"volume.milliliter":      "ml",
		"volume.liter":           "l",
		"temperature.celsius":    "°C",
		"temperature.fahrenheit": "°F",
	}

	for locale := range units.LocalizedLabelCatalogs() {
		for id, want := range symbols {
			if got := units.LabelForLocale(id, four, locale); got != want {
				t.Errorf("%s %s = %q, want %q", locale, id, got, want)
			}
		}
	}
}
