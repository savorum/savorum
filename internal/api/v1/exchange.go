package v1

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/importer"
	"github.com/savorum/savorum/internal/importer/webrecipe"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipetext"
	"github.com/savorum/savorum/internal/sref"
)

// ImportInput carries SREF recipe documents, validated against SREF rather
// than restated in this API's schema. on_duplicate says what to do when a
// document's identity is already in the library.
type ImportInput struct {
	Recipes     []srefImportDocument `json:"recipes" minItems:"1" nullable:"false" maxItems:"500" doc:"SREF recipe documents, each carrying its own sref version member"`
	OnDuplicate string               `json:"on_duplicate,omitempty" enum:"reject,skip,replace" doc:"Defaults to reject, which changes nothing and reports what was already here"`
}

type srefImportDocument struct {
	json.RawMessage
}

func (srefImportDocument) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject, AdditionalProperties: true,
		Description: "A portable recipe document governed by the SREF version it declares. See https://savorum.app/sref/.",
	}
}

func streamExternalRecipeImport(service ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(response, request.Body, httpsecurity.ExternalImportBodyBytes)
		if err := request.ParseMultipartForm(httpsecurity.ExternalImportBodyBytes); err != nil {
			writeAssetHTTPError(response, http.StatusBadRequest, "recipe-import-invalid", "Choose a supported recipe export.")
			return
		}
		defer func() { _ = request.MultipartForm.RemoveAll() }()

		var inputs []importer.Input

		for _, headers := range request.MultipartForm.File {
			for _, header := range headers {
				opened, err := header.Open()
				if err != nil {
					writeAssetHTTPError(response, http.StatusUnprocessableEntity, "recipe-import-invalid", "One selected export could not be opened.")
					return
				}

				body, readErr := io.ReadAll(io.LimitReader(opened, 64<<20))
				_ = opened.Close()

				if readErr != nil {
					writeAssetHTTPError(response, http.StatusUnprocessableEntity, "recipe-import-invalid", "One selected export could not be read.")
					return
				}

				inputs = append(inputs, importer.Input{Name: header.Filename, Data: body})
			}
		}

		if len(inputs) == 0 {
			writeAssetHTTPError(response, http.StatusBadRequest, "recipe-import-empty", "Choose at least one supported recipe export.")
			return
		}

		selectedFormats, err := service.ProbeSources(request.Context(), inputs)
		if err != nil {
			status := http.StatusUnprocessableEntity
			if errors.Is(err, importer.ErrUnsupportedFormat) {
				status = http.StatusUnsupportedMediaType
			}

			writeAssetHTTPError(response, status, "recipe-import-format", err.Error())

			return
		}

		policy := library.DuplicatePolicy(request.URL.Query().Get("on_duplicate"))
		if policy == "" {
			policy = library.DuplicateSkip
		}

		outlastWriteTimeout(response)

		results, err := service.ImportSources(request.Context(), inputs, importer.Options{}, policy)
		if err != nil {
			status, kind, detail := importHTTPError(err)
			writeAssetHTTPError(response, status, kind, detail)

			return
		}

		response.Header().Set("Content-Type", "application/json")

		formatNames := uniqueFormatNames(selectedFormats)
		_ = json.NewEncoder(response).Encode(map[string]any{"items": importResults(results).Body.Items, "formats": formatNames})
	}
}

func uniqueFormatNames(formats []importer.Format) []string {
	names := make([]string, 0, len(formats))
	seen := make(map[string]bool, len(formats))

	for _, format := range formats {
		if !seen[format.Name] {
			seen[format.Name] = true
			names = append(names, format.Name)
		}
	}

	sort.Strings(names)

	return names
}

func outlastWriteTimeout(response http.ResponseWriter) {
	_ = http.NewResponseController(response).SetWriteDeadline(time.Time{})
}

// ImportedRecipe describes a recipe created by an import.
type ImportedRecipe struct {
	ImportEventID  string   `json:"import_event_id,omitempty"`
	LibraryEntryID string   `json:"library_entry_id"`
	RecipeID       string   `json:"recipe_id"`
	Title          string   `json:"title"`
	Revision       uint64   `json:"revision" minimum:"1"`
	Outcome        string   `json:"outcome" enum:"created,replaced,skipped"`
	DroppedAssets  int      `json:"dropped_assets" minimum:"0" doc:"Images the recipe named that could not be retrieved and were left out"`
	DeferredAssets int      `json:"deferred_assets" minimum:"0" doc:"Images not fetched yet whose addresses the recipe retains"`
	Warnings       []string `json:"warnings,omitempty" doc:"What the import had to work around, in the reader's words"`
}

