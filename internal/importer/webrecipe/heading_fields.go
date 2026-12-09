package webrecipe

import (
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

type pageFields struct {
	ingredients []IngredientGroup
	method      []InstructionSection
}

func (d heuristicExtractor) headedFields(root *html.Node, title string, standalone bool) pageFields {
	fields := map[string][]listGroup{}
	priorities := map[string]int{}

	var (
		method       []listGroup
		priorHeading *html.Node
	)

	for node := range d.descendants(root) {
		level := headingLevel(node)
		if level == 0 && (!standalone || node.Data != "p") || !d.visibleRecipeField(node, root) {
			continue
		}

		label := strings.TrimRight(d.text(node), "*: ")

		kind, qualified := fieldHeading(label, title, level, standalone)

		if kind == "" {
			if level > 1 && recipeTitleMethodHeading(label, title) {
				method = appendList(method, listGroup{title: label, rows: d.paragraphRows(node)})
			}

			continue
		}

		if standalone && priorHeading != nil && node.Parent == priorHeading.Parent && headingLevel(priorHeading) > 0 && level > headingLevel(priorHeading) {
			continue
		}

		priorHeading = node

		priority := 2
		if qualified {
			priority = 1
		}

		if priorities[kind] > priority {
			continue
		}

		groups := d.fieldRows(node, kind, standalone)
		if len(groups) == 0 || kind == "ingredients" && !listsContainAmounts(groups) {
			continue
		}

		if priorities[kind] == priority {
			if !standalone || !slices.EqualFunc(fields[kind], groups, sameListGroup) {
				fields[kind] = nil
			}

			continue
		}

		fields[kind], priorities[kind] = groups, priority
	}

	if priorities["instructions"] == 0 {
		fields["instructions"] = method
	}

	return pageFields{ingredients: ingredientGroups(fields["ingredients"]), method: instructionSections(fields["instructions"])}
}

func sameListGroup(a, b listGroup) bool {
	return a.title == b.title && slices.Equal(a.rows, b.rows)
}

func recipeTitleMethodHeading(label, title string) bool {
	if textKey(title) == textKey(label) {
		return true
	}

	if strings.HasSuffix(label, "?") {
		return false
	}

	baseTitle, _, _ := strings.Cut(textKey(title), " - ")

	titleKey, labelKey := wordKey(baseTitle), wordKey(label)
	if titleKey == "" || !strings.Contains(" "+labelKey+" ", " "+titleKey+" ") {
		return false
	}

	words := strings.Fields(labelKey)

	return len(words) >= 2 && len(words) <= 6 && recipetext.InstructionStart(words[len(words)-1])
}

func (d heuristicExtractor) fieldRows(node *html.Node, kind string, standalone bool) []listGroup {
	if standalone {
		if groups := d.immediateLists(node, kind); len(groups) > 0 {
			return groups
		}
	}

	return d.headingRows(node, kind)
}

func fieldHeading(label, title string, level int, standalone bool) (string, bool) {
	if level == 0 {
		kind, _ := recipetext.Heading(label)
		return kind, false
	}

	if standalone {
		if named, ok := recipetext.MethodTitle(wordKey(label)); ok && (named == "" || sameTitle(wordKey(title), named)) {
			return "instructions", true
		}
	}

	kind, _, qualified := semanticSection(label, level)
	if kind == "" {
		before, after, ok := strings.Cut(strings.NewReplacer(" – ", " - ", " — ", " - ").Replace(label), " - ")
		if ok && sameTitle(title, before) {
			kind, _ = recipetext.Heading(after)
			if kind == "" {
				_, noun, _ := strings.Cut(after, " ")
				kind, _ = recipetext.Heading(noun)
			}
		}
	}

	return kind, qualified
}

func (d heuristicExtractor) immediateLists(heading *html.Node, kind string) []listGroup {
	var groups []listGroup

	pendingTitle := ""

	for n := nextElement(heading); n != nil; n = nextElement(n) {
		if semanticExcluded(n) || hasClass(n, "nav") || d.text(n) == "" || d.controlsOnlyBlock(n) {
			continue
		}

		if headingLevel(n) > 0 {
			if title := d.ingredientSubgroupHeading(n, kind, len(groups)); title != "" {
				pendingTitle = title
				continue
			}

			break
		}

		if n.Data == "hr" || semanticEntryRegion(n) {
			break
		}

		list, title := d.siblingList(n, kind)
		if title == "" {
			title = pendingTitle
		}

		pendingTitle = ""

		if list.Parent == n.Parent {
			n = list
		}

		if list.Data != "ol" && list.Data != "ul" {
			if n.Data == "p" && len(d.tags(n, "br")) > 0 {
				return appendList(groups, listGroup{rows: d.paragraphLines(n, kind)})
			}

			break
		}

		if visuallyHidden(list) {
			continue
		}

		rows := d.directListRows(list, kind)
		if len(rows) == 0 {
			break
		}

		groups = append(groups, listGroup{title: title, rows: rows})

		if kind == "instructions" && list.Data == "ol" {
			break
		}
	}

	return groups
}

func (d heuristicExtractor) ingredientSubgroupHeading(n *html.Node, kind string, existing int) string {
	if kind != "ingredients" || existing == 0 {
		return ""
	}

	label := strings.TrimSuffix(d.text(n), ":")
	secKind, _ := recipetext.Heading(label)
	_, isMethod := recipetext.MethodTitle(wordKey(label))

	next := nextNonEmptyElement(n, d)
	if secKind != "" || isMethod || recipetext.OtherHeading(label) || recipetext.StepCounter(label) ||
		len(label) > 60 || next == nil || singleContent(next).Data != "ul" {
		return ""
	}

	return label
}

func (d heuristicExtractor) siblingList(node *html.Node, kind string) (*html.Node, string) {
	list := singleContent(node)
	if kind == "ingredients" && (list.Data == "strong" || list.Data == "b") {
		if next := nextElement(node); next != nil && next.Data == "ul" {
			return next, strings.TrimSuffix(d.text(list), ":")
		}
	}

	return list, ""
}

func (d heuristicExtractor) controlsOnlyBlock(n *html.Node) bool {
	return (len(d.tags(n, "select")) > 0 || len(d.tags(n, "button")) > 0) && len(d.tags(n, "ul"))+len(d.tags(n, "ol")) == 0
}

func singleContent(node *html.Node) *html.Node {
	for node.Data == "div" || node.Data == "section" {
		first := firstElementChild(node)
		if first == nil || nextElement(first) != nil {
			break
		}

		node = first
	}

	return node
}

func childElements(parent *html.Node, tags ...string) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		for child := range parent.ChildNodes() {
			if child.Type == html.ElementNode && (len(tags) == 0 || slices.Contains(tags, child.Data)) && !yield(child) {
				return
			}
		}
	}
}

