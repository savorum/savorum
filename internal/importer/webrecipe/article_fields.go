package webrecipe

import (
	"strings"

	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

func (d heuristicExtractor) pairedRecipe(warnings *[]Warning, c *semanticCandidate) *Recipe {
	root := c.root

	title := d.heading
	if c.titleLevel == 1 {
		title = c.title
	}

	if root == nil || title == "" || c.unsupportedTable || c.mixedMethod() {
		return nil
	}

	fields := d.fieldRegions(root, root, true)

	headed := d.headedFields(root, title, true)
	if fields["instructions"] == nil && fields["ingredients"] == nil {
		if c.titleLevel == 0 && len(d.tags(d.root, "h1")) == 0 {
			return nil
		}

		if len(headed.ingredients)+len(headed.method) == 0 && c.ingredientMarkers != 0 && !c.implicitMethod {
			return nil
		}
	}

	if c.uncertain && d.competingHeading(root, title) {
		return nil
	}

	groups := d.boundedIngredients(c, headed.ingredients, fields["ingredients"])

	method := headed.method
	if len(method) == 0 && fields["instructions"] != nil {
		method = d.visibleMethod(fields["instructions"], nil)
	}

	if len(method) == 0 && len(groups) > 0 {
		method = d.recipeParagraphs(root, title)
		if len(method) == 0 && c.implicitMethod && !c.uncertain && c.amounts >= 3 && c.procedures >= 2 && c.procedures == countSteps(c.sections) {
			return d.semanticReading(warnings, c)
		}
	}

	if len(method) == 0 && c.instructionMarkers == 1 && !c.uncertain {
		method = c.sections
	}

	if result := d.readFields(warnings, title, groups, method); result != nil {
		return result
	}

	if !c.uncertain && c.listSteps && c.procedures >= 2 && c.procedures == countSteps(method) &&
		fields["ingredients"] != nil && fields["instructions"] != nil && countIngredients(groups) >= 2 {
		return d.semanticReading(warnings, &semanticCandidate{title: title, groups: groups, sections: method})
	}

	return nil
}

func (c *semanticCandidate) mixedMethod() bool {
	if c.paragraphSteps && c.listSteps {
		for _, block := range c.blocks {
			if next := nextElement(block.node); block.node.Data == "p" && !block.end && next != nil && next.Data == "ol" && semanticProcedure(semanticPlain(block.text)) {
				return true
			}
		}
	}

	return false
}

func (d heuristicExtractor) competingHeading(root *html.Node, title string) bool {
	for _, h := range d.tags(root, "h1") {
		if d.visibleRecipeField(h, root) && !sameTitle(title, d.text(h)) {
			return true
		}
	}

	return false
}

func (d heuristicExtractor) labelledRecipe(warnings *[]Warning) *Recipe {
	if d.root == nil {
		return nil
	}

	fields := d.fieldRegions(d.root, nil, true)

	method := fields["instructions"]
	if method == nil {
		if multi := d.multiPartLabelledRecipe(warnings); multi != nil {
			return multi
		}

		return d.tabbedRecipe(warnings)
	}

	var groups []IngredientGroup
	if region := fields["ingredients"]; region != nil {
		groups = d.listIngredients(region)
	} else {
		root := nearestArticle(method)
		if root == nil {
			root = d.root
		}

		groups = d.parallelMeasures(root)
		if len(groups) == 0 {
			groups = d.nearbyIngredientLists(method)
		}
	}

	if ingredients := fields["ingredients"]; ingredients != nil && nearestArticle(ingredients) != nearestArticle(method) {
		return nil
	}

	title := d.heading

	if article := nearestArticle(method); article != nil {
		for _, heading := range d.tags(article, "h1") {
			if visibleWithin(heading, article) && !sameTitle(title, d.text(heading)) {
				return nil
			}
		}
	}

	r := d.readFields(warnings, title, groups, d.visibleMethod(method, nil))
	if r != nil {
		r.scopedFields = true
	}

	return r
}

func (d heuristicExtractor) tabbedRecipe(warnings *[]Warning) *Recipe {
	title := d.heading

	root := d.recipeFieldRoot(&Recipe{Name: title})
	if root == nil {
		return nil
	}

	panel := d.ingredientTabPanel(root)
	if panel == nil {
		return nil
	}

	var lists []listGroup

	for list := range d.descendants(panel) {
		if list.Data != "ul" && list.Data != "ol" {
			continue
		}

		if (list.Parent == panel || hasClass(list, "ingredient-list")) && d.visibleRecipeField(list, panel) {
			lists = appendList(lists, listGroup{rows: d.directListRows(list, "ingredients")})
		}
	}

	var method *html.Node

	for heading := range d.descendants(root) {
		if headingLevel(heading) < 2 {
			continue
		}

		section := heading.Parent
		if section.Data != "section" || firstElementChild(section) != heading || nearestArticle(section) != nearestArticle(panel) || !d.visibleRecipeField(heading, root) {
			continue
		}

		kind, _ := fieldHeading(d.text(heading), title, headingLevel(heading), true)
		if kind == "instructions" {
			if method != nil {
				return nil
			}

			method = section
		}
	}

	if method == nil {
		return nil
	}

	r := d.readFields(warnings, title, ingredientGroups(lists), d.panelMethod(method))
	if r != nil {
		r.scopedFields = true
	}

	return r
}

func (d heuristicExtractor) ingredientTabPanel(root *html.Node) *html.Node {
	var tab *html.Node

	for node := range d.descendants(root) {
		if attribute(node, "role") != "tab" || attribute(node, "id") == "" || attribute(node, "aria-controls") == "" || hiddenMarkup(node) || !d.visibleRecipeField(node.Parent, root) {
			continue
		}

		kind, _ := recipetext.Heading(d.text(node))
		if kind == "ingredients" {
			if tab != nil {
				return nil
			}

			tab = node
		}
	}

	if tab == nil {
		return nil
	}

	var panel *html.Node

	for node := range d.descendants(root) {
		if attribute(node, "role") != "tabpanel" || attribute(node, "id") != attribute(tab, "aria-controls") || attribute(node, "aria-labelledby") != attribute(tab, "id") || !d.visibleRecipeField(node, root) {
			continue
		}

		if panel != nil || nearestArticle(node) != nearestArticle(tab) {
			return nil
		}

		panel = node
	}

	return panel
}

func (d heuristicExtractor) readFields(warnings *[]Warning, title string, groups []IngredientGroup, sections []InstructionSection) *Recipe {
	candidate := semanticCandidate{title: title, locale: d.language, groups: groups, sections: sections, ingredientMarkers: 1, instructionMarkers: 1}
	for _, group := range groups {
		for _, item := range group.Ingredients {
			if d.budget.spend(1+len(item.Text)) != nil {
				return nil
			}

			if candidate.statesAmount(item.Text) {
				candidate.amounts++
			}
		}
	}

	for _, section := range sections {
		for _, step := range section.Steps {
			if semanticProcedure(plainStep(step.Text)) {
				candidate.procedures++
			}
		}
	}

	if !candidate.strong() {
		return nil
	}

	return d.semanticReading(warnings, &candidate)
}

// splitArticleRecipe pairs an <article> holding only the recipe method with
// an explicitly headed, measured ingredient list in a direct sibling <aside>
// on a single-recipe page.
func (d heuristicExtractor) splitArticleRecipe(warnings *[]Warning, c *semanticCandidate) *Recipe {
	if c.root == nil || d.root == nil || d.heading == "" || d.competingHeading(d.root, d.heading) {
		return nil
	}

	title := d.heading
	if c.titleLevel == 1 {
		title = c.title
	}

	inside := d.headedFields(c.root, title, true)
	if len(inside.ingredients) > 0 || len(inside.method) == 0 {
		return nil
	}

	groups := d.siblingAsideIngredients(c.root, title)
	if len(groups) == 0 {
		return nil
	}

	return d.readFields(warnings, title, groups, inside.method)
}

// siblingAsideIngredients reads an explicitly headed, measured ingredient list
// from a direct sibling <aside> when an <article> holds only the recipe method.
func (d heuristicExtractor) siblingAsideIngredients(article *html.Node, title string) []IngredientGroup {
	if article == nil || article.Parent == nil {
		return nil
	}

	for sibling := range childElements(article.Parent, "aside") {
		if found := d.headedFields(sibling, title, true); len(found.ingredients) > 0 {
			return found.ingredients
		}
	}

	return nil
}

// multiPartLabelledRecipe handles single-recipe pages that interleave multiple
// sibling ingredients and instructions blocks (such as dish, sauce, and topping)
// under one <main> or <article>.
func (d heuristicExtractor) multiPartLabelledRecipe(warnings *[]Warning) *Recipe {
	if d.root == nil || d.heading == "" || d.competingHeading(d.root, d.heading) {
		return nil
	}

	scope := d.soleLandmark()
	if scope == nil {
		return nil
	}

	var (
		groups   []IngredientGroup
		sections []InstructionSection
		ingCount int
		insCount int
	)

	for child := scope.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || d.subtrees[child].excluded {
			continue
		}

		switch elementFieldClass(child) {
		case "ingredients":
			if part := d.listIngredients(child); len(part) > 0 {
				groups = append(groups, part...)
				ingCount++
			}
		case "instructions":
			if part := d.visibleMethod(child, nil); len(part) > 0 {
				sections = append(sections, part...)
				insCount++
			}
		}
	}

	if ingCount < 2 || insCount < 2 {
		return nil
	}

	r := d.readFields(warnings, d.heading, groups, sections)
	if r != nil {
		r.scopedFields = true
	}

	return r
}