type (
	importInput  struct{ Body ImportInput }
	importOutput struct {
		Body struct {
			Items []ImportedRecipe `json:"items"`
		}
	}
)

// ExchangeService brings recipes in as SREF. It needs the asset store as well
// as the library, because a package carries the bytes of the photographs its
// recipe declares. Export is a separate service with a separate contract; see
// export.go.
type ExchangeService interface {
	ProbeSources(ctx context.Context, inputs []importer.Input) ([]importer.Format, error)
	ImportSources(ctx context.Context, inputs []importer.Input, options importer.Options, policy library.DuplicatePolicy) ([]library.ImportResult, error)
	ImportDocuments(ctx context.Context, documents [][]byte, policy library.DuplicatePolicy) ([]library.ImportResult, error)
	ImportPackage(ctx context.Context, data []byte, policy library.DuplicatePolicy) ([]library.ImportResult, error)
	ImportURL(ctx context.Context, rawURL string, policy library.DuplicatePolicy) ([]library.ImportResult, error)
	PreviewFiles(ctx context.Context, uploads []exchange.UploadedImport) (exchange.ImportPreview, error)
	PreviewURL(ctx context.Context, rawURL string) (exchange.ImportPreview, error)
	PreviewImage(ctx context.Context, previewID, itemID string) (exchange.PreviewAsset, error)
	Preview(ctx context.Context, previewID string) (exchange.ImportPreview, error)
	MeasurementResolutionGroup(ctx context.Context, previewID, groupID string) (exchange.MeasurementResolutionGroupDetail, error)
	CreateMeasurementResolutionPlan(ctx context.Context, previewID string, request exchange.MeasurementResolutionPlanRequest) (exchange.MeasurementResolutionPlan, error)
	ApplyMeasurementResolutionPlan(ctx context.Context, previewID, planID string, expectedRevision uint64) (exchange.MeasurementResolutionPlan, error)
	RevertMeasurementResolutionPlan(ctx context.Context, previewID, planID string, expectedRevision uint64) (exchange.ImportPreview, error)
	CommitPreview(ctx context.Context, previewID string, itemIDs []string, policy library.DuplicatePolicy) (exchange.ImportCommitResult, error)
	PlanPreviewImport(ctx context.Context, previewID string, selections []exchange.PreviewResolution, resolved bool) (exchange.ImportPlan, error)
	ReconcilePreview(ctx context.Context, previewID string, selections []exchange.PreviewResolution) (exchange.ImportCommitResult, error)
	CancelPreviewScoped(ctx context.Context, previewID string) error
}

type batchURLPreviewer interface {
	PreviewURLs(ctx context.Context, rawURLs []string) (exchange.ImportPreview, error)
}

func registerExchange(api huma.API, exchanger ExchangeService) {
	huma.Register(api, huma.Operation{
		OperationID: "preview-recipe-url", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), Method: http.MethodPost, Path: "/api/v1/recipes/import-url/preview",
		Summary:     "Preview one or more web pages",
		Description: "Fetches and interprets one or more public recipe pages without changing the library. The response uses the same candidate and diagnostic model as uploaded JSON-LD and SREF files.",
		Tags:        []string{"Import"}, Errors: []int{413, 422, 502, 503, 504},
	}, func(ctx context.Context, input *previewURLInput) (*importPreviewOutput, error) {
		var (
			preview exchange.ImportPreview
			err     error
		)

		if len(input.Body.URLs) > 0 {
			batch, ok := exchanger.(batchURLPreviewer)
			if !ok {
				return nil, problem(http.StatusBadRequest, "recipe-import-invalid", "Batch URL preview is unavailable")
			}

			preview, err = batch.PreviewURLs(ctx, input.Body.URLs)
		} else {
			if strings.TrimSpace(input.Body.URL) == "" {
				return nil, problem(http.StatusUnprocessableEntity, "recipe-import-invalid", "Provide url or urls to preview")
			}

			preview, err = exchanger.PreviewURL(ctx, input.Body.URL)
		}

		if err != nil {
			return nil, mapImportError(err)
		}

		return &importPreviewOutput{Body: importPreviewResponse(preview)}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "import-recipe-url", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), Method: http.MethodPost, Path: "/api/v1/recipes/import-url",
		Summary: "Import a web page",
		Description: "Fetches a public recipe page under Savorum's outbound policy and extracts its recipe. " +
			"Structured data is read tolerantly: a page with one unreadable block and one good one still imports. " +
			"A page that refused to answer, a page with no recipe on it, and a page whose recipe has no ingredients " +
			"or method are reported as three different problems, because they are.",
		Tags: []string{"Import"}, Errors: []int{409, 422, 502, 504},
	}, func(ctx context.Context, input *importURLInput) (*importOutput, error) {
		results, err := exchanger.ImportURL(ctx, input.Body.URL, library.DuplicatePolicy(input.Body.OnDuplicate))
		if err != nil {
			return nil, mapImportError(err)
		}

		return importResults(results), nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "import-recipes", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeImportsWrite), Method: http.MethodPost, Path: "/api/v1/recipes/import",
		Summary:     "Import SREF documents",
		Description: "Reads SREF recipe documents. Every recipe is validated before any is written. A recipe already in this library is reported rather than duplicated unless on_duplicate says otherwise. A recipe with photographs travels as a `.sref` package and is uploaded to `/api/v1/recipes/import-package`.",
		Tags:        []string{"Import"}, DefaultStatus: 200, Errors: []int{409, 422},
	}, func(ctx context.Context, input *importInput) (*importOutput, error) {
		documents := make([][]byte, 0, len(input.Body.Recipes))
		for _, document := range input.Body.Recipes {
			documents = append(documents, append([]byte(nil), document.RawMessage...))
		}

		results, err := exchanger.ImportDocuments(ctx, documents, library.DuplicatePolicy(input.Body.OnDuplicate))
		if err != nil {
			return nil, mapImportError(err)
		}

		return importResults(results), nil
	})
}

