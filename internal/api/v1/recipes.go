package v1

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	lru "github.com/hashicorp/golang-lru/v2"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/ingredientparser"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/routecatalog"
)

type getRecipeInput struct {
	ID string `path:"id" doc:"Library entry identifier"`
}

type listRecipesInput struct {
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum number of entries to return"`
	Offset int    `query:"offset" default:"0" minimum:"0" doc:"Number of entries to skip"`
	Query  string `query:"q" maxLength:"200" doc:"Recipe text with bounded title/author typo matching, unspaced-script search, and structured filters: tag:, course:, cuisine:, method:, dietary:, book:, source:, author:, ingredient:, favorite:, rating:, made: (never, yes, ever, >=N, >N, <=N, <N, before:YYYY-MM-DD, after:YYYY-MM-DD), time: and active: (e.g. <=30m, <1h), lang:/language:, review:, import:, stated:, free:, and -qualifier: negation. author: requires full author-name membership with Unicode case, NFC, and whitespace normalization; accents and punctuation are preserved. ingredient: requires literal word-prefix matches within one ingredient name (or substring matching for unspaced scripts), including optional and alternative names, with original-line fallback only when that name is absent"`
	State  string `query:"state" default:"active" enum:"active,trash" doc:"Library state to list"`
	Sort   string `query:"sort" default:"relevance" enum:"relevance,updated-desc,title-asc,rating-desc,total-time-asc,cooked-desc,created-desc,cooked-asc,active-time-asc,times-cooked-desc,random" doc:"Recipe list ordering"`
	Seed   int64  `query:"seed" default:"0" minimum:"0" maximum:"2147483647" doc:"Shuffle seed for random ordering. Reuse it across pages; change it to reshuffle. Other sort modes ignore it"`
	// Huma reads query parameters from direct fields only, so these repeat on
	// each input that groups translations.
	GroupTranslations bool   `query:"group_translations" doc:"Present each set of translated recipes once, as the rendition the preferred languages choose among those that match"`
	Languages         string `query:"languages" maxLength:"1000" doc:"Comma-separated BCP 47 content languages in order of preference, used when grouping translations"`
}

// groupTranslations applies a request's translation grouping to list options.
func groupTranslations(options library.ListOptions, group bool, languages string) library.ListOptions {
	options.GroupTranslations = group
	for value := range strings.SplitSeq(languages, ",") {
		if value = strings.TrimSpace(value); value != "" && len(options.PreferredLanguages) < 20 {
			options.PreferredLanguages = append(options.PreferredLanguages, value)
		}
	}

	return options
}

type listRecipesOutput struct {
	Body struct {
		Items  []RecipeSummary `json:"items"`
		Total  int             `json:"total" minimum:"0"`
		Limit  int             `json:"limit"`
		Offset int             `json:"offset"`
	}
}

type measurementKey struct {
	library  string
	id       library.EntryID
	revision uint64
}

