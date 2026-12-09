package webrecipe

import (
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"golang.org/x/net/html"
)

// microdataRecipe reads Schema.org microdata into the same generic map shape
// JSON-LD produces, so that every normalization rule above applies to it
// unchanged. Microdata is a fallback: when a page carries both, the JSON-LD is
// the representation its author maintains and the microdata is usually older.
func (d structuredExtractor) microdataRecipe() (jsonvalue.Object, bool, error) {
	if d.root == nil {
		return nil, false, nil
	}

	var (
		found   *html.Node
		walkErr error
	)

	forEachElement(d.root, func(node *html.Node) {
		if found != nil || walkErr != nil {
			return
		}

		if walkErr = d.budget.spend(1); walkErr != nil || attribute(node, "itemscope") == "" && !hasItemScope(node) {
			return
		}

		if isRecipeItemType(attribute(node, "itemtype")) {
			found = node
		}
	})

	if walkErr != nil {
		return nil, false, controlledExtractionError(walkErr)
	}

	if found == nil {
		return d.unscopedRecipe(d.root)
	}

	node, err := d.microdataObject(found, 1)
	if err != nil {
		return nil, false, controlledExtractionError(err)
	}

	if firstString(node["name"]) == "" {
		if heading := d.heading; heading != "" {
			node["name"] = jsonvalue.FromString(heading)
		}
	}

	if recipeContent(node) == 0 && sameTitle(firstString(node["name"]), d.heading) {
		if region := nearestArticle(found); region != nil {
			orphan, ok, err := d.unscopedRecipe(region)
			if err != nil {
				return nil, false, err
			}

			if ok {
				node["recipeIngredient"] = recipeIngredients(orphan)
				node["recipeInstructions"] = orphan["recipeInstructions"]
			}
		}
	}

	return node, true, nil
}

// Recover a pair of orphaned recipe properties only inside the same article.
func (d structuredExtractor) unscopedRecipe(root *html.Node) (jsonvalue.Object, bool, error) {
	ingredients, methods := d.orphanProperties(root)

	if len(ingredients) == 0 || len(methods) == 0 || len(methods) > maximumSemanticCandidates {
		return nil, false, nil
	}

	if len(methods) > 1 {
		panel := methods[0].Parent
		for panel != nil && !slices.ContainsFunc(ingredients, func(row *html.Node) bool { return withinNode(row, panel) }) {
			if d.budget.spend(len(ingredients)) != nil {
				return nil, false, d.check()
			}

			panel = panel.Parent
		}

		if panel != nil && !slices.ContainsFunc(methods[1:], func(method *html.Node) bool { return withinNode(method, panel) }) {
			first := d.text(methods[0])
			for _, method := range methods[1:] {
				if d.text(method) != first {
					return nil, false, nil
				}
			}

			ingredients = slices.DeleteFunc(ingredients, func(row *html.Node) bool { return !withinNode(row, panel) })
			methods = methods[:1]
		}
	}

	region := nearestArticle(methods[0])

	if region == nil {
		return nil, false, nil
	}

	result := jsonvalue.Object{"@type": jsonvalue.FromString("Recipe"), "name": jsonvalue.FromString(d.heading)}

	c := microdataCollector{document: d, result: result, ingredientElements: len(ingredients)}
	for _, node := range append(ingredients, methods...) {
		if nearestArticle(node) != region {
			return nil, false, nil
		}

		if err := c.readElement(node); err != nil {
			return nil, false, controlledExtractionError(err)
		}
	}

	return result, true, nil
}