func consecutiveParagraphs(first *html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		for node := first; node != nil && node.Data == "p"; node = nextElement(node) {
			if !yield(node) {
				return
			}
		}
	}
}

func (d heuristicExtractor) directListRows(list *html.Node, kind string) []string {
	var rows []string

	for row := range childElements(list, list.Data, "li") {
		if row.Data == list.Data {
			rows = append(rows, d.directListRows(row, kind)...)
			continue
		}

		if semanticLinkedOnly(row) || !d.canRead(row) {
			return nil
		}

		var line string
		if kind == "instructions" {
			line = strings.Join(markupLines(row, lineOptions{visible: true}), " ")
		} else {
			line = ingredientRowText(row)
		}

		if line != "" {
			rows = append(rows, line)
		}
	}

	return rows
}

func (d heuristicExtractor) paragraphLines(first *html.Node, kind string) []string {
	var rows []string

	for p := range consecutiveParagraphs(first) {
		if p != first && d.paragraphHeading(p) {
			break
		}

		if !d.canRead(p) {
			return nil
		}

		for _, line := range markupLines(p, lineOptions{method: kind == "instructions"}) {
			switch kind {
			case "instructions":
				if !semanticProcedure(plainStep(line)) || len(rows) > 0 && semanticNumber.MatchString(rows[0]) && !semanticNumber.MatchString(line) {
					return rows
				}
			case "ingredients":
				if semanticLong(line) {
					return rows
				}
			}

			rows = append(rows, line)
		}
	}

	return rows
}

func (d heuristicExtractor) numberedParagraphs(root *html.Node) []InstructionSection {
	var (
		sections []InstructionSection
		parent   *html.Node
	)

	for heading := range d.descendants(root) {
		if headingLevel(heading) == 0 || !d.visibleRecipeField(heading, root) {
			continue
		}

		section := InstructionSection{Title: d.text(heading)}
		for p := range consecutiveParagraphs(nextElement(heading)) {
			text := d.text(p)
			n := strconv.Itoa(len(section.Steps) + 1)

			body := semanticNumber.ReplaceAllString(text, "$1")
			if strings.TrimSuffix(text, strings.TrimLeft(text, "0123456789")) != n || body == text || !semanticProcedure(body) {
				break
			}

			section.Steps = append(section.Steps, Step{Text: body})
		}

		if len(section.Steps) >= 2 {
			if parent != nil && parent != heading.Parent {
				return nil
			}

			parent = heading.Parent

			sections = append(sections, section)
		}
	}

	return sections
}

func (d heuristicExtractor) paragraphRows(after *html.Node) []string {
	var rows []string

	for n := nextElement(after); n != nil; n = nextElement(n) {
		if n.Data == "hr" || n.Data == "p" && d.text(n) == "" {
			continue
		}

		if n.Data != "p" || semanticLinkedOnly(n) {
			break
		}

		text := d.text(n)
		if !semanticProcedure(text) {
			break
		}

		rows = append(rows, text)
	}

	return rows
}

