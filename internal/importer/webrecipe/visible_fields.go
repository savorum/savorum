package webrecipe

import (
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

type fieldRegions map[string]*html.Node

func (d heuristicExtractor) visibleRecipeField(node, root *html.Node) bool {
	for n := node; n != nil; n = n.Parent {
		if n == root {
			return true
		}

		if d.budget.spend(1) != nil || semanticEntryRegion(n) || d.subtrees[n].excluded {
			return false
		}
	}

	return false
}

func (d heuristicExtractor) fieldRegions(root, scope *html.Node, standalone bool) fieldRegions {
	fields := fieldRegions{}
	texts := map[string]string{}

	var walk func(*html.Node) bool

	walk = func(node *html.Node) bool {
		if d.budget.spend(1) != nil {
			return false
		}

		if node == nil || d.subtrees[node].excluded || scope != nil && node != scope && semanticEntryRegion(node) {
			return true
		}

		switch node.Data {
		case "article", "section", "div", "ul", "ol", "dl", "table", "li", "span", "p":
			for class := range strings.FieldsSeq(attribute(node, "class") + " " + attribute(node, "id")) {
				field := classField(class, standalone)
				if field == "" {
					continue
				}

				if !d.recordField(fields, texts, field, node) {
					return false
				}
			}
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if !walk(child) {
				return false
			}
		}

		return true
	}
	if !walk(root) {
		return nil
	}

	return fields
}

func (d heuristicExtractor) recordField(fields fieldRegions, texts map[string]string, field string, node *html.Node) bool {
	prior, seen := fields[field]
	switch {
	case !seen:
		fields[field] = node
	case prior != nil && !withinNode(node, prior):
		if _, ok := texts[field]; !ok {
			texts[field] = d.text(prior)
		}

		value := d.text(node)
		if d.budget.spend(len(value)) != nil {
			return false
		}

		if texts[field] != value {
			fields[field] = nil
		}
	}

	return true
}

func classField(class string, standalone bool) string {
	block, element, bem := strings.Cut(class, "__")
	if !bem {
		return fieldClassName(class, standalone)
	}

	if field := fieldClassName(element, standalone); field != "" {
		return field
	}

	if element == "list" && strings.HasSuffix(strings.ToLower(block), "ingredients") {
		return "ingredients"
	}

	return ""
}

func fieldClassName(class string, standalone bool) string {
	class = strings.ToLower(strings.ReplaceAll(class, "_", "-"))
	if standalone && class == "preparation" {
		return "instructions"
	}

	switch class {
	case "ingredients-wrapper", "ingredientlist", "ingredients", "ingredients-wrap", "ingredients-list", "table-ingredients", "recipe-ingredients", "ingredient-list":
		return "ingredients"
	case "recipe-preparation", "instructions", "steps", "method", "directions", "recipe-method", "recipe-steps", "recipe-instructions", "instructions-container":
		return "instructions"
	case "recipe-author-name":
		return "author"
	case "servings", "recipe-yield", "recipe-servings":
		return "yield"
	case "equipment", "utensils", "recipe-equipment":
		return "equipment"
	default:
		return ""
	}
}

func (d heuristicExtractor) supplementFromVisibleFields(r *Recipe, root *html.Node) {
	if r.ReviewText != "" {
		return
	}

	fields := d.fieldRegions(root, root, false)
	d.supplementMetadata(r, fields)

	if !r.scopedFields {
		d.supplementLists(r, root, fields)
	}

	d.confirmStepWording(r, root)

	r.IngredientGroups = d.mergeVisibleIngredients(d.parallelMeasures(root), r.IngredientGroups)
}

func (d heuristicExtractor) supplementLists(r *Recipe, root *html.Node, fields fieldRegions) {
	headed := d.headedFields(root, r.Name, false)
	r.IngredientGroups = d.mergeVisibleIngredients(headed.ingredients, r.IngredientGroups)

	if countSteps(headed.method) > r.stepCount() {
		r.completeMethod(headed.method)
	}

	if region := fields["ingredients"]; region != nil {
		groups := d.listIngredients(region)
		r.IngredientGroups = d.mergeVisibleIngredients(groups, r.IngredientGroups)
	}

	if region := fields["instructions"]; region != nil {
		r.completeMethod(d.visibleMethod(region, r.Sections))
	}
}

func (r *Recipe) completeMethod(sections []InstructionSection) {
	if len(sections) == 0 {
		return
	}

	if r.stepCount() == 0 || r.methodRepeatsSummary() {
		r.Sections = sections
		return
	}

	if merged := mergeSteps(sections, r.Sections); merged != nil {
		r.Sections = merged
	}
}

func (d heuristicExtractor) recipeFieldRoot(recipe *Recipe) *html.Node {
	var scope *html.Node

	competing := map[*html.Node]bool{}

	for _, h := range d.tags(d.root, "h1") {
		titleText := d.text(h)
		if !visibleWithin(h, d.root) || titleText == "" {
			continue
		}

		owner := nearestArticle(h)
		if !sameTitle(recipe.Name, titleText) {
			competing[owner] = true
			continue
		}

		if owner == nil {
			continue
		}

		if scope != nil && owner != scope {
			return nil
		}

		scope = owner
	}

	if len(competing) > 0 && !recipe.Usable() {
		return nil
	}

	if scope != nil {
		if competing[scope] {
			return nil
		}

		return scope
	}

	// Some pages put the title in a banner above the recipe article.
	name, _, _ := strings.Cut(textKey(recipe.Name), " - ")
	prefix := wordKey(name) + " "

	for _, h := range d.tags(d.root, "h2") {
		owner := nearestArticle(h)
		if owner == nil || !semanticEntryRegion(owner) || !visibleWithin(h, d.root) || !strings.HasPrefix(wordKey(d.text(h))+" ", prefix) {
			continue
		}

		if scope != nil && scope != owner {
			return nil
		}

		scope = owner
	}

	if scope != nil {
		return scope
	}

	if len(competing) > 0 {
		if owner, ok := d.singlePageTitleRoot(recipe.Name); ok && recipe.Usable() {
			return owner
		}

		return nil
	}

	return d.root
}

// singlePageTitleMatch reports whether the page has a single visible <h1> whose
// words match the structured recipe name in order.
func (d heuristicExtractor) singlePageTitleMatch(name string) bool {
	_, ok := d.singlePageTitleRoot(name)
	return ok
}

// singlePageTitleRoot returns the owning article (or d.root) when the page has
// exactly one visible <h1> without competing headings and every word of the
// shorter title appears in order inside the longer one.
func (d heuristicExtractor) singlePageTitleRoot(name string) (*html.Node, bool) {
	if name == "" || d.root == nil {
		return nil, false
	}

	var (
		only     string
		onlyNode *html.Node
	)

	count := 0

	for _, h := range d.tags(d.root, "h1") {
		titleText := d.text(h)
		if !visibleWithin(h, d.root) || titleText == "" {
			continue
		}

		only = titleText
		onlyNode = h
		count++
	}

	if count != 1 {
		return nil, false
	}

	a, b := strings.Fields(wordKey(name)), strings.Fields(wordKey(only))
	if !containsOrderedWords(a, b) && !containsOrderedWords(b, a) {
		return nil, false
	}

	if owner := nearestArticle(onlyNode); owner != nil {
		return owner, true
	}

	return d.root, true
}

func containsOrderedWords(haystack, needle []string) bool {
	if len(needle) < 2 || len(needle) >= len(haystack) {
		return false
	}

	j := 0
	for _, word := range haystack {
		if word == needle[j] {
			j++
			if j == len(needle) {
				return true
			}
		}
	}

	return false
}

// confirmStepWording decodes double-escaped HTML entities in structured steps
// only when the visible page confirms the decoded wording.
func (d heuristicExtractor) confirmStepWording(r *Recipe, root *html.Node) {
	if !sectionsHaveEncodedEntities(r.Sections) || !d.canRead(root) {
		return
	}

	pageWords := wordKey(d.text(root))
	if pageWords == "" || d.budget.spend(len(pageWords)) != nil {
		return
	}

	confirmSectionWording(r.Sections, " "+pageWords+" ")
}

func sectionsHaveEncodedEntities(sections []InstructionSection) bool {
	for _, section := range sections {
		for _, step := range section.Steps {
			if strings.ContainsRune(step.Text, '&') && decodeEntities(step.Text) != step.Text {
				return true
			}
		}

		if sectionsHaveEncodedEntities(section.Sections) {
			return true
		}
	}

	return false
}

func confirmSectionWording(sections []InstructionSection, pageWords string) {
	for i := range sections {
		for j := range sections[i].Steps {
			text := sections[i].Steps[j].Text
			if !strings.ContainsRune(text, '&') {
				continue
			}

			decoded := decodeEntities(text)
			if decoded == text {
				continue
			}

			key := wordKey(decoded)
			if key != "" && strings.Contains(pageWords, " "+key+" ") {
				sections[i].Steps[j].Text = decoded
			}
		}

		confirmSectionWording(sections[i].Sections, pageWords)
	}
}

func (d heuristicExtractor) supplementMetadata(r *Recipe, fields fieldRegions) {
	if len(r.Authors) == 0 {
		r.Authors = normalizeAuthors(d.DOMIndex, jsonvalue.FromString(d.text(fields["author"])))
	}

	if len(r.Yields) == 0 && fields["yield"] != nil {
		text := d.text(fields["yield"])
		if kind, value := recipetext.Fact(text); kind == recipetext.FactYield {
			r.Yields = normalizeYields(jsonvalue.FromString(value))
		} else if bareNumber.MatchString(text) || recipetext.ServingLine(text) {
			r.Yields = normalizeYields(jsonvalue.FromString(text))
		}
	}

	if len(r.Equipment) == 0 {
		for _, item := range d.tags(fields["equipment"], "li") {
			if value := d.text(item); value != "" {
				r.Equipment = append(r.Equipment, value)
			}
		}
	}
}

func (d heuristicExtractor) visibleMethod(region *html.Node, existing []InstructionSection) []InstructionSection {
	if len(existing) != 1 || len(existing[0].Steps) == 0 {
		return d.methodSections(region, textContent)
	}

	known := make(map[string]bool, len(existing[0].Steps))
	for _, step := range existing[0].Steps {
		known[step.Text] = true
	}

	return d.methodSections(region, func(row *html.Node) string {
		if paragraphs := d.tags(row, "p"); len(paragraphs) == 1 {
			if text := d.text(paragraphs[0]); known[text] {
				return text
			}
		}

		return d.text(row)
	})
}

func (d heuristicExtractor) methodSections(region *html.Node, rowText func(*html.Node) string) []InstructionSection {
	var steps []Step

	for _, node := range d.classes(region, "step") {
		if visibleWithin(node, region) {
			if text := d.text(node); text != "" {
				steps = append(steps, Step{Text: text})
			}
		}
	}

	if len(steps) > 0 {
		return []InstructionSection{{Steps: steps}}
	}

	if sections := d.listSections(region, rowText); len(sections) > 0 {
		return sections
	}

	for _, p := range d.tags(region, "p") {
		if text := d.text(p); visibleWithin(p, region) && semanticProcedure(text) {
			steps = append(steps, Step{Text: text})
		}
	}

	if len(steps) > 0 {
		return []InstructionSection{{Steps: steps}}
	}

	return nil
}