func (d heuristicExtractor) soleLandmark() *html.Node {
	for _, tag := range []string{"main", "article"} {
		var scope *html.Node

		for _, node := range d.tags(d.root, tag) {
			if !visibleWithin(node, d.root) {
				continue
			}

			if scope != nil {
				scope = nil
				break
			}

			scope = node
		}

		if scope != nil {
			return scope
		}
	}

	return nil
}

func elementFieldClass(node *html.Node) string {
	for class := range strings.FieldsSeq(attribute(node, "class")) {
		if f := classField(class, true); f == "ingredients" || f == "instructions" {
			return f
		}
	}

	return ""
}

// headinglessRecipe recognizes a single-recipe page whose title heading is
// followed directly by a measured ingredient list and procedural paragraphs,
// without separate "Ingredients" or "Method" headings.
func (d heuristicExtractor) headinglessRecipe(warnings *[]Warning) *Recipe {
	if d.root == nil {
		return nil
	}

	pageTitle := d.pageRecipeTitle()
	if pageTitle == "" {
		return nil
	}

	var (
		matched    *Recipe
		candidates int
	)

	for node := range d.descendants(d.root) {
		level := headingLevel(node)
		if level == 0 || level > 3 || !visibleWithin(node, d.root) {
			continue
		}

		list := nextNonEmptyElement(node, d)
		if list == nil || list.Data != "ul" || !d.canRead(list) {
			continue
		}

		group := measuredList(list, false)
		if len(group.Ingredients) < 3 {
			continue
		}

		rows := d.paragraphRows(list)
		if len(rows) < 2 {
			continue
		}

		candidates++
		if candidates > 1 {
			return nil
		}

		label := d.text(node)
		if !matchesPageRecipeTitle(pageTitle, label) || !hasCookingProcedure(rows) {
			continue
		}

		if r := d.readFields(warnings, label, []IngredientGroup{group}, instructionSections([]listGroup{{rows: rows}})); r != nil {
			r.scopedFields = true
			matched = r
		}
	}

	return matched
}

