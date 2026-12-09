package v1

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/routecatalog"
)

type measurementPlanRequest struct {
	PreviewID string `path:"preview_id"`
	PlanID    string `path:"plan_id"`
	Body      MeasurementResolutionPlanApplyInput
}

func registerResolution(api huma.API, service *exchange.MeasurementResolver) {
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "get-measurement-resolution-group", Method: http.MethodGet,
		Path:    "/api/v1/recipes/import-previews/{preview_id}/measurement-resolution-groups/{group_id}",
		Summary: "Get a measurement group", Tags: []string{"Import"},
		Responses: map[string]*huma.Response{"200": {Description: "The group and every affected recipe ingredient."}},
		Errors:    withImportFailures(),
	}, func(ctx context.Context, input *struct {
		PreviewID string `path:"preview_id"`
		GroupID   string `path:"group_id"`
	},
	) (*bodyEnvelope[MeasurementResolutionGroupDetail], error) {
		detail, err := service.MeasurementResolutionGroup(ctx, input.PreviewID, input.GroupID)
		if err != nil {
			return nil, mapImportError(err)
		}

		result := MeasurementResolutionGroupDetail{
			Group:       measurementResolutionGroup(detail.Group),
			Occurrences: mapItems(detail.Occurrences, measurementResolutionOccurrence),
		}

		return &bodyEnvelope[MeasurementResolutionGroupDetail]{Body: result}, nil
	})
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "create-measurement-resolution-plan", Method: http.MethodPost,
		Path:    "/api/v1/recipes/import-previews/{preview_id}/measurement-resolution-plans",
		Summary: "Create a measurement plan", Tags: []string{"Import"},
		Responses: map[string]*huma.Response{"200": {Description: "The validated effects without changing the staged recipes."}},
		Errors:    withImportFailures(400), MaxBodyBytes: 1 << 20,
	}, func(ctx context.Context, input *previewRequest[MeasurementResolutionPlanInput]) (*bodyEnvelope[MeasurementResolutionPlanResponse], error) {
		plan, err := service.CreateMeasurementResolutionPlan(ctx, input.PreviewID, exchange.MeasurementResolutionPlanRequest{
			GroupIDs: input.Body.ResolutionGroupIDs, Interpretation: input.Body.Interpretation,
			ExcludedOccurrenceIDs: input.Body.ExcludedOccurrenceIDs, ExcludedItemIDs: input.Body.ExcludedItemIDs,
			ExpectedRevision: input.Body.ExpectedPreviewRevision,
		})
		if err != nil {
			return nil, mapImportError(err)
		}

		return &bodyEnvelope[MeasurementResolutionPlanResponse]{Body: measurementResolutionPlanResponse(plan)}, nil
	})
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "apply-measurement-resolution-plan", Method: http.MethodPost,
		Path:    "/api/v1/recipes/import-previews/{preview_id}/measurement-resolution-plans/{plan_id}/apply",
		Summary: "Apply a measurement plan", Tags: []string{"Import"},
		Responses: map[string]*huma.Response{"200": {Description: "The applied plan and revised import preview."}},
		Errors:    withImportFailures(400), MaxBodyBytes: 1 << 20,
	}, func(ctx context.Context, input *measurementPlanRequest) (*bodyEnvelope[MeasurementResolutionPlanResponse], error) {
		plan, err := service.ApplyMeasurementResolutionPlan(ctx, input.PreviewID, input.PlanID, input.Body.ExpectedPreviewRevision)
		if err != nil {
			return nil, mapImportError(err)
		}

		return &bodyEnvelope[MeasurementResolutionPlanResponse]{Body: measurementResolutionPlanResponse(plan)}, nil
	})
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "delete-measurement-resolution-plan", Method: http.MethodDelete,
		Path:    "/api/v1/recipes/import-previews/{preview_id}/measurement-resolution-plans/{plan_id}",
		Summary: "Delete a measurement plan", Tags: []string{"Import"},
		Responses: map[string]*huma.Response{"200": {Description: "The preview with the plan removed."}},
		Errors:    withImportFailures(400), MaxBodyBytes: 1 << 20,
	}, func(ctx context.Context, input *measurementPlanRequest) (*bodyEnvelope[ImportPreviewResponse], error) {
		preview, err := service.RevertMeasurementResolutionPlan(ctx, input.PreviewID, input.PlanID, input.Body.ExpectedPreviewRevision)
		if err != nil {
			return nil, mapImportError(err)
		}

		return &bodyEnvelope[ImportPreviewResponse]{Body: importPreviewResponse(preview)}, nil
	})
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

