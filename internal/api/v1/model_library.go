package v1

import (
	"time"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
)

// StepAmount locates one explicit scalable mass or volume measure inside step
// prose. Start and End are Unicode code point offsets into Step.Text.
type StepAmount struct {
	Start         int      `json:"start" minimum:"0"`
	End           int      `json:"end" minimum:"1"`
	Quantity      Quantity `json:"quantity"`
	IngredientRef string   `json:"ingredient_ref,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
}

// LibraryEntry is the API representation of a stored recipe.
type LibraryEntry struct {
	ID     string         `json:"id" doc:"Identifier of this entry in the local Savorum library"`
	Recipe RecipeDocument `json:"recipe"`
	// TimeSummary applies Savorum's presentation policy to the authored coarse
	// clock and any named phases. It is reported so every client answers "how
	// much work" and "how long until we eat" the same way.
	TimeSummary TimeSummary `json:"time_summary"`
	// StepAmounts locates explicit scalable mass and volume measures inside
	// step prose, keyed by step ID. Offsets are Unicode code points.
	StepAmounts map[string][]StepAmount `json:"step_amounts,omitempty" readOnly:"true" doc:"Explicit scalable mass and volume spans inside step prose, keyed by step ID"`
	// StepIngredients conservatively links steps without authored
	// ingredient_uses to unambiguously named ingredients, keyed by step ID.
	StepIngredients map[string][]string `json:"step_ingredients,omitempty" readOnly:"true" doc:"Derived ingredient references for steps without authored ingredient_uses, keyed by step ID"`
	Revision        uint64              `json:"revision" minimum:"1"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
	DeletedAt       *time.Time          `json:"deleted_at,omitempty"`
}

// AssetReference identifies an asset referenced by an API resource.
type AssetReference struct {
	AssetID      string `json:"asset_id" pattern:"^sha256:[a-f0-9]{64}$"`
	LocalAssetID string `json:"local_asset_id"`
	MediaType    string `json:"media_type"`
	Alt          string `json:"alt,omitempty"`
	Caption      string `json:"caption,omitempty"`
	URL          string `json:"url,omitempty" doc:"Immutable asset URL"`
}

// LibraryBookSummary summarizes a book containing a recipe.
type LibraryBookSummary struct {
	ID    string `json:"id"`
	Kind  string `json:"kind" enum:"personal,publication"`
	Title string `json:"title"`
}

// TagSummary summarizes a tag assigned to a recipe.
type TagSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// FacetSummary identifies a library category assigned to a recipe.
type FacetSummary struct {
	ID    string `json:"id"`
	Kind  string `json:"kind" enum:"course,cuisine,method,dietary"`
	Value string `json:"value"`
}

// RecipeSummary provides a compact recipe representation.
type RecipeSummary struct {
	ID           string               `json:"id" doc:"Identifier of this entry in the local Savorum library"`
	RecipeID     string               `json:"recipe_id" doc:"Portable recipe document identifier"`
	Title        string               `json:"title"`
	Description  string               `json:"description,omitempty"`
	Authors      []string             `json:"authors"`
	ActiveTime   string               `json:"active_time,omitempty" doc:"Derived time this recipe needs the cook"`
	TotalTime    string               `json:"total_time,omitempty" doc:"Derived time from starting to being able to eat"`
	Revision     uint64               `json:"revision" minimum:"1"`
	CreatedAt    time.Time            `json:"created_at"`
	UpdatedAt    time.Time            `json:"updated_at"`
	DeletedAt    *time.Time           `json:"deleted_at,omitempty"`
	PrimaryImage *AssetReference      `json:"primary_image,omitempty"`
	Tags         []TagSummary         `json:"tags"`
	Facets       []FacetSummary       `json:"facets,omitempty" doc:"Library categories assigned to this recipe"`
	Books        []LibraryBookSummary `json:"books" doc:"Books this recipe was deliberately placed in"`
	SourceBooks  []LibraryBookSummary `json:"source_books" doc:"Publication books this recipe was taken from"`
	Favorite     bool                 `json:"favorite"`
	TimesCooked  uint64               `json:"times_cooked" minimum:"0" doc:"Imported baseline plus this reader's cooking records"`
	LastCooked   *string              `json:"last_cooked,omitempty" format:"date" doc:"Most recent cooking record"`
	Language     string               `json:"language,omitempty" doc:"The recipe's primary language as a BCP 47 tag"`
	Translations []SummaryRendition   `json:"translations,omitempty" doc:"Other renditions of a result grouped by translation; present only when grouping was requested"`
}

