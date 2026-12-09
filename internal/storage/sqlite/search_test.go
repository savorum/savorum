package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func TestSearchRankingOrganizationAndRebuild(t *testing.T) {
	ctx := access.SystemContext(context.Background())

	store, err := OpenStores(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	service, err := library.NewRecipeService(store, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	var entries []library.Entry

	for i, title := range []string{"Saffron supper", "Rice supper", "Simple supper", "Garden supper"} {
		d := testfixture.Document()
		d.ID = recipe.RecipeID(fmt.Sprintf("search-fixture-%d", i+1))

		d.Title = title
		if i == 1 {
			d.IngredientSections[0].Ingredients[0].Name = "saffron"
		}

		if i == 2 {
			d.Description = "Serve after a discussion about saffron."
		}

		d.Cuisines = []string{"Mediterranean"}
		d.Authors = []recipe.Author{{Name: "Renée"}}

		e, err := service.Create(ctx, d)
		if err != nil {
			t.Fatal(err)
		}

		entries = append(entries, e)
	}

	query := func(q string) []library.Summary {
		t.Helper()

		v, err := service.List(ctx, library.ListOptions{Query: q, Limit: 25})
		if err != nil {
			t.Fatal(err)
		}

		return v
	}

	got := query("saffron")
	if len(got) != 3 || got[0].ID != entries[0].ID || got[1].ID != entries[1].ID {
		t.Fatalf("title/ingredient ranking: %+v", got)
	}

	if got := query("renee Mediterranean"); len(got) != 4 {
		t.Fatalf("diacritics/multi-field tokens: %d", len(got))
	}

	if _, err := store.db.ExecContext(access.SystemContext(t.Context()), `INSERT INTO tags(id,name,normalized_name,revision,created_at,updated_at) VALUES('tag-search','Weekend','weekend',1,'2026-09-05T00:00:00Z','2026-09-05T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	if _, err := store.db.ExecContext(access.SystemContext(t.Context()), `INSERT INTO recipe_tags(entry_id,tag_id) VALUES(?,'tag-search')`, entries[0].ID); err != nil {
		t.Fatal(err)
	}

	if got := query("saffron tag:tag-search"); len(got) != 1 || got[0].ID != entries[0].ID {
		t.Fatal(got)
	}

	if got := query("Weekend"); len(got) != 1 {
		t.Fatal(got)
	}

	if _, err := store.db.ExecContext(access.SystemContext(t.Context()), `UPDATE tags SET name='Celebration',normalized_name='celebration' WHERE id='tag-search'`); err != nil {
		t.Fatal(err)
	}

	if len(query("Weekend")) != 0 || len(query("Celebration")) != 1 {
		t.Fatal("renamed organization index stale")
	}

	if _, err := service.Trash(ctx, entries[0].ID, 1); err != nil {
		t.Fatal(err)
	}

	if len(query("Celebration")) != 0 {
		t.Fatal("trash appeared in search")
	}

	before := query("saffron")

	if _, err := store.db.ExecContext(access.SystemContext(t.Context()), `DELETE FROM library_recipes_fts`); err != nil {
		t.Fatal(err)
	}

	if len(query("saffron")) != 0 {
		t.Fatal("test did not clear index")
	}

	if err := store.RebuildSearchIndex(ctx); err != nil {
		t.Fatal(err)
	}

	after := query("saffron")
	if len(after) != len(before) || after[0].ID != before[0].ID {
		t.Fatalf("rebuild changed results: %+v", after)
	}

	for _, e := range after {
		if e.Revision != 1 {
			t.Fatal("rebuilding created recipe revision")
		}
	}
}

func TestSearchBookLifecycleAndStablePages(t *testing.T) {
	ctx := access.SystemContext(context.Background())

	store, err := OpenStores(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	service, _ := library.NewServices(store, units.DefaultCatalog())

	var members []library.BookEntry

	for i := range 3 {
		d := testfixture.Document()
		d.ID = recipe.RecipeID(fmt.Sprintf("book-search-%d", i))

		entry, err := service.Create(ctx, d)
		if err != nil {
			t.Fatal(err)
		}

		members = append(members, library.BookEntry{EntryID: entry.ID, Position: i + 1})
	}

	book, err := service.CreateBook(ctx, library.Book{Kind: library.BookPersonal, Title: "Weekends", Entries: members})
	if err != nil {
		t.Fatal(err)
	}

	query := func(text string, offset, limit int) []library.Summary {
		t.Helper()

		items, err := service.List(ctx, library.ListOptions{Query: text, Offset: offset, Limit: limit})
		if err != nil {
			t.Fatal(err)
		}

		return items
	}

	all := query("Weekends", 0, 3)
	if len(all) != 3 {
		t.Fatal(all)
	}

	for i := range 3 {
		page := query("Weekends", i, 1)
		if len(page) != 1 || page[0].ID != all[i].ID {
			t.Fatal("unstable relevance pagination", page)
		}
	}

	book.Title = "Celebrations"

	book, err = service.ReplaceBook(ctx, book.ID, book.Revision, book)
	if err != nil {
		t.Fatal(err)
	}

	if len(query("Weekends", 0, 3)) != 0 || len(query("Celebrations", 0, 3)) != 3 {
		t.Fatal("book rename left stale search projection")
	}

	if err := service.DeleteBook(ctx, book.ID, book.Revision); err != nil {
		t.Fatal(err)
	}

	if len(query("Celebrations", 0, 3)) != 0 || len(query("book:"+book.ID, 0, 3)) != 0 {
		t.Fatal("trashed curated book still searchable")
	}

	if _, err := service.RestoreBook(ctx, book.ID, book.Revision+1); err != nil {
		t.Fatal(err)
	}

	if len(query("Celebrations", 0, 3)) != 3 {
		t.Fatal("book restoration not reindexed")
	}
}

func TestSearchNegationTimeLanguageMadeAndCJK(t *testing.T) {
	ctx := access.SystemContext(context.Background())

	store, err := OpenStores(ctx, filepath.Join(t.TempDir(), "search-advanced.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	service, err := library.NewRecipeService(store, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	clearTimingRefs := func(d *recipe.Document) {
		for si := range d.InstructionSections {
			for st := range d.InstructionSections[si].Steps {
				d.InstructionSections[si].Steps[st].TimingRefs = nil
			}
		}
	}

	quick := testfixture.Document()
	clearTimingRefs(&quick)
	quick.ID = "adv-1"
	quick.Title = "Quick Miso Eggplant"
	quick.Language = "en-US"
	quick.Times = &recipe.Times{Prep: &recipe.DurationExpression{Value: "PT10M"}, Total: &recipe.DurationExpression{Value: "PT20M"}}
	quick.IngredientSections[0].Ingredients[0].Name = "eggplant"

	slow := testfixture.Document()
	clearTimingRefs(&slow)
	slow.ID = "adv-2"
	slow.Title = "なすの味噌炒めと味噌ラーメン 東京と京都の料理"
	slow.Language = "ja"
	slow.Times = &recipe.Times{Prep: &recipe.DurationExpression{Value: "PT25M"}, Total: &recipe.DurationExpression{Value: "PT1H30M"}}
	slow.IngredientSections[0].Ingredients[0].Name = "白味噌"
	slow.IngredientSections[0].Ingredients = append(slow.IngredientSections[0].Ingredients, recipe.Ingredient{ID: "i2", Name: "peanuts", SourceText: "peanuts"})

	e1, err := service.Create(ctx, quick)
	if err != nil {
		t.Fatal(err)
	}

	e2, err := service.Create(ctx, slow)
	if err != nil {
		t.Fatal(err)
	}

	// Mark e1 as cooked twice on 2026-06-15.
	if _, err := store.db.ExecContext(ctx, `INSERT INTO recipe_user_state(entry_id, user_id, favorite, personal_note, times_cooked, last_cooked) VALUES(?, 'local', 0, '', 2, '2026-06-15T18:00:00Z')`, e1.ID); err != nil {
		t.Fatal(err)
	}

	query := func(q string) []library.Summary {
		t.Helper()

		got, err := service.List(ctx, library.ListOptions{Query: q, Limit: 25})
		if err != nil {
			t.Fatalf("query %q: %v", q, err)
		}

		return got
	}

	if got := query("time:<=30m"); len(got) != 1 || got[0].ID != e1.ID {
		t.Fatalf("time:<=30m = %+v", got)
	}

	if got := query("active:>15m"); len(got) != 1 || got[0].ID != e2.ID {
		t.Fatalf("active:>15m = %+v", got)
	}

	if got := query("lang:en"); len(got) != 1 || got[0].ID != e1.ID {
		t.Fatalf("lang:en = %+v", got)
	}

	if got := query("-lang:en"); len(got) != 1 || got[0].ID != e2.ID {
		t.Fatalf("-lang:en = %+v", got)
	}

	if got := query("-ingredient:peanuts"); len(got) != 1 || got[0].ID != e1.ID {
		t.Fatalf("-ingredient:peanuts = %+v", got)
	}

	if got := query("made:yes"); len(got) != 1 || got[0].ID != e1.ID {
		t.Fatalf("made:yes = %+v", got)
	}

	if got := query("made:>=2 made:after:2026-06-01 made:before:2026-07-01"); len(got) != 1 || got[0].ID != e1.ID {
		t.Fatalf("made range = %+v", got)
	}

	// CJK 2-char, 3-char, and 1-char substring queries inside unspaced Japanese text.
	for _, cjkQuery := range []string{"味噌", "味噌炒め", "め", "ラーメン", "ingredient:味噌", "ingredient:白"} {
		got := query(cjkQuery)
		if len(got) != 1 || got[0].ID != e2.ID {
			t.Fatalf("CJK query %q = %+v, want %s", cjkQuery, got, e2.ID)
		}
	}

	if got := query("東京都"); len(got) != 0 {
		t.Fatalf("東京都 matches separated bigrams: %+v", got)
	}

	if got := query("-ingredient:味噌"); len(got) != 1 || got[0].ID != e1.ID {
		t.Fatalf("-ingredient:味噌 = %+v", got)
	}
}
