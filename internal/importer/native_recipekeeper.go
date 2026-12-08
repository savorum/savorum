package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/savorum/savorum/internal/importer/webrecipe/boundedhtml"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
)

type recipeKeeperAdapter struct{}

func (a recipeKeeperAdapter) AvailableFormat() (Format, bool) { return a.Format(), true }

func (recipeKeeperAdapter) Format() Format {
	return Format{
		InputKinds: []string{"file"},
		MediaTypes: []string{"application/zip"},
		ID:         "recipekeeper",
		Name:       "RecipeKeeper",
		Version:    "native",
		Extensions: []string{".zip"},
		Capabilities: Capabilities{
			Collection: true, Images: true, SourceIdentity: true, Organization: true,
		},
	}
}

func (recipeKeeperAdapter) Probe(ctx context.Context, in Input) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{}
	}

	trimmed := bytes.TrimSpace(in.Data)
	if !bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) {
		return ProbeResult{}
	}

	err := visitNativeMembers(trimmed, 5000, archivepolicy.NewBudget(nativeMaxArchive), func(f *zip.File) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !strings.EqualFold(filepath.Base(f.Name), "recipes.html") {
			return nil
		}

		body, err := readArchiveMember(f, 8<<20)
		if err != nil {
			return err
		}

		if bytes.Contains(body, []byte("recipe-details")) && bytes.Contains(body, []byte(`itemprop="name"`)) {
			return errProbeMatched
		}

		return nil
	})
	if errors.Is(err, errProbeMatched) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "RecipeKeeper recipes.html archive"}
	}

	return ProbeResult{}
}

func (recipeKeeperAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	budget := options.workBudget(nativeMaxArchive)
	trimmed := bytes.TrimSpace(in.Data)

	var htmlBytes []byte

	imageFiles := map[string][]byte{}

	err := readNativeZipBudget(trimmed, 5000, budget, func(name string, data []byte) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		lower := strings.ToLower(name)
		if filepath.Base(lower) == "recipes.html" {
			htmlBytes = append([]byte(nil), data...)
			return nil
		}

		if strings.HasPrefix(lower, "images/") || strings.Contains(lower, "/images/") {
			imageFiles[lower] = append([]byte(nil), data...)
			imageFiles[strings.ToLower(filepath.Base(name))] = imageFiles[lower]
		}

		return nil
	})
	if err != nil {
		return ImportBatch{}, err
	}

	if len(htmlBytes) == 0 {
		return ImportBatch{}, fmt.Errorf("RecipeKeeper archive does not contain recipes.html")
	}

	root, err := boundedhtml.Parse(ctx, htmlBytes, boundedhtml.Limits{
		Nodes: 200_000, Work: 32 << 20, TokenBytes: 256 << 10, AttributeBytes: 64 << 10,
	})
	if err != nil {
		return ImportBatch{}, fmt.Errorf("parse RecipeKeeper recipes.html: %w", err)
	}

	var out ImportBatch

	sourceIDs := map[string]bool{}
	sourceIDNext := map[string]int{}

	var walk func(*html.Node) error

	walk = func(n *html.Node) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if n.Type == html.ElementNode && n.Data == "div" && hasHTMLClass(n, "recipe-details") {
			if item, ok := parseRecipeKeeperBlock(n, sourceIDs, sourceIDNext, imageFiles); ok {
				out.Recipes = append(out.Recipes, item)
			}

			return nil
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := walk(c); err != nil {
				return err
			}
		}

		return nil
	}
	if err := walk(root); err != nil {
		return ImportBatch{}, err
	}

	if len(out.Recipes) == 0 {
		return ImportBatch{}, fmt.Errorf("RecipeKeeper archive contains no recipes")
	}

	return out, nil
}

type recipeKeeperFields struct {
	title, sourceText, sourceURL, yieldText, prepTime, cookTime string
	courses, categories, ingredientLines, directionLines, notes []string
	imageSrcs                                                   []string
	rating                                                      uint8
	favorite                                                    bool
}

// parseRecipeKeeperBlock identifies a recipe by its title, since the export
// carries no recipe identifier. Only a repeated title takes a number.
func parseRecipeKeeperBlock(block *html.Node, sourceIDs map[string]bool, sourceIDNext map[string]int, imageFiles map[string][]byte) (ImportedRecipe, bool) {
	fields := extractRecipeKeeperFields(block)
	if fields.title == "" {
		return ImportedRecipe{}, false
	}

	slug := strings.ToLower(strings.ReplaceAll(fields.title, " ", "-"))

	baseID := "rk-" + slug

	sourceID := baseID
	if sourceIDs[sourceID] {
		number := max(sourceIDNext[baseID], 2)
		for {
			candidate := fmt.Sprintf("%s-%d", baseID, number)
			number++

			if !sourceIDs[candidate] {
				sourceID = candidate
				sourceIDNext[baseID] = number

				break
			}
		}
	}

	sourceIDs[sourceID] = true
	doc := sourceDoc("RecipeKeeper", sourceID, fields.title)

	if fields.yieldText != "" {
		doc.Yields = []recipe.Yield{{Text: fields.yieldText}}
	}

	if fields.sourceURL != "" {
		doc.Source.URL = fields.sourceURL
	}

	if fields.sourceText != "" {
		doc.Source.Attribution = fields.sourceText
	}

	doc.Courses = fields.courses

	if prep, cook := rkDuration(fields.prepTime), rkDuration(fields.cookTime); prep != nil || cook != nil {
		doc.Times = &recipe.Times{Prep: prep, Cook: cook}
	}

	if len(fields.ingredientLines) > 0 {
		addNativeLines(&doc, []nativeLineGroup{{lines: fields.ingredientLines}}, ReadingLocale(doc))
	}

	if len(fields.directionLines) > 0 {
		addDirections(&doc, []nativeLineGroup{{lines: fields.directionLines}})
	}

	doc.Notes = fields.notes

	item := ImportedRecipe{
		Document:  doc,
		SourceKey: sourceID,
	}

	if fields.rating > 0 {
		item.LibraryMetadata.Rating = &fields.rating
	}

	if fields.favorite {
		item.LibraryMetadata.Favorite = &fields.favorite
	}

	for _, cat := range fields.categories {
		item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(cat), Name: cat})
	}

	attachRecipeKeeperImages(&item, fields.imageSrcs, imageFiles)
	appendUnresolvedDiagnostic(&item)

	return item, true
}

