package v1

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/routecatalog"
)

type multipartUpload struct {
	name string
	data []byte
}

func readMultipartUploads(response http.ResponseWriter, request *http.Request, invalidDetail, openDetail, readDetail string) ([]multipartUpload, map[string][]string, bool) {
	request.Body = http.MaxBytesReader(response, request.Body, httpsecurity.ExternalImportBodyBytes)
	if err := request.ParseMultipartForm(httpsecurity.ExternalImportBodyBytes); err != nil {
		writeAssetHTTPError(response, http.StatusBadRequest, "recipe-import-invalid", invalidDetail)
		return nil, nil, false
	}
	defer func() { _ = request.MultipartForm.RemoveAll() }()

	var uploads []multipartUpload

	for _, headers := range request.MultipartForm.File {
		for _, header := range headers {
			opened, err := header.Open()
			if err != nil {
				writeAssetHTTPError(response, http.StatusUnprocessableEntity, "recipe-import-invalid", openDetail)
				return nil, nil, false
			}

			body, readErr := io.ReadAll(io.LimitReader(opened, httpsecurity.ExternalImportBodyBytes+1))
			_ = opened.Close()

			if readErr != nil || int64(len(body)) > httpsecurity.ExternalImportBodyBytes {
				writeAssetHTTPError(response, http.StatusUnprocessableEntity, "recipe-import-invalid", readDetail)
				return nil, nil, false
			}

			uploads = append(uploads, multipartUpload{name: header.Filename, data: body})
		}
	}

	return uploads, request.MultipartForm.Value, true
}

func writeImportError(response http.ResponseWriter, err error) {
	p := mapImportError(err)
	writeAssetHTTPError(response, p.Status, p.Code, p.Detail)
}

func writeImportJSON(response http.ResponseWriter, value any) {
	if err := httpsecurity.WriteJSON(response, http.StatusOK, value); err != nil {
		writeAssetHTTPError(response, http.StatusInternalServerError, "internal-error", "The response could not be encoded.")
	}
}

func streamImportPreview(service *exchange.PreviewStore) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		rawUploads, values, ok := readMultipartUploads(
			response,
			request,
			"Choose one or more supported recipe files.",
			"One selected file could not be opened.",
			"One selected file could not be read safely.",
		)
		if !ok {
			return
		}

		ocrLanguage := ""
		if langs := values["ocr_language"]; len(langs) > 0 {
			ocrLanguage = strings.TrimSpace(langs[0])
		}

		uploads := make([]exchange.UploadedImport, 0, len(rawUploads))
		for _, upload := range rawUploads {
			uploads = append(uploads, exchange.UploadedImport{Filename: upload.name, Data: upload.data, OCRLanguage: ocrLanguage})
		}

		preview, err := service.PreviewFiles(request.Context(), uploads)
		if err != nil {
			writeImportError(response, err)
			return
		}

		writeImportJSON(response, importPreviewResponse(preview))
	}
}

// ImportPreviewCommitInput supplies selections for committing an import preview.
type ImportPreviewCommitInput struct {
	ItemIDs             []string                     `json:"item_ids,omitempty"`
	Resolutions         []exchange.PreviewResolution `json:"resolutions,omitempty"`
	OnDuplicate         string                       `json:"on_duplicate,omitempty" enum:"reject,skip,replace"`
	RetainSourceItemIDs []string                     `json:"retain_source_item_ids,omitempty" maxItems:"500" doc:"Uploaded preview item IDs whose original files should be retained with the imported revision"`
}

func streamImportPreviewImage(service *exchange.PreviewStore) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		asset, err := service.PreviewImage(request.Context(), request.PathValue("preview_id"), request.PathValue("item_id"))
		if err != nil {
			writeImportError(response, err)
			return
		}

		mediaType := strings.TrimSpace(asset.MediaType)
		if mediaType == "" {
			mediaType = "application/octet-stream"
		}

		response.Header().Set("Content-Type", mediaType)
		response.Header().Set("Cache-Control", "private, no-store")
		response.Header().Set("X-Content-Type-Options", "nosniff")
		response.WriteHeader(http.StatusOK)
		_, _ = response.Write(asset.Bytes)
	}
}

