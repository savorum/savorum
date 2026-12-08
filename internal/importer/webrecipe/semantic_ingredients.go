package webrecipe

import (
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

func (c *semanticCandidate) namesGroup(text string) bool {
	title := strings.TrimSuffix(semanticPlain(text), ":")

	return slices.ContainsFunc(c.groups, func(group IngredientGroup) bool {
		return group.Title != "" && strings.EqualFold(strings.TrimSuffix(group.Title, ":"), title)
	})
}

func semanticGroupLabel(block semanticBlock, blocks []semanticBlock, index int) bool {
	text := collapseSpace(block.text)
	if text == "" || len(text) > 100 || semanticAmount.MatchString(text) || semanticNumber.MatchString(text) {
		return false
	}

	if index+1 >= len(blocks) || (blocks[index+1].node.Data != "ul" && blocks[index+1].node.Data != "ol") {
		return false
	}

	between := index > 0 && (blocks[index-1].node.Data == "ul" || blocks[index-1].node.Data == "ol") &&
		len(strings.Fields(text)) <= 4 && !strings.ContainsAny(text, ".!?")

	return block.level > 0 || strings.HasSuffix(text, ":") || between || semanticEmphasized(block)
}

func semanticEmphasized(block semanticBlock) bool {
	text := collapseSpace(block.text)

	for _, strong := range append(elementsByTag(block.node, "strong"), elementsByTag(block.node, "b")...) {
		if collapseSpace(textContent(strong)) == text {
			return true
		}
	}

	return false
}

func (c *semanticCandidate) readIngredients(d *document, list *html.Node, title string) error {
	group := IngredientGroup{Title: title}

	for row := list.FirstChild; row != nil; row = row.NextSibling {
		if row.Type == html.ElementNode && (row.Data == "ul" || row.Data == "ol") && row.Data == list.Data {
			if err := c.readIngredients(d, row, title); err != nil {
				return err
			}

			continue
		}

		if !c.semanticEntry(row) {
			continue
		}

		text, err := d.semanticText(row, true)
		if err != nil {
			return err
		}

		nested, err := d.semanticNestedLists(row)
		if err != nil {
			return err
		}

		if len(nested) > 0 {
			if err := c.readNestedOrNote(d, &group, text, title, nested); err != nil {
				return err
			}

			continue
		}

		if text != "" && !recipetext.ServingLine(semanticPlain(text)) {
			c.addIngredient(&group, semanticPlain(text))
		}
	}

	if len(group.Ingredients) > 0 {
		c.groups = append(c.groups, group)
	}

	return nil
}

func (c *semanticCandidate) addIngredient(group *IngredientGroup, text string) {
	group.Ingredients = append(group.Ingredients, Ingredient{Text: text})
	if c.statesAmount(text) {
		c.amounts++
	}
}

func (c *semanticCandidate) readNestedOrNote(d *document, group *IngredientGroup, text, title string, nested []*html.Node) error {
	if c.statesAmount(text) {
		if notes, ok, err := d.nestedIngredientNotes(nested); err != nil {
			return err
		} else if ok {
			c.addIngredient(group, semanticPlain(text+" ("+strings.Join(notes, "; ")+")"))
			return nil
		}
	}

	if len(group.Ingredients) > 0 {
		c.groups = append(c.groups, *group)
		*group = IngredientGroup{Title: title}
	}

	nestedTitle := text
	if title != "" && text != "" {
		nestedTitle = title + " · " + text
	}

	return c.readNestedIngredients(d, nested, nestedTitle)
}

func (d *document) semanticNestedLists(root *html.Node) ([]*html.Node, error) {
	var (
		lists []*html.Node
		walk  func(*html.Node) error
	)

	walk = func(node *html.Node) error {
		if semanticExcluded(node) {
			return nil
		}

		if err := d.budget.spend(1); err != nil {
			return err
		}

		if node.Data == "ul" || node.Data == "ol" {
			lists = append(lists, node)
			return nil
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := walk(child); err != nil {
				return err
			}
		}

		return nil
	}

	err := walk(root)

	return lists, err
}

func (c *semanticCandidate) readNestedIngredients(d *document, lists []*html.Node, title string) error {
	if title == "" || semanticAmount.MatchString(title) {
		c.uncertain = true
	}

	for _, list := range lists {
		if err := c.readIngredients(d, list, title); err != nil {
			return err
		}
	}

	return nil
}

// nestedIngredientNotes returns short annotation items inside a single nested
// list attached to a measured ingredient row (such as a prep note or swap).
func (d *document) nestedIngredientNotes(lists []*html.Node) ([]string, bool, error) {
	if len(lists) != 1 {
		return nil, false, nil
	}

	var notes []string

	for child := lists[0].FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "li" || semanticExcluded(child) {
			continue
		}

		text, err := d.semanticText(child, true)
		if err != nil {
			return nil, false, err
		}

		note := semanticPlain(text)
		if note == "" || semanticLong(note) {
			return nil, false, nil
		}

		notes = append(notes, note)
		if len(notes) > 2 {
			return nil, false, nil
		}
	}

	return notes, len(notes) > 0, nil
}

