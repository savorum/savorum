package v1

import (
	"encoding/json"
	"net/http"

	"github.com/savorum/savorum/internal/exchange"
)

func streamMeasurementResolutionGroup(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		detail, err := service.MeasurementResolutionGroup(request.Context(), request.PathValue("preview_id"), request.PathValue("group_id"))
		if err != nil {
			status, kind, message := importHTTPError(err)
			writeAssetHTTPError(response, status, kind, message)

			return
		}

		result := MeasurementResolutionGroupDetail{
			Group:       measurementResolutionGroup(detail.Group),
			Occurrences: make([]MeasurementResolutionOccurrence, 0, len(detail.Occurrences)),
		}
		for _, occurrence := range detail.Occurrences {
			result.Occurrences = append(result.Occurrences, measurementResolutionOccurrence(occurrence))
		}

		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(result)
	}
}

func streamMeasurementResolutionPlan(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(response, request.Body, 1<<20)

		var input MeasurementResolutionPlanInput

		decoder := json.NewDecoder(request.Body)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			writeAssetHTTPError(response, http.StatusBadRequest, "measurement-resolution-invalid", "Choose a valid measurement interpretation.")
			return
		}

		plan, err := service.CreateMeasurementResolutionPlan(request.Context(), request.PathValue("preview_id"), exchange.MeasurementResolutionPlanRequest{
			GroupIDs: input.ResolutionGroupIDs,
			Interpretation: exchange.MeasurementResolutionInterpretation{
				Kind: input.Interpretation.Kind, UnitID: input.Interpretation.UnitID, Convention: input.Interpretation.Convention,
			},
			ExcludedOccurrenceIDs: input.ExcludedOccurrenceIDs, ExcludedItemIDs: input.ExcludedItemIDs,
			ExpectedRevision: input.ExpectedPreviewRevision,
		})
		if err != nil {
			status, kind, message := importHTTPError(err)
			writeAssetHTTPError(response, status, kind, message)

			return
		}

		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(measurementResolutionPlanResponse(plan))
	}
}

func streamMeasurementResolutionPlanApply(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(response, request.Body, 1<<20)

		var input MeasurementResolutionPlanApplyInput

		decoder := json.NewDecoder(request.Body)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			writeAssetHTTPError(response, http.StatusBadRequest, "measurement-resolution-invalid", "The preview revision is required.")
			return
		}

		plan, err := service.ApplyMeasurementResolutionPlan(request.Context(), request.PathValue("preview_id"), request.PathValue("plan_id"), input.ExpectedPreviewRevision)
		if err != nil {
			status, kind, message := importHTTPError(err)
			writeAssetHTTPError(response, status, kind, message)

			return
		}

		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(measurementResolutionPlanResponse(plan))
	}
}

func streamMeasurementResolutionPlanRevert(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(response, request.Body, 1<<20)

		var input MeasurementResolutionPlanApplyInput

		decoder := json.NewDecoder(request.Body)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&input); err != nil {
			writeAssetHTTPError(response, http.StatusBadRequest, "measurement-resolution-invalid", "The preview revision is required.")
			return
		}

		preview, err := service.RevertMeasurementResolutionPlan(request.Context(), request.PathValue("preview_id"), request.PathValue("plan_id"), input.ExpectedPreviewRevision)
		if err != nil {
			status, kind, message := importHTTPError(err)
			writeAssetHTTPError(response, status, kind, message)

			return
		}

		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(importPreviewResponse(preview))
	}
}

// AssumedMeasurementConvention records a convention inferred from the source domain.
type AssumedMeasurementConvention struct {
	Convention string `json:"convention" enum:"us,au,imperial,metric"`
	Label      string `json:"label"`
	Host       string `json:"host"`
	PlanID     string `json:"plan_id"`
	Revertible bool   `json:"revertible"`
}

// MeasurementResolutionProfile describes a measurement convention in an import.
type MeasurementResolutionProfile struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Selects is the exact identities this convention chooses, and Unanswered
	// the measure families it does not answer for.
	Selects             []string `json:"selects"`
	Unanswered          []string `json:"unanswered"`
	UnitRegistryVersion string   `json:"unit_registry_version"`
}