func (d structuredExtractor) orphanProperties(root *html.Node) (ingredients, methods []*html.Node) {
	var visit func(*html.Node)

	visit = func(node *html.Node) {
		if d.budget.spend(1) != nil || semanticExcluded(node) {
			return
		}

		if hasItemScope(node) && !articlePropertyScope(node) {
			if attribute(node, "itemprop") == "recipeInstructions" && (hasType(jsonvalue.FromString(attribute(node, "itemtype")), "HowToSection") || hasType(jsonvalue.FromString(attribute(node, "itemtype")), "HowToStep")) {
				methods = append(methods, node)
			}

			return
		}

		switch attribute(node, "itemprop") {
		case "recipeIngredient", "ingredients":
			ingredients = append(ingredients, node)
			return
		case "recipeInstructions":
			methods = append(methods, node)
			return
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)

	return ingredients, methods
}

func articlePropertyScope(node *html.Node) bool {
	if !semanticEntryRegion(node) {
		return false
	}

	t := attribute(node, "itemtype")

	return t == "" || hasType(jsonvalue.FromString(t), "Article") || hasType(jsonvalue.FromString(t), "BlogPosting") || hasType(jsonvalue.FromString(t), "NewsArticle")
}

func nearestArticle(node *html.Node) *html.Node {
	for n := node.Parent; n != nil; n = n.Parent {
		if semanticEntryRegion(n) || n.Data == "main" {
			return n
		}
	}

	return nil
}

func hasItemScope(node *html.Node) bool {
	for _, item := range node.Attr {
		if strings.EqualFold(item.Key, "itemscope") {
			return true
		}
	}

	return false
}

func isRecipeItemType(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.HasSuffix(value, "schema.org/recipe") || strings.HasSuffix(value, "/recipe")
}

// microdataObject collects the itemprops belonging to one item scope. A nested
// scope becomes a nested object rather than being flattened into its parent,
// which is what keeps a HowToSection's steps attached to their section.
func (d structuredExtractor) microdataObject(scope *html.Node, scopeDepth int) (jsonvalue.Object, error) {
	if scopeDepth > maximumJSONNesting {
		return nil, errExtractionLimited
	}

	result := jsonvalue.Object{}
	if itemType := attribute(scope, "itemtype"); itemType != "" {
		result["@type"] = jsonvalue.FromString(lastPathSegment(itemType))
	}

	collector := microdataCollector{document: d, result: result, scopeDepth: scopeDepth}

	forEachElement(scope, func(node *html.Node) {
		if slices.Contains(strings.Fields(attribute(node, "itemprop")), "recipeIngredient") {
			collector.ingredientElements++
		}
	})

	if err := collector.walk(scope); err != nil {
		return nil, err
	}

	if hasType(result["@type"], "Recipe") {
		for _, pair := range [][2]string{{"ingredient", "recipeIngredient"}, {"instructions", "recipeInstructions"}, {"yield", "recipeYield"}} {
			if result[pair[1]] == nil && result[pair[0]] != nil {
				result[pair[1]] = result[pair[0]]
			}
		}
	} else if hasType(result["@type"], "RecipeIngredient") && result["value"] == nil {
		result["value"] = result["amount"]
	}

	return result, nil
}

type microdataCollector struct {
	document           structuredExtractor
	result             jsonvalue.Object
	scopeDepth         int
	text               strings.Builder
	ingredientElements int
}

func (c *microdataCollector) walk(node *html.Node) error {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := c.document.budget.spend(1); err != nil {
			return err
		}

		if child.Type == html.TextNode {
			c.text.WriteString(child.Data)

			continue
		}

		if child.Type != html.ElementNode || child.Data == "style" || child.Data == "script" {
			continue
		}

		if err := c.readElement(child); err != nil {
			return err
		}
	}

	return nil
}

func (c *microdataCollector) readElement(node *html.Node) error {
	property := strings.TrimSpace(attribute(node, "itemprop"))
	if hasItemScope(node) && property != "" {
		value, err := c.document.microdataObject(node, c.scopeDepth+1)
		if err != nil {
			return err
		}

		if property == "recipeInstructions" && hasType(c.result["@type"], "HowToSection") {
			property = "itemListElement"
		}

		addMicrodataProperty(c.result, property, jsonvalue.FromObject(value))

		return nil
	}

	start := c.text.Len()
	if err := c.walk(node); err != nil {
		return err
	}

	appendBlockSpace(&c.text, node)

	if property == "" {
		return nil
	}

	if property == "recipeIngredient" || property == "ingredients" {
		if lines := markupLines(node, lineOptions{ingredients: true, divisions: c.ingredientElements == 1}); len(lines) > 1 {
			for _, line := range lines {
				addMicrodataProperty(c.result, property, jsonvalue.FromString(line))
			}

			return nil
		}
	}

	if property == "recipeInstructions" || property == "instructions" {
		if lines := markupLines(node, lineOptions{divisions: true}); len(lines) > 1 {
			addMicrodataProperty(c.result, property, jsonvalue.FromString(strings.Join(lines, "\n")))
			return nil
		}
	}

	return c.readValue(node, property, start)
}

func (c *microdataCollector) readValue(node *html.Node, property string, start int) error {
	value, found := microdataMachineValue(node)
	if found && (strings.HasPrefix(value, "[{") || strings.HasPrefix(value, `["`)) && (property == "recipeIngredient" || property == "recipeInstructions") {
		read, err := c.readArray(property, value)
		if err != nil || read {
			return err
		}

		found = false
	}

	if !found {
		if err := c.document.budget.spend(c.text.Len() - start); err != nil {
			return err
		}

		value = collapseSpace(c.text.String()[start:])
	}

	if strings.TrimSpace(value) == "" {
		return nil
	}

	addMicrodataProperty(c.result, property, jsonvalue.FromString(value))

	return nil
}

func (c *microdataCollector) readArray(property, value string) (bool, error) {
	values, _, err := parseJSONValues(c.document.budget.ctx, c.document.budget, value)
	if err != nil {
		return false, err
	}

	if len(values) == 1 {
		if list, ok := values[0].AsArray(); ok {
			for _, entry := range list {
				addMicrodataProperty(c.result, property, entry)
			}

			return true, nil
		}
	}

	return false, nil
}

func appendBlockSpace(builder *strings.Builder, node *html.Node) {
	if proseBoundary(node.Data) {
		builder.WriteByte(' ')
	}
}

