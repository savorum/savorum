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

type taxonomyResource[I, D, O any] struct {
	name, label string
	decode      func(I) D
	encode      func(D) O
	identity    func(D) (string, uint64)
	create      func(context.Context, D) (D, error)
	get         func(context.Context, string) (D, error)
	replace     func(context.Context, string, uint64, D) (D, error)
	delete      func(context.Context, string, uint64) error
	merge       func(context.Context, string, uint64, string) error
}

func (r taxonomyResource[I, D, O]) output(v D, created bool) *locatedOutput[O] {
	id, rev := r.identity(v)

	out := &locatedOutput[O]{ETag: revisionETag(rev), Body: r.encode(v)}
	if created {
		out.Location = "/api/v1/" + r.name + "s/" + id
	}

	return out
}

type (
	tagsOutput   itemsEnvelope[Tag]
	facetsOutput itemsEnvelope[Facet]
)

func registerTaxonomy(api *retryAPI, service *library.OrganizationService) {
	registerTaxonomyResource(api, taxonomyResource[TagInput, library.Tag, Tag]{
		name: "tag", label: "Tags", decode: toTag, encode: fromTag,
		identity: func(v library.Tag) (string, uint64) { return v.ID, v.Revision },
		create:   service.CreateTag, get: service.GetTag, replace: service.ReplaceTag, delete: service.DeleteTag, merge: service.MergeTag,
	})
	registerTaxonomyResource(api, taxonomyResource[FacetInput, library.Facet, Facet]{
		name: "facet", label: "Facets", decode: toFacet, encode: fromFacet,
		identity: func(v library.Facet) (string, uint64) { return v.ID, v.Revision },
		create:   service.CreateFacet, get: service.GetFacet, replace: service.ReplaceFacet, delete: service.DeleteFacet, merge: service.MergeFacet,
	})
	huma.Register(api, huma.Operation{OperationID: "list-tags", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/tags", Summary: "List tags", Tags: []string{"Tags"}}, func(ctx context.Context, _ *struct{}) (*tagsOutput, error) {
		values, err := service.ListTags(ctx)
		if err != nil {
			return nil, mapOrganizationError(err, "tag")
		}

		output := &tagsOutput{}
		output.Body.Items = mapItems(values, fromTag)

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-facets", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/facets", Summary: "List facets", Tags: []string{"Facets"}, Errors: []int{422}}, func(ctx context.Context, input *listFacetsInput) (*facetsOutput, error) {
		values, err := service.ListFacets(ctx, library.FacetKind(input.Kind))
		if err != nil {
			return nil, mapOrganizationError(err, "facet")
		}

		output := &facetsOutput{}
		output.Body.Items = mapItems(values, fromFacet)

		return output, nil
	})
}

func registerTaxonomyResource[I, D, O any](api *retryAPI, resource taxonomyResource[I, D, O]) {
	operation := func(verb, method, suffix, summary string, status int, errors ...int) huma.Operation {
		scope := routecatalog.ScopeLibraryWrite
		if method == http.MethodGet {
			scope = routecatalog.ScopeLibraryRead
		}

		return huma.Operation{OperationID: verb + "-" + resource.name, Metadata: routecatalog.ScopeOperation(scope), Method: method, Path: "/api/v1/" + resource.name + "s" + suffix, Summary: summary + " a " + resource.name, Tags: []string{resource.label}, DefaultStatus: status, Errors: errors}
	}
	huma.Register(api, operation("create", http.MethodPost, "", "Create", 201, 404, 409, 422), func(ctx context.Context, input *bodyEnvelope[I]) (*locatedOutput[O], error) {
		value, err := retryCreate(ctx, api, "create-"+resource.name, "", input, func(work context.Context) (D, error) { return resource.create(work, resource.decode(input.Body)) }, resource.get)
		if err != nil {
			return nil, mapOrganizationError(err, resource.name)
		}

		return resource.output(value, true), nil
	})
	huma.Register(api, operation("get", http.MethodGet, "/{id}", "Get", 200, 404), func(ctx context.Context, input *idInput) (*locatedOutput[O], error) {
		value, err := resource.get(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, resource.name)
		}

		return resource.output(value, false), nil
	})
	huma.Register(api, operation("replace", http.MethodPut, "/{id}", "Replace", 200, 400, 404, 409, 412, 422, 428), func(ctx context.Context, input *replaceInput[I]) (*locatedOutput[O], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, resource.name)
		if err != nil {
			return nil, err
		}

		value, err := resource.replace(ctx, input.ID, expected, resource.decode(input.Body))
		if err != nil {
			return nil, mapOrganizationError(err, resource.name)
		}

		return resource.output(value, false), nil
	})
	huma.Register(api, operation("delete", http.MethodDelete, "/{id}", "Delete", 204, 400, 404, 409, 412, 428), func(ctx context.Context, input *revisionInputByID) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, resource.name)
		if err != nil {
			return nil, err
		}

		if err := resource.delete(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, resource.name)
		}

		return &noContentOutput{}, nil
	})
	huma.Register(api, operation("merge", http.MethodPost, "/{id}/merge", "Merge", 204, 400, 404, 409, 412, 422, 428), func(ctx context.Context, input *mergeTaxonomyInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, resource.name)
		if err != nil {
			return nil, err
		}

		if err := resource.merge(ctx, input.ID, expected, input.Body.TargetID); err != nil {
			return nil, mapOrganizationError(err, resource.name)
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