// Allow columns for an ingredient name, amount, and unit or note.
const maximumIngredientColumns = 3

func (c *semanticCandidate) readTableIngredients(d *document, table *html.Node, title string) bool {
	group := IngredientGroup{Title: title}
	read := false

	for _, row := range d.ingredientTableRows(table) {
		if len(row) > maximumIngredientColumns {
			return false
		}

		line := strings.Join(slices.DeleteFunc(row, func(cell string) bool { return cell == "" }), " ")

		switch {
		case line == "":
		case len(row) == 1 && !c.statesAmount(line):
			if len(group.Ingredients) > 0 {
				c.groups = append(c.groups, group)
			}

			group = IngredientGroup{Title: strings.TrimSuffix(line, ":")}
		default:
			group.Ingredients = append(group.Ingredients, Ingredient{Text: line})
			read = true

			if c.statesAmount(line) {
				c.amounts++
			}
		}
	}

	if len(group.Ingredients) > 0 {
		c.groups = append(c.groups, group)
	}

	return read
}

func (d *document) ingredientTableRows(table *html.Node) [][]string {
	var rows [][]string

	text := func(node *html.Node) string {
		value, err := d.semanticText(node, false)
		if err != nil {
			return ""
		}

		return collapseSpace(semanticPlain(value))
	}

	if table.Data == "dl" {
		for _, term := range elementsByTag(table, "dt") {
			row := []string{text(term)}

			for next := term.NextSibling; next != nil && (next.Type != html.ElementNode || next.Data != "dt"); next = next.NextSibling {
				if next.Type == html.ElementNode && next.Data == "dd" {
					row = append(row, text(next))
				}
			}

			rows = append(rows, row)
		}
	} else {
		for _, tableRow := range elementsByTag(table, "tr") {
			var row []string

			for cell := tableRow.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
					row = append(row, text(cell))
				}
			}

			rows = append(rows, row)
		}
	}

	return rows
}

func (c *semanticCandidate) readParagraphIngredients(text string, node *html.Node, group string) bool {
	ingredients := IngredientGroup{Title: group}
	ended := false

	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if recipetext.OtherHeading(semanticPlain(line)) {
			ended = true
			break
		}

		if recipetext.ServingLine(semanticPlain(line)) {
			continue
		}

		if label, found := strings.CutSuffix(line, ":"); found && !semanticAmount.MatchString(line) && len(strings.Fields(label)) <= 5 {
			if len(ingredients.Ingredients) > 0 {
				c.addParagraphGroup(ingredients)
			}

			ingredients = IngredientGroup{Title: semanticPlain(label)}

			continue
		}

		ingredients.Ingredients = append(ingredients.Ingredients, Ingredient{Text: line})

		amount := c.statesAmount(line)

		switch {
		case semanticLinkedOnly(node) || semanticProse(line) && (!amount || semanticLong(line)):
			c.uncertain = true
		case amount:
			c.amounts++
		}
	}

	if len(ingredients.Ingredients) > 0 {
		c.addParagraphGroup(ingredients)
	}

	return ended
}

func (c *semanticCandidate) addParagraphGroup(group IngredientGroup) {
	if last := len(c.groups) - 1; last >= 0 && c.groups[last].Title == group.Title {
		c.groups[last].Ingredients = append(c.groups[last].Ingredients, group.Ingredients...)
		return
	}

	c.groups = append(c.groups, group)
}

func (c *semanticCandidate) statesAmount(line string) bool {
	if semanticStatesAmount(line) {
		return true
	}

	parsed := ingredientparser.ParseDetailed(semanticPlain(line), "", c.locale)

	return len(parsed.Ambiguities) > 0 || parsed.Ingredient.Quantity != nil && parsed.Ingredient.Quantity.Kind != recipe.QuantityOpaque
}

func semanticStatesAmount(line string) bool {
	line = strings.TrimLeft(line, semanticBullets+" \t")

	return semanticAmount.MatchString(line) || semanticTrailingAmount.MatchString(line)
}