func registerRecipes(api *retryAPI, service *library.RecipeService) {
	// Parser and registry versions are constant for the lifetime of this API.
	measurements, err := lru.New[measurementKey, ingredientparser.StepMeasurements](128)
	if err != nil {
		panic(err)
	}

	huma.Register(api, huma.Operation{
		OperationID: "create-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite),
		Method:          http.MethodPost,
		Path:            "/api/v1/recipes",
		Summary:         "Create a recipe",
		Tags:            []string{"Recipes"},
		Errors:          []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
		DefaultStatus:   http.StatusCreated,
		MaxBodyBytes:    16 * 1024 * 1024,
		BodyReadTimeout: 15 * time.Second,
	}, func(ctx context.Context, input *bodyEnvelope[RecipeDocument]) (*locatedOutput[LibraryEntry], error) {
		entry, err := retryCreate(ctx, api, "create-recipe", "", input, func(work context.Context) (library.Entry, error) { return service.Create(work, toDomain(input.Body)) }, func(work context.Context, id string) (library.Entry, error) {
			return service.Get(work, library.EntryID(id))
		})
		if err != nil {
			return nil, mapError(err)
		}

		return &locatedOutput[LibraryEntry]{
			Location: "/api/v1/recipes/" + string(entry.ID),
			ETag:     revisionETag(entry.Revision),
			Body:     fromLibrary(entry),
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead),
		Method:  http.MethodGet,
		Path:    "/api/v1/recipes/{id}",
		Summary: "Get a recipe",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusNotFound},
	}, func(ctx context.Context, input *getRecipeInput) (*etagOutput[LibraryEntry], error) {
		entry, err := service.Get(ctx, library.EntryID(input.ID))
		if err != nil {
			return nil, mapError(err)
		}

		key := measurementKey{access.LibraryID(ctx), entry.ID, entry.Revision}

		measures, found := measurements.Get(key)
		if !found {
			measures = ingredientparser.AnalyzeStepAmounts(entry.Recipe)

			count := 0
			for _, spans := range measures.Scalable {
				count += len(spans)
			}

			for _, ranges := range measures.AsWritten {
				count += len(ranges)
			}

			if count <= 256 {
				measurements.Add(key, measures)
			}
		}

		body := presentEntry(entry, measures)
		if err := linkRecipeDependencies(ctx, service, &body.Recipe); err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: body}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-trashed-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead),
		Method:  http.MethodGet,
		Path:    "/api/v1/trash/recipes/{id}",
		Summary: "Get a trashed recipe",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusNotFound},
	}, func(ctx context.Context, input *getRecipeInput) (*etagOutput[LibraryEntry], error) {
		entry, err := service.GetTrashed(ctx, library.EntryID(input.ID))
		if err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: fromLibrary(entry)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-recipes", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead),
		Method:  http.MethodGet,
		Path:    "/api/v1/recipes",
		Summary: "List recipes",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *listRecipesInput) (*listRecipesOutput, error) {
		options := library.ListOptions{
			Limit: input.Limit, Offset: input.Offset, Query: input.Query,
			State: library.State(input.State), Sort: library.ListSort(input.Sort), Seed: input.Seed,
		}

		return readRecipePage(ctx, service, groupTranslations(options, input.GroupTranslations, input.Languages))
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-recipe-references",
		Method:      http.MethodGet,
		Path:        "/api/v1/recipe-references",
		Summary:     "List recipe references",
		Tags:        []string{"Recipes"},
		Errors:      []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *listRecipeReferencesInput) (*listRecipeReferencesOutput, error) {
		references, err := service.ListReferences(ctx, library.State(input.State))
		if err != nil {
			return nil, mapError(err)
		}

		output := &listRecipeReferencesOutput{}

		output.Body.Items = listItems(references)

		return output, nil
	})

	registerRecipeLifecycle(api, service)
}

type listRecipeReferencesInput struct {
	State string `query:"state" default:"active" enum:"active,trash" doc:"Library state to list"`
}

type listRecipeReferencesOutput itemsEnvelope[library.RecipeReference]

func readRecipePage(ctx context.Context, service *library.RecipeService, options library.ListOptions) (*listRecipesOutput, error) {
	entries, total, err := service.ListPage(ctx, options)
	if err != nil {
		return nil, mapError(err)
	}

	output := &listRecipesOutput{}

	output.Body.Items = mapItems(entries, fromSummary)

	output.Body.Total = total
	output.Body.Limit = options.Limit
	output.Body.Offset = options.Offset

	return output, nil
}

type reviseRecipeInput struct {
	ID      string `path:"id" doc:"Library entry identifier"`
	IfMatch string `header:"If-Match" doc:"Strong ETag of the revision being changed"`
	Body    RecipeDocument
}

type preconditionedRecipeInput struct {
	ID      string `path:"id" doc:"Library entry identifier"`
	IfMatch string `header:"If-Match" doc:"Strong ETag of the revision being changed"`
}

type revisionInput struct {
	ID       string `path:"id" doc:"Library entry identifier"`
	Revision uint64 `path:"revision" minimum:"1" doc:"Historical revision number"`
}

type restoreRevisionInput struct {
	ID       string `path:"id" doc:"Library entry identifier"`
	Revision uint64 `path:"revision" minimum:"1" doc:"Historical revision number"`
	IfMatch  string `header:"If-Match" doc:"Strong ETag of the current revision"`
}

