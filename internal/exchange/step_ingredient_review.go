package exchange

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
)

// StepAmountReview identifies a step whose prose amounts remain ambiguous
// without explicit ingredient links in step.ingredient_uses.
type StepAmountReview struct {
	StepID         string   `json:"step_id"`
	StepNumber     int      `json:"step_number" minimum:"1"`
	SectionTitle   string   `json:"section_title,omitempty"`
	Text           string   `json:"text"`
	Amounts        []string `json:"amounts"`
	IngredientRefs []string `json:"ingredient_refs,omitempty"`
	Resolved       bool     `json:"resolved"`
}

func stepAmountReviews(document recipe.Document, reviewed map[string][]string) []StepAmountReview {
	if !documentHasIngredients(document) {
		return nil
	}

	analyzed := ingredientparser.AnalyzeStepAmounts(document)
	if len(analyzed.AsWritten) == 0 && len(reviewed) == 0 {
		return nil
	}

	var reviews []StepAmountReview

	for _, section := range document.InstructionSections {
		for index, step := range section.Steps {
			asWritten := stepAsWrittenTexts(step.Text, analyzed.AsWritten[step.ID])
			prior, wasReviewed := reviewed[step.ID]

			if len(asWritten) == 0 && !wasReviewed {
				continue
			}

			amounts := asWritten
			if len(amounts) == 0 {
				amounts = append([]string(nil), prior...)
			}

			refs := stepIngredientRefs(step.IngredientUses)
			reviews = append(reviews, StepAmountReview{
				StepID:         step.ID,
				StepNumber:     index + 1,
				SectionTitle:   strings.TrimSpace(section.Title),
				Text:           step.Text,
				Amounts:        amounts,
				IngredientRefs: refs,
				Resolved:       len(asWritten) == 0 && len(refs) > 0,
			})
		}
	}

	return reviews
}

func documentHasIngredients(document recipe.Document) bool {
	for _, section := range document.IngredientSections {
		if len(section.Ingredients) > 0 {
			return true
		}
	}

	return false
}

func documentIngredientIDs(document recipe.Document) map[string]bool {
	ids := make(map[string]bool)

	for _, section := range document.IngredientSections {
		for _, ingredient := range section.Ingredients {
			if ingredient.ID != "" {
				ids[ingredient.ID] = true
			}

			for _, branch := range ingredient.Alternatives {
				if branch.ID != "" {
					ids[branch.ID] = true
				}
			}
		}
	}

	return ids
}

func stepAsWrittenTexts(text string, ranges []ingredientparser.StepAmountRange) []string {
	if len(ranges) == 0 {
		return nil
	}

	runes := []rune(text)

	var out []string

	for _, span := range ranges {
		if span.Start < 0 || span.Start >= span.End || span.End > len(runes) {
			continue
		}

		value := string(runes[span.Start:span.End])
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
	}

	return out
}

func stepIngredientRefs(uses []recipe.IngredientUse) []string {
	if len(uses) == 0 {
		return nil
	}

	refs := make([]string, 0, len(uses))
	for _, use := range uses {
		if use.IngredientRef != "" {
			refs = append(refs, use.IngredientRef)
		}
	}

	return refs
}

