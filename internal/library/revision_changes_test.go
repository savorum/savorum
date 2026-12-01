package library

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/units"
)

func TestChangedAreasNamesTheRecipePartsThatDiffer(t *testing.T) {
	t.Parallel()

	previous := refreshDocument()

	current := cloneRefresh(t, previous)
	current.Title = "Better soup"
	current.IngredientSections[0].Ingredients[1].Note = "cold"
	current.Notes = []string{"Rest it."}
	current.Cuisines = []string{"french"}

	areas := ChangedAreas(previous, current)
	if want := []string{AreaTitle, AreaIngredients, AreaNotes, AreaLabels}; !slices.Equal(areas, want) {
		t.Fatalf("changed areas = %v, want %v", areas, want)
	}
}

func TestChangedAreasIgnoresAReencodingThatSaysTheSameThing(t *testing.T) {
	t.Parallel()

	previous := refreshDocument()

	current := cloneRefresh(t, previous)
	if areas := ChangedAreas(previous, current); len(areas) != 0 {
		t.Fatalf("unchanged recipe reported %v", areas)
	}
}

func TestChangedAreasReportsARemovedField(t *testing.T) {
	t.Parallel()

	previous := refreshDocument()
	previous.Notes = []string{"Rest it."}

	current := cloneRefresh(t, previous)
	current.Notes = nil

	if areas := ChangedAreas(previous, current); !slices.Equal(areas, []string{AreaNotes}) {
		t.Fatalf("changed areas = %v, want [notes]", areas)
	}
}

func TestChangedAreasComparesPreservedIntegersExactly(t *testing.T) {
	t.Parallel()

	previous := refreshDocument()
	previous.Extensions = map[string]any{"x-example": map[string]any{"sequence": json.Number("9007199254740992")}}

	current := cloneRefresh(t, previous)
	current.Extensions = map[string]any{"x-example": map[string]any{"sequence": json.Number("9007199254740993")}}

	if areas := ChangedAreas(previous, current); !slices.Equal(areas, []string{AreaOther}) {
		t.Fatalf("changed areas = %v, want [other]", areas)
	}
}

func TestChangedAreasIgnoresHowANumberIsSpelled(t *testing.T) {
	t.Parallel()

	previous := refreshDocument()
	previous.Extensions = map[string]any{"x-example": map[string]any{"scale": json.Number("2.0"), "limit": json.Number("1E+2")}}

	// A client that decodes numbers as float64 writes the same values back as 2 and 100.
	current := cloneRefresh(t, previous)
	current.Extensions = map[string]any{"x-example": map[string]any{"scale": float64(2), "limit": float64(100)}}

	if areas := ChangedAreas(previous, current); len(areas) != 0 {
		t.Fatalf("changed areas = %v, want none", areas)
	}
}

func TestDocumentAreaNamesNestedPathsByTheirField(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]string{
		"ingredient_sections[main].ingredients[salt].name": AreaIngredients,
		"instruction_sections[method]":                     AreaInstructions,
		"times":                                            AreaTimes,
		"assets[photo].alt":                                AreaPhotos,
		"published":                                        AreaSource,
		"cooking_methods":                                  AreaLabels,
		"extensions_raw":                                   AreaOther,
	} {
		if got := DocumentArea(path); got != want {
			t.Errorf("DocumentArea(%q) = %q, want %q", path, got, want)
		}
	}
}

// revisionHistoryRepository holds an entry's retained revisions in order, so a
// history listing can be asked what each one changed.
type revisionHistoryRepository struct {
	*memoryRepository
	revisions     []Revision
	summaryReads  int
	documentReads int
}

func (repository *revisionHistoryRepository) ListRevisions(_ context.Context, id EntryID, options RevisionListOptions) ([]RevisionSummary, error) {
	repository.summaryReads++

	summaries := make([]RevisionSummary, 0, len(repository.revisions))
	for _, revision := range repository.revisions {
		summaries = append(summaries, RevisionSummary{EntryID: id, Number: revision.Number, State: revision.State, Cause: revision.Cause, CreatedAt: revision.CreatedAt})
	}

	return page(summaries, options), nil
}

func (repository *revisionHistoryRepository) ListRevisionDocuments(_ context.Context, _ EntryID, options RevisionListOptions) ([]Revision, error) {
	repository.documentReads++

	return page(repository.revisions, options), nil
}

func page[T any](values []T, options RevisionListOptions) []T {
	if options.Offset >= len(values) {
		return nil
	}

	end := min(options.Offset+options.Limit, len(values))

	return values[options.Offset:end]
}