type importPreviewTextInput struct {
	Text string `json:"text"`
}

type importPreviewStepIngredientsInput struct {
	StepID         string   `json:"step_id" minLength:"1"`
	IngredientRefs []string `json:"ingredient_refs" maxItems:"1000"`
}

type (
	previewPath struct {
		PreviewID string `path:"preview_id"`
	}
	previewRequest[T any] struct {
		PreviewID string `path:"preview_id"`
		Body      T
	}
)

func registerPreview(api huma.API, service *exchange.Service) {
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "get-import-preview", Method: http.MethodGet,
		Path:    "/api/v1/recipes/import-previews/{preview_id}",
		Summary: "Get an import preview", Tags: []string{"Import"},
		Description: "A review can be finished in passes. This returns the preview as it stands, " +
			"so what was left after an earlier selection was imported can be taken up again.",
		Responses: map[string]*huma.Response{"200": {Description: "The staged preview, with the candidates already imported taken out."}},
		Errors:    withImportFailures(),
	}, func(ctx context.Context, input *previewPath) (*bodyEnvelope[ImportPreviewResponse], error) {
		preview, err := service.Previews.Preview(ctx, input.PreviewID)
		if err != nil {
			return nil, mapImportError(err)
		}

		return &bodyEnvelope[ImportPreviewResponse]{Body: importPreviewResponse(preview)}, nil
	})
	registerPreviewCommit(api, service)
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "update-import-preview-text",
		Method:      http.MethodPost,
		Path:        "/api/v1/recipes/import-previews/{preview_id}/items/{item_id}/text",
		Summary:     "Update preview item text",
		Description: "Reparses corrected text through the common recipe importer while keeping the uploaded original available for the explicit retention choice.",
		Tags:        []string{"Import"},
		Responses:   map[string]*huma.Response{"200": {Description: "The revised preview."}},
		Errors:      withImportFailures(400, 501), MaxBodyBytes: 8 << 20,
	}, func(ctx context.Context, input *struct {
		PreviewID string `path:"preview_id"`
		ItemID    string `path:"item_id"`
		Body      importPreviewTextInput
	},
	) (*bodyEnvelope[ImportPreviewResponse], error) {
		preview, err := service.Previews.EditPreviewText(ctx, input.PreviewID, input.ItemID, input.Body.Text)
		if err != nil {
			return nil, mapImportError(err)
		}

		return &bodyEnvelope[ImportPreviewResponse]{Body: importPreviewResponse(preview)}, nil
	})
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "update-import-preview-step-ingredients",
		Method:      http.MethodPost,
		Path:        "/api/v1/recipes/import-previews/{preview_id}/items/{item_id}/step-ingredients",
		Summary:     "Set preview step ingredients",
		Description: "Populates step.ingredient_uses on a staged preview item so ambiguous step amounts scale cleanly when imported.",
		Tags:        []string{"Import"},
		Responses:   map[string]*huma.Response{"200": {Description: "The revised preview."}},
		Errors:      withImportFailures(400), MaxBodyBytes: 256 << 10,
	}, func(ctx context.Context, input *struct {
		PreviewID string `path:"preview_id"`
		ItemID    string `path:"item_id"`
		Body      importPreviewStepIngredientsInput
	},
	) (*bodyEnvelope[ImportPreviewResponse], error) {
		preview, err := service.Previews.UpdatePreviewStepIngredients(ctx, input.PreviewID, input.ItemID, input.Body.StepID, input.Body.IngredientRefs)
		if err != nil {
			return nil, mapImportError(err)
		}

		return &bodyEnvelope[ImportPreviewResponse]{Body: importPreviewResponse(preview)}, nil
	})
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "cancel-import-preview",
		Method:      http.MethodDelete,
		Path:        "/api/v1/recipes/import-previews/{preview_id}",
		Summary:     "Cancel an import preview",
		Description: "A preview that has expired, has been committed, or was started by another caller returns 404. A client that only wants the preview gone can treat 404 as success.",
		Tags:        []string{"Import"},
		Responses:   map[string]*huma.Response{"204": {Description: "The preview is gone."}},
		Errors:      []int{404}, DefaultStatus: 204,
	}, func(ctx context.Context, input *previewPath) (*noContentOutput, error) {
		if err := service.Previews.CancelPreviewScoped(ctx, input.PreviewID); err != nil {
			return nil, mapImportError(err)
		}

		return &noContentOutput{}, nil
	})
}