// MeasurementResolutionChoice is one selectable interpretation of a measurement.
type MeasurementResolutionChoice struct {
	UnitID     string `json:"unit_id"`
	Label      string `json:"label"`
	Convention string `json:"convention"`
	// ConventionLabel names only the measuring convention, for a choice shown
	// beside a measure that has already been named.
	ConventionLabel string `json:"convention_label,omitempty"`
	// Magnitude is how much this identity holds, read out of the registry.
	Magnitude string `json:"magnitude,omitempty"`
}

// MeasurementResolutionSubgroup groups related measurement-resolution choices.
type MeasurementResolutionSubgroup struct {
	SourceText  string `json:"source_text"`
	Occurrences int    `json:"occurrences" minimum:"1"`
	Recipes     int    `json:"recipes" minimum:"1"`
}

// MeasurementResolutionExample provides an authored example for a resolution.
type MeasurementResolutionExample struct {
	RecipeTitle string `json:"recipe_title"`
	SourceText  string `json:"source_text"`
	Before      string `json:"before"`
	After       string `json:"after,omitempty"`
}

// MeasurementResolutionGroup contains related unresolved measurements.
type MeasurementResolutionGroup struct {
	ID               string                          `json:"id"`
	Kind             string                          `json:"kind" enum:"unit_alias"`
	AuthoredForm     string                          `json:"authored_form"`
	Occurrences      int                             `json:"occurrences" minimum:"1"`
	Ingredients      int                             `json:"ingredients" minimum:"0"`
	Recipes          int                             `json:"recipes" minimum:"1"`
	SourceLabel      string                          `json:"source_label,omitempty"`
	CandidateUnitIDs []string                        `json:"candidate_unit_ids"`
	Choices          []MeasurementResolutionChoice   `json:"choices"`
	Subgroups        []MeasurementResolutionSubgroup `json:"subgroups"`
	Examples         []MeasurementResolutionExample  `json:"examples"`
}

// MeasurementResolutionDecision is one question about one measure within one
// source, covering every spelling of it the source used.
type MeasurementResolutionDecision struct {
	ID           string `json:"id"`
	SourceLabel  string `json:"source_label,omitempty"`
	MeasureLabel string `json:"measure_label"`
	// AuthoredForms are the spellings the source used, commonest first.
	AuthoredForms    []string                       `json:"authored_forms"`
	GroupIDs         []string                       `json:"group_ids"`
	Occurrences      int                            `json:"occurrences" minimum:"1"`
	Ingredients      int                            `json:"ingredients" minimum:"0"`
	Recipes          int                            `json:"recipes" minimum:"1"`
	CandidateUnitIDs []string                       `json:"candidate_unit_ids"`
	Choices          []MeasurementResolutionChoice  `json:"choices"`
	Examples         []MeasurementResolutionExample `json:"examples"`
}

// MeasurementResolutionOccurrence identifies one unresolved measurement occurrence.
type MeasurementResolutionOccurrence struct {
	ID               string   `json:"id"`
	GroupID          string   `json:"group_id"`
	ItemID           string   `json:"item_id"`
	RecipeID         string   `json:"recipe_id"`
	RecipeTitle      string   `json:"recipe_title"`
	IngredientID     string   `json:"ingredient_id"`
	SourceText       string   `json:"source_text"`
	AuthoredForm     string   `json:"authored_form"`
	CandidateUnitIDs []string `json:"candidate_unit_ids"`
	ResolutionKey    string   `json:"resolution_key"`
	Fingerprint      string   `json:"fingerprint"`
}

// MeasurementResolutionGroupDetail provides the choices for a resolution group.
type MeasurementResolutionGroupDetail struct {
	Group       MeasurementResolutionGroup        `json:"group"`
	Occurrences []MeasurementResolutionOccurrence `json:"occurrences"`
}

// MeasurementResolutionInterpretationInput supplies a chosen unit interpretation.
type MeasurementResolutionInterpretationInput struct {
	Kind       string `json:"kind" enum:"canonical-unit,convention,keep-written"`
	UnitID     string `json:"unit_id,omitempty"`
	Convention string `json:"convention,omitempty" enum:"us,au,imperial,metric"`
}

