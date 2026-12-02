package v1

import (
	"context"
	"net/http"
	"time"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/library"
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

// BookSourceRecipe identifies the source recipe for a book entry.
type BookSourceRecipe struct {
	LibraryEntryID string  `json:"library_entry_id" doc:"Identifier of the sourced entry in the local Savorum library"`
	Title          string  `json:"title"`
	PageStart      *uint64 `json:"page_start,omitempty"`
	PageEnd        *uint64 `json:"page_end,omitempty"`
	OriginalTitle  string  `json:"original_title,omitempty"`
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

// BookRevisionSummary provides a compact book revision representation.
type BookRevisionSummary struct {
	ActorID        string    `json:"actor_id,omitempty"`
	ActorName      string    `json:"actor_name,omitempty"`
	BookID         string    `json:"book_id"`
	Revision       uint64    `json:"revision" minimum:"1"`
	State          string    `json:"state" enum:"active,trash"`
	Cause          string    `json:"cause" enum:"api,manual_edit,restore,trash,recipe_lifecycle"`
	SourceRevision *uint64   `json:"source_revision,omitempty" minimum:"1"`
	CreatedAt      time.Time `json:"created_at"`
}

// BookSummary omits ordered entries and sections. PreviewEntryID scopes access
// to a recipe photograph used when the book has no cover.
type BookSummary struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind" enum:"personal,publication"`
	Title          string     `json:"title"`
	CoverAssetID   string     `json:"cover_asset_id,omitempty"`
	PreviewAssetID string     `json:"preview_asset_id,omitempty" doc:"A recipe photograph for a book without a cover"`
	PreviewEntryID string     `json:"preview_entry_id,omitempty" doc:"The accessible recipe that scopes the preview photograph"`
	Author         string     `json:"author,omitempty"`
	EntryCount     int        `json:"entry_count" minimum:"0"`
	ContainsEntry  bool       `json:"contains_entry,omitempty"`
	Revision       uint64     `json:"revision" minimum:"1"`
	UpdatedAt      time.Time  `json:"updated_at"`
	DeletedAt      *time.Time `json:"deleted_at,omitempty"`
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

type (
	createBookInput struct{ Body BookInput }
	bookPathInput   struct {
		ID string `path:"id"`
	}
)

type replaceBookInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match"`
	Body    BookInput
}
type preconditionedBookInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match"`
}
type bookRevisionPathInput struct {
	ID       string `path:"id"`
	Revision uint64 `path:"revision" minimum:"1"`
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
type bookOutput struct {
	Location string `header:"Location"`
	ETag     string `header:"ETag"`
	Body     Book
}
type (
	bookRevisionOutput  struct{ Body BookRevision }
	bookRevisionsOutput struct {
		Body struct {
			Items []BookRevisionSummary `json:"items"`
		}
	}
)

type booksOutput struct {
	Body struct {
		Items  []BookSummary `json:"items"`
		Total  int           `json:"total" minimum:"0"`
		Limit  int           `json:"limit"`
		Offset int           `json:"offset"`
	}
}
type listBooksInput struct {
	Limit   int    `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum number of books to return"`
	Offset  int    `query:"offset" default:"0" minimum:"0" doc:"Number of books to skip"`
	EntryID string `query:"entry_id" doc:"Report whether each book contains this library recipe entry"`
	State   string `query:"state" default:"active" enum:"active,trash" doc:"Book lifecycle state to list"`
}
type bookSourceRecipesOutput struct {
	Body struct {
		Items []BookSourceRecipe `json:"items"`
	}
}

func registerBooks(api huma.API, service OrganizationService) {
	registerBookCollection(api, service)
	registerBookLifecycle(api, service)
	registerBookHistory(api, service)
}

func registerBookCollection(api huma.API, service OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "create-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/books", Summary: "Create a book", Tags: []string{"Books"}, DefaultStatus: 201, Errors: []int{404, 409, 422}}, func(ctx context.Context, input *createBookInput) (*bookOutput, error) {
		value, err := retryCreate(ctx, api, "create-book", input, func(work context.Context) (library.Book, error) { return service.CreateBook(work, toBook(input.Body)) }, service.GetBook)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookOutput{Location: "/api/v1/books/" + value.ID, ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-books", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books", Summary: "List books", Tags: []string{"Books"}}, func(ctx context.Context, input *listBooksInput) (*booksOutput, error) {
		values, total, err := service.ListBooks(ctx, library.BookListOptions{Limit: input.Limit, Offset: input.Offset, EntryID: library.EntryID(input.EntryID), State: library.State(input.State)})
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		output := &booksOutput{}
		output.Body.Items = make([]BookSummary, len(values))

		output.Body.Total, output.Body.Limit, output.Body.Offset = total, input.Limit, input.Offset
		for i, value := range values {
			output.Body.Items[i] = BookSummary{
				ID: value.ID, Kind: string(value.Kind), Title: value.Title,
				CoverAssetID: value.CoverAssetID, PreviewAssetID: value.PreviewAssetID, PreviewEntryID: value.PreviewEntryID, Author: value.Author,
				EntryCount: value.EntryCount, ContainsEntry: value.ContainsEntry,
				Revision: value.Revision, UpdatedAt: value.UpdatedAt,
				DeletedAt: value.DeletedAt,
			}
		}

		return output, nil
	})
}

