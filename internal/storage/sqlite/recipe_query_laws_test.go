package sqlite_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/storage/sqlite"
	"github.com/savorum/savorum/internal/units"
)

// TestRecipeQueryLaws checks the laws every library search obeys over one
// small library: which recipes match does not depend on how they are sorted,
// paged, counted, or which state they are in; a filter and its negation split
// the library; a name matches one way whatever it names; and a typed value is
// never read as pattern syntax.
func TestRecipeQueryLaws(t *testing.T) {
	ctx := access.SystemContext(context.Background())

	store, err := sqlite.OpenStores(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	service, err := library.NewServices(store, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	create := func(id, title, language string, edit func(*recipe.Document)) library.Entry {
		t.Helper()

		document := testfixture.Document()
		document.ID, document.Title, document.Language = recipe.RecipeID(id), title, language

		if edit != nil {
			edit(&document)
		}

		entry, err := service.Create(ctx, document)
		if err != nil {
			t.Fatal(err)
		}

		return entry
	}

	summer := create("summer", "Summer salad", "fr", func(document *recipe.Document) {
		document.Courses = []string{"Été"}
		document.Cuisines = []string{"ÖSTERREICHISCH"}
		document.AllergenDeclarations = []recipe.AllergenDeclaration{{Text: "Sans ARACHIDES", Substance: "ARACHIDES", Presence: recipe.AllergenFreeFrom}}
	})
	spiced := create("spiced", "Spiced supper", "en-GB", nil)
	favorite := create("favorite", "Favourite supper", "en", nil)
	ottolenghi := create("ottolenghi", "Roast cauliflower", "en", func(document *recipe.Document) {
		document.Authors = []recipe.Author{{Name: "Ottolenghi"}}
	})
	create("plain", "Plain rice", "en-AU", nil)

	creme, err := service.CreateTag(ctx, library.Tag{Name: "Crème"})
	if err != nil {
		t.Fatal(err)
	}

	organize := func(entry library.Entry, change func(*library.Organization)) {
		t.Helper()

		organization, err := service.GetOrganization(ctx, string(entry.ID))
		if err != nil {
			t.Fatal(err)
		}

		change(&organization)

		if _, err := service.ReplaceOrganization(ctx, string(entry.ID), organization.Revision, organization, nil); err != nil {
			t.Fatal(err)
		}
	}

	organize(spiced, func(organization *library.Organization) {
		organization.TagIDs = []string{creme.ID}
		organization.Sources = []library.RecipeSource{{Kind: library.SourceOther, Attribution: "ÉPICÉ Kitchen"}}
	})
	organize(favorite, func(organization *library.Organization) { organization.State.Favorite = true })

	if _, err := service.CreateBook(ctx, library.Book{Kind: library.BookPersonal, Title: "ÉTÉ", Entries: []library.BookEntry{{EntryID: summer.ID, Position: 1}}}); err != nil {
		t.Fatal(err)
	}

	list := func(state library.State, query string, sort library.ListSort) []library.Summary {
		t.Helper()

		summaries, err := service.List(ctx, library.ListOptions{Query: query, State: state, Sort: sort, Limit: library.MaximumListLimit, Seed: 7})
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}

		return summaries
	}

	ids := func(state library.State, query string) []library.EntryID {
		t.Helper()

		var found []library.EntryID
		for _, summary := range list(state, query, library.ListSortTitleAsc) {
			found = append(found, summary.ID)
		}

		slices.Sort(found)

		return found
	}

	active := func(query string) []library.EntryID { return ids(library.StateActive, query) }

	t.Run("sorting, paging, and counting do not change the matches", func(t *testing.T) {
		sorts := []library.ListSort{
			library.ListSortRelevance, library.ListSortTitleAsc, library.ListSortRandom,
			library.ListSortTimesCookedDesc, library.ListSortCookedDesc, library.ListSortRatingDesc,
		}

		for _, query := range []string{"", "supper", "Spiced", "Spicd", "tag:crème", "-tag:crème supper", "favorite:true"} {
			want := active(query)

			for _, sort := range sorts {
				full := list(library.StateActive, query, sort)

				var paged []library.EntryID

				for offset := 0; offset <= len(full)+2; offset += 2 {
					page, total, err := service.ListPage(ctx, library.ListOptions{Query: query, Sort: sort, Limit: 2, Offset: offset, Seed: 7})
					if err != nil {
						t.Fatal(err)
					}

					if total != len(want) {
						t.Errorf("%q by %s: page at %d reports %d matches, want %d", query, sort, offset, total, len(want))
					}

					for _, summary := range page {
						paged = append(paged, summary.ID)
					}
				}

				var listed []library.EntryID
				for _, summary := range full {
					listed = append(listed, summary.ID)
				}

				if !slices.Equal(paged, listed) {
					t.Errorf("%q by %s: pages read %v, the list reads %v", query, sort, paged, listed)
				}

				slices.Sort(listed)

				if !slices.Equal(listed, want) {
					t.Errorf("%q by %s matches %v, want %v", query, sort, listed, want)
				}
			}

			if count, err := service.Count(ctx, library.ListOptions{Query: query}); err != nil || count != len(want) {
				t.Errorf("%q counts %d (%v), want %d", query, count, err, len(want))
			}
		}
	})

	t.Run("a filter and its negation split the library", func(t *testing.T) {
		all := len(active(""))

		for _, filter := range []string{
			"tag:crème", "course:été", "cuisine:österreichisch", `book:"été"`, "source:épicé",
			"ingredient:rice", "lang:en", "free:arachides", "favorite:true", "made:yes", "author:ottolenghi",
		} {
			positive, negative := active(filter), active("-"+filter)

			for _, id := range positive {
				if slices.Contains(negative, id) {
					t.Errorf("%s and its negation both match %s", filter, id)
				}
			}

			if len(positive)+len(negative) != all {
				t.Errorf("%s matches %d and its negation %d of %d", filter, len(positive), len(negative), all)
			}
		}
	})

	t.Run("a name matches one way whatever it names", func(t *testing.T) {
		for query, want := range map[string]library.EntryID{
			"course:été":             summer.ID,
			"course:Été":             summer.ID,
			"cuisine:österreichisch": summer.ID,
			`book:"été"`:             summer.ID,
			"free:Arachides":         summer.ID,
			"tag:CRÈME":              spiced.ID,
			"tag:\"Crème\"":         spiced.ID,
			"source:épicé":           spiced.ID,
			"author:OTTOLENGHI":      ottolenghi.ID,
		} {
			if got := active(query); !slices.Equal(got, []library.EntryID{want}) {
				t.Errorf("%s matches %v, want %s", query, got, want)
			}
		}
	})

	t.Run("a typed value is never pattern syntax", func(t *testing.T) {
		for _, query := range []string{`source:"_"`, `source:"%"`, `lang:"%"`, `lang:"_n"`} {
			if got := active(query); len(got) != 0 {
				t.Errorf("%s matches %v", query, got)
			}
		}

		if got := active("lang:en"); len(got) != 4 {
			t.Errorf("lang:en matches %v, want en and its regional forms", got)
		}
	})

	t.Run("the trash reads searches as the library does", func(t *testing.T) {
		for _, entry := range []library.Entry{favorite, ottolenghi} {
			if _, err := service.Trash(ctx, entry.ID, entry.Revision); err != nil {
				t.Fatal(err)
			}
		}

		if got := ids(library.StateTrash, "Otolenghi"); !slices.Equal(got, []library.EntryID{ottolenghi.ID}) {
			t.Errorf("a misspelled author in the trash matches %v", got)
		}

		for _, summary := range list(library.StateTrash, "", library.ListSortTitleAsc) {
			if summary.Favorite {
				t.Errorf("trashed %s reads as a favorite", summary.ID)
			}
		}

		if got := ids(library.StateTrash, "favorite:true"); len(got) != 0 {
			t.Errorf("favorite:true matches trashed %v, which read as not favorite", got)
		}

		if got := ids(library.StateTrash, "favorite:false"); len(got) != 2 {
			t.Errorf("favorite:false matches %v in the trash, want both trashed recipes", got)
		}
	})
}