// UpdatePreviewStepIngredients populates step.ingredient_uses on a staged
// preview candidate so ambiguous step amounts scale cleanly when imported.
func (s *PreviewStore) UpdatePreviewStepIngredients(ctx context.Context, previewID, itemID, stepID string, ingredientRefs []string) (ImportPreview, error) {
	stepID = strings.TrimSpace(stepID)
	if stepID == "" {
		return ImportPreview{}, fmt.Errorf("%w: choose a step to update", ErrPreviewState)
	}

	s.previewsMu.Lock()
	defer s.previewsMu.Unlock()

	session := s.previews[previewID]
	if session == nil || session.expired || session.scope != s.previewScope(ctx) {
		return ImportPreview{}, ErrPreviewNotFound
	}

	if session.busy {
		return ImportPreview{}, fmt.Errorf("%w: this preview is already being changed", ErrPreviewState)
	}

	candidate := session.candidates[itemID]
	if candidate == nil {
		return ImportPreview{}, fmt.Errorf("%w: preview item %q was not found", ErrPreviewState, itemID)
	}

	uniqueRefs, err := validatedIngredientRefs(candidate.view.Recipe, ingredientRefs)
	if err != nil {
		return ImportPreview{}, err
	}

	recordReviewedStepAmounts(session, itemID, stepID, candidate.view.Recipe)

	sections, foundStep := applyStepIngredientUses(candidate.view.Recipe.InstructionSections, stepID, uniqueRefs)
	if !foundStep {
		return ImportPreview{}, fmt.Errorf("%w: step %q was not found", ErrPreviewState, stepID)
	}

	doc := candidate.view.Recipe
	doc.InstructionSections = sections
	candidate.view.Recipe = doc
	updatedDoc := doc
	candidate.item.Document = &updatedDoc

	candidate.view.Diagnostics = withoutUnwritableDiagnostics(candidate.view.Diagnostics)
	candidate.view.Diagnostics = append(candidate.view.Diagnostics, unwritableDiagnostics(doc, candidate.item)...)
	candidate.view.CanCommit = doc.ID != "" && !hasError(candidate.view.Diagnostics)

	session.revision++
	session.resolutionPlans = map[string]*storedResolutionPlan{}

	return previewFromSession(previewID, session), nil
}

func validatedIngredientRefs(document recipe.Document, ingredientRefs []string) ([]string, error) {
	validIDs := documentIngredientIDs(document)
	uniqueRefs := make([]string, 0, len(ingredientRefs))
	seen := make(map[string]bool, len(ingredientRefs))

	for _, raw := range ingredientRefs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}

		if !validIDs[ref] {
			return nil, fmt.Errorf("%w: ingredient %q is not in this recipe", ErrPreviewState, ref)
		}

		if seen[ref] {
			continue
		}

		seen[ref] = true
		uniqueRefs = append(uniqueRefs, ref)
	}

	return uniqueRefs, nil
}

func recordReviewedStepAmounts(session *previewSession, itemID, stepID string, document recipe.Document) {
	if session.reviewedSteps == nil {
		session.reviewedSteps = make(map[string]map[string][]string)
	}

	if session.reviewedSteps[itemID] == nil {
		session.reviewedSteps[itemID] = make(map[string][]string)
	}

	if _, recorded := session.reviewedSteps[itemID][stepID]; recorded {
		return
	}

	analyzed := ingredientparser.AnalyzeStepAmounts(document)
	for _, section := range document.InstructionSections {
		for _, step := range section.Steps {
			if step.ID == stepID {
				session.reviewedSteps[itemID][stepID] = stepAsWrittenTexts(step.Text, analyzed.AsWritten[stepID])
				return
			}
		}
	}
}

func applyStepIngredientUses(sections []recipe.InstructionSection, stepID string, refs []string) ([]recipe.InstructionSection, bool) {
	out := make([]recipe.InstructionSection, len(sections))
	found := false

	for sIdx, section := range sections {
		copiedSection := section
		copiedSteps := make([]recipe.Step, len(section.Steps))
		copy(copiedSteps, section.Steps)

		for pIdx, step := range copiedSteps {
			if step.ID != stepID {
				continue
			}

			found = true
			copiedSteps[pIdx].IngredientUses = mergedIngredientUses(step.IngredientUses, refs)
		}

		copiedSection.Steps = copiedSteps
		out[sIdx] = copiedSection
	}

	return out, found
}

func mergedIngredientUses(current []recipe.IngredientUse, refs []string) []recipe.IngredientUse {
	if len(refs) == 0 {
		return nil
	}

	existing := make(map[string]*recipe.Quantity, len(current))
	for _, use := range current {
		existing[use.IngredientRef] = use.Quantity
	}

	uses := make([]recipe.IngredientUse, 0, len(refs))
	for _, ref := range refs {
		uses = append(uses, recipe.IngredientUse{IngredientRef: ref, Quantity: existing[ref]})
	}

	return uses
}

func withoutUnwritableDiagnostics(values []ImportDiagnostic) []ImportDiagnostic {
	filtered := make([]ImportDiagnostic, 0, len(values))
	for _, value := range values {
		if value.Code == "candidate-invalid" {
			continue
		}

		filtered = append(filtered, value)
	}

	return filtered
}
