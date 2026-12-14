package v1

import (
	"time"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
)

// LibraryEntry is the API representation of a stored recipe.
type LibraryEntry struct {
	ID                   string                                        `json:"id" doc:"Identifier of this entry in the local Savorum library"`
	Recipe               RecipeDocument                                `json:"recipe"`
	TimeSummary          recipe.TimeSummary                            `json:"time_summary"`
	StepAmounts          map[string][]ingredientparser.StepAmount      `json:"step_amounts,omitempty" readOnly:"true" doc:"Explicit scalable mass and volume spans inside step prose, keyed by step ID"`
	StepAmountsAsWritten map[string][]ingredientparser.StepAmountRange `json:"step_amounts_as_written,omitempty" readOnly:"true" doc:"Recognized unresolved measures left as written, by step ID. Each half-open range counts Unicode code points in the source text. Detection is not exhaustive."`
	StepIngredients      map[string][]string                           `json:"step_ingredients,omitempty" readOnly:"true" doc:"Derived ingredient references for steps without authored ingredient_uses, keyed by step ID"`
	Revision             uint64                                        `json:"revision" minimum:"1"`
	CreatedAt            time.Time                                     `json:"created_at"`
	UpdatedAt            time.Time                                     `json:"updated_at"`
	DeletedAt            *time.Time                                    `json:"deleted_at,omitempty"`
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
	ID           string                     `json:"id" doc:"Identifier of this entry in the local Savorum library"`
	RecipeID     string                     `json:"recipe_id" doc:"Portable recipe document identifier"`
	Title        string                     `json:"title"`
	Description  string                     `json:"description,omitempty"`
	Authors      []string                   `json:"authors"`
	ActiveTime   string                     `json:"active_time,omitempty" doc:"Derived time this recipe needs the cook"`
	TotalTime    string                     `json:"total_time,omitempty" doc:"Derived time from starting to being able to eat"`
	Revision     uint64                     `json:"revision" minimum:"1"`
	CreatedAt    time.Time                  `json:"created_at"`
	UpdatedAt    time.Time                  `json:"updated_at"`
	DeletedAt    *time.Time                 `json:"deleted_at,omitempty"`
	PrimaryImage *AssetReference            `json:"primary_image,omitempty"`
	Tags         []TagSummary               `json:"tags"`
	Facets       []FacetSummary             `json:"facets,omitempty" doc:"Library categories assigned to this recipe"`
	Books        []library.BookSummary      `json:"books" doc:"Books this recipe was deliberately placed in"`
	SourceBooks  []library.BookSummary      `json:"source_books" doc:"Publication books this recipe was taken from"`
	Favorite     bool                       `json:"favorite"`
	TimesCooked  uint64                     `json:"times_cooked" minimum:"0" doc:"Imported baseline plus this reader's cooking records"`
	LastCooked   *string                    `json:"last_cooked,omitempty" format:"date" doc:"Most recent cooking record"`
	Language     string                     `json:"language,omitempty" doc:"The recipe's primary language as a BCP 47 tag"`
	Translations []library.SummaryRendition `json:"translations,omitempty" doc:"Other renditions of a result grouped by translation; present only when grouping was requested"`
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

func fromLibrary(entry library.Entry) LibraryEntry {
	return presentEntry(entry, ingredientparser.AnalyzeStepAmounts(entry.Recipe))
}

func presentEntry(entry library.Entry, measures ingredientparser.StepMeasurements) LibraryEntry {
	return LibraryEntry{
		ID: string(entry.ID), Recipe: fromDomain(entry.Recipe),
		TimeSummary:          recipe.SummarizeTimes(entry.Recipe),
		StepAmounts:          measures.Scalable,
		StepAmountsAsWritten: measures.AsWritten,
		StepIngredients:      ingredientparser.ExtractStepIngredients(entry.Recipe),
		Revision:             entry.Revision,
		CreatedAt:            entry.CreatedAt, UpdatedAt: entry.UpdatedAt,
		DeletedAt: entry.DeletedAt,
	}
}

func fromSummary(summary library.Summary) RecipeSummary {
	result := RecipeSummary{
		ID: string(summary.ID), RecipeID: string(summary.RecipeID), Title: summary.Title,
		Description: summary.Description, Authors: append([]string(nil), summary.Authors...),
		ActiveTime: summary.ActiveTime, TotalTime: summary.TotalTime,
		Revision: summary.Revision, CreatedAt: summary.CreatedAt,
		UpdatedAt: summary.UpdatedAt, DeletedAt: summary.DeletedAt,
		Tags: []TagSummary{}, Books: listItems(summary.Books), SourceBooks: listItems(summary.SourceBooks),
		Favorite: summary.Favorite, TimesCooked: summary.TimesCooked, Language: summary.Language, Translations: summary.Translations,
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
