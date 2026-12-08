package v1

import (
	"net/http"
	"reflect"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/library"
)

// documentDirectImports describes multipart uploads and binary transfers.
func documentDirectImports(api huma.API) {
	document := api.OpenAPI()
	registry := document.Components.Schemas

	importedRecipes := &huma.Schema{
		Type: huma.TypeObject,
		Properties: map[string]*huma.Schema{
			"items": {Type: huma.TypeArray, Items: registry.Schema(reflect.TypeFor[ImportedRecipe](), true, "ImportedRecipe")},
		},
		Required: []string{"items"},
	}
	previewSchema := registry.Schema(reflect.TypeFor[ImportPreviewResponse](), true, "ImportPreviewResponse")
	problems := problemResponses(registry.Schema(reflect.TypeFor[huma.ErrorModel](), true, ""))

	document.AddOperation(&huma.Operation{
		OperationID: "import-recipe-package",
		Method:      http.MethodPost,
		Path:        "/api/v1/recipes/import-package",
		Summary:     "Import an SREF package",
		Description: "The request body is the archive itself. `on_duplicate` chooses what happens to a recipe the library already holds.",
		Tags:        []string{"Import"},
		Parameters:  []*huma.Param{onDuplicate(library.DuplicateReject)},
		RequestBody: &huma.RequestBody{
			Required: true,
			Content: map[string]*huma.MediaType{
				"application/zip":          {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
				"application/octet-stream": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
			},
		},
		Responses: problems(jsonResponse(importedRecipes, "The recipes the package carried, and what became of each."), withImportFailures(415)...),
	})

	document.AddOperation(&huma.Operation{
		OperationID: "import-external-recipes",
		Method:      http.MethodPost,
		Path:        "/api/v1/recipes/import-external",
		Summary:     "Import third-party exports",
		Description: "A multipart upload of exports from other applications. Every file part is read; the field names carry no meaning.",
		Tags:        []string{"Import"},
		Parameters:  []*huma.Param{onDuplicate(library.DuplicateSkip)},
		RequestBody: multipartFiles("The exports to import."),
		Responses: problems(jsonResponse(&huma.Schema{
			Type: huma.TypeObject,
			Properties: map[string]*huma.Schema{
				"items":   importedRecipes.Properties["items"],
				"formats": {Type: huma.TypeArray, Items: &huma.Schema{Type: huma.TypeString}, Description: "The importers that recognized the uploads."},
			},
			Required: []string{"items", "formats"},
		}, "What was imported, and which formats were recognized."), withImportFailures(400, 415)...),
	})

	document.AddOperation(&huma.Operation{
		OperationID: "create-import-preview",
		Method:      http.MethodPost,
		Path:        "/api/v1/recipes/import-preview",
		Summary:     "Create an import preview",
		Description: "Accepts every format the exchange service understands: SREF documents, packages, bundles, saved recipe pages and third-party exports. Nothing reaches the library until the preview is committed.",
		Tags:        []string{"Import"},
		RequestBody: multipartFiles("The files to review before importing."),
		Responses:   problems(jsonResponse(previewSchema, "The staged preview, its items, and when it expires."), withImportFailures(400)...),
	})

	document.AddOperation(&huma.Operation{
		OperationID: "get-import-preview-image",
		Method:      http.MethodGet,
		Path:        "/api/v1/recipes/import-previews/{preview_id}/items/{item_id}/image",
		Summary:     "Get a preview item image",
		Description: "The bytes are served from the preview, not the library, and are never stored: a preview writes nothing.",
		Tags:        []string{"Import"},
		Parameters:  []*huma.Param{previewID(), itemID()},
		Responses: problems(map[string]*huma.Response{
			"200": {
				Description: "The image, with its own media type.",
				Content:     map[string]*huma.MediaType{"*/*": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}},
				Headers: map[string]*huma.Param{
					"Cache-Control":          {Description: "`private, no-store`: a preview image is not the library's copy.", Schema: &huma.Schema{Type: huma.TypeString}},
					"X-Content-Type-Options": {Description: "`nosniff`.", Schema: &huma.Schema{Type: huma.TypeString}},
				},
			},
		}, withImportFailures()...),
	})
}

// importFailures are the statuses mapImportError produces for a preview or
// import failure.
var importFailures = []int{
	http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusRequestEntityTooLarge,
	http.StatusUnprocessableEntity, http.StatusServiceUnavailable,
}

func withImportFailures(statuses ...int) []int {
	return append(statuses, importFailures...)
}

// problemResponses documents the application/problem+json bodies that
// writeAssetHTTPError writes, as huma does for its registered operations.
func problemResponses(errorModel *huma.Schema) func(map[string]*huma.Response, ...int) map[string]*huma.Response {
	return func(responses map[string]*huma.Response, statuses ...int) map[string]*huma.Response {
		for _, status := range append(statuses, http.StatusInternalServerError) {
			responses[strconv.Itoa(status)] = &huma.Response{
				Description: http.StatusText(status),
				Content:     map[string]*huma.MediaType{"application/problem+json": {Schema: errorModel}},
			}
		}

		return responses
	}
}

// binaryResponse documents a streamed 200 body that huma cannot infer from a
// StreamResponse.
func binaryResponse(description string, mediaTypes ...string) map[string]*huma.Response {
	content := map[string]*huma.MediaType{}
	for _, mediaType := range mediaTypes {
		content[mediaType] = &huma.MediaType{Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}
	}

	return map[string]*huma.Response{"200": {Description: description, Content: content}}
}

func jsonResponse(schema *huma.Schema, description string) map[string]*huma.Response {
	return map[string]*huma.Response{
		"200": {
			Description: description,
			Content:     map[string]*huma.MediaType{"application/json": {Schema: schema}},
		},
	}
}

func multipartFiles(description string) *huma.RequestBody {
	return &huma.RequestBody{
		Required:    true,
		Description: description,
		Content: map[string]*huma.MediaType{
			"multipart/form-data": {
				Schema: &huma.Schema{
					Type: huma.TypeObject,
					// Every file part is read whatever it is called.
					AdditionalProperties: &huma.Schema{Type: huma.TypeString, Format: "binary"},
				},
			},
		},
	}
}

func onDuplicate(fallback library.DuplicatePolicy) *huma.Param {
	return &huma.Param{
		Name: "on_duplicate", In: "query",
		Description: "What to do with a recipe the library already holds.",
		Schema: &huma.Schema{
			Type:    huma.TypeString,
			Enum:    []any{string(library.DuplicateReject), string(library.DuplicateSkip), string(library.DuplicateReplace)},
			Default: string(fallback),
		},
	}
}

func previewID() *huma.Param {
	return &huma.Param{Name: "preview_id", In: "path", Required: true, Schema: &huma.Schema{Type: huma.TypeString}}
}

func itemID() *huma.Param {
	return &huma.Param{Name: "item_id", In: "path", Required: true, Schema: &huma.Schema{Type: huma.TypeString}}
}
