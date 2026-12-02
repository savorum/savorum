package v1

import (
	"context"
	"net/http"
	"time"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/library"
)

// SavedView is the API representation of a saved recipe view.
type SavedView struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Query     string    `json:"query"`
	Sort      string    `json:"sort,omitempty" enum:"relevance,updated-desc,title-asc,rating-desc,total-time-asc,cooked-desc,created-desc,cooked-asc,active-time-asc,times-cooked-desc,random"`
	Revision  uint64    `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SavedViewInput supplies a saved recipe view to create or replace.
type SavedViewInput struct {
	Title string `json:"title" minLength:"1" maxLength:"1000"`
	Query string `json:"query" maxLength:"200"`
	Sort  string `json:"sort,omitempty" maxLength:"100" enum:"relevance,updated-desc,title-asc,rating-desc,total-time-asc,cooked-desc,created-desc,cooked-asc,active-time-asc,times-cooked-desc,random"`
}

type (
	createSavedViewInput struct{ Body SavedViewInput }
	savedViewPathInput   struct {
		ID string `path:"id"`
	}
)

type savedViewRecipesInput struct {
	Seed              int64  `query:"seed" default:"0" minimum:"0" maximum:"2147483647" doc:"Shuffle seed for a saved view with random ordering. Reuse it across pages; change it to reshuffle"`
	ID                string `path:"id"`
	Limit             int    `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum number of entries to return"`
	Offset            int    `query:"offset" default:"0" minimum:"0" doc:"Number of entries to skip"`
	GroupTranslations bool   `query:"group_translations" doc:"Present each set of translated recipes once, as the rendition the preferred languages choose among those that match"`
	Languages         string `query:"languages" maxLength:"1000" doc:"Comma-separated BCP 47 content languages in order of preference, used when grouping translations"`
}
type replaceSavedViewInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match"`
	Body    SavedViewInput
}
type preconditionedSavedViewInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match"`
}
type savedViewOutput struct {
	Location string `header:"Location"`
	ETag     string `header:"ETag"`
	Body     SavedView
}
type savedViewsOutput struct {
	Body struct {
		Items []SavedView `json:"items"`
	}
}

func registerSavedViews(api huma.API, service OrganizationService, recipes RecipeService) {
	huma.Register(api, huma.Operation{OperationID: "create-saved-view", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite, viewerWrite()), Method: http.MethodPost, Path: "/api/v1/saved-views", Summary: "Create a saved view", Tags: []string{"Saved views"}, DefaultStatus: 201, Errors: []int{404, 409, 422}}, func(ctx context.Context, input *createSavedViewInput) (*savedViewOutput, error) {
		value, err := retryCreate(ctx, api, "create-saved-view", input, func(work context.Context) (library.SavedView, error) {
			return service.CreateSavedView(work, toSavedView(input.Body))
		}, service.GetSavedView)
		if err != nil {
			return nil, mapOrganizationError(err, "saved view")
		}

		return &savedViewOutput{Location: "/api/v1/saved-views/" + value.ID, ETag: revisionETag(value.Revision), Body: fromSavedView(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-saved-views", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/saved-views", Summary: "List saved views", Tags: []string{"Saved views"}}, func(ctx context.Context, _ *struct{}) (*savedViewsOutput, error) {
		values, err := service.ListSavedViews(ctx)
		if err != nil {
			return nil, mapOrganizationError(err, "saved view")
		}

		output := &savedViewsOutput{}

		output.Body.Items = make([]SavedView, len(values))
		for i, value := range values {
			output.Body.Items[i] = fromSavedView(value)
		}

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-saved-view", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/saved-views/{id}", Summary: "Get a saved view", Tags: []string{"Saved views"}, Errors: []int{404}}, func(ctx context.Context, input *savedViewPathInput) (*savedViewOutput, error) {
		value, err := service.GetSavedView(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "saved view")
		}

		return &savedViewOutput{ETag: revisionETag(value.Revision), Body: fromSavedView(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-saved-view-recipes", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead), Method: http.MethodGet, Path: "/api/v1/saved-views/{id}/recipes", Summary: "List saved view recipes", Tags: []string{"Saved views"}, Errors: []int{404, 422}}, func(ctx context.Context, input *savedViewRecipesInput) (*listRecipesOutput, error) {
		view, err := service.GetSavedView(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "saved view")
		}

		return readRecipePage(ctx, recipes, groupTranslations(library.ListOptions{
			Limit: input.Limit, Offset: input.Offset, Query: view.Query,
			State: library.StateActive, Sort: view.Sort, Seed: input.Seed,
		}, input.GroupTranslations, input.Languages))
	})
	huma.Register(api, huma.Operation{OperationID: "replace-saved-view", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite, viewerWrite()), Method: http.MethodPut, Path: "/api/v1/saved-views/{id}", Summary: "Replace a saved view", Tags: []string{"Saved views"}, Errors: []int{400, 404, 412, 422, 428}}, func(ctx context.Context, input *replaceSavedViewInput) (*savedViewOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "saved view")
		if err != nil {
			return nil, err
		}

		value, err := service.ReplaceSavedView(ctx, input.ID, expected, toSavedView(input.Body))
		if err != nil {
			return nil, mapOrganizationError(err, "saved view")
		}

		return &savedViewOutput{ETag: revisionETag(value.Revision), Body: fromSavedView(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "delete-saved-view", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite, viewerWrite()), Method: http.MethodDelete, Path: "/api/v1/saved-views/{id}", Summary: "Delete a saved view", Tags: []string{"Saved views"}, DefaultStatus: 204, Errors: []int{400, 404, 412, 428}}, func(ctx context.Context, input *preconditionedSavedViewInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "saved view")
		if err != nil {
			return nil, err
		}

		if err := service.DeleteSavedView(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, "saved view")
		}

		return &noContentOutput{}, nil
	})
}

func toSavedView(v SavedViewInput) library.SavedView {
	return library.SavedView{Title: v.Title, Query: v.Query, Sort: library.ListSort(v.Sort)}
}

func fromSavedView(v library.SavedView) SavedView {
	return SavedView{ID: v.ID, Title: v.Title, Query: v.Query, Sort: string(v.Sort), Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
