package v1

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/library"
)

// CookingRecord is one remembered occasion on which a recipe was cooked.
type CookingRecord struct {
	CookedTime string    `json:"cooked_time,omitempty"`
	ID         string    `json:"id"`
	SessionID  *string   `json:"session_id,omitempty"`
	CookedOn   string    `json:"cooked_on" format:"date"`
	Note       string    `json:"note,omitempty" maxLength:"10000"`
	Scale      *string   `json:"scale,omitempty" pattern:"^([1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128" doc:"Batch actually made, as a factor of the recipe as written"`
	CreatedAt  time.Time `json:"created_at"`
}

// CookingInput supplies a recorded cooking event.
type CookingInput struct {
	CookedTime string  `json:"cooked_time,omitempty" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"Optional local clock time; omitted for day-only history"`
	CookedOn   string  `json:"cooked_on,omitempty" format:"date" doc:"Defaults to today"`
	Note       string  `json:"note,omitempty" maxLength:"10000"`
	Scale      *string `json:"scale,omitempty" pattern:"^([1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" maxLength:"128"`
	SessionID  *string `json:"session_id,omitempty" pattern:"^[A-Za-z0-9._:-]{1,128}$" maxLength:"128" doc:"Cooking session key used to make retries idempotent"`
}

// CookingHistory reports actual records plus any provenance-bearing imported
// baseline. An imported aggregate never authors a last_cooked date.
type CookingHistory struct {
	LibraryEntryID    string                              `json:"library_entry_id"`
	TimesCooked       uint64                              `json:"times_cooked" minimum:"0"`
	ImportedBaselines []library.ImportedCookCountBaseline `json:"imported_baselines,omitempty"`
	LastCooked        *string                             `json:"last_cooked,omitempty" format:"date"`
	Items             []CookingRecord                     `json:"items"`
}

type listCookingsInput struct {
	ID     string `path:"id"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum number of cookings to return"`
	Offset int    `query:"offset" default:"0" minimum:"0" doc:"Number of cookings to skip"`
}
type recordCookingInput struct {
	ID   string `path:"id"`
	Body CookingInput
}
type cookingPathInput struct {
	ID        string `path:"id"`
	CookingID string `path:"cooking_id"`
}
type replaceCookingInput struct {
	ID        string `path:"id"`
	CookingID string `path:"cooking_id"`
	Body      CookingInput
}
type cookingOutput struct {
	Location string `header:"Location"`
	Body     CookingRecord
}
type cookingHistoryOutput struct{ Body CookingHistory }

// Cookings carry no revision ETag; entries are added, replaced, or deleted individually.
func registerCookings(api huma.API, service OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "list-recipe-cookings", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead), Method: http.MethodGet, Path: "/api/v1/recipes/{id}/cookings", Summary: "List cookings", Description: "Returns the remembered cookings, most recent first, with the count and most recent date derived from them.", Tags: []string{"Cooking history"}, Errors: []int{404}}, func(ctx context.Context, input *listCookingsInput) (*cookingHistoryOutput, error) {
		history, err := service.ListCookings(ctx, input.ID, library.CookingListOptions{Limit: input.Limit, Offset: input.Offset})
		if err != nil {
			return nil, mapOrganizationError(err, "recipe")
		}

		return &cookingHistoryOutput{Body: fromCookingHistory(history)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "create-recipe-cooking", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite, viewerWrite()), Method: http.MethodPost, Path: "/api/v1/recipes/{id}/cookings", Summary: "Record a cooking", Tags: []string{"Cooking history"}, DefaultStatus: 201, Errors: []int{404, 409, 422}}, func(ctx context.Context, input *recordCookingInput) (*cookingOutput, error) {
		record, err := retryCreate(ctx, api, "create-recipe-cooking", input, func(work context.Context) (library.CookingRecord, error) {
			return service.RecordCooking(work, input.ID, toCooking(input.Body))
		}, func(work context.Context, id string) (library.CookingRecord, error) {
			configured, ok := api.(*retryAPI)
			if !ok {
				return library.CookingRecord{}, library.ErrNotFound
			}

			if reader := configured.cooking; reader != nil {
				return reader.GetCooking(work, input.ID, id)
			}

			return library.CookingRecord{}, library.ErrNotFound
		})
		if err != nil {
			return nil, mapCookingError(err, "recipe")
		}

		return &cookingOutput{Location: "/api/v1/recipes/" + input.ID + "/cookings/" + record.ID, Body: fromCooking(record)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "replace-recipe-cooking", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite, viewerWrite()), Method: http.MethodPut, Path: "/api/v1/recipes/{id}/cookings/{cooking_id}", Summary: "Replace a cooking", Tags: []string{"Cooking history"}, Errors: []int{404, 422}}, func(ctx context.Context, input *replaceCookingInput) (*cookingOutput, error) {
		record, err := service.ReplaceCooking(ctx, input.ID, input.CookingID, toCooking(input.Body))
		if err != nil {
			return nil, mapCookingError(err, "cooking")
		}

		return &cookingOutput{Location: "/api/v1/recipes/" + input.ID + "/cookings/" + record.ID, Body: fromCooking(record)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "delete-recipe-cooking", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesWrite, viewerWrite()), Method: http.MethodDelete, Path: "/api/v1/recipes/{id}/cookings/{cooking_id}", Summary: "Delete a cooking", Tags: []string{"Cooking history"}, DefaultStatus: 204, Errors: []int{404}}, func(ctx context.Context, input *cookingPathInput) (*noContentOutput, error) {
		if err := service.DeleteCooking(ctx, input.ID, input.CookingID); err != nil {
			return nil, mapOrganizationError(err, "cooking")
		}

		return &noContentOutput{}, nil
	})
}

func mapCookingError(err error, entity string) error {
	if _, ok := errors.AsType[huma.StatusError](err); ok {
		return err
	}

	if exhausted := storageProblem(err); exhausted != nil {
		return exhausted
	}

	if errors.Is(err, library.ErrInvalidOrganization) {
		return problem(422, "cooking-invalid", "A cooking needs a real calendar date, and a batch size greater than zero")
	}

	return mapOrganizationError(err, entity)
}

func toCooking(v CookingInput) library.CookingRecord {
	return library.CookingRecord{CookedOn: library.Date(v.CookedOn), CookedTime: v.CookedTime, Note: v.Note, Scale: toRational(v.Scale), SessionID: v.SessionID}
}

func fromCooking(v library.CookingRecord) CookingRecord {
	return CookingRecord{ID: v.ID, SessionID: v.SessionID, CookedOn: v.CookedOn.String(), CookedTime: v.CookedTime, Note: v.Note, Scale: fromRational(v.Scale), CreatedAt: v.CreatedAt}
}

func fromCookingHistory(v library.CookingHistory) CookingHistory {
	result := CookingHistory{LibraryEntryID: string(v.EntryID), TimesCooked: v.TimesCooked, ImportedBaselines: v.ImportedBaselines, Items: []CookingRecord{}}
	if v.LastCooked != nil {
		value := v.LastCooked.String()
		result.LastCooked = &value
	}

	for _, record := range v.Records {
		result.Items = append(result.Items, fromCooking(record))
	}

	return result
}
