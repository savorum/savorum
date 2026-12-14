package units_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/savorum/savorum/internal/devtools/srefcheckout"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

type srefConversionCorpus struct {
	Cases []struct {
		ID         string        `json:"id"`
		SourceUnit string        `json:"source_unit"`
		TargetUnit string        `json:"target_unit"`
		Input      recipe.Amount `json:"input"`
		Expected   struct {
			Amount      *recipe.Amount `json:"amount"`
			Approximate bool           `json:"approximate"`
			Error       string         `json:"error"`
		} `json:"expected"`
	} `json:"cases"`
}

func TestSREFConversionCorpus(t *testing.T) {
	t.Parallel()

	path := filepath.Join(srefcheckout.Root(t), "tests", "units", "conversions.json")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read conversions corpus: %v", err)
	}

	var corpus srefConversionCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatalf("decode conversions corpus: %v", err)
	}

	catalog := units.DefaultCatalog()

	for _, entry := range corpus.Cases {
		t.Run(entry.ID, func(t *testing.T) {
			t.Parallel()

			checkField := func(src, want *recipe.Rational) (bool, string, bool) {
				if src == nil {
					return false, "", true
				}

				converted, err := catalog.Convert(*src, entry.SourceUnit, entry.TargetUnit)
				if err != nil {
					switch {
					case errors.Is(err, units.ErrUnknownUnit):
						return false, "unknown-unit", false
					case errors.Is(err, units.ErrNotPhysical):
						return false, "nonphysical-unit", false
					case errors.Is(err, units.ErrDimensionMismatch):
						return false, "incompatible-dimension", false
					case errors.Is(err, units.ErrNegativeAmount):
						return false, "negative-amount", false
					default:
						t.Fatalf("unexpected error: %v", err)
					}
				}

				if entry.Expected.Error != "" {
					t.Fatalf("expected error %q, got %s", entry.Expected.Error, converted.Rat().RatString())
				}

				if want == nil || converted.Rat().RatString() != want.String() {
					t.Fatalf("got %s, want %v", converted.Rat().RatString(), want)
				}

				return !converted.Exact(), "", true
			}

			var wantVal, wantMin, wantMax *recipe.Rational
			if entry.Expected.Amount != nil {
				wantVal = entry.Expected.Amount.Value
				wantMin = entry.Expected.Amount.Min
				wantMax = entry.Expected.Amount.Max
			}

			approx := entry.Input.Approximate

			for _, pair := range [][2]*recipe.Rational{
				{entry.Input.Value, wantVal},
				{entry.Input.Min, wantMin},
				{entry.Input.Max, wantMax},
			} {
				inexact, errCode, ok := checkField(pair[0], pair[1])
				if !ok {
					if errCode != entry.Expected.Error {
						t.Fatalf("error = %q, want %q", errCode, entry.Expected.Error)
					}

					return
				}

				approx = approx || inexact
			}

			if entry.Expected.Error != "" {
				t.Fatalf("expected error %q, succeeded", entry.Expected.Error)
			}

			if approx != entry.Expected.Approximate {
				t.Fatalf("approximate = %v, want %v", approx, entry.Expected.Approximate)
			}
		})
	}
}
