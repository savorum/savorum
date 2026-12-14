package units_test

import (
	"testing"

	"github.com/savorum/savorum/internal/units"
	"pgregory.net/rapid"
)

func TestLaws25To31UnitResolutionDecisions(t *testing.T) {
	t.Parallel()

	catalog := units.DefaultCatalog()

	us, err := catalog.NewConventionProfile(units.ConventionUS, "us", map[string]string{
		"volume.cup":        "volume.cup.us.customary",
		"volume.tablespoon": "volume.tablespoon.us.customary",
		"volume.teaspoon":   "volume.teaspoon.us.customary",
	})
	if err != nil {
		t.Fatal(err)
	}

	cupOnlyUS, err := catalog.NewConventionProfile(units.ConventionUS, "us-cup-only", map[string]string{
		"volume.cup": "volume.cup.us.customary",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Law 25: explicit unit ID and qualified alias forms are never overridden by decisions.
	rapid.Check(t, func(t *rapid.T) {
		locale := rapid.SampledFrom([]string{"", "en-US", "en-AU", "en-GB"}).Draw(t, "locale")
		decisions := units.Decisions{
			Interpretation: "volume.teaspoon.us.customary",
			Convention:     &us,
		}

		id, res := catalog.ResolveOccurrence(
			units.Occurrence{ExplicitUnitID: "volume.teaspoon.metric.culinary", Form: "tsp"},
			locale,
			decisions,
		)
		if id != "volume.teaspoon.metric.culinary" || res != units.AliasResolved {
			t.Fatalf("explicit unit overridden: %q/%v", id, res)
		}

		qid, qres := catalog.ResolveOccurrence(
			units.Occurrence{Form: "metric teaspoons"},
			locale,
			decisions,
		)
		if qid != "volume.teaspoon.metric.culinary" || qres != units.AliasResolved {
			t.Fatalf("qualified form overridden: %q/%v", qid, qres)
		}
	})

	// Law 26: occurrence interpretation overrides ingredient convention, which overrides locale.
	id, res := catalog.ResolveOccurrence(
		units.Occurrence{Form: "tsp"},
		"en-US",
		units.Decisions{Interpretation: "volume.teaspoon.au", Convention: &us},
	)
	if id != "volume.teaspoon.au" || res != units.AliasResolved {
		t.Fatalf("interpretation did not override convention: %q/%v", id, res)
	}

	id, res = catalog.ResolveOccurrence(
		units.Occurrence{Form: "cup"},
		"en-AU",
		units.Decisions{Convention: &us},
	)
	if id != "volume.cup.us.customary" || res != units.AliasResolved {
		t.Fatalf("convention did not override locale: %q/%v", id, res)
	}

	// Law 31: contested family uncovered by chosen convention stays unresolved (no locale fallback).
	if id, res := catalog.ResolveOccurrence(
		units.Occurrence{Form: "tsp"},
		"en-US",
		units.Decisions{Convention: &cupOnlyUS},
	); res != units.AliasAmbiguous || id != "" {
		t.Fatalf("uncovered contested family fell back to locale: %q/%v", id, res)
	}

	// Uncontested unit (gram) still resolves even inside a cup-only convention.
	if id, res := catalog.ResolveOccurrence(
		units.Occurrence{Form: "g"},
		"en-US",
		units.Decisions{Convention: &cupOnlyUS},
	); id != "mass.gram" || res != units.AliasResolved {
		t.Fatalf("uncontested gram failed under cup-only convention: %q/%v", id, res)
	}
}