// ImportPreviewDiagnostic is a diagnostic displayed during import review.
type ImportPreviewDiagnostic struct {
	Code     string                   `json:"code"`
	Class    string                   `json:"class" enum:"blocking,actionable,informational"`
	Severity string                   `json:"severity" enum:"info,warning,error"`
	Area     string                   `json:"area"`
	Message  string                   `json:"message"`
	Count    int                      `json:"count" minimum:"1"`
	Targets  []ImportDiagnosticTarget `json:"targets,omitempty"`
}

// ImportDiagnosticTarget identifies the recipe element named by a diagnostic.
type ImportDiagnosticTarget struct {
	ObjectID   string                      `json:"object_id,omitempty"`
	Field      string                      `json:"field,omitempty"`
	Evidence   string                      `json:"evidence,omitempty"`
	Preserved  string                      `json:"preserved,omitempty"`
	Action     string                      `json:"action,omitempty"`
	Resolution *ImportResolutionDescriptor `json:"resolution,omitempty"`
}

// ImportResolutionDescriptor describes an import choice requiring resolution.
type ImportResolutionDescriptor struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	AuthoredForm     string   `json:"authored_form"`
	SourceStart      int      `json:"source_start" minimum:"0"`
	SourceEnd        int      `json:"source_end" minimum:"0"`
	CandidateUnitIDs []string `json:"candidate_unit_ids"`
	ResolutionKey    string   `json:"resolution_key"`
}

// ImportPreviewSource describes the source submitted for an import preview.
type ImportPreviewSource struct {
	FormatID      string `json:"format_id"`
	FormatName    string `json:"format_name"`
	Filename      string `json:"filename,omitempty"`
	URL           string `json:"url,omitempty"`
	Attribution   string `json:"attribution,omitempty"`
	CanRetain     bool   `json:"can_retain" doc:"The uploaded original can be retained explicitly when this preview item is committed"`
	ExtractedText string `json:"extracted_text,omitempty" doc:"Text extracted from a document upload, editable before commit"`
	SharedFrom    string `json:"shared_from,omitempty" doc:"The social post that led to url"`
}

// ImportPreviewAssets counts photographs that are available, deferred until
// import, failed but retried at import, or unavailable. Each keeps its address
// on the recipe.
type ImportPreviewAssets struct {
	Discovered  int    `json:"discovered" minimum:"0"`
	Available   int    `json:"available" minimum:"0"`
	Deferred    int    `json:"deferred" minimum:"0"`
	Failed      int    `json:"failed" minimum:"0"`
	Unavailable int    `json:"unavailable" minimum:"0"`
	PreviewURL  string `json:"preview_url,omitempty" doc:"Retrieves this recipe's leading photograph on demand; answers 404 with a problem type saying whether it is pending or unavailable"`
}

// ImportPreviewMatch describes a possible existing-recipe match.
type ImportPreviewMatch struct {
	EntryID         string   `json:"entry_id"`
	Revision        uint64   `json:"revision" minimum:"1"`
	RecipeID        string   `json:"recipe_id"`
	Title           string   `json:"title"`
	Authors         []string `json:"authors"`
	Yield           string   `json:"yield,omitempty"`
	IngredientCount int      `json:"ingredient_count" minimum:"0"`
	Evidence        string   `json:"evidence" enum:"source-identity,canonical-url,portable-id,similarity"`
	Score           float64  `json:"score" minimum:"0" maximum:"1"`
}