func TestListRevisionsSaysWhatEachRevisionChanged(t *testing.T) {
	t.Parallel()

	first := refreshDocument()

	second := cloneRefresh(t, first)
	second.IngredientSections[0].Ingredients[0].Name = "sea salt"

	third := cloneRefresh(t, second)
	third.Notes = []string{"Rest it."}

	repository := &revisionHistoryRepository{
		memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: third, Revision: 3}},
		// Newest first, as history is read.
		revisions: []Revision{
			{EntryID: "soup-entry", Number: 3, Recipe: third, State: StateActive, Cause: RevisionCauseManualEdit},
			{EntryID: "soup-entry", Number: 2, Recipe: second, State: StateActive, Cause: RevisionCauseManualEdit},
			{EntryID: "soup-entry", Number: 1, Recipe: first, State: StateActive, Cause: RevisionCauseAPI},
		},
	}

	service, err := NewService(repository, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	revisions, err := service.ListRevisions(context.Background(), "soup-entry", RevisionListOptions{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}

	if len(revisions) != 3 {
		t.Fatalf("history returned %d revisions", len(revisions))
	}

	if !slices.Equal(revisions[0].Changes, []string{AreaNotes}) {
		t.Errorf("newest revision changed %v, want [notes]", revisions[0].Changes)
	}

	if !slices.Equal(revisions[1].Changes, []string{AreaIngredients}) {
		t.Errorf("second revision changed %v, want [ingredients]", revisions[1].Changes)
	}

	// The first revision has nil Changes, not an empty list.
	if revisions[2].Changes != nil {
		t.Errorf("oldest revision reported changes %v", revisions[2].Changes)
	}
}

func TestListRevisionsReadsEachPageWithItsPredecessorOnce(t *testing.T) {
	t.Parallel()

	documents := []Revision{{
		EntryID: "soup-entry", Number: 1, Recipe: refreshDocument(),
		State: StateActive, Cause: RevisionCauseAPI,
	}}

	for number := 2; number <= 5; number++ {
		document := cloneRefresh(t, documents[number-2].Recipe)
		document.Notes = []string{fmt.Sprintf("revision %d", number)}
		documents = append(documents, Revision{
			EntryID: "soup-entry", Number: uint64(number), Recipe: document,
			State: StateActive, Cause: RevisionCauseManualEdit,
		})
	}

	slices.Reverse(documents)

	repository := &revisionHistoryRepository{
		memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: documents[0].Recipe, Revision: 5}},
		revisions:        documents,
	}

	service, err := NewService(repository, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		offset  int
		numbers []uint64
		changes [][]string
	}{
		{offset: 0, numbers: []uint64{5, 4}, changes: [][]string{{AreaNotes}, {AreaNotes}}},
		{offset: 2, numbers: []uint64{3, 2}, changes: [][]string{{AreaNotes}, {AreaNotes}}},
		{offset: 4, numbers: []uint64{1}, changes: [][]string{nil}},
	} {
		revisions, err := service.ListRevisions(context.Background(), "soup-entry", RevisionListOptions{Limit: 2, Offset: test.offset})
		if err != nil {
			t.Fatalf("offset %d: %v", test.offset, err)
		}

		if len(revisions) != len(test.numbers) {
			t.Fatalf("offset %d: history returned %d revisions", test.offset, len(revisions))
		}

		for index, number := range test.numbers {
			if revisions[index].Number != number {
				t.Errorf("offset %d: revision %d = number %d, want %d", test.offset, index, revisions[index].Number, number)
			}

			if !slices.Equal(revisions[index].Changes, test.changes[index]) {
				t.Errorf("offset %d: revision %d changed %v, want %v", test.offset, number, revisions[index].Changes, test.changes[index])
			}
		}
	}

	if repository.documentReads != 3 || repository.summaryReads != 0 {
		t.Fatalf("history reads = %d document, %d summary; want 3 document, 0 summary", repository.documentReads, repository.summaryReads)
	}
}

func TestListRevisionsKeepsAnUnchangedRevisionDistinctFromTheFirst(t *testing.T) {
	t.Parallel()

	document := refreshDocument()
	repository := &revisionHistoryRepository{
		memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: document, Revision: 2}},
		revisions: []Revision{
			{EntryID: "soup-entry", Number: 2, Recipe: document, State: StateTrash, Cause: RevisionCauseTrash},
			{EntryID: "soup-entry", Number: 1, Recipe: document, State: StateActive, Cause: RevisionCauseAPI},
		},
	}

	service, err := NewService(repository, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	revisions, err := service.ListRevisions(context.Background(), "soup-entry", RevisionListOptions{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}

	if revisions[0].Changes == nil || len(revisions[0].Changes) != 0 {
		t.Errorf("unchanged revision reported changes %#v, want an empty list", revisions[0].Changes)
	}

	if revisions[1].Changes != nil {
		t.Errorf("first revision reported changes %v, want nil", revisions[1].Changes)
	}
}
