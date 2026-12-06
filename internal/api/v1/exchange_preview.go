package v1

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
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

func decodeImportJSON(response http.ResponseWriter, request *http.Request, limit int64, dst any, kind, detail string) bool {
	request.Body = http.MaxBytesReader(response, request.Body, limit)

	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()

	var extra any
	if err := decoder.Decode(dst); err != nil || decoder.Decode(&extra) != io.EOF {
		writeAssetHTTPError(response, http.StatusBadRequest, kind, detail)
		return false
	}

	return true
}

func writeImportError(response http.ResponseWriter, err error) {
	status, kind, detail := importHTTPError(err)
	writeAssetHTTPError(response, status, kind, detail)
}

func writeImportJSON(response http.ResponseWriter, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		writeAssetHTTPError(response, http.StatusInternalServerError, "internal-error", "The response could not be encoded.")
		return
	}

	response.Header().Set("Content-Type", "application/json")
	_, _ = response.Write(append(body, '\n'))
}

func streamImportPreview(service ExchangeService) http.HandlerFunc {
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
	ItemIDs             []string                       `json:"item_ids,omitempty"`
	Resolutions         []ImportPreviewResolutionInput `json:"resolutions,omitempty"`
	OnDuplicate         string                         `json:"on_duplicate,omitempty" enum:"reject,skip,replace"`
	RetainSourceItemIDs []string                       `json:"retain_source_item_ids,omitempty" maxItems:"500" doc:"Uploaded preview item IDs whose original files should be retained with the imported revision"`
}

// ImportPreviewResolutionInput supplies a resolution selected during import review.
type ImportPreviewResolutionInput struct {
	ItemID        string `json:"item_id"`
	Action        string `json:"action" enum:"separate,update,skip"`
	TargetEntryID string `json:"target_entry_id,omitempty"`
}

func streamImportPreviewCommit(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		var input ImportPreviewCommitInput
		if !decodeImportJSON(response, request, 1<<20, &input, "import-preview-invalid", "Choose the recipes to import.") {
			return
		}

		policy := library.DuplicatePolicy(input.OnDuplicate)
		if policy == "" {
			policy = library.DuplicateSkip
		}

		var (
			committed exchange.ImportCommitResult
			err       error
		)

		outlastWriteTimeout(response)

		if len(input.Resolutions) > 0 {
			resolutions := make([]exchange.PreviewResolution, len(input.Resolutions))
			for index, resolution := range input.Resolutions {
				resolutions[index] = exchange.PreviewResolution{
					ItemID: resolution.ItemID, Action: library.ImportResolutionAction(resolution.Action),
					TargetEntryID: library.EntryID(resolution.TargetEntryID),
				}
			}

			if retained, ok := service.(interface {
				ReconcilePreviewWithOptions(context.Context, string, []exchange.PreviewResolution, exchange.PreviewCommitOptions) (exchange.ImportCommitResult, error)
			}); ok {
				committed, err = retained.ReconcilePreviewWithOptions(request.Context(), request.PathValue("preview_id"), resolutions, exchange.PreviewCommitOptions{RetainSourceItemIDs: input.RetainSourceItemIDs})
			} else {
				committed, err = service.ReconcilePreview(request.Context(), request.PathValue("preview_id"), resolutions)
			}
		} else {
			if retained, ok := service.(interface {
				CommitPreviewWithOptions(context.Context, string, []string, library.DuplicatePolicy, exchange.PreviewCommitOptions) (exchange.ImportCommitResult, error)
			}); ok {
				committed, err = retained.CommitPreviewWithOptions(request.Context(), request.PathValue("preview_id"), input.ItemIDs, policy, exchange.PreviewCommitOptions{RetainSourceItemIDs: input.RetainSourceItemIDs})
			} else {
				committed, err = service.CommitPreview(request.Context(), request.PathValue("preview_id"), input.ItemIDs, policy)
			}
		}

		if err != nil {
			writeImportError(response, err)
			return
		}

		result := ImportPreviewCommitResponse{Items: importResults(committed.Items).Body.Items}
		if committed.Remaining != nil {
			remaining := importPreviewResponse(*committed.Remaining)
			result.Remaining = &remaining
		}

		writeImportJSON(response, result)
	}
}

