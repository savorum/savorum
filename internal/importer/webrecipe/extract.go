package webrecipe

import (
	"context"
	"errors"
	"strings"
)

const maximumConcurrentExtractions = 2

var extractionSlots = make(chan struct{}, maximumConcurrentExtractions)

// Extract runs the whole pipeline against an already-loaded page.
//
// Enrichment runs before the recipe is judged usable, so a page whose
// structured data carries only a name and an image can still be imported when
// its recipe card holds the content.
func Extract(page *Page) (*Recipe, error) {
	return ExtractContext(context.Background(), page)
}

// ExtractContext runs extraction under cancellation, deterministic work
// budgets, and a small process-wide admission limit so hostile pages cannot
// monopolize every server worker concurrently.
func ExtractContext(ctx context.Context, page *Page) (*Recipe, error) {
	select {
	case extractionSlots <- struct{}{}:
		defer func() { <-extractionSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	parsed, err := parse(ctx, page)
	if err != nil {
		return nil, err
	}

	if err := parsed.check(); err != nil {
		return nil, err
	}

	return parsed.extract()
}

func (d *document) extract() (*Recipe, error) {
	var err error

	found := d.candidates()
	if err := d.check(); err != nil {
		return nil, err
	}

	usedMicrodata := false

	if len(found) == 0 {
		var err error

		found, usedMicrodata, err = d.markupRecipe()
		if err != nil {
			return nil, err
		}
	}

	var (
		result *Recipe
		card   recipeCard
	)

	if len(found) == 0 && d.root != nil {
		card = d.findCard(d.heading)
	}

	switch {
	case len(found) > 0:
		chosen, _ := d.selectCandidate(found)

		normalized, err := d.normalize(chosen)
		if err != nil {
			return nil, failuref(NormalizationFailed, err, "this page's recipe could not be interpreted")
		}

		result = normalized
	case card.root != nil:
		result = d.semanticMetadata(d.heading)
		result.warn("recipe-card-only", "This page publishes no structured recipe data. Savorum read its recipe card instead.")
	default:
		result, err = d.semanticRecipe("")
		if err != nil {
			return nil, err
		}

		if result == nil {
			if err := d.check(); err != nil {
				return nil, err
			}

			if d.allBroken() {
				return nil, failuref(MalformedStructuredData, nil,
					"this page's recipe data could not be read")
			}

			return nil, failuref(NoRecipeStructuredData, nil,
				"this page does not publish a recipe Savorum can read")
		}
	}

	if usedMicrodata {
		result.warn("microdata-fallback", "This page describes its recipe in an older way that carries less detail, so some of it may be missing.")
	}

	if card.root == nil && d.root != nil {
		card = d.findCard(result.Name)
	}

	card.enrich(d, result)

	if err := d.enrichFromPage(result, len(found) <= 1, card); err != nil {
		return nil, err
	}

	if len(result.Images) == 0 {
		result.Images = d.pageImages()
	}

	if len(result.Images) == 0 && len(found) <= 1 {
		result.Images = d.recipePageImage(result.Name)
	}

	if err := d.check(); err != nil {
		return nil, err
	}

	if !result.Usable() && result.ReviewText == "" {
		return nil, failuref(RecipeIncomplete, nil,
			"this page names a recipe but does not publish its ingredients or method")
	}

	return result, nil
}

func (d *document) enrichFromPage(result *Recipe, single bool, card recipeCard) error {
	needsArticle := !result.Usable()
	if needsArticle {
		if err := d.completeFromArticle(result); err != nil {
			return err
		}
	}

	if len(result.Authors) == 0 && d.root != nil && single {
		result.Authors = d.pageAuthors(result.Name)
	}

	if single && d.root != nil {
		root := card.root
		if root == nil {
			root = d.recipeFieldRoot(result)
			if root != nil && (root != d.root || sameTitle(result.Name, d.heading) || d.singlePageTitleMatch(result.Name)) {
				d.supplementFromVisibleFields(result, root)
			}
		}

		if root != nil {
			result.IngredientGroups = d.reconcileIngredientLists(root, result.IngredientGroups)
		}
	}

	if needsArticle {
		return nil
	}

	return d.completeFromArticle(result)
}

func (d *document) completeFromArticle(result *Recipe) error {
	if result.ReviewText != "" || result.ExtractionMethod == "semantic-html" || result.ingredientCount() > 1 && result.stepCount() > 0 && !result.methodRepeatsSummary() {
		return nil
	}

	article, err := d.semanticRecipe(result.Name)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	switch {
	case err == nil && article != nil && (article.ReviewText == "" || !result.Usable()):
		result.withArticle(article)

		if article.ReviewText != "" {
			result.ReviewText = article.ReviewText
			if len(result.Notes) == 0 {
				result.Notes = article.Notes
			}
		}
	case result.ingredientCount() > 0 && result.stepCount() == 0:
		sections := d.semanticMethod(result.Name)
		if len(sections) == 0 {
			if root := d.recipeFieldRoot(result); root != nil {
				sections = d.numberedParagraphs(root)
			}
		}

		if len(sections) > 0 {
			result.Sections = sections
			result.warn("instructions-enriched", "Instructions were read from the page's article.")
		}
	}

	return nil
}

func (r *Recipe) methodRepeatsSummary() bool {
	if len(r.Sections) != 1 || len(r.Sections[0].Steps) != 1 || len(r.Sections[0].Sections) > 0 {
		return false
	}

	step := r.Sections[0].Steps[0]
	if step.hasDetails() {
		return false
	}

	return step.Text == r.Description || step.Text == r.Name
}

func (r *Recipe) withArticle(article *Recipe) {
	if !r.Usable() {
		r.scopedFields = article.scopedFields
		r.IngredientGroups, r.Sections, r.ExtractionMethod = article.IngredientGroups, article.Sections, article.ExtractionMethod
		r.Warnings = append(r.Warnings, article.Warnings...)
	} else {
		if article.stepCount() > r.stepCount() && (r.stepCount() == 0 || r.methodRepeatsSummary()) {
			r.Sections = article.Sections
			r.warn("instructions-enriched", "Instructions were read from the page's article.")
		}

		if article.ingredientCount() > r.ingredientCount() && r.ingredientCount() <= 1 {
			r.IngredientGroups = article.IngredientGroups
			r.warn("ingredients-enriched", "Ingredients were read from the page's article.")
		}
	}

	if len(r.Equipment) == 0 {
		r.Equipment = article.Equipment
	}

	if len(r.Yields) == 0 {
		r.Yields = article.Yields
	}

	if len(r.Images) == 0 {
		r.Images, r.ImageProvenance = article.Images, article.ImageProvenance
	}
}

func (d *document) markupRecipe() ([]candidate, bool, error) {
	node, ok, err := d.microdataRecipe()

	switch {
	case err != nil:
		return nil, false, err
	case ok:
		if recipeContent(node) == 0 {
			if card, found := d.hRecipe(); found && sameTitle(firstString(card["name"]), firstString(node["name"])) {
				for key, value := range card {
					if countMembers(node[key]) == 0 {
						node[key] = value
					}
				}
			}
		}

		if firstString(node["description"]) == "" && sameTitle(firstString(node["name"]), d.heading) {
			node["description"] = d.semanticMetaValue("description", "og:description")
		}

		return []candidate{{node: node}}, true, nil
	}

	if node, ok := d.hRecipe(); ok {
		return []candidate{{node: node}}, false, nil
	}

	return nil, false, nil
}

func sameTitle(first, second string) bool {
	first, second = strings.ToLower(collapseSpace(first)), strings.ToLower(collapseSpace(second))
	if first == "" || second == "" {
		return false
	}

	if strings.Contains(first, second) || strings.Contains(second, first) {
		return true
	}

	if strings.Contains(first, " ") && strings.Contains(second, " ") {
		return sharedStem(strings.Fields(first), strings.Fields(second), 2)
	}

	return sharedStem([]rune(first), []rune(second), 4)
}

func sharedStem[T comparable](a, b []T, minimum int) bool {
	shared := 0
	for shared < len(a) && shared < len(b) && a[shared] == b[shared] {
		shared++
	}

	return shared >= minimum && shared*5 >= min(len(a), len(b))*3
}

// FetchAndExtract is the URL entry point: the safe fetch and the extraction,
// with the fetched address carried into selection so that the recipe the page
// is about can be told from the recipes it merely mentions.
func FetchAndExtract(ctx context.Context, rawURL string) (*Recipe, error) {
	page, err := Fetch(ctx, rawURL)
	if err != nil {
		return nil, err
	}

	return ExtractContext(ctx, page)
}

// Load prepares a page that did not come from a fetch, so an uploaded file
// goes through exactly the same pipeline as a URL.
func Load(data []byte, contentType, documentURL string) *Page {
	return &Page{
		URL: documentURL, Body: data, declaredContentType: contentType,
		ContentType: strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0])),
	}
}