// MeasurementResolutionExample provides an authored example for a resolution.
type MeasurementResolutionExample struct {
	RecipeTitle string `json:"recipe_title"`
	SourceText  string `json:"source_text"`
	Before      string `json:"before"`
	After       string `json:"after,omitempty"`
}

// MeasurementResolutionGroup contains related unresolved measurements.
type MeasurementResolutionGroup struct {
	ID               string                                   `json:"id"`
	Kind             string                                   `json:"kind" enum:"unit_alias"`
	AuthoredForm     string                                   `json:"authored_form"`
	Occurrences      int                                      `json:"occurrences" minimum:"1"`
	Ingredients      int                                      `json:"ingredients" minimum:"0"`
	Recipes          int                                      `json:"recipes" minimum:"1"`
	SourceLabel      string                                   `json:"source_label,omitempty"`
	CandidateUnitIDs []string                                 `json:"candidate_unit_ids"`
	Choices          []MeasurementResolutionChoice            `json:"choices"`
	Subgroups        []exchange.MeasurementResolutionSubgroup `json:"subgroups"`
	Examples         []MeasurementResolutionExample           `json:"examples"`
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

// MeasurementResolutionPlanInput selects an interpretation for a preview revision.
type MeasurementResolutionPlanInput struct {
	ResolutionGroupIDs      []string                                     `json:"resolution_group_ids,omitempty"`
	Interpretation          exchange.MeasurementResolutionInterpretation `json:"interpretation"`
	ExcludedOccurrenceIDs   []string                                     `json:"excluded_occurrence_ids,omitempty"`
	ExcludedItemIDs         []string                                     `json:"excluded_item_ids,omitempty"`
	ExpectedPreviewRevision uint64                                       `json:"expected_preview_revision" minimum:"1"`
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
		Choices:          mapItems(group.Choices, measurementResolutionChoice),
		Subgroups:        listItems(group.Subgroups),
		Examples:         mapItems(group.Examples, measurementResolutionExample),
	}

	return result
}

func measurementResolutionChoice(choice exchange.MeasurementResolutionChoice) MeasurementResolutionChoice {
	return MeasurementResolutionChoice(choice)
}

func measurementResolutionDecision(decision exchange.MeasurementResolutionDecision) MeasurementResolutionDecision {
	return MeasurementResolutionDecision{
		ID: decision.ID, SourceLabel: decision.SourceLabel, MeasureLabel: decision.MeasureLabel,
		AuthoredForms:    append(make([]string, 0, len(decision.AuthoredForms)), decision.AuthoredForms...),
		GroupIDs:         append(make([]string, 0, len(decision.GroupIDs)), decision.GroupIDs...),
		Occurrences:      decision.Occurrences,
		Ingredients:      decision.Ingredients,
		Recipes:          decision.Recipes,
		CandidateUnitIDs: append(make([]string, 0, len(decision.CandidateUnitIDs)), decision.CandidateUnitIDs...),
		Choices:          mapItems(decision.Choices, measurementResolutionChoice),
		Examples:         mapItems(decision.Examples, measurementResolutionExample),
	}
}

func measurementResolutionExample(example exchange.MeasurementResolutionExample) MeasurementResolutionExample {
	return MeasurementResolutionExample(example)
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
		Examples:                mapItems(plan.Examples, measurementResolutionExample),
		Occurrences:             mapItems(plan.Occurrences, measurementResolutionOccurrence),
		UnresolvableOccurrences: mapItems(plan.UnresolvableOccurrences, measurementResolutionOccurrence),
		PendingOccurrences:      mapItems(plan.PendingOccurrences, measurementResolutionOccurrence),
	}

	if plan.Preview != nil {
		preview := importPreviewResponse(*plan.Preview)
		result.Preview = &preview
	}

	return result
}