// MeasurementResolutionPlanInput supplies choices for a resolution plan.
type MeasurementResolutionPlanInput struct {
	ResolutionGroupIDs      []string                                 `json:"resolution_group_ids,omitempty"`
	Interpretation          MeasurementResolutionInterpretationInput `json:"interpretation"`
	ExcludedOccurrenceIDs   []string                                 `json:"excluded_occurrence_ids,omitempty"`
	ExcludedItemIDs         []string                                 `json:"excluded_item_ids,omitempty"`
	ExpectedPreviewRevision uint64                                   `json:"expected_preview_revision" minimum:"1"`
}

// MeasurementResolutionPlanApplyInput identifies a plan revision to apply.
type MeasurementResolutionPlanApplyInput struct {
	ExpectedPreviewRevision uint64 `json:"expected_preview_revision" minimum:"1"`
}

// MeasurementResolutionPlanResponse is the API representation of a resolution plan.
type MeasurementResolutionPlanResponse struct {
	PlanID                         string   `json:"plan_id"`
	PreviewRevision                uint64   `json:"preview_revision" minimum:"1"`
	ImpactDigest                   string   `json:"impact_digest"`
	AffectedOccurrences            int      `json:"affected_occurrences" minimum:"0"`
	AffectedIngredients            int      `json:"affected_ingredients" minimum:"0"`
	AffectedRecipes                int      `json:"affected_recipes" minimum:"0"`
	RemainingActionableOccurrences int      `json:"remaining_actionable_occurrences" minimum:"0"`
	UnchangedOccurrences           int      `json:"unchanged_occurrences" minimum:"0"`
	CurrentActionableOccurrences   int      `json:"current_actionable_occurrences" minimum:"0"`
	ResultingActionableOccurrences int      `json:"resulting_actionable_occurrences" minimum:"0"`
	ValidationFailures             []string `json:"validation_failures"`
	// UnresolvableOccurrences keep their authored wording because no answer can
	// settle them. They are reported rather than refusing the plan.
	UnresolvableOccurrences []MeasurementResolutionOccurrence `json:"unresolvable_occurrences"`
	// PendingOccurrences are answered measures inside an ingredient that is not
	// yet complete enough to store. The answers are kept and stop being asked
	// about; the ingredient waits for the rest of its measures.
	PendingOccurrences []MeasurementResolutionOccurrence `json:"pending_occurrences"`
	Examples           []MeasurementResolutionExample    `json:"examples"`
	Occurrences        []MeasurementResolutionOccurrence `json:"occurrences"`
	Preview            *ImportPreviewResponse            `json:"preview,omitempty"`
}

func measurementResolutionGroup(group exchange.MeasurementResolutionGroup) MeasurementResolutionGroup {
	result := MeasurementResolutionGroup{
		ID: group.ID, Kind: group.Kind, AuthoredForm: group.AuthoredForm, Occurrences: group.Occurrences,
		Ingredients: group.Ingredients, Recipes: group.Recipes, SourceLabel: group.SourceLabel,
		CandidateUnitIDs: append(make([]string, 0, len(group.CandidateUnitIDs)), group.CandidateUnitIDs...),
		Choices:          make([]MeasurementResolutionChoice, 0, len(group.Choices)),
		Subgroups:        make([]MeasurementResolutionSubgroup, 0, len(group.Subgroups)),
		Examples:         make([]MeasurementResolutionExample, 0, len(group.Examples)),
	}
	for _, choice := range group.Choices {
		result.Choices = append(result.Choices, measurementResolutionChoice(choice))
	}

	for _, subgroup := range group.Subgroups {
		result.Subgroups = append(result.Subgroups, MeasurementResolutionSubgroup{SourceText: subgroup.SourceText, Occurrences: subgroup.Occurrences, Recipes: subgroup.Recipes})
	}

	for _, example := range group.Examples {
		result.Examples = append(result.Examples, measurementResolutionExample(example))
	}

	return result
}

func measurementResolutionChoice(choice exchange.MeasurementResolutionChoice) MeasurementResolutionChoice {
	return MeasurementResolutionChoice{
		UnitID: choice.UnitID, Label: choice.Label, Convention: choice.Convention,
		ConventionLabel: choice.ConventionLabel, Magnitude: choice.Magnitude,
	}
}