// ImportPreviewAnalysis groups analysis produced while reviewing an import.
type ImportPreviewAnalysis struct {
	Status  string               `json:"status" enum:"new,definite-match,likely-duplicate,ambiguous"`
	Matches []ImportPreviewMatch `json:"matches"`
}

// ImportPreviewSection describes one section in an import preview.
type ImportPreviewSection struct {
	Title string   `json:"title,omitempty"`
	Items []string `json:"items"`
}

// ImportPreviewRecipe is intentionally reader-facing. It exposes the recipe a
// person needs to recognize and assess without dumping Savorum's storage
// schema into the review UI.
type ImportPreviewRecipe struct {
	Title           string                 `json:"title"`
	Description     string                 `json:"description,omitempty"`
	Yield           string                 `json:"yield,omitempty"`
	IngredientCount int                    `json:"ingredient_count" minimum:"0"`
	StepCount       int                    `json:"step_count" minimum:"0"`
	Ingredients     []ImportPreviewSection `json:"ingredients,omitempty"`
	Instructions    []ImportPreviewSection `json:"instructions,omitempty"`
}

// ImportPreviewItem describes one candidate recipe in an import preview.
type ImportPreviewItem struct {
	ID     string              `json:"id"`
	Recipe ImportPreviewRecipe `json:"recipe"`
	// Document is the recipe to save, omitted for untitled candidates.
	Document          *RecipeDocument             `json:"document,omitempty"`
	Source            ImportPreviewSource         `json:"source"`
	Analysis          ImportPreviewAnalysis       `json:"analysis"`
	Diagnostics       []ImportPreviewDiagnostic   `json:"diagnostics"`
	StepAmountReviews []exchange.StepAmountReview `json:"step_amount_reviews,omitempty"`
	Assets            ImportPreviewAssets         `json:"assets"`
	AlreadyHere       bool                        `json:"already_here"`
	CanCommit         bool                        `json:"can_commit"`
}

// ImportPreviewResponse is the API response for an import preview.
type ImportPreviewResponse struct {
	ID                  string                                  `json:"id"`
	ExpiresAt           string                                  `json:"expires_at" format:"date-time"`
	PreviewRevision     uint64                                  `json:"preview_revision" minimum:"1"`
	Items               []ImportPreviewItem                     `json:"items"`
	ResolutionDecisions []MeasurementResolutionDecision         `json:"resolution_decisions"`
	ResolutionGroups    []MeasurementResolutionGroup            `json:"resolution_groups"`
	ResolutionProfiles  []exchange.MeasurementConventionProfile `json:"resolution_profiles"`
	AssumedConvention   *exchange.AssumedConvention             `json:"assumed_convention,omitempty"`
}

// ImportPreviewCommitResponse is the API response for a committed preview.
type ImportPreviewCommitResponse struct {
	Items     []ImportedRecipe       `json:"items"`
	Remaining *ImportPreviewResponse `json:"remaining,omitempty"`
}

