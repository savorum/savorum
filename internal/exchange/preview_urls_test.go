package exchange_test

import (
	"context"
	"errors"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/importer/webrecipe"
)

func TestPreviewURLsCollectsRecipesAndReportsPerURLFailures(t *testing.T) {
	t.Parallel()

	html := `<!doctype html><html><head><script type="application/ld+json">{
		"@context":"https://schema.org","@type":"Recipe",
		"name":"Herb Omelette",
		"recipeIngredient":["3 eggs","10 g butter"],
		"recipeInstructions":[{"@type":"HowToStep","text":"Whisk eggs and cook in butter."}]
	}</script></head><body></body></html>`

	fetcher := func(_ context.Context, rawURL string) (*webrecipe.Page, error) {
		if rawURL == "https://example.com/good" {
			return &webrecipe.Page{URL: rawURL, ContentType: "text/html", Body: []byte(html)}, nil
		}

		return nil, errors.New("upstream unavailable")
	}

	svc := exchange.NewService(&importLibrary{}, &countingAssets{}, exchange.WithPageFetcher(fetcher))

	preview, err := svc.Previews.PreviewURLs(access.SystemContext(t.Context()), []string{"https://example.com/good", "https://example.com/bad"})
	if err != nil {
		t.Fatalf("PreviewURLs: %v", err)
	}

	if len(preview.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(preview.Items))
	}

	if !preview.Items[0].CanCommit || preview.Items[0].Recipe.Title != "Herb Omelette" {
		t.Fatalf("first item = %+v", preview.Items[0])
	}

	if preview.Items[1].CanCommit || preview.Items[1].Source.URL != "https://example.com/bad" {
		t.Fatalf("second item = %+v", preview.Items[1])
	}
}