type listRevisionsInput struct {
	ID     string `path:"id" doc:"Library entry identifier"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset int    `query:"offset" default:"0" minimum:"0"`
}

type listRevisionsOutput struct {
	Body struct {
		Items  []library.RevisionSummary `json:"items"`
		Limit  int                       `json:"limit"`
		Offset int                       `json:"offset"`
	}
}

type purgeRecipeOutput struct{}

type emptyTrashInput struct {
	Body struct {
		Recipes []library.PurgeTarget     `json:"recipes,omitempty" maxItems:"1000" doc:"Trashed recipes reviewed for permanent removal"`
		Books   []library.BookPurgeTarget `json:"books,omitempty" maxItems:"1000" doc:"Trashed books reviewed for permanent removal"`
	}
}

func registerRecipeLifecycle(api huma.API, service *library.RecipeService) {
	registerRecipeMutations(api, service)
	registerRecipeHistory(api, service)
	registerTrash(api, service)
}

func registerRecipeMutations(api huma.API, service *library.RecipeService) {
	huma.Register(api, huma.Operation{
		OperationID: "replace-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite),
		Method:       http.MethodPut,
		Path:         "/api/v1/recipes/{id}",
		Summary:      "Replace a recipe",
		Tags:         []string{"Recipes"},
		Errors:       []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnprocessableEntity, http.StatusPreconditionRequired},
		MaxBodyBytes: 16 * 1024 * 1024,
	}, func(ctx context.Context, input *reviseRecipeInput) (*etagOutput[LibraryEntry], error) {
		expected, err := parseIfMatch(input.IfMatch)
		if err != nil {
			return nil, err
		}

		entry, err := service.Update(ctx, library.EntryID(input.ID), expected, toDomain(input.Body))
		if err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: fromLibrary(entry)}, nil
	})

	huma.Register(api, huma.Operation{OperationID: "update-recipe-microwave-analysis", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite), Method: http.MethodPost, Path: "/api/v1/recipes/{id}/reanalyze/microwave", Summary: "Reanalyze microwave timings", Tags: []string{"Recipes"}, Errors: []int{http.StatusNotFound, http.StatusPreconditionFailed, http.StatusPreconditionRequired}}, func(ctx context.Context, input *preconditionedRecipeInput) (*etagOutput[LibraryEntry], error) {
		expected, err := parseIfMatch(input.IfMatch)
		if err != nil {
			return nil, err
		}

		entry, err := service.ReanalyzeMicrowave(ctx, library.EntryID(input.ID), expected)
		if err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: fromLibrary(entry)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "trash-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite),
		Method:  http.MethodDelete,
		Path:    "/api/v1/recipes/{id}",
		Summary: "Move a recipe to trash",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired},
	}, func(ctx context.Context, input *preconditionedRecipeInput) (*etagOutput[LibraryEntry], error) {
		expected, err := parseIfMatch(input.IfMatch)
		if err != nil {
			return nil, err
		}

		entry, err := service.Trash(ctx, library.EntryID(input.ID), expected)
		if err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: fromLibrary(entry)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "restore-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite),
		Method:  http.MethodPost,
		Path:    "/api/v1/recipes/{id}/restore",
		Summary: "Restore a recipe from trash",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired},
	}, func(ctx context.Context, input *preconditionedRecipeInput) (*etagOutput[LibraryEntry], error) {
		expected, err := parseIfMatch(input.IfMatch)
		if err != nil {
			return nil, err
		}

		entry, err := service.Restore(ctx, library.EntryID(input.ID), expected)
		if err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: fromLibrary(entry)}, nil
	})
}

func registerRecipeHistory(api huma.API, service *library.RecipeService) {
	huma.Register(api, huma.Operation{
		OperationID: "list-recipe-revisions", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead),
		Method:  http.MethodGet,
		Path:    "/api/v1/recipes/{id}/revisions",
		Summary: "List recipe revisions",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *listRevisionsInput) (*listRevisionsOutput, error) {
		revisions, err := service.ListRevisions(ctx, library.EntryID(input.ID), library.RevisionListOptions{Limit: input.Limit, Offset: input.Offset})
		if err != nil {
			return nil, mapError(err)
		}

		output := &listRevisionsOutput{}

		output.Body.Items = listItems(revisions)

		output.Body.Limit = input.Limit
		output.Body.Offset = input.Offset

		return output, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-recipe-revision", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead),
		Method:  http.MethodGet,
		Path:    "/api/v1/recipes/{id}/revisions/{revision}",
		Summary: "Get a recipe revision",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusNotFound, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, input *revisionInput) (*bodyEnvelope[RecipeRevision], error) {
		revision, err := service.GetRevision(ctx, library.EntryID(input.ID), input.Revision)
		if err != nil {
			return nil, mapError(err)
		}

		body := fromRevision(revision)
		if err := linkRecipeDependencies(ctx, service, &body.Recipe); err != nil {
			return nil, mapError(err)
		}

		return &bodyEnvelope[RecipeRevision]{Body: body}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "restore-recipe-revision", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite),
		Method:  http.MethodPost,
		Path:    "/api/v1/recipes/{id}/revisions/{revision}/restore",
		Summary: "Restore a recipe revision",
		Tags:    []string{"Recipes"},
		Errors:  []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired},
	}, func(ctx context.Context, input *restoreRevisionInput) (*etagOutput[LibraryEntry], error) {
		expected, err := parseIfMatch(input.IfMatch)
		if err != nil {
			return nil, err
		}

		entry, err := service.RestoreRevision(ctx, library.EntryID(input.ID), input.Revision, expected)
		if err != nil {
			return nil, mapError(err)
		}

		return &etagOutput[LibraryEntry]{ETag: revisionETag(entry.Revision), Body: fromLibrary(entry)}, nil
	})
}

func registerTrash(api huma.API, service *library.RecipeService) {
	huma.Register(api, huma.Operation{
		OperationID: "delete-trashed-recipe", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite),
		Method:        http.MethodDelete,
		Path:          "/api/v1/trash/recipes/{id}",
		Summary:       "Delete a trashed recipe",
		Description:   "Permanently deletes the recipe, its retained revisions, and data owned solely by it. Referenced assets remain until reference-aware garbage collection proves that no retained object uses them.",
		Tags:          []string{"Recipes"},
		Errors:        []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *preconditionedRecipeInput) (*purgeRecipeOutput, error) {
		expected, err := parseIfMatch(input.IfMatch)
		if err != nil {
			return nil, err
		}

		if err := service.Purge(ctx, library.EntryID(input.ID), expected); err != nil {
			return nil, mapError(err)
		}

		return &purgeRecipeOutput{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "empty-trash",
		Method:        http.MethodPost,
		Path:          "/api/v1/trash/empty",
		Summary:       "Empty the trash",
		Description:   "Removes the named trashed recipes and books in one transaction. Every entry names the revision it was reviewed at, and the whole batch fails if any no longer matches.",
		Tags:          []string{"Recipes"},
		Errors:        []int{http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnprocessableEntity},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *emptyTrashInput) (*purgeRecipeOutput, error) {
		if err := service.EmptyTrash(ctx, input.Body.Recipes, input.Body.Books); err != nil {
			return nil, mapTrashError(err)
		}

		return &purgeRecipeOutput{}, nil
	})
}

func parseIfMatch(value string) (uint64, error) { return parseRevisionPrecondition(value, "recipe") }

func revisionETag(revision uint64) string {
	return `"` + strconv.FormatUint(revision, 10) + `"`
}

// mapTrashError reports a mixed batch in the words of whichever object stopped
// it. A book that library data still cites must not be described as a recipe.
func mapTrashError(err error) error {
	if mapped := commonProblem(err); mapped != nil {
		return mapped
	}

	var book *library.BookPurgeError
	if !errors.As(err, &book) {
		return mapError(err)
	}

	switch {
	case errors.Is(err, library.ErrConflict):
		return problem(http.StatusConflict, "book-conflict", fmt.Sprintf("%q is still recorded as the source of a recipe, so it cannot be deleted permanently yet", book.Name()))
	case errors.Is(err, library.ErrNotFound):
		return problem(http.StatusNotFound, "book-not-found", fmt.Sprintf("Book %s does not exist", book.BookID))
	case errors.Is(err, library.ErrInvalidState):
		return problem(http.StatusConflict, "book-state-conflict", fmt.Sprintf("%q is not in the trash", book.Name()))
	case errors.Is(err, library.ErrPreconditionFailed):
		if precondition, ok := errors.AsType[*library.PreconditionError](err); ok {
			return revisionProblem("book-revision-conflict", fmt.Sprintf("%q changed since it was loaded. Expected revision %d, current revision is %d", book.Name(), precondition.Expected, precondition.Current), precondition.Expected, precondition.Current)
		}

		return problem(http.StatusPreconditionFailed, "book-revision-conflict", fmt.Sprintf("%q changed since it was loaded", book.Name()))
	default:
		return problem(http.StatusInternalServerError, "internal-error", "The request could not be completed")
	}
}

func linkRecipeDependencies(ctx context.Context, service *library.RecipeService, document *RecipeDocument) error {
	entries := map[recipe.RecipeID]string{}
	link := func(dependency *RecipeDependency) error {
		if dependency == nil || dependency.RecipeID == "" {
			return nil
		}

		entryID, seen := entries[dependency.RecipeID]
		if !seen {
			id, err := service.FindActiveByDocumentID(ctx, dependency.RecipeID)
			if err != nil && !errors.Is(err, library.ErrNotFound) {
				return err
			}

			entryID = string(id)
			entries[dependency.RecipeID] = entryID
		}

		dependency.EntryID = entryID

		return nil
	}

	for _, section := range document.IngredientSections {
		for index := range section.Ingredients {
			ingredient := &section.Ingredients[index]
			if err := link(ingredient.Recipe); err != nil {
				return err
			}

			for branch := range ingredient.Alternatives {
				if err := link(ingredient.Alternatives[branch].Recipe); err != nil {
					return err
				}
			}
		}
	}

	return nil
}
