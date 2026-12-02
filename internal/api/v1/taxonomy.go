package v1

import (
	"context"
	"net/http"
	"time"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/library"
)

// Facet is the API representation of an organization facet.
type Facet struct {
	ID    string `json:"id"`
	Kind  string `json:"kind" enum:"course,cuisine,method,dietary"`
	Value string `json:"value"`
	// RecipeCount is how many active recipes carry the facet as local organization; set on lists.
	RecipeCount uint64    `json:"recipe_count,omitempty"`
	Revision    uint64    `json:"revision" minimum:"1"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Tag is the API representation of a recipe tag.
type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
	// RecipeCount is how many active recipes carry the tag; set on lists.
	RecipeCount uint64    `json:"recipe_count,omitempty"`
	Revision    uint64    `json:"revision" minimum:"1"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// FacetInput supplies a facet to create or replace.
type FacetInput struct {
	Kind  string `json:"kind" enum:"course,cuisine,method,dietary"`
	Value string `json:"value" minLength:"1" maxLength:"100"`
}

// TagInput supplies a tag to create or replace.
type TagInput struct {
	Name  string `json:"name" minLength:"1" maxLength:"100"`
	Color string `json:"color,omitempty" pattern:"^#[A-Fa-f0-9]{6}$"`
}

type taxonomyPathInput struct {
	ID string `path:"id"`
}
type preconditionedTaxonomyInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match"`
}
type (
	createTagInput  struct{ Body TagInput }
	replaceTagInput struct {
		ID      string `path:"id"`
		IfMatch string `header:"If-Match"`
		Body    TagInput
	}
)

type (
	createFacetInput  struct{ Body FacetInput }
	replaceFacetInput struct {
		ID      string `path:"id"`
		IfMatch string `header:"If-Match"`
		Body    FacetInput
	}
)

type listFacetsInput struct {
	Kind string `query:"kind" enum:"course,cuisine,method,dietary"`
}
type mergeTaxonomyInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match"`
	Body    struct {
		TargetID string `json:"target_id"`
	}
}
type taxonomyOutput[T any] struct {
	Location string `header:"Location"`
	ETag     string `header:"ETag"`
	Body     T
}
type tagsOutput struct {
	Body struct {
		Items []Tag `json:"items"`
	}
}
type facetsOutput struct {
	Body struct {
		Items []Facet `json:"items"`
	}
}

func registerTaxonomy(api huma.API, service OrganizationService) {
	registerTags(api, service)
	registerFacets(api, service)
}

