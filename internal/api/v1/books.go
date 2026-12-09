package v1

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/routecatalog"
)

// BookSection is one ordered section of a book.
type BookSection struct {
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	Position int    `json:"position"`
}

// BookEntry is a recipe entry in a book.
type BookEntry struct {
	ID             string `json:"id,omitempty"`
	SectionID      string `json:"section_id,omitempty"`
	LibraryEntryID string `json:"library_entry_id" doc:"Identifier of the member entry in the local Savorum library"`
	Position       int    `json:"position"`
	Note           string `json:"note,omitempty"`
	RecipeState    string `json:"recipe_state" enum:"active,trash" readOnly:"true" doc:"Derived recipe state. Omit this field from book write entries."`
}

// BookEntryInput supplies a recipe entry for a book.
type BookEntryInput struct {
	ID             string `json:"id,omitempty"`
	SectionID      string `json:"section_id,omitempty"`
	LibraryEntryID string `json:"library_entry_id" doc:"Identifier of the member entry in the local Savorum library"`
	Position       int    `json:"position"`
	Note           string `json:"note,omitempty"`
}

// Book includes ordered entries and sections; collection responses use BookSummary.
type Book struct {
	ID              string        `json:"id"`
	Kind            string        `json:"kind" enum:"personal,publication"`
	Title           string        `json:"title"`
	Subtitle        string        `json:"subtitle,omitempty"`
	Description     string        `json:"description,omitempty"`
	CoverAssetID    string        `json:"cover_asset_id,omitempty"`
	Author          string        `json:"author,omitempty"`
	Editor          string        `json:"editor,omitempty"`
	Edition         string        `json:"edition,omitempty"`
	ISBN            string        `json:"isbn,omitempty"`
	Publisher       string        `json:"publisher,omitempty"`
	PublicationDate string        `json:"publication_date,omitempty"`
	Sections        []BookSection `json:"sections"`
	Entries         []BookEntry   `json:"entries"`
	Revision        uint64        `json:"revision"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
	DeletedAt       *time.Time    `json:"deleted_at,omitempty"`
	PreviewAssetID  string        `json:"preview_asset_id,omitempty" readOnly:"true"`
	PreviewEntryID  string        `json:"preview_entry_id,omitempty" readOnly:"true"`
}

// BookRevision represents a historical recipe-book revision.
type BookRevision struct {
	ActorID        string    `json:"actor_id,omitempty"`
	ActorName      string    `json:"actor_name,omitempty"`
	Book           Book      `json:"book"`
	State          string    `json:"state" enum:"active,trash"`
	Cause          string    `json:"cause" enum:"api,manual_edit,restore,trash,recipe_lifecycle"`
	SourceRevision *uint64   `json:"source_revision,omitempty" minimum:"1"`
	CreatedAt      time.Time `json:"created_at"`
}

// BookInput supplies a recipe book to create or replace.
type BookInput struct {
	Kind            string           `json:"kind" enum:"personal,publication"`
	Title           string           `json:"title" minLength:"1" maxLength:"1000"`
	Subtitle        string           `json:"subtitle,omitempty"`
	Description     string           `json:"description,omitempty"`
	CoverAssetID    string           `json:"cover_asset_id,omitempty"`
	Author          string           `json:"author,omitempty"`
	Editor          string           `json:"editor,omitempty"`
	Edition         string           `json:"edition,omitempty"`
	ISBN            string           `json:"isbn,omitempty"`
	Publisher       string           `json:"publisher,omitempty"`
	PublicationDate string           `json:"publication_date,omitempty"`
	Sections        []BookSection    `json:"sections" maxItems:"100"`
	Entries         []BookEntryInput `json:"entries" maxItems:"1000"`
}

type restoreBookRevisionInput struct {
	ID       string `path:"id"`
	Revision uint64 `path:"revision" minimum:"1"`
	IfMatch  string `header:"If-Match"`
}
type listBookRevisionsInput struct {
	ID     string `path:"id"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset int    `query:"offset" default:"0" minimum:"0"`
}
type (
	bookRevisionsOutput itemsEnvelope[library.BookRevisionSummary]
)

type booksOutput struct {
	Body struct {
		Items  []library.BookListItem `json:"items"`
		Total  int                    `json:"total" minimum:"0"`
		Limit  int                    `json:"limit"`
		Offset int                    `json:"offset"`
	}
}
type bookSourceRecipesOutput itemsEnvelope[library.BookSourceRecipe]

func registerBooks(api *retryAPI, service *library.OrganizationService) {
	registerBookCollection(api, service)
	registerBookLifecycle(api, service)
	registerBookHistory(api, service)
}

func registerBookCollection(api *retryAPI, service *library.OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "create-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/books", Summary: "Create a book", Tags: []string{"Books"}, DefaultStatus: 201, Errors: []int{404, 409, 422}}, func(ctx context.Context, input *bodyEnvelope[BookInput]) (*locatedOutput[Book], error) {
		value, err := retryCreate(ctx, api, "create-book", "", input, func(work context.Context) (library.Book, error) { return service.CreateBook(work, toBook(input.Body)) }, service.GetBook)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &locatedOutput[Book]{Location: "/api/v1/books/" + value.ID, ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-books", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books", Summary: "List books", Tags: []string{"Books"}}, func(ctx context.Context, input *library.BookListOptions) (*booksOutput, error) {
		values, total, err := service.ListBooks(ctx, *input)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		output := &booksOutput{}
		output.Body.Items = listItems(values)

		output.Body.Total, output.Body.Limit, output.Body.Offset = total, input.Limit, input.Offset

		return output, nil
	})
}