func importPreviewResponse(preview exchange.ImportPreview) ImportPreviewResponse {
	response := ImportPreviewResponse{
		ID: preview.ID, ExpiresAt: preview.ExpiresAt.UTC().Format(time.RFC3339), PreviewRevision: preview.Revision,
		Items:               make([]ImportPreviewItem, 0, len(preview.Items)),
		ResolutionProfiles:  listItems(preview.ResolutionProfiles),
		AssumedConvention:   preview.AssumedConvention,
		ResolutionGroups:    mapItems(preview.ResolutionGroups, measurementResolutionGroup),
		ResolutionDecisions: mapItems(preview.ResolutionDecisions, measurementResolutionDecision),
	}

	for _, item := range preview.Items {
		mapped := ImportPreviewItem{
			ID:                item.ID,
			Recipe:            previewRecipe(item.Recipe, item.Source.Filename),
			Diagnostics:       make([]ImportPreviewDiagnostic, 0, len(item.Diagnostics)),
			StepAmountReviews: append([]exchange.StepAmountReview(nil), item.StepAmountReviews...),
			Source: ImportPreviewSource{
				FormatID: item.Source.FormatID, FormatName: item.Source.FormatName,
				Filename: item.Source.Filename, URL: item.Source.URL, Attribution: item.Source.Attribution, CanRetain: item.Source.CanRetain,
				ExtractedText: item.Source.ExtractedText, SharedFrom: item.Source.SharedFrom,
			},
			Analysis: ImportPreviewAnalysis{
				Status:  string(item.Analysis.Status),
				Matches: make([]ImportPreviewMatch, 0, len(item.Analysis.Matches)),
			},
			Assets: ImportPreviewAssets{
				Discovered: item.Assets.Discovered, Available: item.Assets.Available, Deferred: item.Assets.Deferred,
				Failed: item.Assets.Failed, Unavailable: item.Assets.Unavailable,
			},
			AlreadyHere: item.AlreadyHere, CanCommit: item.CanCommit,
		}
		mapped.Document = previewDocument(item.ID, item.Recipe, mapped.Recipe.Title)

		// Retrieval is on demand, so offer the image whenever one may exist.
		if item.Assets.Discovered > item.Assets.Unavailable {
			mapped.Assets.PreviewURL = "/api/v1/recipes/import-previews/" + preview.ID + "/items/" + item.ID + "/image"
		}

		for _, match := range item.Analysis.Matches {
			mapped.Analysis.Matches = append(mapped.Analysis.Matches, ImportPreviewMatch{
				EntryID: string(match.EntryID), Revision: match.Revision, RecipeID: string(match.RecipeID), Title: match.Title,
				Authors: append([]string(nil), match.Authors...), Yield: match.Yield,
				IngredientCount: match.IngredientCount, Evidence: string(match.Evidence), Score: match.Score,
			})
		}

		for _, diagnostic := range item.Diagnostics {
			targets := make([]ImportDiagnosticTarget, 0, len(diagnostic.Targets))
			for _, target := range diagnostic.Targets {
				mappedTarget := ImportDiagnosticTarget{
					ObjectID: target.ObjectID, Field: target.Field, Evidence: target.Evidence,
					Preserved: target.Preserved, Action: target.Action,
				}
				if target.Resolution != nil {
					mappedTarget.Resolution = &ImportResolutionDescriptor{
						ID: target.Resolution.ID, Kind: target.Resolution.Kind, AuthoredForm: target.Resolution.AuthoredForm,
						SourceStart: target.Resolution.SourceStart, SourceEnd: target.Resolution.SourceEnd,
						CandidateUnitIDs: append([]string(nil), target.Resolution.CandidateUnitIDs...), ResolutionKey: target.Resolution.ResolutionKey,
					}
				}

				targets = append(targets, mappedTarget)
			}

			mapped.Diagnostics = append(mapped.Diagnostics, ImportPreviewDiagnostic{
				Code: diagnostic.Code, Class: string(diagnostic.Class), Severity: string(diagnostic.Severity),
				Area: diagnostic.Area, Message: diagnostic.Message, Count: diagnostic.Count, Targets: targets,
			})
		}

		response.Items = append(response.Items, mapped)
	}

	return response
}

func previewDocument(itemID string, document recipe.Document, title string) *RecipeDocument {
	if title == "" {
		return nil
	}

	mapped := fromDomain(document)
	mapped.Title = title

	if mapped.ID == "" {
		mapped.ID = itemID
	}

	if mapped.SchemaVersion == 0 {
		mapped.SchemaVersion = recipe.CurrentDocumentSchemaVersion
	}

	return &mapped
}

