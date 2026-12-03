package recipe_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
)

// TestGoldenMicrowaveEstimates reads the corpus the web and native clients
// also run, so every client offers the same estimate for the same timing.
func TestGoldenMicrowaveEstimates(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("../../testdata/golden/microwave.json")
	if err != nil {
		t.Fatal(err)
	}

	type estimated struct {
		Value       string `json:"value,omitempty"`
		Min         string `json:"min,omitempty"`
		Max         string `json:"max,omitempty"`
		Approximate bool   `json:"approximate,omitempty"`
	}

	type expected struct {
		Applicable     bool       `json:"applicable"`
		Reason         string     `json:"reason,omitempty"`
		SourceWatts    int        `json:"source_watts,omitempty"`
		PowerPercent   string     `json:"power_percent,omitempty"`
		AuthoredChoice bool       `json:"authored_choice,omitempty"`
		Estimated      *estimated `json:"estimated,omitempty"`
	}

	var corpus struct {
		Estimates []struct {
			Name        string                 `json:"name"`
			Assertion   recipe.TimingAssertion `json:"assertion"`
			TargetWatts int                    `json:"target_watts"`
			Expected    expected               `json:"expected"`
		} `json:"estimates"`
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}

	for _, test := range corpus.Estimates {
		result := recipe.EstimateMicrowaveTime(test.Assertion, test.TargetWatts)

		got := expected{
			Applicable: result.Applicable, Reason: result.Reason, SourceWatts: result.SourceWatts,
			PowerPercent: string(result.PowerPercent), AuthoredChoice: result.AuthoredChoice,
		}
		if result.Applicable {
			got.Estimated = &estimated{
				Value: result.Estimated.Value, Min: result.Estimated.Min, Max: result.Estimated.Max,
				Approximate: result.Estimated.Approximate,
			}
		}

		if !reflect.DeepEqual(got, test.Expected) {
			t.Errorf("%s: %+v, want %+v", test.Name, got, test.Expected)
		}
	}
}