func hasCookingProcedure(rows []string) bool {
	for _, row := range rows {
		if len(recipetext.Timings(row)) > 0 {
			return true
		}

		for sentence := range strings.SplitSeq(row, ". ") {
			if recipetext.InstructionStart(strings.TrimSpace(sentence)) {
				return true
			}
		}
	}

	return false
}

func (d heuristicExtractor) pageRecipeTitle() string {
	for _, key := range []string{"og:title", "twitter:title"} {
		if value := d.semanticMetaValue(key); value != "" {
			return value
		}
	}

	for _, t := range d.tags(d.root, "title") {
		if text := d.text(t); text != "" {
			return text
		}
	}

	return d.heading
}

func matchesPageRecipeTitle(pageTitle, heading string) bool {
	if sameTitle(pageTitle, heading) {
		return true
	}

	// Compare after stripping a leading category/label prefix before ":".
	_, pRest, pCut := strings.Cut(pageTitle, ":")

	_, hRest, hCut := strings.Cut(heading, ":")
	if pCut && hCut {
		return sameTitle(strings.TrimSpace(pRest), strings.TrimSpace(hRest))
	}

	return false
}

func nextNonEmptyElement(node *html.Node, d heuristicExtractor) *html.Node {
	for n := nextElement(node); n != nil; n = nextElement(n) {
		if n.Data == "hr" || n.Data == "p" && d.text(n) == "" {
			continue
		}

		return n
	}

	return nil
}