// PreviewURLInput supplies one or more recipe page URLs to preview.
type PreviewURLInput struct {
	URL  string   `json:"url,omitempty" format:"uri" doc:"Single public recipe page URL to preview"`
	URLs []string `json:"urls,omitempty" maxItems:"25" doc:"Multiple public recipe page URLs to preview together in one review session"`
}

// ImportURLInput supplies a URL to import.
type ImportURLInput struct {
	URL         string `json:"url" format:"uri"`
	OnDuplicate string `json:"on_duplicate,omitempty" enum:"reject,skip,replace"`
}
type (
	previewURLInput     struct{ Body PreviewURLInput }
	importURLInput      struct{ Body ImportURLInput }
	importPreviewOutput struct{ Body ImportPreviewResponse }
)

func importResults(results []library.ImportResult) *importOutput {
	output := &importOutput{}

	output.Body.Items = make([]ImportedRecipe, 0, len(results))
	for _, result := range results {
		output.Body.Items = append(output.Body.Items, ImportedRecipe{
			LibraryEntryID: string(result.EntryID), RecipeID: string(result.RecipeID),
			ImportEventID: result.ImportEventID, Title: result.Title, Revision: result.Revision,
			Outcome: string(result.Outcome), DroppedAssets: result.DroppedAssets, DeferredAssets: result.DeferredAssets,
			Warnings: result.Warnings,
		})
	}

	return output
}

func streamPackageImport(exchanger ExchangeService) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		contentType := strings.TrimSpace(strings.Split(request.Header.Get("Content-Type"), ";")[0])
		if contentType != "application/zip" && contentType != "application/octet-stream" {
			writeAssetHTTPError(response, http.StatusUnsupportedMediaType, "package-content-type",
				"A package upload uses Content-Type: application/zip")

			return
		}

		policy := library.DuplicatePolicy(request.URL.Query().Get("on_duplicate"))
		request.Body = http.MaxBytesReader(response, request.Body, httpsecurity.PackageImportBodyBytes)

		data, err := io.ReadAll(request.Body)
		if err != nil {
			writeAssetHTTPError(response, http.StatusRequestEntityTooLarge, "package-too-large",
				"The package exceeds the configured size limit")

			return
		}

		outlastWriteTimeout(response)

		results, err := exchanger.ImportPackage(request.Context(), data, policy)
		if err != nil {
			status, kind, detail := importHTTPError(err)
			writeAssetHTTPError(response, status, kind, detail)

			return
		}

		response.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(response).Encode(importResults(results).Body)
	}
}

type importErrorFormatter[T any] func(status int, kind, detail string, params map[string]any) T

func importHTTPError(err error) (int, string, string) {
	type tuple struct {
		status int
		kind   string
		detail string
	}

	result := mapImportErrorAs(err, func(status int, kind, detail string, _ map[string]any) tuple {
		return tuple{status: status, kind: kind, detail: detail}
	})

	return result.status, result.kind, result.detail
}