func extractRecipeKeeperFields(block *html.Node) recipeKeeperFields {
	var fields recipeKeeperFields

	var visit func(*html.Node)

	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && applyRecipeKeeperNode(&fields, n) {
			return
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}

	visit(block)

	return fields
}

func applyRecipeKeeperNode(fields *recipeKeeperFields, n *html.Node) bool {
	switch htmlAttr(n, "itemprop") {
	case "name":
		if fields.title == "" {
			fields.title = strings.TrimSpace(htmlNodeText(n))
		}
	case "recipeSource":
		fields.sourceText = strings.TrimSpace(htmlNodeText(n))
		if href := findFirstHref(n); href != "" {
			fields.sourceURL = href
		}
	case "recipeCourse":
		if v := strings.TrimSpace(htmlNodeText(n)); v != "" {
			fields.courses = append(fields.courses, v)
		}
	case "recipeCategory":
		if v := strings.TrimSpace(htmlNodeText(n)); v != "" {
			fields.categories = append(fields.categories, v)
		}
	case "recipeYield":
		fields.yieldText = strings.TrimSpace(htmlNodeText(n))
	case "prepTime":
		fields.prepTime = htmlContentOrText(n)
	case "cookTime":
		fields.cookTime = htmlContentOrText(n)
	case "recipeIngredients":
		fields.ingredientLines = append(fields.ingredientLines, htmlParagraphLines(n)...)
	case "recipeDirections":
		fields.directionLines = append(fields.directionLines, htmlParagraphLines(n)...)
	case "recipeNotes":
		fields.notes = append(fields.notes, htmlParagraphLines(n)...)
	case "recipeRating":
		if r, err := strconv.Atoi(strings.TrimSpace(htmlAttr(n, "content"))); err == nil && r >= 1 && r <= 5 {
			fields.rating = uint8(r)
		}
	case "recipeIsFavourite":
		if strings.EqualFold(strings.TrimSpace(htmlAttr(n, "content")), "true") {
			fields.favorite = true
		}
	default:
		if n.Data == "img" {
			if src := strings.TrimSpace(htmlAttr(n, "src")); src != "" {
				fields.imageSrcs = append(fields.imageSrcs, src)
			}
		}

		return false
	}

	return true
}

func htmlContentOrText(n *html.Node) string {
	if content := strings.TrimSpace(htmlAttr(n, "content")); content != "" {
		return content
	}

	return strings.TrimSpace(htmlNodeText(n))
}

func attachRecipeKeeperImages(item *ImportedRecipe, imageSrcs []string, imageFiles map[string][]byte) {
	var assets []EmbeddedAsset

	for _, src := range imageSrcs {
		key := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(src), "./"))

		data, ok := imageFiles[key]
		if !ok {
			data, ok = imageFiles[strings.ToLower(filepath.Base(key))]
		}

		if !ok || len(data) == 0 {
			continue
		}

		id := filepath.Base(key)
		assets = append(assets, embeddedAsset(id, "assets/"+id, data))
	}

	attachImages(item, assets)
}

// rkDuration treats a zero ISO 8601 duration as no time.
func rkDuration(raw string) *recipe.DurationExpression {
	raw = strings.TrimSpace(raw)

	parsed, ok := recipe.ParseDuration(raw)
	if !ok {
		return duration(raw)
	}

	if parsed == 0 {
		return nil
	}

	return &recipe.DurationExpression{Value: recipe.FormatDuration(parsed)}
}

func hasHTMLClass(n *html.Node, want string) bool {
	for class := range strings.FieldsSeq(htmlAttr(n, "class")) {
		if class == want {
			return true
		}
	}

	return false
}

func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}

	return ""
}

func findFirstHref(n *html.Node) string {
	if n.Type == html.ElementNode && n.Data == "a" {
		href := strings.TrimSpace(htmlAttr(n, "href"))
		if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
			return href
		}
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if href := findFirstHref(c); href != "" {
			return href
		}
	}

	return ""
}

func htmlNodeText(n *html.Node) string {
	var b strings.Builder

	var walk func(*html.Node)

	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}

		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)

	return strings.TrimSpace(b.String())
}

func htmlParagraphLines(n *html.Node) []string {
	var lines []string

	var walk func(*html.Node)

	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && (node.Data == "p" || node.Data == "li" || node.Data == "div") {
			// If this block contains child <p>/<li> elements, recurse instead.
			hasSubBlock := false

			for c := node.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && (c.Data == "p" || c.Data == "li") {
					hasSubBlock = true
					break
				}
			}

			if !hasSubBlock {
				if t := strings.TrimSpace(htmlNodeText(node)); t != "" {
					lines = append(lines, t)
				}

				return
			}
		}

		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)

	if len(lines) == 0 {
		for line := range strings.SplitSeq(strings.ReplaceAll(htmlNodeText(n), "\r\n", "\n"), "\n") {
			if t := strings.TrimSpace(line); t != "" {
				lines = append(lines, t)
			}
		}
	}

	return lines
}
