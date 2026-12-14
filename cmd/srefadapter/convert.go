package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

type conversionCorpus struct {
	UnitRegistry string           `json:"unit_registry"`
	Cases        []conversionCase `json:"cases"`
}

type conversionCase struct {
	ID         string        `json:"id"`
	SourceUnit string        `json:"source_unit"`
	TargetUnit string        `json:"target_unit"`
	Input      recipe.Amount `json:"input"`
}

type conversionAnswer struct {
	Outcome     string         `json:"outcome"`
	Amount      *recipe.Amount `json:"amount,omitempty"`
	Approximate *bool          `json:"approximate,omitempty"`
	Error       string         `json:"error,omitempty"`
}

func convertBatch(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // path is the conformance fixture explicitly requested by the runner
	if err != nil {
		return fmt.Errorf("read conversion fixture: %w", err)
	}

	var corpus conversionCorpus
	if err := json.Unmarshal(data, &corpus); err != nil {
		return fmt.Errorf("decode conversion fixture: %w", err)
	}

	catalog := units.DefaultCatalog()
	results := make(map[string]conversionAnswer, len(corpus.Cases))

	for _, entry := range corpus.Cases {
		results[entry.ID] = runConversionCase(catalog, entry)
	}

	return emit(map[string]any{
		"outcome": "accepted",
		"results": results,
	})
}

func runConversionCase(catalog units.Catalog, entry conversionCase) conversionAnswer {
	out := recipe.Amount{Approximate: entry.Input.Approximate}
	approx := entry.Input.Approximate

	convertField := func(src *recipe.Rational, dst **recipe.Rational) (string, bool) {
		if src == nil {
			return "", true
		}

		converted, err := catalog.Convert(*src, entry.SourceUnit, entry.TargetUnit)
		if err != nil {
			return conversionErrorCode(err), false
		}

		rat := recipe.Rational(converted.Rat().RatString())
		*dst = &rat

		if !converted.Exact() {
			approx = true
		}

		return "", true
	}

	if code, ok := convertField(entry.Input.Value, &out.Value); !ok {
		return conversionAnswer{Outcome: "rejected", Error: code}
	}

	if code, ok := convertField(entry.Input.Min, &out.Min); !ok {
		return conversionAnswer{Outcome: "rejected", Error: code}
	}

	if code, ok := convertField(entry.Input.Max, &out.Max); !ok {
		return conversionAnswer{Outcome: "rejected", Error: code}
	}

	out.Approximate = approx

	return conversionAnswer{
		Outcome:     "converted",
		Amount:      &out,
		Approximate: &approx,
	}
}

func conversionErrorCode(err error) string {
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