func (d heuristicExtractor) headingRows(heading *html.Node, kind string) []listGroup {
	var groups []listGroup

	group := listGroup{}
	level := headingLevel(heading)

	start := d.headingContainer(heading)

	for node := nextElement(start); node != nil; {
		if d.budget.spend(1) != nil {
			return nil
		}

		if semanticEntryRegion(node) || node.Data == "main" || level == 0 && d.paragraphHeading(node) {
			break
		}

		if d.subtrees[node].excluded || node.Data == "figure" || node.Data == "thead" {
			node = followingElement(node, start.Parent)
			continue
		}

		if h := headingLevel(node); h > 0 {
			label := d.text(node)
			if level == 0 || h <= level || recipetext.OtherHeading(label) {
				break
			}

			if rows := d.multilineHeadingRows(node, kind); len(rows) > 0 {
				group.rows = append(group.rows, rows...)
				node = followingElement(node, start.Parent)

				continue
			}

			groups = appendList(groups, group)
			group = listGroup{title: strings.TrimSuffix(label, ":")}
		} else if title := d.ingredientParagraphTitle(node, kind); title != "" {
			groups = appendList(groups, group)
			group = listGroup{title: title}
		} else {
			line, row := d.fieldRow(node, kind)
			switch {
			case !row:
				if child := firstElementChild(node); child != nil {
					node = child
					continue
				}
			case kind == "ingredients" && ingredientProse(node, line):
				return appendList(groups, group)
			case kind == "instructions" && len(group.rows) > 0 && node.Data == "p" && d.endsParagraphMethod(node, line, group.rows[0]):
				return appendList(groups, group)
			case line != "":
				group.rows = append(group.rows, line)
			}
		}

		node = followingElement(node, start.Parent)
	}

	return appendList(groups, group)
}

func (d heuristicExtractor) multilineHeadingRows(node *html.Node, kind string) []string {
	if kind != "ingredients" || len(d.tags(node, "br")) == 0 || !d.canRead(node) {
		return nil
	}

	lines := markupLines(node, lineOptions{})
	if len(lines) < 2 || !slices.ContainsFunc(lines, semanticStatesAmount) {
		return nil
	}

	var rows []string

	for _, line := range lines {
		if !semanticLong(line) {
			rows = append(rows, line)
		}
	}

	return rows
}

func (d heuristicExtractor) headingContainer(heading *html.Node) *html.Node {
	for heading.Parent != nil && heading.Parent.Data == "div" && !semanticEntryRegion(heading.Parent) {
		if next := nextElement(heading); next != nil && !d.controlsOnly(next) {
			break
		}

		heading = heading.Parent
	}

	return heading
}

func (d heuristicExtractor) ingredientParagraphTitle(node *html.Node, kind string) string {
	if kind != "ingredients" || node.Data != "p" {
		return ""
	}

	next := nextElement(node)
	if next == nil || next.Data != "p" || !semanticStatesAmount(d.text(next)) {
		return ""
	}

	title := groupHeading(node)
	if semanticStatesAmount(title) {
		return ""
	}

	return title
}

func ingredientProse(node *html.Node, line string) bool {
	return semanticLong(line) && (node.Data != "li" || !semanticStatesAmount(line))
}

func (d heuristicExtractor) endsParagraphMethod(node *html.Node, line, first string) bool {
	if line == "" {
		return false
	}

	if semanticNumber.MatchString(first) {
		return !semanticNumber.MatchString(line)
	}

	return len(d.tags(node, "a")) > 0 && semanticEmphasized(semanticBlock{node: node, text: line})
}

func (d heuristicExtractor) paragraphHeading(node *html.Node) bool {
	if node.Data != "p" {
		return false
	}

	label := d.text(node)
	kind, _ := recipetext.Heading(label)

	return kind != "" || recipetext.OtherHeading(label)
}

func followingElement(node, boundary *html.Node) *html.Node {
	for ; node != nil && node != boundary; node = node.Parent {
		if next := nextElement(node); next != nil {
			return next
		}
	}

	return nil
}

func (d heuristicExtractor) fieldRow(n *html.Node, kind string) (string, bool) {
	var line string

	switch {
	case kind == "ingredients" && (n.Data == "p" || ingredientListRow(n)):
		line = ingredientRowText(n)
	case kind == "instructions" && (n.Data == "p" || n.Data == "li" || n.Data == "div" && d.directlyContainsProse(n)):
		line = trimRowFurniture(d.text(n))
		if n.Data == "p" && recipetext.StepCounter(line) {
			return "", true
		}

	default:
		return "", false
	}

	if fact, _ := recipetext.Fact(line); fact != "" || recipetext.ServingLine(line) {
		return "", true
	}

	return line, true
}

func (d heuristicExtractor) directlyContainsProse(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && !semanticInlineNode(c) {
			return false
		}
	}

	text := d.text(n)
	if _, value, labelled := strings.Cut(text, ":"); labelled && semanticDurationText(strings.TrimSpace(value)) {
		return false
	}

	return semanticProcedure(text)
}

func (d heuristicExtractor) controlsOnly(n *html.Node) bool {
	return n != nil && nextElement(n) == nil && len(d.tags(n, "button")) > 0 && len(d.tags(n, "li")) == 0 && len(d.tags(n, "p")) == 0
}

func listsContainAmounts(groups []listGroup) bool {
	for _, group := range groups {
		if slices.ContainsFunc(group.rows, semanticStatesAmount) {
			return true
		}
	}

	return false
}
