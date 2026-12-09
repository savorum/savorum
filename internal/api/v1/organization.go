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

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/routecatalog"
)

// RecipeSource describes the source of a recipe in an organization view.
type RecipeSource struct {
	ID                string     `json:"id,omitempty"`
	Kind              string     `json:"kind" enum:"url,publication,other"`
	URL               string     `json:"url,omitempty"`
	PublicationBookID string     `json:"publication_book_id,omitempty"`
	PageStart         *uint64    `json:"page_start,omitempty"`
	PageEnd           *uint64    `json:"page_end,omitempty"`
	OriginalTitle     string     `json:"original_title,omitempty"`
	Attribution       string     `json:"attribution,omitempty"`
	AccessedAt        *time.Time `json:"accessed_at,omitempty"`
}

// RecipeOrganization describes a recipe's organization metadata.
type RecipeOrganization struct {
	LibraryEntryID string            `json:"library_entry_id" doc:"Identifier of the organized entry in the local Savorum library"`
	Revision       uint64            `json:"revision"`
	FacetIDs       []string          `json:"facet_ids"`
	TagIDs         []string          `json:"tag_ids"`
	UserState      library.UserState `json:"user_state"`
	Sources        []RecipeSource    `json:"sources"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

// OrganizationInput supplies organization metadata for a recipe.
type OrganizationInput struct {
	FacetIDs       []string                       `json:"facet_ids" maxItems:"100"`
	TagIDs         []string                       `json:"tag_ids" maxItems:"100"`
	UserState      library.UserState              `json:"user_state"`
	Sources        []RecipeSource                 `json:"sources" maxItems:"100"`
	BookMembership []library.BookMembershipChange `json:"book_membership,omitempty" maxItems:"100" doc:"Book membership changes applied in the same transaction"`
}

type noContentOutput struct{}

func registerOrganization(api *retryAPI, service *library.OrganizationService) {
	registerTaxonomy(api, service)
	registerCookings(api, service)
	registerRecipeOrganization(api, service)
	registerBooks(api, service)
	registerSavedViews(api, service)
}

func registerRecipeOrganization(api huma.API, service *library.OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "get-recipe-organization", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/recipes/{id}/organization", Summary: "Get recipe organization", Tags: []string{"Organization"}, Errors: []int{404, 409}}, func(ctx context.Context, input *idInput) (*etagOutput[RecipeOrganization], error) {
		value, err := service.GetOrganization(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "organization")
		}

		return &etagOutput[RecipeOrganization]{ETag: revisionETag(value.Revision), Body: fromOrganization(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "replace-recipe-organization", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite, viewerWrite()), Method: http.MethodPut, Path: "/api/v1/recipes/{id}/organization", Summary: "Replace recipe organization", Description: "Replaces tags, categories, personal state, and provenance, and applies any named book membership changes in the same transaction.", Tags: []string{"Organization"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *replaceInput[OrganizationInput]) (*etagOutput[RecipeOrganization], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "organization")
		if err != nil {
			return nil, err
		}

		value, err := service.ReplaceOrganization(ctx, input.ID, expected, toOrganization(input.ID, input.Body), input.Body.BookMembership)
		if err != nil {
			return nil, mapOrganizationError(err, "organization")
		}

		return &etagOutput[RecipeOrganization]{ETag: revisionETag(value.Revision), Body: fromOrganization(value)}, nil
	})
}

func parseRevisionPrecondition(value, noun string) (uint64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, problem(428, "precondition-required", "If-Match is required for changes to an existing "+noun)
	}

	if strings.HasPrefix(value, "W/") || len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return 0, problem(400, "invalid-if-match", "If-Match must contain one strong "+noun+" revision ETag")
	}

	revision, err := strconv.ParseUint(value[1:len(value)-1], 10, 64)
	if err != nil || revision == 0 {
		return 0, problem(400, "invalid-if-match", "If-Match must contain one strong "+noun+" revision ETag")
	}

	return revision, nil
}

func mapOrganizationError(err error, entity string) error {
	if mapped := commonProblem(err,
		problemRule{library.ErrInvalidOrganization, 422, "organization-invalid", "Those tags, books, or collections could not be applied as given"},
		problemRule{library.ErrBookIdentityInUse, 409, "book-identity-conflict", "A section or entry ID in this book is already used by another book. Use new IDs."},
		problemRule{library.ErrUnknownMember, 404, "recipe-not-found", "A book entry names a recipe this library does not hold"},
	); mapped != nil {
		return mapped
	}

	switch {
	case errors.Is(err, library.ErrNotFound):
		return problem(404, strings.ReplaceAll(entity, " ", "-")+"-not-found", "The requested "+entity+" does not exist")
	case errors.Is(err, library.ErrInvalidState):
		return problem(409, "organization-state-conflict", "The recipe is not active")
	case errors.Is(err, library.ErrNameInUse):
		return problem(409, strings.ReplaceAll(entity, " ", "-")+"-name-conflict", "That "+entity+" name is taken")
	case errors.Is(err, library.ErrConflict):
		return problem(409, strings.ReplaceAll(entity, " ", "-")+"-conflict", "The "+entity+" conflicts with retained library data")
	case errors.Is(err, library.ErrPreconditionFailed):
		if p, ok := errors.AsType[*library.PreconditionError](err); ok {
			return revisionProblem(strings.ReplaceAll(entity, " ", "-")+"-revision-conflict", fmt.Sprintf("The %s changed since it was loaded. Expected revision %d, current revision is %d", entity, p.Expected, p.Current), p.Expected, p.Current)
		}

		return problem(412, "revision-conflict", "The resource changed since it was loaded")
	default:
		return problem(500, "internal-error", "The request could not be completed")
	}
}

func toOrganization(recipeID string, input OrganizationInput) library.Organization {
	r := library.Organization{EntryID: library.EntryID(recipeID), FacetIDs: append([]string(nil), input.FacetIDs...), TagIDs: append([]string(nil), input.TagIDs...), State: input.UserState}
	for _, v := range input.Sources {
		r.Sources = append(r.Sources, library.RecipeSource{ID: v.ID, Kind: library.SourceKind(v.Kind), URL: v.URL, PublicationBookID: v.PublicationBookID, PageStart: v.PageStart, PageEnd: v.PageEnd, OriginalTitle: v.OriginalTitle, Attribution: v.Attribution, AccessedAt: v.AccessedAt})
	}

	return r
}

func fromOrganization(v library.Organization) RecipeOrganization {
	r := RecipeOrganization{LibraryEntryID: string(v.EntryID), Revision: v.Revision, FacetIDs: append([]string(nil), v.FacetIDs...), TagIDs: append([]string(nil), v.TagIDs...), UserState: v.State, UpdatedAt: v.UpdatedAt, Sources: []RecipeSource{}}
	for _, x := range v.Sources {
		r.Sources = append(r.Sources, RecipeSource{ID: x.ID, Kind: string(x.Kind), URL: x.URL, PublicationBookID: x.PublicationBookID, PageStart: x.PageStart, PageEnd: x.PageEnd, OriginalTitle: x.OriginalTitle, Attribution: x.Attribution, AccessedAt: x.AccessedAt})
	}

	return r
}