// SummaryRendition is another rendition of a grouped search result.
type SummaryRendition struct {
	ID       string `json:"id" doc:"Library entry identifier"`
	Title    string `json:"title"`
	Language string `json:"language" doc:"The rendition's primary language as a BCP 47 tag"`
	Matched  bool   `json:"matched" doc:"The rendition also matched the search; false when the request had no search"`
}

// RecipeReference names one library entry for pickers that do not need its summary.
type RecipeReference struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Revision uint64 `json:"revision" minimum:"1"`
}

// RecipeRevision represents a historical recipe revision.
type RecipeRevision struct {
	ActorID        string         `json:"actor_id,omitempty"`
	ActorName      string         `json:"actor_name,omitempty"`
	LibraryEntryID string         `json:"library_entry_id" doc:"Identifier of the owning entry in the local Savorum library"`
	Revision       uint64         `json:"revision" minimum:"1"`
	Recipe         RecipeDocument `json:"recipe"`
	State          string         `json:"state" enum:"active,trash"`
	Cause          string         `json:"cause" enum:"api,manual_edit,import,restore,trash"`
	SourceRevision *uint64        `json:"source_revision,omitempty" minimum:"1"`
	CreatedAt      time.Time      `json:"created_at"`
}

// RecipeRevisionSummary provides a compact historical revision representation.
type RecipeRevisionSummary struct {
	ActorID        string    `json:"actor_id,omitempty"`
	ActorName      string    `json:"actor_name,omitempty"`
	LibraryEntryID string    `json:"library_entry_id"`
	Revision       uint64    `json:"revision" minimum:"1"`
	State          string    `json:"state" enum:"active,trash"`
	Cause          string    `json:"cause" enum:"api,manual_edit,import,restore,trash"`
	SourceRevision *uint64   `json:"source_revision,omitempty" minimum:"1"`
	CreatedAt      time.Time `json:"created_at"`
	// Changes names the parts of the recipe this revision altered against the
	// one before it. It is absent where the document did not change and where
	// there is no earlier revision.
	Changes []string `json:"changes,omitempty" enum:"title,description,yield,times,ingredients,instructions,notes,variants,equipment,photos,source,labels,language,translations,other"`
}

func fromLibrary(entry library.Entry) LibraryEntry {
	times := recipe.SummarizeTimes(entry.Recipe)

	return LibraryEntry{
		ID: string(entry.ID), Recipe: fromDomain(entry.Recipe),
		TimeSummary: TimeSummary{
			Prep: fromDomainDuration(times.Prep), Cook: fromDomainDuration(times.Cook), Active: fromDomainDuration(times.Active),
			Elapsed: fromDomainDuration(times.Elapsed), WrittenTotal: fromDomainDuration(times.WrittenTotal),
		},
		StepAmounts:     fromDomainStepAmounts(ingredientparser.ExtractStepAmounts(entry.Recipe)),
		StepIngredients: ingredientparser.ExtractStepIngredients(entry.Recipe),
		Revision:        entry.Revision,
		CreatedAt:       entry.CreatedAt, UpdatedAt: entry.UpdatedAt,
		DeletedAt: entry.DeletedAt,
	}
}

