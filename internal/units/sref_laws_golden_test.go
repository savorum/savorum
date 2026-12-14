package units_test

import (
	"encoding/json"
	"errors"
	"flag"
	"math/big"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

var (
	updateSREFLaws    = flag.Bool("update-sref-laws", false, "regenerate testdata/golden/sref-laws.json")
	updateUnitsGolden = flag.Bool("update-units-golden", false, "refresh presentations in testdata/golden/units.json")
)

type srefLawsGolden struct {
	Rationals []struct {
		Input string `json:"input"`
		Valid bool   `json:"valid"`
	} `json:"rationals"`
	Conversions []struct {
		Amount      string `json:"amount"`
		From        string `json:"from"`
		To          string `json:"to"`
		Expected    string `json:"expected,omitempty"`
		Approximate bool   `json:"approximate,omitempty"`
		Error       string `json:"error,omitempty"`
	} `json:"conversions"`
	Triples []struct {
		Amount string `json:"amount"`
		A      string `json:"a"`
		B      string `json:"b"`
		C      string `json:"c"`
	} `json:"triples"`
	Scaling []struct {
		Amount   string `json:"amount"`
		S        string `json:"s"`
		U        string `json:"u"`
		Expected string `json:"expected"`
	} `json:"scaling"`
	Presentations []struct {
		Amount   string                  `json:"amount"`
		Unit     string                  `json:"unit"`
		System   units.MeasurementSystem `json:"system"`
		Mode     string                  `json:"mode"`
		Expected goldenPresented         `json:"expected"`
	} `json:"presentations"`
}

func goldenConversionErrorCode(err error) string {
	switch {
	case errors.Is(err, units.ErrUnknownUnit):
		return "unknown-unit"
	case errors.Is(err, units.ErrNotPhysical):
		return "nonphysical-unit"
	case errors.Is(err, units.ErrDimensionMismatch):
		return "incompatible-dimension"
	case errors.Is(err, units.ErrNegativeAmount):
		return "negative-amount"
	default:
		return "invalid-amount"
	}
}

func generateSREFLawsGolden() srefLawsGolden {
	catalog := units.DefaultCatalog()
	byDim, nonPhysical := unitsByDimension()

	dims := make([]recipe.Dimension, 0, len(byDim))
	for dim := range byDim {
		dims = append(dims, dim)
	}

	slices.Sort(dims)

	rng := rand.New(rand.NewPCG(20261214, 42)) //nolint:gosec // deterministic seeded golden generator

	var g srefLawsGolden

	// 1. Rationals: canonical and invalid forms.
	for _, tc := range []struct {
		in    string
		valid bool
	}{
		{"0", true},
		{"1", true},
		{"3/2", true},
		{"1/1000", true},
		{"-40", true},
		{"-1/2", true},
		{"18446744073709551615", true},
		{"-0", false},
		{"2/4", false},
		{"3/1", false},
		{"01", false},
		{"+1", false},
		{"18446744073709551616", false},
	} {
		g.Rationals = append(g.Rationals, struct {
			Input string `json:"input"`
			Valid bool   `json:"valid"`
		}{Input: tc.in, Valid: tc.valid})
	}

	// 2. Conversions: same-unit (including us.culinary), random pairs, rejections.
	sampleVals := []*big.Rat{
		big.NewRat(0, 1), big.NewRat(1, 8), big.NewRat(1, 3), big.NewRat(1, 2),
		big.NewRat(1, 1), big.NewRat(3, 2), big.NewRat(9, 1), big.NewRat(125, 16),
	}

	addConv := func(amt, from, to string) {
		conv, err := catalog.Convert(recipe.Rational(amt), from, to)
		if err != nil {
			code := goldenConversionErrorCode(err)

			g.Conversions = append(g.Conversions, struct {
				Amount      string `json:"amount"`
				From        string `json:"from"`
				To          string `json:"to"`
				Expected    string `json:"expected,omitempty"`
				Approximate bool   `json:"approximate,omitempty"`
				Error       string `json:"error,omitempty"`
			}{Amount: amt, From: from, To: to, Error: code})

			return
		}

		g.Conversions = append(g.Conversions, struct {
			Amount      string `json:"amount"`
			From        string `json:"from"`
			To          string `json:"to"`
			Expected    string `json:"expected,omitempty"`
			Approximate bool   `json:"approximate,omitempty"`
			Error       string `json:"error,omitempty"`
		}{Amount: amt, From: from, To: to, Expected: conv.Rat().RatString(), Approximate: !conv.Exact()})
	}

	for _, uid := range []string{
		"volume.cup.us.culinary", "volume.tablespoon.us.culinary", "volume.teaspoon.us.culinary",
		"mass.gram", "temperature.celsius",
	} {
		addConv("1", uid, uid)
	}

	addConv("9", "volume.teaspoon.us.culinary", "volume.tablespoon.us.culinary")
	addConv("-40", "temperature.celsius", "temperature.fahrenheit")
	addConv("-1", "mass.gram", "mass.kilogram")
	addConv("-1/2", "volume.milliliter", "volume.liter")
	addConv("1", "mass.gram", "volume.milliliter")
	addConv("2", nonPhysical[0], "mass.gram")
	addConv("1", "mass.unknown", "mass.gram")

	for _, dim := range dims {
		members := byDim[dim]
		for i := range 20 {
			a := members[rng.IntN(len(members))]
			b := members[rng.IntN(len(members))]

			val := new(big.Rat).Set(sampleVals[rng.IntN(len(sampleVals))])
			if dim == recipe.DimensionTemperature && i%3 == 0 {
				val.Neg(val)
			}

			addConv(val.RatString(), a, b)
		}
		// 3. Triples for invertibility + transitivity + exactness monotonicity.
		for range 12 {
			a := members[rng.IntN(len(members))]
			b := members[rng.IntN(len(members))]
			c := members[rng.IntN(len(members))]
			val := new(big.Rat).Set(sampleVals[rng.IntN(len(sampleVals))])
			g.Triples = append(g.Triples, struct {
				Amount string `json:"amount"`
				A      string `json:"a"`
				B      string `json:"b"`
				C      string `json:"c"`
			}{Amount: val.RatString(), A: a, B: b, C: c})
		}
	}

	// 4. Scaling composition cases.
	for range 40 {
		x := big.NewRat(int64(rng.IntN(500)+1), int64(rng.IntN(16)+1))
		s := big.NewRat(int64(rng.IntN(12)+1), int64(rng.IntN(8)+1))
		u := big.NewRat(int64(rng.IntN(12)+1), int64(rng.IntN(8)+1))
		out := new(big.Rat).Mul(new(big.Rat).Mul(x, s), u)
		g.Scaling = append(g.Scaling, struct {
			Amount   string `json:"amount"`
			S        string `json:"s"`
			U        string `json:"u"`
			Expected string `json:"expected"`
		}{Amount: x.RatString(), S: s.RatString(), U: u.RatString(), Expected: out.RatString()})
	}

	// 5. Key display presentation cases (rounding-to-zero & us.culinary).
	for _, p := range []struct {
		amt    string
		unit   string
		system units.MeasurementSystem
		mode   string
	}{
		{"1", "volume.cup.us.culinary", units.MeasureAsWritten, "scaled"},
		{"9", "volume.teaspoon.us.culinary", units.MeasureAsWritten, "scaled"},
		{"1/1000", "mass.gram", units.MeasureMetric, "scaled"},
		{"1/1000", "mass.gram", units.MeasureUS, "authored"},
		{"1/1000", "mass.decagram", units.MeasureMetric, "authored"},
		{"1/1000", "mass.pound.avoirdupois", units.MeasureUS, "authored"},
		{"1/4", "length.millimeter", units.MeasureMetric, "scaled"},
		{"0", "temperature.celsius", units.MeasureUS, "authored"},
	} {
		fn := catalog.Present
		if p.mode == "scaled" {
			fn = catalog.PresentNormalized
		}

		shown, err := fn(recipe.Rational(p.amt), p.unit, p.system)
		if err != nil {
			panic(err)
		}

		exp := goldenPresented{Amount: shown.Amount.RatString(), Unit: shown.Unit, Approximate: shown.Approximate}
		for _, part := range shown.Parts {
			exp.Parts = append(exp.Parts, goldenPart{Amount: part.Amount.RatString(), Unit: part.Unit})
		}

		g.Presentations = append(g.Presentations, struct {
			Amount   string                  `json:"amount"`
			Unit     string                  `json:"unit"`
			System   units.MeasurementSystem `json:"system"`
			Mode     string                  `json:"mode"`
			Expected goldenPresented         `json:"expected"`
		}{Amount: p.amt, Unit: p.unit, System: p.system, Mode: p.mode, Expected: exp})
	}

	return g
}

func TestSREFLawsGolden(t *testing.T) {
	if !*updateSREFLaws && !*updateUnitsGolden {
		t.Parallel()
	}

	lawsPath := filepath.Join("..", "..", "testdata", "golden", "sref-laws.json")

	if *updateSREFLaws {
		data, err := json.MarshalIndent(generateSREFLawsGolden(), "", "  ")
		if err != nil {
			t.Fatal(err)
		}

		data = append(data, '\n')
		if err := os.WriteFile(lawsPath, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if *updateUnitsGolden {
		unitsPath := filepath.Join("..", "..", "testdata", "golden", "units.json")

		raw, err := os.ReadFile(unitsPath)
		if err != nil {
			t.Fatal(err)
		}

		var doc map[string]json.RawMessage
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}

		type presEntry struct {
			Amount   string                  `json:"amount"`
			Unit     string                  `json:"unit"`
			System   units.MeasurementSystem `json:"system"`
			Mode     string                  `json:"mode"`
			Expected struct {
				Amount      string       `json:"amount"`
				Unit        string       `json:"unit"`
				Approximate bool         `json:"approximate"`
				Parts       []goldenPart `json:"parts,omitempty"`
			} `json:"expected"`
		}

		var entries []presEntry
		if err := json.Unmarshal(doc["presentations"], &entries); err != nil {
			t.Fatal(err)
		}

		catalog := units.DefaultCatalog()
		for i := range entries {
			fn := catalog.Present
			if entries[i].Mode == "scaled" {
				fn = catalog.PresentNormalized
			}

			shown, err := fn(recipe.Rational(entries[i].Amount), entries[i].Unit, entries[i].System)
			if err != nil {
				t.Fatal(err)
			}

			entries[i].Expected.Amount = shown.Amount.RatString()
			entries[i].Expected.Unit = shown.Unit
			entries[i].Expected.Approximate = shown.Approximate

			entries[i].Expected.Parts = nil
			for _, part := range shown.Parts {
				entries[i].Expected.Parts = append(entries[i].Expected.Parts, goldenPart{Amount: part.Amount.RatString(), Unit: part.Unit})
			}
		}

		updated, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}

		doc["presentations"] = updated

		out, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			t.Fatal(err)
		}

		out = append(out, '\n')
		if err := os.WriteFile(unitsPath, out, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := os.ReadFile(lawsPath)
	if err != nil {
		t.Fatalf("read sref-laws.json: %v", err)
	}

	var corpus srefLawsGolden
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatalf("decode sref-laws.json: %v", err)
	}

	catalog := units.DefaultCatalog()

	for _, tc := range corpus.Rationals {
		_, err := recipe.ParseSignedRational(tc.Input)
		if (err == nil) != tc.Valid {
			t.Errorf("rational %q valid=%v, want %v", tc.Input, err == nil, tc.Valid)
		}
	}

	for _, tc := range corpus.Conversions {
		conv, err := catalog.Convert(recipe.Rational(tc.Amount), tc.From, tc.To)
		if tc.Error != "" {
			if err == nil {
				t.Errorf("convert %s %s->%s: expected error %q", tc.Amount, tc.From, tc.To, tc.Error)
			} else if got := goldenConversionErrorCode(err); got != tc.Error {
				t.Errorf("convert %s %s->%s: error = %q, want %q", tc.Amount, tc.From, tc.To, got, tc.Error)
			}

			continue
		}

		if err != nil {
			t.Errorf("convert %s %s->%s: %v", tc.Amount, tc.From, tc.To, err)
			continue
		}

		if conv.Rat().RatString() != tc.Expected || (!conv.Exact()) != tc.Approximate {
			t.Errorf("convert %s %s->%s = (%s, approx=%v), want (%s, approx=%v)",
				tc.Amount, tc.From, tc.To, conv.Rat().RatString(), !conv.Exact(), tc.Expected, tc.Approximate)
		}
	}

	for _, tc := range corpus.Presentations {
		fn := catalog.Present
		if tc.Mode == "scaled" {
			fn = catalog.PresentNormalized
		}

		shown, err := fn(recipe.Rational(tc.Amount), tc.Unit, tc.System)
		if err != nil {
			t.Errorf("present %s %s: %v", tc.Amount, tc.Unit, err)
			continue
		}

		var parts []goldenPart
		for _, p := range shown.Parts {
			parts = append(parts, goldenPart{Amount: p.Amount.RatString(), Unit: p.Unit})
		}

		if shown.Amount.RatString() != tc.Expected.Amount || shown.Unit != tc.Expected.Unit ||
			shown.Approximate != tc.Expected.Approximate || !slices.Equal(parts, tc.Expected.Parts) {
			t.Errorf("present %s %s (%s/%s) mismatch", tc.Amount, tc.Unit, tc.System, tc.Mode)
		}
	}
}
