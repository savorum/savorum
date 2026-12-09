package webrecipe

import (
	"regexp"
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

type cardSpec struct {
	container            string
	wrapper              string
	title                string
	author               string
	yield                string
	ingredientGroup      string
	ingredientGroupName  string
	ingredient           string
	amount               string
	unit                 string
	name                 string
	note                 string
	instructionGroup     string
	instructionGroupName string
	instruction          string
	equipment            string
	equipmentList        string
	notes                string
	notesBody            string
}

var wpRecipeMaker = cardSpec{
	container:            "wprm-recipe",
	wrapper:              "wprm-recipe-container",
	title:                "wprm-recipe-name",
	author:               "wprm-recipe-author",
	yield:                "wprm-recipe-servings",
	ingredientGroup:      "wprm-recipe-ingredient-group",
	ingredientGroupName:  "wprm-recipe-group-name",
	ingredient:           "wprm-recipe-ingredient",
	amount:               "wprm-recipe-ingredient-amount",
	unit:                 "wprm-recipe-ingredient-unit",
	name:                 "wprm-recipe-ingredient-name",
	note:                 "wprm-recipe-ingredient-notes",
	instructionGroup:     "wprm-recipe-instruction-group",
	instructionGroupName: "wprm-recipe-group-name",
	instruction:          "wprm-recipe-instruction",
	equipment:            "wprm-recipe-equipment-name",
	notes:                "wprm-recipe-notes",
}

var tastyRecipes = cardSpec{
	container:        "tasty-recipes",
	title:            "tasty-recipes-title",
	author:           "tasty-recipes-author-name",
	yield:            "tasty-recipes-yield",
	ingredientGroup:  "tasty-recipes-ingredients",
	instructionGroup: "tasty-recipes-instructions",
	equipmentList:    "tasty-recipes-equipment",
	notes:            "tasty-recipes-notes",
	notesBody:        "tasty-recipes-notes-body",
}

var mediavineCreate = cardSpec{
	container:        "mv-create-card",
	author:           "mv-create-author",
	yield:            "mv-create-time-yield",
	equipment:        "mv-create-products-product-name",
	ingredientGroup:  "mv-create-ingredients",
	instructionGroup: "mv-create-instructions",
	title:            "mv-create-title",
	notes:            "mv-create-notes",
	notesBody:        "mv-create-notes-content",
}

type recipeCard struct {
	*cardSpec
	root *html.Node
}

func (d heuristicExtractor) findCard(name string) recipeCard {
	var only recipeCard

	count := 0
	nameKey := textKey(name)

	for _, spec := range []*cardSpec{&wpRecipeMaker, &tastyRecipes, &mediavineCreate} {
		cards := d.classes(d.root, spec.wrapper)
		if len(cards) == 0 {
			cards = d.classes(d.root, spec.container)
		}

		for _, node := range cards {
			if hasClass(node, "wprm-recipe-snippet") {
				continue
			}

			card := recipeCard{cardSpec: spec, root: node}
			if name != "" && textKey(d.text(d.firstClass(node, spec.title))) == nameKey {
				return card
			}

			only = card
			count++
		}
	}

	if count == 1 {
		title := d.text(d.firstClass(only.root, only.title))
		if name != "" && title != "" && !sameTitle(title, name) {
			return recipeCard{}
		}

		return only
	}

	return recipeCard{}
}

func (c recipeCard) enrich(d heuristicExtractor, target *Recipe) {
	if c.root == nil {
		return
	}

	card := c.root
	if len(target.Notes) == 0 {
		body := d.firstClass(card, c.notesBody)

		skipHeading := body == nil && c.notesBody != ""
		if body == nil {
			body = d.firstClass(card, c.notes)
		}

		if body != nil && d.canRead(body) {
			target.Notes = markupLines(body, lineOptions{divisions: true, skipHeading: skipHeading})
		}
	}

	if len(target.Authors) == 0 {
		target.Authors = normalizeAuthors(d.DOMIndex, jsonvalue.FromString(d.text(d.firstClass(card, c.author))))
	}

	if len(target.Yields) == 0 {
		target.Yields = normalizeYields(jsonvalue.FromString(d.text(d.firstClass(card, c.yield))))
	}

	if groups := c.ingredientGroups(d); improvesIngredients(groups, target.IngredientGroups) {
		preserveIngredientText(groups, target.IngredientGroups)
		target.IngredientGroups = groups
		target.warn("ingredients-enriched", "Ingredient groups were read from the page's recipe card.")
	}

	if sections := c.instructionSections(d); improvesInstructions(sections, target.Sections) {
		if merged := mergeSteps(sections, target.Sections); merged != nil {
			sections = merged
		} else if hasStepDetails(target.Sections) {
			sections = nil
		}

		if len(sections) > 0 {
			target.Sections = sections
			target.warn("instructions-enriched", "Instruction groups were read from the page's recipe card.")
		}
	}

	if len(target.Equipment) == 0 {
		target.Equipment = c.equipmentNames(d)
	}
}

func (c recipeCard) equipmentNames(d heuristicExtractor) []string {
	items := d.classes(c.root, c.equipment)
	for _, area := range d.classes(c.root, c.equipmentList) {
		items = append(items, d.tags(area, "li")...)
		for _, product := range d.classes(area, "tasty-link-card") {
			items = append(items, d.tags(product, "p")...)
		}
	}

	var names []string

	for _, item := range items {
		if name := d.text(item); name != "" {
			names = append(names, name)
		}
	}

	return names
}

func (c recipeCard) ingredientGroups(d heuristicExtractor) []IngredientGroup {
	var groups []IngredientGroup

	containers := d.classes(c.root, c.ingredientGroup)
	if len(containers) == 0 && c.ingredient == "" {
		return nil
	}

	if len(containers) == 0 {
		containers = []*html.Node{c.root}
	}

	for _, container := range containers {
		if c.ingredient == "" {
			groups = append(groups, d.listIngredients(container)...)
			continue
		}

		group := IngredientGroup{Title: d.text(d.firstClass(container, c.ingredientGroupName))}

		for _, row := range d.classes(container, c.ingredient) {
			line := trimRowFurniture(d.text(row))
			if looksLikeIngredientHeading(line) {
				if len(group.Ingredients) > 0 {
					groups = append(groups, group)
				}

				group = IngredientGroup{Title: strings.TrimSuffix(line, ":")}

				continue
			}

			ingredient := Ingredient{
				Text:   line,
				Amount: d.text(d.firstClass(row, c.amount)),
				Unit:   d.text(d.firstClass(row, c.unit)),
				Name:   trimNameClosing(d.text(d.firstClass(row, c.name))),
				Note:   trimNoteOpening(d.text(d.firstClass(row, c.note))),
			}
			if ingredient.Text == "" {
				continue
			}

			group.Ingredients = append(group.Ingredients, ingredient)
		}

		if len(group.Ingredients) > 0 {
			groups = append(groups, group)
		}
	}

	return groups
}

var rowFurniture = regexp.MustCompile(`^[\p{Zs}\p{Cf}▢☐☑☒✓✔✅□■◻◼•·▪‣∙*+\-–—]+`)

func trimRowFurniture(value string) string {
	return strings.TrimSpace(rowFurniture.ReplaceAllString(value, ""))
}

var noteOpening = regexp.MustCompile(`^[\p{Zs},;:.\-–—]+`)

func trimNoteOpening(value string) string {
	return strings.TrimSpace(noteOpening.ReplaceAllString(value, ""))
}

var nameClosing = regexp.MustCompile(`[\p{Zs},;:]+$`)

func trimNameClosing(value string) string {
	return strings.TrimSpace(nameClosing.ReplaceAllString(value, ""))
}

func (c recipeCard) instructionSections(d heuristicExtractor) []InstructionSection {
	var sections []InstructionSection

	containers := d.classes(c.root, c.instructionGroup)
	if len(containers) == 0 {
		return nil
	}

	for _, container := range containers {
		if c.instruction == "" {
			sections = append(sections, d.listSections(container, textContent)...)
			continue
		}

		section := InstructionSection{Title: d.text(d.firstClass(container, c.instructionGroupName))}

		for _, row := range d.classes(container, c.instruction) {
			if text := d.text(row); text != "" {
				section.Steps = append(section.Steps, Step{Text: text})
			}
		}

		if len(section.Steps) > 0 {
			sections = append(sections, section)
		}
	}

	return sections
}

type listGroup struct {
	title string
	rows  []string
}

func appendList(groups []listGroup, group listGroup) []listGroup {
	if len(group.rows) == 0 {
		return groups
	}

	return append(groups, group)
}

func (d heuristicExtractor) cardLists(root *html.Node, isRow func(*html.Node) bool, rowText func(*html.Node) string) []listGroup {
	var sections []listGroup

	section := listGroup{}

	var walk func(*html.Node)

	walk = func(n *html.Node) {
		if d.budget.spend(1) != nil || semanticExcluded(n) {
			return
		}

		if title, heading := d.listHeading(n); heading {
			if title != "" {
				sections = appendList(sections, section)
				section = listGroup{title: title}
			}

			return
		}

		row := isRow(n)
		if n.Data == "p" && !row {
			return
		}

		if row {
			if !d.canRead(n) {
				return
			}

			if child := firstElementChild(n); child != nil && headingLevel(child) > 0 && textContent(child) == textContent(n) {
				walk(child)
				return
			}

			if text := rowText(n); text != "" {
				section.rows = append(section.rows, text)
			}

			return
		}

		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)

	return appendList(sections, section)
}

func (d heuristicExtractor) listHeading(n *html.Node) (string, bool) {
	if n.Type != html.ElementNode {
		return "", false
	}

	heading := headingLevel(n) > 0
	if !heading && n.Data != "p" && n.Data != "strong" && n.Data != "b" {
		return "", false
	}

	value := d.text(n)
	if kind, _ := recipetext.Heading(value); kind != "" {
		return "", true
	}

	if value == "" || n.Data == "p" && !looksLikeIngredientHeading(value) && groupHeading(n) == "" {
		return "", false
	}

	return strings.TrimSuffix(value, ":"), true
}

func (d heuristicExtractor) listSections(root *html.Node, rowText func(*html.Node) string) []InstructionSection {
	return instructionSections(d.cardLists(root, func(n *html.Node) bool { return n.Data == "li" }, rowText))
}

func instructionSections(lists []listGroup) []InstructionSection {
	var sections []InstructionSection

	for _, list := range lists {
		section := InstructionSection{Title: list.title}
		for _, row := range list.rows {
			section.Steps = append(section.Steps, Step{Text: row})
		}

		sections = append(sections, section)
	}

	return sections
}

func (d heuristicExtractor) listIngredients(root *html.Node) []IngredientGroup {
	return ingredientGroups(d.cardLists(root, ingredientListRow, ingredientRowText))
}

func ingredientGroups(lists []listGroup) []IngredientGroup {
	var groups []IngredientGroup

	for _, list := range lists {
		group := IngredientGroup{Title: list.title}
		for _, row := range list.rows {
			group.Ingredients = append(group.Ingredients, Ingredient{Text: row})
		}

		groups = append(groups, group)
	}

	return groups
}

// Retain structured wording when the card supplies parts for the same ordered rows.
func preserveIngredientText(groups, existing []IngredientGroup) {
	if countIngredients(groups) != countIngredients(existing) {
		return
	}

	var lines []Ingredient
	for _, g := range existing {
		lines = append(lines, g.Ingredients...)
	}

	index := 0

	for _, g := range groups {
		for i := range g.Ingredients {
			line := &g.Ingredients[i]
			old := lines[index].Text
			index++

			if line.Name == "" && textKey(old) == textKey(line.Text) {
				line.Text = old
				continue
			}

			if line.Name != "" && strings.Contains(normalizeTitle(old), normalizeTitle(line.Name)) &&
				semanticAmount.MatchString(old) && !strings.Contains(normalizeTitle(line.Text), normalizeTitle(old)) {
				line.Text = old
			}
		}
	}
}

func improvesIngredients(candidate, existing []IngredientGroup) bool {
	candidateRows, existingRows := countIngredients(candidate), countIngredients(existing)
	if candidateRows == 0 {
		return false
	}

	if candidateRows < existingRows {
		return false
	}

	if len(existing) == 0 {
		return true
	}

	candidateGroups, existingGroups := namedGroups(candidate), namedGroups(existing)

	return candidateGroups >= existingGroups && (candidateRows > existingRows ||
		candidateGroups > existingGroups || structuredLines(candidate) > structuredLines(existing))
}

func improvesInstructions(candidate, existing []InstructionSection) bool {
	if len(candidate) == 0 {
		return false
	}

	candidateSteps, existingSteps := countSteps(candidate), countSteps(existing)
	if candidateSteps < existingSteps {
		return false
	}

	return candidateSteps > existingSteps && namedSections(candidate) >= namedSections(existing) || namedSections(candidate) > namedSections(existing)
}

func countIngredients(groups []IngredientGroup) int {
	total := 0
	for _, group := range groups {
		total += len(group.Ingredients)
	}

	return total
}

func namedGroups(groups []IngredientGroup) int {
	total := 0

	for _, group := range groups {
		if strings.TrimSpace(group.Title) != "" {
			total++
		}
	}

	return total
}

func (i Ingredient) hasParts() bool { return i.Amount != "" || i.Unit != "" || i.Name != "" }

func structuredLines(groups []IngredientGroup) int {
	total := 0

	for _, group := range groups {
		for _, ingredient := range group.Ingredients {
			if ingredient.hasParts() {
				total++
			}
		}
	}

	return total
}

func countSteps(sections []InstructionSection) int {
	total := 0
	for _, section := range sections {
		total += len(section.Steps) + countSteps(section.Sections)
	}

	return total
}

func namedSections(sections []InstructionSection) int {
	total := 0

	for _, section := range sections {
		if strings.TrimSpace(section.Title) != "" {
			total++
		}

		total += namedSections(section.Sections)
	}

	return total
}

// elementsWithClass matches one class name exactly, so that a lookup for
// wprm-recipe-ingredient does not also return wprm-recipe-ingredient-name.
func elementsWithClass(root *html.Node, class string) []*html.Node {
	if class == "" || root == nil {
		return nil
	}

	needle := " " + strings.ToLower(class) + " "

	var result []*html.Node

	forEachElement(root, func(node *html.Node) {
		if strings.Contains(classList(node), needle) {
			result = append(result, node)
		}
	})

	return result
}

func (d heuristicExtractor) firstClass(root *html.Node, class string) *html.Node {
	found := d.classes(root, class)
	if len(found) == 0 {
		return nil
	}

	return found[0]
}

// Preserve structured step metadata when the visible method includes additional steps.
func mergeSteps(sections, existing []InstructionSection) []InstructionSection {
	if len(existing) != 1 || existing[0].Title != "" || len(existing[0].Sections) != 0 {
		return nil
	}

	merged := slices.Clone(sections)

	remaining := existing[0].Steps
	for g, section := range merged {
		merged[g].Steps = slices.Clone(section.Steps)
		for i, step := range section.Steps {
			if len(remaining) == 0 {
				return merged
			}

			text := strings.TrimSpace(semanticNumber.ReplaceAllString(step.Text, "$1"))

			prior := remaining[0]
			switch {
			case text == prior.Text:
				merged[g].Steps[i] = prior
			case prior.Text != "" && (strings.Contains(text, prior.Text) || text == decodeEntities(prior.Text)):
				prior.Text = text
				merged[g].Steps[i] = prior
			default:
				continue
			}

			remaining = remaining[1:]
		}
	}

	if len(remaining) > 0 {
		return nil
	}

	return merged
}

func hasStepDetails(sections []InstructionSection) bool {
	for _, section := range sections {
		if slices.ContainsFunc(section.Steps, Step.hasDetails) || hasStepDetails(section.Sections) {
			return true
		}
	}

	return false
}

func (step Step) hasDetails() bool {
	return step.Name != "" || step.URL != "" || len(step.Directions)+len(step.Tips)+len(step.Tools)+len(step.Supply)+len(step.Images) > 0
}