func measurementResolutionDecision(decision exchange.MeasurementResolutionDecision) MeasurementResolutionDecision {
	result := MeasurementResolutionDecision{
		ID: decision.ID, SourceLabel: decision.SourceLabel, MeasureLabel: decision.MeasureLabel,
		AuthoredForms:    append(make([]string, 0, len(decision.AuthoredForms)), decision.AuthoredForms...),
		GroupIDs:         append(make([]string, 0, len(decision.GroupIDs)), decision.GroupIDs...),
		Occurrences:      decision.Occurrences,
		Ingredients:      decision.Ingredients,
		Recipes:          decision.Recipes,
		CandidateUnitIDs: append(make([]string, 0, len(decision.CandidateUnitIDs)), decision.CandidateUnitIDs...),
		Choices:          make([]MeasurementResolutionChoice, 0, len(decision.Choices)),
		Examples:         make([]MeasurementResolutionExample, 0, len(decision.Examples)),
	}
	for _, choice := range decision.Choices {
		result.Choices = append(result.Choices, measurementResolutionChoice(choice))
	}

	for _, example := range decision.Examples {
		result.Examples = append(result.Examples, measurementResolutionExample(example))
	}

	return result
}

func measurementResolutionExample(example exchange.MeasurementResolutionExample) MeasurementResolutionExample {
	return MeasurementResolutionExample{RecipeTitle: example.RecipeTitle, SourceText: example.SourceText, Before: example.Before, After: example.After}
}

func measurementResolutionOccurrence(occurrence exchange.MeasurementResolutionOccurrence) MeasurementResolutionOccurrence {
	return MeasurementResolutionOccurrence{
		ID: occurrence.ID, GroupID: occurrence.GroupID, ItemID: occurrence.ItemID, RecipeID: occurrence.RecipeID,
		RecipeTitle: occurrence.RecipeTitle, IngredientID: occurrence.IngredientID, SourceText: occurrence.SourceText,
		AuthoredForm:     occurrence.AuthoredForm,
		CandidateUnitIDs: append(make([]string, 0, len(occurrence.CandidateUnitIDs)), occurrence.CandidateUnitIDs...),
		ResolutionKey:    occurrence.ResolutionKey, Fingerprint: occurrence.Fingerprint,
	}
}

func measurementResolutionPlanResponse(plan exchange.MeasurementResolutionPlan) MeasurementResolutionPlanResponse {
	result := MeasurementResolutionPlanResponse{
		PlanID: plan.ID, PreviewRevision: plan.PreviewRevision, ImpactDigest: plan.ImpactDigest,
		AffectedOccurrences: plan.AffectedOccurrences, AffectedIngredients: plan.AffectedIngredients,
		AffectedRecipes:                plan.AffectedRecipes,
		RemainingActionableOccurrences: plan.RemainingActionableOccurrences, UnchangedOccurrences: plan.UnchangedOccurrences,
		CurrentActionableOccurrences: plan.CurrentActionableOccurrences, ResultingActionableOccurrences: plan.ResultingActionableOccurrences,
		ValidationFailures:      append(make([]string, 0, len(plan.ValidationFailures)), plan.ValidationFailures...),
		Examples:                make([]MeasurementResolutionExample, 0, len(plan.Examples)),
		Occurrences:             make([]MeasurementResolutionOccurrence, 0, len(plan.Occurrences)),
		UnresolvableOccurrences: make([]MeasurementResolutionOccurrence, 0, len(plan.UnresolvableOccurrences)),
		PendingOccurrences:      make([]MeasurementResolutionOccurrence, 0, len(plan.PendingOccurrences)),
	}
	for _, example := range plan.Examples {
		result.Examples = append(result.Examples, measurementResolutionExample(example))
	}

	for _, occurrence := range plan.Occurrences {
		result.Occurrences = append(result.Occurrences, measurementResolutionOccurrence(occurrence))
	}

	for _, occurrence := range plan.UnresolvableOccurrences {
		result.UnresolvableOccurrences = append(result.UnresolvableOccurrences, measurementResolutionOccurrence(occurrence))
	}

	for _, occurrence := range plan.PendingOccurrences {
		result.PendingOccurrences = append(result.PendingOccurrences, measurementResolutionOccurrence(occurrence))
	}

	if plan.Preview != nil {
		preview := importPreviewResponse(*plan.Preview)
		result.Preview = &preview
	}

	return result
}
