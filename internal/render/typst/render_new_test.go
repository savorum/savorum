//go:build !race

package typst_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/savorum/savorum/internal/devtools/pdfinspect"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/print"
	"github.com/savorum/savorum/internal/units"
)

type bookPrintFixtures struct {
	entries map[library.EntryID]library.Entry
	book    library.Book
}

func (f *bookPrintFixtures) Get(_ context.Context, id library.EntryID) (library.Entry, error) {
	return f.entries[id], nil
}

func (*bookPrintFixtures) GetOrganization(context.Context, string) (library.Organization, error) {
	return library.Organization{}, nil
}

func (f *bookPrintFixtures) GetBook(context.Context, string) (library.Book, error) {
	return f.book, nil
}

func TestRenderBookWithFrontMatterAndTOC(t *testing.T) {
	t.Parallel()

	d1 := testfixture.Document()
	d1.ID = "book-rec-1"
	d1.Title = "Winter Lentil Soup"

	d2 := testfixture.Document()
	d2.ID = "book-rec-2"
	d2.Title = "Apple Galette"

	fixtures := &bookPrintFixtures{
		entries: map[library.EntryID]library.Entry{
			"e1": {ID: "e1", Revision: 1, Recipe: d1},
			"e2": {ID: "e2", Revision: 1, Recipe: d2},
		},
		book: library.Book{
			ID:          "book-1",
			Title:       "Family Favorites",
			Description: "Collected kitchen staples.",
			Revision:    2,
			Sections: []library.BookSection{
				{ID: "sec-1", Title: "Soups", Position: 0},
				{ID: "sec-2", Title: "Desserts", Position: 1},
			},
			Entries: []library.BookEntry{
				{ID: "be-1", EntryID: "e1", SectionID: "sec-1", Position: 0},
				{ID: "be-2", EntryID: "e2", SectionID: "sec-2", Position: 0},
			},
		},
	}

	svc, err := print.NewService(renderer(t), units.DefaultCatalog(), nil, fixtures, fixtures)
	if err != nil {
		t.Fatal(err)
	}

	opts := print.DefaultOptions()
	opts.Size = print.SizeLetter

	artifact, err := svc.Render(t.Context(), print.Request{
		Source:  print.NewBookSource(fixtures, fixtures, "book-1"),
		Options: opts,
	})
	if err != nil {
		t.Fatalf("Render book: %v", err)
	}

	if artifact.Pages < 4 {
		t.Fatalf("expected title page + TOC + 2 recipes (>=4 pages), got %d", artifact.Pages)
	}

	text, err := pdfinspect.Text(artifact.PDF)
	if err != nil {
		t.Fatalf("pdfinspect.Text: %v", err)
	}

	for _, want := range []string{"Family Favorites", "Collected kitchen staples.", "Contents", "Soups", "Desserts", "Winter Lentil Soup", "Apple Galette"} {
		if !strings.Contains(text, want) {
			t.Errorf("book PDF missing %q\nfull text:\n%s", want, text)
		}
	}
}