func registerBookLifecycle(api huma.API, service OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "get-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books/{id}", Summary: "Get a book", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *bookPathInput) (*bookOutput, error) {
		value, err := service.GetBook(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookOutput{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-trashed-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/trash/books/{id}", Summary: "Get a trashed book", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *bookPathInput) (*bookOutput, error) {
		value, err := service.GetTrashedBook(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookOutput{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "list-book-sourced-recipes", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead), Method: http.MethodGet, Path: "/api/v1/books/{id}/sourced-recipes", Summary: "List sourced recipes", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *bookPathInput) (*bookSourceRecipesOutput, error) {
		values, err := service.ListBookSourceRecipes(ctx, input.ID)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		output := &bookSourceRecipesOutput{}

		output.Body.Items = make([]BookSourceRecipe, len(values))
		for index, value := range values {
			output.Body.Items[index] = fromBookSourceRecipe(value)
		}

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "replace-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPut, Path: "/api/v1/books/{id}", Summary: "Replace a book", Tags: []string{"Books"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *replaceBookInput) (*bookOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		value, err := service.ReplaceBook(ctx, input.ID, expected, toBook(input.Body))
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookOutput{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "trash-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodDelete, Path: "/api/v1/books/{id}", Summary: "Move a book to trash", Tags: []string{"Books"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 428}}, func(ctx context.Context, input *preconditionedBookInput) (*noContentOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		if err := service.DeleteBook(ctx, input.ID, expected); err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &noContentOutput{}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "restore-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/books/{id}/restore", Summary: "Restore a book from trash", Tags: []string{"Books"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *preconditionedBookInput) (*bookOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		value, err := service.RestoreBook(ctx, input.ID, expected)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookOutput{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "delete-trashed-book", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodDelete, Path: "/api/v1/trash/books/{id}", Summary: "Delete a trashed book", Description: "Permanently deletes the book and its retained revisions. Cover assets remain until reference-aware garbage collection proves that no retained object uses them.", Tags: []string{"Books"}, DefaultStatus: 204, Errors: []int{400, 404, 409, 412, 428}}, func(ctx context.Context, input *preconditionedBookInput) (*noContentOutput, error) {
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

func registerBookHistory(api huma.API, service OrganizationService) {
	huma.Register(api, huma.Operation{OperationID: "list-book-revisions", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books/{id}/revisions", Summary: "List book revisions", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *listBookRevisionsInput) (*bookRevisionsOutput, error) {
		values, err := service.ListBookRevisions(ctx, input.ID, library.RevisionListOptions{Limit: input.Limit, Offset: input.Offset})
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		output := &bookRevisionsOutput{}

		output.Body.Items = make([]BookRevisionSummary, len(values))
		for index, value := range values {
			output.Body.Items[index] = fromBookRevisionSummary(value)
		}

		return output, nil
	})
	huma.Register(api, huma.Operation{OperationID: "get-book-revision", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryRead), Method: http.MethodGet, Path: "/api/v1/books/{id}/revisions/{revision}", Summary: "Get a book revision", Tags: []string{"Books"}, Errors: []int{404}}, func(ctx context.Context, input *bookRevisionPathInput) (*bookRevisionOutput, error) {
		value, err := service.GetBookRevision(ctx, input.ID, input.Revision)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookRevisionOutput{Body: fromBookRevision(value)}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "restore-book-revision", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeLibraryWrite), Method: http.MethodPost, Path: "/api/v1/books/{id}/revisions/{revision}/restore", Summary: "Restore a book revision", Tags: []string{"Books"}, Errors: []int{400, 404, 409, 412, 422, 428}}, func(ctx context.Context, input *restoreBookRevisionInput) (*bookOutput, error) {
		expected, err := parseRevisionPrecondition(input.IfMatch, "book")
		if err != nil {
			return nil, err
		}

		value, err := service.RestoreBookRevision(ctx, input.ID, input.Revision, expected)
		if err != nil {
			return nil, mapOrganizationError(err, "book")
		}

		return &bookOutput{ETag: revisionETag(value.Revision), Body: fromBook(value)}, nil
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

func fromBookRevisionSummary(v library.BookRevisionSummary) BookRevisionSummary {
	return BookRevisionSummary{BookID: v.BookID, Revision: v.Revision, State: string(v.State), Cause: string(v.Cause), SourceRevision: v.SourceRevision, CreatedAt: v.CreatedAt, ActorID: v.ActorID, ActorName: v.ActorName}
}

func fromBookSourceRecipe(v library.BookSourceRecipe) BookSourceRecipe {
	return BookSourceRecipe{LibraryEntryID: string(v.EntryID), Title: v.Title, PageStart: v.PageStart, PageEnd: v.PageEnd, OriginalTitle: v.OriginalTitle}
}