func registerTags(api huma.API, service OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "create-tag", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/tags", Summary: "Create a tag", Tags: []string{"Tags"}, DefaultStatus: 201, Errors: []int{404, 409, 422}}, func(ctx context.Context, input *createTagInput) (*taxonomyOutput[Tag], error) {
		value, err := retryCreate(ctx, api, "create-tag", input, func(work context.Context) (library.Tag, error) { return service.CreateTag(work, toTag(input.Body)) }, service.GetTag)
		if err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		return &taxonomyOutput[Tag]{Location: "/api/v1/tags/" + value.ID, ETag: revisionETag(value.Revision), Body: fromTag(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-tags", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/tags", Summary: "List tags", Tags: []string{"Tags"}}, func(ctx context.Context, _ *struct{}) (*tagsOutput, error) {
		values, err := service.ListTags(ctx)
		if err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		output := &tagsOutput{}

		output.Body.Items = make([]Tag, len(values))
		for index, value := range values {
			output.Body.Items[index] = fromTag(value)
		}

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-tag", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/tags/{id}", Summary: "Get a tag", Tags: []string{"Tags"}, Errors: []int{404}}, func(ctx context.Context, input *taxonomyPathInput) (*taxonomyOutput[Tag], error) {
		value, err := service.GetTag(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		return &taxonomyOutput[Tag]{ETag: revisionETag(value.Revision), Body: fromTag(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "replace-tag", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPut, Path: "/api/v1/tags/{id}", Summary: "Replace a tag", Tags: []string{"Tags"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *replaceTagInput) (*taxonomyOutput[Tag], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "tag")
		if err != nil {
			return nil, err
		}

		value, err := service.ReplaceTag(ctx, input.ID, expected, toTag(input.Body))
		if err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		return &taxonomyOutput[Tag]{ETag: revisionETag(value.Revision), Body: fromTag(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "delete-tag", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodDelete, Path: "/api/v1/tags/{id}", Summary: "Delete a tag", Tags: []string{"Tags"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 428}}, func(ctx context.Context, input *preconditionedTaxonomyInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "tag")
		if err != nil {
			return nil, err
		}

		if err := service.DeleteTag(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		return &noContentOutput{}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "merge-tag", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/tags/{id}/merge", Summary: "Merge a tag", Tags: []string{"Tags"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *mergeTaxonomyInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "tag")
		if err != nil {
			return nil, err
		}

		if err := service.MergeTag(ctx, input.ID, expected, input.Body.TargetID); err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		return &noContentOutput{}, nil
	})
}

func registerFacets(api huma.API, service OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "create-facet", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/facets", Summary: "Create a facet", Tags: []string{"Facets"}, DefaultStatus: 201, Errors: []int{404, 409, 422}}, func(ctx context.Context, input *createFacetInput) (*taxonomyOutput[Facet], error) {
		value, err := retryCreate(ctx, api, "create-facet", input, func(work context.Context) (library.Facet, error) {
			return service.CreateFacet(work, toFacet(input.Body))
		}, service.GetFacet)
		if err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		return &taxonomyOutput[Facet]{Location: "/api/v1/facets/" + value.ID, ETag: revisionETag(value.Revision), Body: fromFacet(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-facets", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/facets", Summary: "List facets", Tags: []string{"Facets"}, Errors: []int{422}}, func(ctx context.Context, input *listFacetsInput) (*facetsOutput, error) {
		values, err := service.ListFacets(ctx, library.FacetKind(input.Kind))
		if err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		output := &facetsOutput{}

		output.Body.Items = make([]Facet, len(values))
		for index, value := range values {
			output.Body.Items[index] = fromFacet(value)
		}

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-facet", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/facets/{id}", Summary: "Get a facet", Tags: []string{"Facets"}, Errors: []int{404}}, func(ctx context.Context, input *taxonomyPathInput) (*taxonomyOutput[Facet], error) {
		value, err := service.GetFacet(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		return &taxonomyOutput[Facet]{ETag: revisionETag(value.Revision), Body: fromFacet(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "replace-facet", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPut, Path: "/api/v1/facets/{id}", Summary: "Replace a facet", Tags: []string{"Facets"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *replaceFacetInput) (*taxonomyOutput[Facet], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "facet")
		if err != nil {
			return nil, err
		}

		value, err := service.ReplaceFacet(ctx, input.ID, expected, toFacet(input.Body))
		if err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		return &taxonomyOutput[Facet]{ETag: revisionETag(value.Revision), Body: fromFacet(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "delete-facet", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodDelete, Path: "/api/v1/facets/{id}", Summary: "Delete a facet", Tags: []string{"Facets"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 428}}, func(ctx context.Context, input *preconditionedTaxonomyInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "facet")
		if err != nil {
			return nil, err
		}

		if err := service.DeleteFacet(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		return &noContentOutput{}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "merge-facet", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/facets/{id}/merge", Summary: "Merge a facet", Tags: []string{"Facets"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *mergeTaxonomyInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "facet")
		if err != nil {
			return nil, err
		}

		if err := service.MergeFacet(ctx, input.ID, expected, input.Body.TargetID); err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		return &noContentOutput{}, nil
	})
}

func toTag(v TagInput) library.Tag {
	return library.Tag{Name: v.Name, Color: v.Color}
}

func fromTag(v library.Tag) Tag {
	return Tag{ID: v.ID, Name: v.Name, Color: v.Color, RecipeCount: v.RecipeCount, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

func toFacet(v FacetInput) library.Facet {
	return library.Facet{Kind: library.FacetKind(v.Kind), Value: v.Value}
}

func fromFacet(v library.Facet) Facet {
	return Facet{ID: v.ID, Kind: string(v.Kind), Value: v.Value, RecipeCount: v.RecipeCount, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
