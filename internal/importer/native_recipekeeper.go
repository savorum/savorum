package importer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/savorum/savorum/internal/recipe"
)

type recipeKeeperAdapter struct{}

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

	matched := false
	_ = readNativeZip(trimmed, 5000, func(name string, data []byte) error {
		if strings.EqualFold(filepath.Base(name), "recipes.html") &&
			bytes.Contains(data, []byte("recipe-details")) &&
			bytes.Contains(data, []byte(`itemprop="name"`)) {
			matched = true
			return errStopProbe
		}

		return nil
	})

	if matched {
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

	root, err := html.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		return ImportBatch{}, fmt.Errorf("parse RecipeKeeper recipes.html: %w", err)
	}

	var out ImportBatch

	var walk func(*html.Node)

	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "div" && hasHTMLClass(n, "recipe-details") {
			if item, ok := parseRecipeKeeperBlock(n, len(out.Recipes)+1, imageFiles); ok {
				out.Recipes = append(out.Recipes, item)
			}

			return
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)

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

func parseRecipeKeeperBlock(block *html.Node, index int, imageFiles map[string][]byte) (ImportedRecipe, bool) {
	fields := extractRecipeKeeperFields(block)
	if fields.title == "" {
		return ImportedRecipe{}, false
	}

	sourceID := fmt.Sprintf("rk-%d-%s", index, strings.ToLower(strings.ReplaceAll(fields.title, " ", "-")))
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
	setTimes(&doc, rkDuration(fields.prepTime), rkDuration(fields.cookTime), nil)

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

		sum := sha256.Sum256(data)
		id := filepath.Base(key)
		assets = append(assets, EmbeddedAsset{
			ID:        id,
			Path:      "assets/" + id,
			MediaType: sniffImageMedia(data),
			SHA256:    fmt.Sprintf("%x", sum),
			Bytes:     data,
		})
	}

	if len(assets) > 0 {
		attachEmbedded(&item.Document, assets)
		item.EmbeddedAssets = assets
		item.PortableAssetReferences = true
	}
}

func rkDuration(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}

	if strings.HasPrefix(raw, "PT") || strings.HasPrefix(raw, "P") {
		if d, ok := recipe.ParseDuration(raw); ok && d > 0 {
			return int(d.Minutes())
		}
	}

	return raw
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