func registerBookLifecycle(api huma.API, service *library.OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "get-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books/{id}", Summary: "Get a book", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *idInput) (*locatedOutput[Book], error) {
		value, err := service.GetBook(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &locatedOutput[Book]{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-trashed-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/trash/books/{id}", Summary: "Get a trashed book", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *idInput) (*locatedOutput[Book], error) {
		value, err := service.GetTrashedBook(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &locatedOutput[Book]{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-book-sourced-recipes", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead), Method: http.MethodGet, Path: "/api/v1/books/{id}/sourced-recipes", Summary: "List sourced recipes", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *idInput) (*bookSourceRecipesOutput, error) {
		values, err := service.ListBookSourceRecipes(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		output := &bookSourceRecipesOutput{}

		output.Body.Items = listItems(values)

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "replace-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPut, Path: "/api/v1/books/{id}", Summary: "Replace a book", Tags: []string{"Books"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *replaceInput[BookInput]) (*locatedOutput[Book], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		value, err := service.ReplaceBook(ctx, input.ID, expected, toBook(input.Body))
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &locatedOutput[Book]{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "trash-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodDelete, Path: "/api/v1/books/{id}", Summary: "Move a book to trash", Tags: []string{"Books"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 428}}, func(ctx context.Context, input *revisionInputByID) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		if err := service.DeleteBook(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &noContentOutput{}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "restore-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/books/{id}/restore", Summary: "Restore a book from trash", Tags: []string{"Books"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *revisionInputByID) (*locatedOutput[Book], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		value, err := service.RestoreBook(ctx, input.ID, expected)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &locatedOutput[Book]{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "delete-trashed-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodDelete, Path: "/api/v1/trash/books/{id}", Summary: "Delete a trashed book", Description: "Permanently deletes the book and its retained revisions. Cover assets remain until reference-aware garbage collection proves that no retained object uses them.", Tags: []string{"Books"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 428}}, func(ctx context.Context, input *revisionInputByID) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		if err := service.PurgeBook(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &noContentOutput{}, nil
	})
}

func registerBookHistory(api huma.API, service *library.OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "list-book-revisions", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books/{id}/revisions", Summary: "List book revisions", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *listBookRevisionsInput) (*bookRevisionsOutput, error) {
		values, err := service.ListBookRevisions(ctx, input.ID, library.RevisionListOptions{Limit: input.Limit, Offset: input.Offset})
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		output := &bookRevisionsOutput{}

		output.Body.Items = listItems(values)

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-book-revision", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books/{id}/revisions/{revision}", Summary: "Get a book revision", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *revisionPathInput) (*bodyEnvelope[BookRevision], error) {
		value, err := service.GetBookRevision(ctx, input.ID, input.Revision)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bodyEnvelope[BookRevision]{Body: fromBookRevision(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "restore-book-revision", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/books/{id}/revisions/{revision}/restore", Summary: "Restore a book revision", Tags: []string{"Books"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *restoreBookRevisionInput) (*locatedOutput[Book], error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		value, err := service.RestoreBookRevision(ctx, input.ID, input.Revision, expected)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &locatedOutput[Book]{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
}

func toBook(v BookInput) library.Book {
	r := library.Book{Kind: library.BookKind(v.Kind), Title: v.Title, Subtitle: v.Subtitle, Description: v.Description, CoverAssetID: v.CoverAssetID, Author: v.Author, Editor: v.Editor, Edition: v.Edition, ISBN: v.ISBN, Publisher: v.Publisher, PublicationDate: v.PublicationDate}
	for _, x := range v.Sections {
		r.Sections = append(r.Sections, library.BookSection{ID: x.ID, Title: x.Title, Position: x.Position})
	}

	for _, x := range v.Entries {
		r.Entries = append(r.Entries, library.BookEntry{ID: x.ID, SectionID: x.SectionID, EntryID: library.EntryID(x.LibraryEntryID), Position: x.Position, Note: x.Note})
	}

	return r
}

func fromBook(v library.Book) Book {
	r := Book{
		ID: v.ID, Kind: string(v.Kind), Title: v.Title, Subtitle: v.Subtitle,
		Description: v.Description, CoverAssetID: v.CoverAssetID,
		PreviewAssetID: v.PreviewAssetID, PreviewEntryID: v.PreviewEntryID,
		Author: v.Author, Editor: v.Editor, Edition: v.Edition, ISBN: v.ISBN,
		Publisher: v.Publisher, PublicationDate: v.PublicationDate,
		Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, DeletedAt: v.DeletedAt,
		Sections: []BookSection{}, Entries: []BookEntry{},
	}
	for _, x := range v.Sections {
		r.Sections = append(r.Sections, BookSection{ID: x.ID, Title: x.Title, Position: x.Position})
	}

	for _, x := range v.Entries {
		r.Entries = append(r.Entries, BookEntry{ID: x.ID, SectionID: x.SectionID, LibraryEntryID: string(x.EntryID), Position: x.Position, Note: x.Note, RecipeState: string(x.State)})
	}

	return r
}

func fromBookRevision(v library.BookRevision) BookRevision {
	return BookRevision{Book: fromBook(v.Book), State: string(v.State), Cause: string(v.Cause), SourceRevision: v.SourceRevision, CreatedAt: v.CreatedAt, ActorID: v.ActorID, ActorName: v.ActorName}
}