func (d *document) boundedIngredients(c *semanticCandidate, groups []IngredientGroup, region *html.Node) []IngredientGroup {
	if len(groups) > 0 {
		return groups
	}

	if region != nil {
		if groups = d.listIngredients(region); len(groups) > 0 {
			return groups
		}
	}

	if c.ingredientMarkers == 1 && !c.unplacedMeasure {
		return c.groups
	}

	if c.ingredientMarkers == 0 && c.instructionMarkers == 1 && !c.uncertain && len(c.sections) > 0 {
		if found := d.measuredIngredientLists(c.root); countIngredients(found) >= 3 {
			return found
		}
	}

	return nil
}

// measuredIngredientLists collects measured <ul> groups sharing one container
// inside root when an article has an explicit method section but no heading
// above its ingredients.
func (d *document) measuredIngredientLists(root *html.Node) []IngredientGroup {
	var (
		groups []IngredientGroup
		parent *html.Node
	)

	for _, list := range d.tags(root, "ul") {
		if !visibleWithin(list, root) || len(d.tags(list, "ul")) > 1 {
			continue
		}

		if !d.canRead(list) {
			return nil
		}

		group := measuredList(list)
		if len(group.Ingredients) < 2 {
			continue
		}

		if parent != nil && list.Parent != parent {
			return nil
		}

		parent = list.Parent

		groups = append(groups, group)
	}

	return groups
}

func (d *document) nearbyIngredientLists(method *html.Node) []IngredientGroup {
	owner := nearestArticle(method)
	if owner == method {
		owner = nearestArticle(method.Parent)
	}

	var groups []IngredientGroup

	for child := method; child.Parent != nil; child = child.Parent {
		parent := child.Parent
		if parent.Data == "body" || parent.Data == "html" {
			break
		}

		for sibling := parent.FirstChild; sibling != nil; sibling = sibling.NextSibling {
			if d.budget.spend(1) != nil {
				return nil
			}

			if sibling == child || sibling.Type != html.ElementNode || semanticExcluded(sibling) {
				continue
			}

			groups = append(groups, d.nearbyMeasuredGroups(sibling, parent, owner)...)
		}

		if countIngredients(groups) >= 3 {
			return groups
		}

		if semanticEntryRegion(parent) || parent.Data == "main" {
			break
		}
	}

	return nil
}

func (d *document) nearbyMeasuredGroups(root, parent, owner *html.Node) []IngredientGroup {
	var groups []IngredientGroup

	for _, list := range d.tags(root, "ul") {
		if nearestArticle(list) != owner || !visibleWithin(list, parent) || len(d.tags(list, "ul")) > 1 {
			continue
		}

		if !d.canRead(list) {
			return nil
		}

		if group := measuredList(list); len(group.Ingredients) > 0 {
			groups = append(groups, group)
		}
	}

	if len(groups) > 0 {
		return groups
	}

	seen := map[*html.Node]bool{}
	for node := range d.descendants(root) {
		if checkboxIngredientContent(node) == nil || seen[node.Parent] {
			continue
		}

		list := node.Parent
		seen[list] = true

		if nearestArticle(list) != owner || !visibleWithin(list, parent) || !d.canRead(list) {
			continue
		}

		if group := measuredCheckboxList(list); len(group.Ingredients) > 0 {
			groups = append(groups, group)
		}
	}

	return groups
}

func measuredCheckboxList(list *html.Node) IngredientGroup {
	group := IngredientGroup{Title: listTitle(list)}
	amounts := 0

	for row := list.FirstChild; row != nil; row = row.NextSibling {
		if checkboxIngredientContent(row) == nil {
			continue
		}

		line := ingredientRowText(row)
		if line == "" || semanticProse(line) && !semanticStatesAmount(line) {
			return IngredientGroup{}
		}

		group.Ingredients = append(group.Ingredients, Ingredient{Text: line})
		if semanticStatesAmount(line) {
			amounts++
		}
	}

	if amounts*2 < len(group.Ingredients) {
		return IngredientGroup{}
	}

	return group
}

func measuredList(list *html.Node) IngredientGroup {
	group := IngredientGroup{Title: listTitle(list)}
	amounts := 0

	for row := list.FirstChild; row != nil; row = row.NextSibling {
		if row.Type != html.ElementNode || row.Data != "li" {
			continue
		}

		line := ingredientRowText(row)
		if line == "" || semanticProse(line) && !semanticStatesAmount(line) || semanticLinkedOnly(row) && len(group.Ingredients) == 0 {
			return IngredientGroup{}
		}

		group.Ingredients = append(group.Ingredients, Ingredient{Text: line})
		if semanticStatesAmount(line) {
			amounts++
		}
	}

	if amounts*2 < len(group.Ingredients) {
		return IngredientGroup{}
	}

	return group
}