func mapImportErrorAs[T any](err error, format importErrorFormatter[T]) T {
	if exhausted := storageProblem(err); exhausted != nil {
		return format(exhausted.Status, exhausted.Code, exhausted.Detail, nil)
	}

	if denied := accessProblem(err); denied != nil {
		return format(denied.Status, denied.Code, denied.Detail, nil)
	}

	if failure, ok := errors.AsType[*webrecipe.Failure](err); ok {
		if problemKind, known := webImportProblems[failure.Code]; known {
			return format(problemKind.status, problemKind.kind, recipetext.Capitalize(failure.Message), nil)
		}

		message := recipetext.Capitalize(failure.Message)

		return format(http.StatusUnprocessableEntity, "import-invalid", message, map[string]any{"diagnostic": message})
	}

	var duplicate *library.DuplicateError
	switch {
	case errors.As(err, &duplicate):
		return format(http.StatusConflict, "recipe-already-here",
			"This library already holds “"+duplicate.Title+"”. Choose whether to keep what is here, replace it, or leave it out.", nil)
	case errors.Is(err, library.ErrImportTargetChanged):
		return format(http.StatusConflict, "import-preview-stale", "A recipe changed after this preview. Refresh the import and review the current recipe before choosing again.", nil)
	case errors.Is(err, exchange.ErrResolutionPlanStale):
		return format(http.StatusConflict, "measurement-resolution-stale", "This import preview changed after the measurement plan was generated. Review a fresh plan before applying it.", nil)
	case errors.Is(err, exchange.ErrResolutionPlanInvalid):
		return format(http.StatusUnprocessableEntity, "measurement-resolution-invalid", err.Error(), nil)
	case errors.Is(err, sref.ErrUnsafePackage):
		return format(http.StatusUnprocessableEntity, "package-unsafe", "The package could not be read safely: "+err.Error(), nil)
	case errors.Is(err, sref.ErrUnsupportedVersion):
		return format(http.StatusUnprocessableEntity, "sref-version-unsupported", err.Error(), nil)
	case errors.Is(err, sref.ErrInvalidDocument):
		return format(http.StatusUnprocessableEntity, "sref-invalid", "The SREF recipe document is invalid.", nil)
	case errors.Is(err, library.ErrNotFound):
		return format(http.StatusNotFound, "recipe-not-found", "The requested recipe does not exist", nil)
	case errors.Is(err, library.ErrInvalidState):
		return format(http.StatusConflict, "import-state-conflict", "A recipe this import would replace is in the trash. Restore it first.", nil)
	case errors.Is(err, library.ErrInvalidOrganization):
		return format(http.StatusUnprocessableEntity, "import-invalid", "The import could not be read as a set of recipes this library can hold", nil)
	case errors.Is(err, exchange.ErrPreviewImagePending):
		return format(http.StatusNotFound, "import-preview-image-pending",
			"This photograph has not been retrieved yet. Savorum fetches it when the recipe is imported.", nil)
	case errors.Is(err, exchange.ErrPreviewImageUnavailable):
		return format(http.StatusNotFound, "import-preview-image-unavailable",
			"This photograph could not be retrieved. The recipe keeps its address so it can be tried again.", nil)
	case errors.Is(err, exchange.ErrPreviewNotFound):
		return format(http.StatusNotFound, "import-preview-expired", "This import preview has expired. Choose the source again.", nil)
	case errors.Is(err, exchange.ErrPreviewTooLarge):
		return format(http.StatusRequestEntityTooLarge, "import-preview-too-large", "That is more than Savorum can review at once. Choose a smaller source.", nil)
	case errors.Is(err, exchange.ErrPreviewBusy):
		return format(http.StatusServiceUnavailable, "import-preview-busy", "Savorum is already reviewing as many imports as it can hold. Finish or close one, then try again.", nil)
	case errors.Is(err, exchange.ErrPreviewState):
		return format(http.StatusUnprocessableEntity, "import-preview-invalid", err.Error(), nil)
	default:
		return format(http.StatusUnprocessableEntity, "import-invalid", err.Error(), nil)
	}
}

var webImportProblems = map[webrecipe.FailureCode]struct {
	status int
	kind   string
}{
	webrecipe.FetchRejected:           {422, "import-url-rejected"},
	webrecipe.FetchBlocked:            {502, "import-url-blocked"},
	webrecipe.FetchTimeout:            {504, "import-url-timeout"},
	webrecipe.FetchTooLarge:           {422, "import-url-too-large"},
	webrecipe.UnsupportedContentType:  {422, "import-url-unsupported-type"},
	webrecipe.NoRecipeStructuredData:  {422, "import-no-recipe-found"},
	webrecipe.MalformedStructuredData: {422, "import-recipe-unreadable"},
	webrecipe.ExtractionLimited:       {422, "import-recipe-too-complex"},
	webrecipe.RecipeIncomplete:        {422, "import-recipe-incomplete"},
	webrecipe.NormalizationFailed:     {422, "import-recipe-unreadable"},
}

func mapImportError(err error) error {
	return mapImportErrorAs(err, func(status int, kind, detail string, params map[string]any) error {
		result := problem(status, kind, detail)
		if params != nil {
			result.Params = params
		}

		return result
	})
}