func TestRenderShoppingListAndMealPlanPDFRoundTrip(t *testing.T) {
	t.Parallel()

	svc, err := print.NewService(renderer(t), units.DefaultCatalog(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	opts := print.DefaultOptions()
	opts.Size = print.SizeLetter

	shopInput := print.ShoppingListInput{
		ID:       "default",
		Name:     "Weekend Groceries",
		Revision: 3,
		Items: []print.ShoppingListItemInput{
			{Name: "Carrots", Buy: "500 g", Category: "Produce", Sources: []string{"Lentil Soup"}},
			{Name: "Olive oil", Needed: "2 tbsp", Note: "Extra virgin", Category: "Pantry"},
			{Name: "Salt", Bought: true, Category: "Pantry"},
		},
	}

	shopArt, err := svc.RenderShoppingList(t.Context(), shopInput, opts)
	if err != nil {
		t.Fatalf("RenderShoppingList: %v", err)
	}

	shopArt2, err := svc.RenderShoppingList(t.Context(), shopInput, opts)
	if err != nil {
		t.Fatalf("RenderShoppingList second call: %v", err)
	}

	if !bytes.Equal(shopArt.PDF, shopArt2.PDF) {
		t.Fatal("shopping list PDF is not deterministic")
	}

	shopText, err := pdfinspect.Text(shopArt.PDF)
	if err != nil {
		t.Fatalf("pdfinspect shopping list: %v", err)
	}

	for _, want := range []string{"Weekend Groceries", "Produce", "Carrots", "500 g", "Lentil Soup", "Pantry", "Olive oil", "Extra virgin"} {
		if !strings.Contains(shopText, want) {
			t.Errorf("shopping PDF missing %q\ntext:\n%s", want, shopText)
		}
	}

	if strings.Contains(shopText, "Salt") {
		t.Errorf("bought item should be omitted by default, got:\n%s", shopText)
	}

	planInput := print.MealPlanInput{
		From:       "2026-11-30",
		To:         "2026-12-06",
		RangeLabel: "2026-11-30 to 2026-12-06",
		Days: []print.MealPlanDayInput{
			{
				DateLabel: "Monday, November 30",
				Meals: []print.MealPlanEntryInput{
					{
						MealType: "dinner",
						Title:    "Cozy Supper",
						Notes:    "Soak lentils in the morning",
						Dishes: []print.PrintMealDish{
							{Title: "Winter Lentil Soup", Scale: "2×"},
							{Title: "Crusty Bread"},
						},
					},
				},
			},
		},
		Unscheduled: []print.MealPlanEntryInput{
			{
				Title:  "Weekend Baking",
				Dishes: []print.PrintMealDish{{Title: "Apple Galette"}},
			},
		},
	}

	planArt, err := svc.RenderMealPlan(t.Context(), planInput, opts)
	if err != nil {
		t.Fatalf("RenderMealPlan: %v", err)
	}

	planText, err := pdfinspect.Text(planArt.PDF)
	if err != nil {
		t.Fatalf("pdfinspect meal plan: %v", err)
	}

	for _, want := range []string{"Meal plan", "2026-11-30 to 2026-12-06", "Monday, November 30", "Dinner", "Cozy Supper", "Winter Lentil Soup", "2×", "Soak lentils in the morning", "Unscheduled", "Apple Galette"} {
		if !strings.Contains(planText, want) {
			t.Errorf("meal plan PDF missing %q\ntext:\n%s", want, planText)
		}
	}
}

func TestRenderLongMealPlanGroupsAcrossPages(t *testing.T) {
	t.Parallel()

	svc, err := print.NewService(renderer(t), units.DefaultCatalog(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	input := print.MealPlanInput{From: "2026-11-30", To: "2026-12-06"}
	for i := 100; i < 130; i++ {
		input.Unscheduled = append(input.Unscheduled, print.MealPlanEntryInput{
			Title:  fmt.Sprintf("MealMarker%d", i),
			Dishes: []print.PrintMealDish{{Title: fmt.Sprintf("DishMarker%d", i)}},
		})
	}

	for _, size := range []print.Size{print.SizeLetter, print.SizeA4} {
		t.Run(string(size), func(t *testing.T) {
			opts := print.DefaultOptions()
			opts.Size = size

			artifact, err := svc.RenderMealPlan(t.Context(), input, opts)
			if err != nil {
				t.Fatal(err)
			}

			pages, err := pdfinspect.Pages(artifact.PDF)
			if err != nil {
				t.Fatal(err)
			}

			if len(pages) != 2 {
				t.Fatalf("got %d pages, want 2", len(pages))
			}

			if !strings.Contains(pages[0].Text, "Unscheduled") ||
				!strings.Contains(pages[0].Text, "MealMarker100") ||
				!strings.Contains(pages[1].Text, "DishMarker129") {
				t.Fatal("the meal group does not span both pages")
			}

			if meals, dishes := strings.Count(pages[0].Text+pages[1].Text, "MealMarker"),
				strings.Count(pages[0].Text+pages[1].Text, "DishMarker"); meals != 30 || dishes != 30 {
				t.Fatalf("got %d meals and %d dishes, want 30 of each", meals, dishes)
			}
		})
	}
}