func previewRecipe(document recipe.Document, fallback string) ImportPreviewRecipe {
	result := ImportPreviewRecipe{Title: document.Title, Description: document.Description}
	if result.Title == "" {
		result.Title = fallback
	}

	if first := document.FirstYield(); first != nil {
		result.Yield = first.Text
	}

	for _, section := range document.IngredientSections {
		mapped := ImportPreviewSection{Title: section.Title}
		for _, ingredient := range section.Ingredients {
			text := strings.TrimSpace(ingredient.SourceText)
			if text == "" {
				text = strings.TrimSpace(strings.Join([]string{ingredient.Name, ingredient.Note}, " "))
			}

			if text != "" {
				mapped.Items = append(mapped.Items, text)
			}
		}

		if len(mapped.Items) > 0 {
			result.Ingredients = append(result.Ingredients, mapped)
			result.IngredientCount += len(mapped.Items)
		}
	}

	for _, section := range document.InstructionSections {
		mapped := ImportPreviewSection{Title: section.Title}
		for _, step := range section.Steps {
			text := strings.TrimSpace(step.Text)
			if text == "" {
				text = strings.TrimSpace(step.Title)
			}

			if text != "" {
				mapped.Items = append(mapped.Items, text)
			}
		}

		if len(mapped.Items) > 0 {
			result.Instructions = append(result.Instructions, mapped)
			result.StepCount += len(mapped.Items)
		}
	}

	return result
}

type previewCommitter interface {
	CommitPreviewWithOptions(context.Context, string, []string, library.DuplicatePolicy, exchange.PreviewCommitOptions) (exchange.ImportCommitResult, error)
	ReconcilePreviewWithOptions(context.Context, string, []exchange.PreviewResolution, exchange.PreviewCommitOptions) (exchange.ImportCommitResult, error)
}

func registerPreviewCommit(api huma.API, service previewCommitter) {
	huma.Register(api, huma.Operation{
		Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), OperationID: "commit-import-preview",
		Method:  http.MethodPost,
		Path:    "/api/v1/recipes/import-previews/{preview_id}/commit",
		Summary: "Commit an import preview",
		Description: "Either `item_ids` with an `on_duplicate` policy, or `resolutions` naming what to do with each item individually. A preview with items left over comes back as `remaining`. " +
			"For large previews or ones with photographs on the web, use `start-import-job`: this request waits for every recipe and can outlast a proxy's timeout.",
		Tags:      []string{"Import"},
		Responses: map[string]*huma.Response{"200": {Description: "What was imported, and whatever the preview still holds."}},
		Errors:    withImportFailures(400), MaxBodyBytes: 1 << 20, Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			_, w := humago.Unwrap(ctx)
			outlastWriteTimeout(w)
			next(ctx)
		}},
	}, func(ctx context.Context, input *previewRequest[ImportPreviewCommitInput]) (*bodyEnvelope[ImportPreviewCommitResponse], error) {
		policy := library.DuplicatePolicy(input.Body.OnDuplicate)
		if policy == "" {
			policy = library.DuplicateSkip
		}

		var (
			committed exchange.ImportCommitResult
			err       error
		)

		if len(input.Body.Resolutions) > 0 {
			resolutions := input.Body.Resolutions

			committed, err = service.ReconcilePreviewWithOptions(ctx, input.PreviewID, resolutions, exchange.PreviewCommitOptions{RetainSourceItemIDs: input.Body.RetainSourceItemIDs})
		} else {
			committed, err = service.CommitPreviewWithOptions(ctx, input.PreviewID, input.Body.ItemIDs, policy, exchange.PreviewCommitOptions{RetainSourceItemIDs: input.Body.RetainSourceItemIDs})
		}

		if err != nil {
			return nil, mapImportError(err)
		}

		result := ImportPreviewCommitResponse{Items: importResults(committed.Items).Body.Items}
		if committed.Remaining != nil {
			remaining := importPreviewResponse(*committed.Remaining)
			result.Remaining = &remaining
		}

		return &bodyEnvelope[ImportPreviewCommitResponse]{Body: result}, nil
	})
}
