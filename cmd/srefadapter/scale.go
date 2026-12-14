package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref"
)

type scaleCorpus struct {
	Cases []scaleCase `json:"cases"`
}

type scaleCase struct {
	ID       string           `json:"id"`
	Factor   string           `json:"factor"`
	Quantity *recipe.Quantity `json:"quantity,omitempty"`
	Document json.RawMessage  `json:"document,omitempty"`
}

type scaleAnswer struct {
	Outcome  string           `json:"outcome"`
	Quantity *recipe.Quantity `json:"quantity,omitempty"`
	Document map[string]any   `json:"document,omitempty"`
	Error    string           `json:"error,omitempty"`
}

func scaleBatch(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // path is the conformance fixture explicitly requested by the runner
	if err != nil {
		return fmt.Errorf("read scale fixture: %w", err)
	}

	var corpus scaleCorpus
	if err := json.Unmarshal(data, &corpus); err != nil {
		return fmt.Errorf("decode scale fixture: %w", err)
	}

	results := make(map[string]scaleAnswer, len(corpus.Cases))
	for _, entry := range corpus.Cases {
		results[entry.ID] = runScaleCase(entry)
	}

	return emit(map[string]any{
		"outcome": "accepted",
		"results": results,
	})
}

func runScaleCase(entry scaleCase) scaleAnswer {
	rat, err := recipe.ParseSignedRational(entry.Factor)
	if err != nil {
		return scaleAnswer{Outcome: "rejected", Error: "invalid-factor"}
	}

	factor, err := rat.Rat()
	if err != nil || factor.Sign() <= 0 {
		return scaleAnswer{Outcome: "rejected", Error: "invalid-factor"}
	}

	if entry.Quantity != nil {
		scaled, err := entry.Quantity.Scaled(factor)
		if err != nil {
			return scaleAnswer{Outcome: "rejected", Error: "out-of-range"}
		}

		return scaleAnswer{Outcome: "scaled", Quantity: &scaled}
	}

	if len(entry.Document) > 0 {
		doc, err := sref.Decode(entry.Document)
		if err != nil {
			return scaleAnswer{Outcome: "rejected", Error: "invalid-document"}
		}

		if err := scaleDocumentQuantities(&doc, factor); err != nil {
			return scaleAnswer{Outcome: "rejected", Error: "out-of-range"}
		}

		written, err := sref.Encode(doc)
		if err != nil {
			return scaleAnswer{Outcome: "rejected", Error: "out-of-range"}
		}

		var parsed map[string]any
		if err := json.Unmarshal(written, &parsed); err != nil {
			return scaleAnswer{Outcome: "rejected", Error: "out-of-range"}
		}

		return scaleAnswer{Outcome: "scaled", Document: parsed}
	}

	return scaleAnswer{Outcome: "rejected", Error: "invalid-case"}
}

func scaleOptionalQuantity(q **recipe.Quantity, factor *big.Rat) error {
	if *q == nil {
		return nil
	}

	scaled, err := (*q).Scaled(factor)
	if err != nil {
		return err
	}

	*q = &scaled

	return nil
}

func scaleDocumentQuantities(doc *recipe.Document, factor *big.Rat) error {
	for si := range doc.IngredientSections {
		for ii := range doc.IngredientSections[si].Ingredients {
			ing := &doc.IngredientSections[si].Ingredients[ii]
			if err := scaleOptionalQuantity(&ing.Quantity, factor); err != nil {
				return err
			}

			for ai := range ing.Alternatives {
				if err := scaleOptionalQuantity(&ing.Alternatives[ai].Quantity, factor); err != nil {
					return err
				}
			}
		}
	}

	for si := range doc.InstructionSections {
		for sti := range doc.InstructionSections[si].Steps {
			step := &doc.InstructionSections[si].Steps[sti]
			for ui := range step.IngredientUses {
				if err := scaleOptionalQuantity(&step.IngredientUses[ui].Quantity, factor); err != nil {
					return err
				}
			}
		}
	}

	return nil
}