func streamImportPreviewCancel(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if err := service.CancelPreviewScoped(request.Context(), request.PathValue("preview_id")); err != nil {
			writeImportError(response, err)
			return
		}

		response.WriteHeader(http.StatusNoContent)
	}
}

func streamStagedImportPreview(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		preview, err := service.Preview(request.Context(), request.PathValue("preview_id"))
		if err != nil {
			writeImportError(response, err)
			return
		}

		writeImportJSON(response, importPreviewResponse(preview))
	}
}

func streamImportPreviewImage(service ExchangeService) http.HandlerFunc {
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

func streamImportPreviewText(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		editable, ok := service.(interface {
			EditPreviewText(context.Context, string, string, string) (exchange.ImportPreview, error)
		})
		if !ok {
			writeAssetHTTPError(response, http.StatusNotImplemented, "import-preview-edit-unavailable", "Extracted text editing is unavailable.")
			return
		}

		var input importPreviewTextInput
		if !decodeImportJSON(response, request, 8<<20, &input, "import-preview-invalid", "Enter the corrected recipe text.") {
			return
		}

		preview, err := editable.EditPreviewText(request.Context(), request.PathValue("preview_id"), request.PathValue("item_id"), input.Text)
		if err != nil {
			writeImportError(response, err)
			return
		}

		writeImportJSON(response, importPreviewResponse(preview))
	}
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
	Document    *RecipeDocument           `json:"document,omitempty"`
	Source      ImportPreviewSource       `json:"source"`
	Analysis    ImportPreviewAnalysis     `json:"analysis"`
	Diagnostics []ImportPreviewDiagnostic `json:"diagnostics"`
	Assets      ImportPreviewAssets       `json:"assets"`
	AlreadyHere bool                      `json:"already_here"`
	CanCommit   bool                      `json:"can_commit"`
}

// ImportPreviewResponse is the API response for an import preview.
type ImportPreviewResponse struct {
	ID                  string                          `json:"id"`
	ExpiresAt           string                          `json:"expires_at" format:"date-time"`
	PreviewRevision     uint64                          `json:"preview_revision" minimum:"1"`
	Items               []ImportPreviewItem             `json:"items"`
	ResolutionDecisions []MeasurementResolutionDecision `json:"resolution_decisions"`
	ResolutionGroups    []MeasurementResolutionGroup    `json:"resolution_groups"`
	ResolutionProfiles  []MeasurementResolutionProfile  `json:"resolution_profiles"`
	AssumedConvention   *AssumedMeasurementConvention   `json:"assumed_convention,omitempty"`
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
		ResolutionProfiles:  make([]MeasurementResolutionProfile, 0, len(preview.ResolutionProfiles)),
		ResolutionGroups:    make([]MeasurementResolutionGroup, 0, len(preview.ResolutionGroups)),
		ResolutionDecisions: make([]MeasurementResolutionDecision, 0, len(preview.ResolutionDecisions)),
	}
	if assumed := preview.AssumedConvention; assumed != nil {
		response.AssumedConvention = &AssumedMeasurementConvention{
			Convention: assumed.Convention, Label: assumed.Label, Host: assumed.Host,
			PlanID: assumed.PlanID, Revertible: assumed.Revertible,
		}
	}

	for _, profile := range preview.ResolutionProfiles {
		response.ResolutionProfiles = append(response.ResolutionProfiles, MeasurementResolutionProfile{
			ID: profile.ID, Label: profile.Label, Selects: profile.Selects,
			Unanswered: profile.Unanswered, UnitRegistryVersion: profile.UnitRegistryVersion,
		})
	}

	for _, group := range preview.ResolutionGroups {
		response.ResolutionGroups = append(response.ResolutionGroups, measurementResolutionGroup(group))
	}

	for _, decision := range preview.ResolutionDecisions {
		response.ResolutionDecisions = append(response.ResolutionDecisions, measurementResolutionDecision(decision))
	}

	for _, item := range preview.Items {
		mapped := ImportPreviewItem{
			ID:          item.ID,
			Recipe:      previewRecipe(item.Recipe, item.Source.Filename),
			Diagnostics: make([]ImportPreviewDiagnostic, 0, len(item.Diagnostics)),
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