func proseBoundary(tag string) bool {
	switch tag {
	case "p", "div", "li", "br", "tr", "td", "th", "section", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}

	return false
}

// addMicrodataProperty accumulates repeated properties into an array, because
// recipeIngredient appearing forty times is a list and not forty overwrites.
func addMicrodataProperty(target jsonvalue.Object, property string, value *jsonvalue.Value) {
	existing, present := target[property]
	if !present {
		if isRepeatedMicrodataProperty(property) {
			target[property] = jsonvalue.FromArray([]*jsonvalue.Value{value})
			return
		}

		target[property] = value

		return
	}

	if list, ok := existing.AsArray(); ok {
		target[property] = jsonvalue.FromArray(append(list, value))
		return
	}

	target[property] = jsonvalue.FromArray([]*jsonvalue.Value{existing, value})
}

func isRepeatedMicrodataProperty(property string) bool {
	switch property {
	case "recipeIngredient", "ingredients", "recipeInstructions", "image", "author",
		"itemListElement", "supply", "tool", "recipeCuisine", "recipeCategory":
		return true
	}

	return false
}

// microdataMachineValue reads a property's explicit machine-readable value.
// The caller indexes visible subtree text once and uses that as the fallback.
func microdataMachineValue(node *html.Node) (string, bool) {
	for _, name := range []string{"content", "datetime", "value"} {
		if value := strings.TrimSpace(attribute(node, name)); value != "" {
			return value, true
		}
	}

	switch node.Data {
	case "a", "link", "area":
		if value := strings.TrimSpace(attribute(node, "href")); value != "" {
			return value, true
		}
	case "img", "audio", "video", "source", "embed", "iframe":
		if value := strings.TrimSpace(attribute(node, "src")); value != "" {
			return value, true
		}
	case "meta":
		return strings.TrimSpace(attribute(node, "content")), true
	case "time":
		if value := strings.TrimSpace(attribute(node, "datetime")); value != "" {
			return value, true
		}
	}

	return "", false
}

func lastPathSegment(value string) string {
	value = strings.TrimSpace(strings.TrimSuffix(value, "/"))
	if index := strings.LastIndexAny(value, "/#"); index >= 0 && index < len(value)-1 {
		return value[index+1:]
	}

	return value
}

type lineOptions struct {
	visible     bool
	method      bool
	ingredients bool
	divisions   bool
	skipHeading bool
}

type markupReader struct {
	lineOptions
	root                          *html.Node
	lines                         []string
	line                          strings.Builder
	bold, plain, linked, unlinked bool
	finished                      bool
}

func markupLines(root *html.Node, options lineOptions) []string {
	r := markupReader{root: root, lineOptions: options}
	r.walk(root, false, false)
	r.flush()

	return r.lines
}

func (r *markupReader) flush() {
	text := collapseSpace(r.line.String())
	if r.method && r.linked && !r.unlinked && len(r.lines) > 0 {
		r.finished = true
	}

	if text != "" && !r.finished {
		if r.ingredients && r.bold && !r.plain && !strings.HasSuffix(text, ":") {
			text += ":"
		}

		r.lines = append(r.lines, text)
	}

	r.line.Reset()
	r.bold, r.plain, r.linked, r.unlinked = false, false, false, false
}

func (r *markupReader) walk(node *html.Node, emphasized, linked bool) {
	for child := node.FirstChild; child != nil && !r.finished; child = child.NextSibling {
		switch {
		case child.Type == html.TextNode:
			if strings.TrimSpace(child.Data) != "" {
				r.bold, r.plain = r.bold || emphasized, r.plain || !emphasized
				r.linked, r.unlinked = r.linked || linked, r.unlinked || !linked
			}

			r.line.WriteString(child.Data)
		case child.Type != html.ElementNode || semanticExcluded(child) || r.visible && visuallyHidden(child):
		case r.skipHeading && node == r.root && headingLevel(child) > 0:
		case child.Data == "br":
			r.flush()
		default:
			block := child.Data == "p" || child.Data == "li" || r.divisions && child.Data == "div"
			if block {
				r.flush()
			}

			r.walk(child, emphasized || child.Data == "strong" || child.Data == "b", linked || child.Data == "a")

			if block {
				r.flush()
			}
		}
	}
}

func visuallyHidden(n *html.Node) bool {
	for class := range strings.FieldsSeq(attribute(n, "class")) {
		switch strings.TrimPrefix(strings.TrimPrefix(class, "u-"), "d-") {
		case "visuallyhidden", "visually-hidden", "sr-only":
			return true
		}
	}

	return false
}

func (d structuredExtractor) markupRecipe() ([]candidate, bool, error) {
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
			node["description"] = jsonvalue.FromString(d.semanticMetaValue("description", "og:description"))
		}

		return []candidate{{node: node}}, true, nil
	}

	if node, ok := d.hRecipe(); ok {
		return []candidate{{node: node}}, false, nil
	}

	return nil, false, nil
}