func fromDomainStepAmounts(extracted map[string][]ingredientparser.StepAmount) map[string][]StepAmount {
	if len(extracted) == 0 {
		return nil
	}

	result := make(map[string][]StepAmount, len(extracted))
	for stepID, spans := range extracted {
		out := make([]StepAmount, 0, len(spans))
		for _, span := range spans {
			converted := fromDomainQuantity(&span.Quantity)
			if converted == nil {
				continue
			}

			out = append(out, StepAmount{
				Start:         span.Start,
				End:           span.End,
				Quantity:      *converted,
				IngredientRef: span.IngredientRef,
			})
		}

		if len(out) > 0 {
			result[stepID] = out
		}
	}

	if len(result) == 0 {
		return nil
	}

	return result
}

func fromSummary(summary library.Summary) RecipeSummary {
	result := RecipeSummary{
		ID: string(summary.ID), RecipeID: string(summary.RecipeID), Title: summary.Title,
		Description: summary.Description, Authors: append([]string(nil), summary.Authors...),
		ActiveTime: summary.ActiveTime, TotalTime: summary.TotalTime,
		Revision: summary.Revision, CreatedAt: summary.CreatedAt,
		UpdatedAt: summary.UpdatedAt, DeletedAt: summary.DeletedAt,
		Tags: []TagSummary{}, Books: []LibraryBookSummary{}, SourceBooks: []LibraryBookSummary{},
		Favorite: summary.Favorite, TimesCooked: summary.TimesCooked, Language: summary.Language,
	}
	for _, rendition := range summary.Translations {
		result.Translations = append(result.Translations, SummaryRendition{
			ID: string(rendition.ID), Title: rendition.Title, Language: rendition.Language, Matched: rendition.Matched,
		})
	}

	if summary.LastCooked != nil {
		value := summary.LastCooked.String()
		result.LastCooked = &value
	}

	for _, tag := range summary.Tags {
		result.Tags = append(result.Tags, TagSummary{ID: tag.ID, Name: tag.Name, Color: tag.Color})
	}

	for _, facet := range summary.Facets {
		result.Facets = append(result.Facets, FacetSummary{ID: facet.ID, Kind: string(facet.Kind), Value: facet.Value})
	}

	for _, book := range summary.Books {
		result.Books = append(result.Books, LibraryBookSummary{ID: book.ID, Kind: string(book.Kind), Title: book.Title})
	}

	for _, book := range summary.SourceBooks {
		result.SourceBooks = append(result.SourceBooks, LibraryBookSummary{ID: book.ID, Kind: string(book.Kind), Title: book.Title})
	}

	if summary.PrimaryImage != nil {
		result.PrimaryImage = &AssetReference{
			AssetID: summary.PrimaryImage.ID, LocalAssetID: summary.PrimaryImage.LocalAssetID,
			MediaType: summary.PrimaryImage.MediaType, Alt: summary.PrimaryImage.Alt,
			Caption: summary.PrimaryImage.Caption,
		}
		if summary.PrimaryImage.Available {
			result.PrimaryImage.URL = "/api/v1/recipes/" + string(summary.ID) + "/assets/" + summary.PrimaryImage.ID
		}
	}

	return result
}

func fromRevision(revision library.Revision) RecipeRevision {
	return RecipeRevision{
		LibraryEntryID: string(revision.EntryID), Revision: revision.Number, Recipe: fromDomain(revision.Recipe),
		State: string(revision.State), Cause: string(revision.Cause),
		SourceRevision: revision.SourceRevision, CreatedAt: revision.CreatedAt, ActorID: revision.ActorID, ActorName: revision.ActorName,
	}
}

func fromRevisionSummary(revision library.RevisionSummary) RecipeRevisionSummary {
	return RecipeRevisionSummary{
		LibraryEntryID: string(revision.EntryID), Revision: revision.Number,
		State: string(revision.State), Cause: string(revision.Cause),
		SourceRevision: revision.SourceRevision, CreatedAt: revision.CreatedAt, ActorID: revision.ActorID, ActorName: revision.ActorName,
		Changes: revision.Changes,
	}
}
