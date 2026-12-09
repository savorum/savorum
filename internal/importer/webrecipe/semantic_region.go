package webrecipe

import (
	"cmp"
	"strings"

	"golang.org/x/net/html"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipetext"
)

func semanticSection(text string, level int) (kind, locale string, qualified bool) {
	if kind, locale = recipetext.Heading(text); kind != "" || level == 1 {
		return kind, locale, false
	}

	if fields := strings.Fields(text); len(fields) >= 2 && semanticDurationText(strings.Join(fields[len(fields)-2:], " ")) {
		return "", "", false
	}

	kind = recipetext.QualifiedHeading(text)

	return kind, "", kind != ""
}

type semanticLabel struct {
	kind, locale string
	node         *html.Node
}

type localizedCandidate struct {
	candidate semanticCandidate
	language  string
}

// Without article markup, accept only an unambiguous region containing both section labels.
// Use the page language to choose among multilingual candidates.
func (d heuristicExtractor) headingBoundedRecipe() (*semanticCandidate, error) {
	if d.root == nil {
		return nil, nil
	}

	if draft, err := d.labelledPanelDraft(); draft != nil || err != nil {
		return draft, err
	}

	labels, err := d.semanticLabels()
	if err != nil {
		return nil, err
	}

	var candidates []localizedCandidate

	visited := map[*html.Node]bool{}

	for index := 0; index+1 < len(labels); index++ {
		first := labels[index]
		if first.kind == labels[index+1].kind {
			continue
		}

		for next := index + 1; next < len(labels) && next <= index+maximumLabelTries && labels[next].kind != first.kind; next++ {
			candidate, ok, err := d.labelRegion(first, labels[next], visited)
			if err != nil {
				return nil, err
			}

			if ok {
				candidates = append(candidates, localizedCandidate{
					candidate: candidate,
					language:  cmp.Or(first.locale, labels[next].locale),
				})
				index = next

				break
			}
		}

		if len(candidates) > maximumSemanticCandidates {
			return nil, errExtractionLimited
		}
	}

	return d.inPageLanguage(candidates), nil
}

// Keep labelled accordion panels together when their columns lack row markup.
func (d heuristicExtractor) labelledPanelDraft() (*semanticCandidate, error) {
	panels := fieldRegions{}

	for node := range d.descendants(d.root) {
		labelID := attribute(node, "aria-labelledby")
		if labelID == "" {
			continue
		}

		kind := d.panelSection(node, labelID)
		if kind == "" || !visibleWithin(node, d.root) {
			continue
		}

		if _, exists := panels[kind]; exists {
			return nil, nil
		}

		panels[kind] = node
	}

	ingredients, method := panels["ingredients"], panels["instructions"]
	if ingredients == nil || method == nil || nearestArticle(ingredients) != nearestArticle(method) || d.heading == "" {
		return nil, nil
	}

	for row := range d.descendants(ingredients) {
		if row.Type == html.ElementNode && (row.Data == "li" || row.Data == "tr") {
			return nil, nil
		}
	}

	candidate := semanticCandidate{title: d.heading, uncertain: true}
	if groups := d.ingredientGrid(ingredients); len(groups) > 0 {
		sections := d.panelMethod(method)

		if countSteps(sections) >= 2 {
			candidate.groups, candidate.sections = groups, sections
			candidate.ingredientMarkers, candidate.instructionMarkers = 1, 1
			candidate.procedures = countSteps(sections)
			candidate.measuredGrid, candidate.uncertain = true, false

			return &candidate, nil
		}
	}

	for _, panel := range []*html.Node{ingredients, method} {
		text, err := d.semanticText(panel, false)
		if err != nil {
			return nil, err
		}

		for line := range strings.SplitSeq(text, "\n") {
			line = semanticPlain(line)
			switch {
			case panel == ingredients && semanticStatesAmount(line):
				candidate.amounts++
			case panel == method && semanticProcedure(semanticNumber.ReplaceAllString(line, "$1")):
				candidate.procedures++
			}
		}

		candidate.blocks = append(candidate.blocks, semanticBlock{node: panel, text: text})
	}

	if candidate.amounts < 2 || candidate.procedures < 2 {
		return nil, nil
	}

	return &candidate, nil
}

func (d heuristicExtractor) panelMethod(method *html.Node) []InstructionSection {
	if !d.canRead(method) {
		return nil
	}

	sections := d.listSections(method, textContent)
	if len(sections) == 0 {
		var steps []Step

		for _, p := range d.tags(method, "p") {
			for _, line := range markupLines(p, lineOptions{}) {
				if semanticProcedure(plainStep(line)) {
					steps = append(steps, Step{Text: line})
				}
			}
		}

		sections = []InstructionSection{{Steps: steps}}
	}

	return sections
}

// A shared header establishes the order and units of each repeated group of cells.
func (d heuristicExtractor) ingredientGrid(panel *html.Node) []IngredientGroup {
	var groups []IngredientGroup

	for header := range d.descendants(panel) {
		if header.Type != html.ElementNode || firstElementChild(header) != nil {
			continue
		}

		if kind, _ := recipetext.Heading(d.text(header)); kind != "ingredients" {
			continue
		}

		group, ok := d.ingredientGridGroup(header)
		if !ok {
			return nil
		}

		if len(group.Ingredients) > 0 {
			groups = append(groups, group)
		}
	}

	return groups
}

func (d heuristicExtractor) ingredientGridGroup(header *html.Node) (IngredientGroup, bool) {
	var group IngredientGroup

	cell := header
	if nextElement(cell) == nil {
		cell = cell.Parent
	}

	unitCell := nextElement(cell)
	if unitCell == nil {
		return group, true
	}

	unit := strings.ToLower(d.text(unitCell))
	if !ingredientparser.MeasureOnly("1 "+unit, d.language) {
		return group, true
	}

	name := nextElement(unitCell)

	percent := name != nil && d.text(name) == "%"
	if percent {
		name = nextElement(name)
	}

	if first := firstElementChild(cell.Parent); first != cell && nextElement(first) == cell {
		group.Title = d.text(first)
	}

	for name != nil {
		amount := nextElement(name)
		if amount == nil || d.budget.spend(1) != nil {
			return group, false
		}

		line := d.text(name)
		q := d.text(amount)

		if line == "" {
			return group, false
		}

		if bareNumber.MatchString(q) {
			line = q + " " + unit + " " + line
		} else if q != "-" && q != "–" {
			return group, false
		}

		name = nextElement(amount)
		if percent {
			if name == nil || !bareNumber.MatchString(d.text(name)) {
				return group, false
			}

			line += " (" + d.text(name) + "%)"
			name = nextElement(name)
		}

		group.Ingredients = append(group.Ingredients, Ingredient{Text: line})
	}

	return group, true
}

func (d heuristicExtractor) panelSection(node *html.Node, labelID string) string {
	for label := node.PrevSibling; label != nil; label = label.PrevSibling {
		if label.Type == html.ElementNode {
			if attribute(label, "id") == labelID {
				kind, _ := recipetext.Heading(d.text(label))
				return kind
			}

			break
		}
	}

	return ""
}

const maximumLabelTries = 8

func (d heuristicExtractor) labelRegion(first, second semanticLabel, visited map[*html.Node]bool) (semanticCandidate, bool, error) {
	region := commonAncestor(first.node, second.node)
	if region != nil && region.Data == "p" {
		region = region.Parent
	}

	if region == nil || visited[region] {
		return semanticCandidate{}, false, nil
	}

	visited[region] = true

	candidate, err := d.regionCandidate(region)

	reviewable := candidate.ingredientMarkers == 1 && candidate.instructionMarkers == 1 && candidate.amounts >= 3 && countSteps(candidate.sections) >= 2

	return candidate, err == nil && (candidate.strong() || reviewable), err
}

func (d heuristicExtractor) semanticLabels() ([]semanticLabel, error) {
	blocks, err := d.semanticBlocks(d.root, nil)
	if err != nil {
		return nil, err
	}

	var labels []semanticLabel

	for _, block := range blocks {
		if block.end {
			continue
		}

		if kind, locale, _ := semanticSection(semanticPlain(block.text), block.level); kind != "" {
			labels = append(labels, semanticLabel{kind: kind, locale: locale, node: block.node})
		}
	}

	return labels, nil
}

func (d heuristicExtractor) regionCandidate(region *html.Node) (semanticCandidate, error) {
	blocks, err := d.semanticBlocks(region, nil)
	if err != nil {
		return semanticCandidate{}, err
	}

	candidate := semanticCandidate{root: region, blocks: blocks}
	if err := candidate.read(d); err != nil {
		return semanticCandidate{}, err
	}

	if candidate.title == "" {
		candidate.title = semanticPlain(d.heading)
	}

	return candidate, nil
}

func (d heuristicExtractor) inPageLanguage(candidates []localizedCandidate) *semanticCandidate {
	if len(candidates) == 1 {
		return &candidates[0].candidate
	}

	page, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(d.language, "_", "-")), "-")

	var chosen *semanticCandidate

	for index := range candidates {
		if page != "" && candidates[index].language == page {
			if chosen != nil {
				return nil
			}

			chosen = &candidates[index].candidate
		}
	}

	return chosen
}

func commonAncestor(first, second *html.Node) *html.Node {
	ancestors := map[*html.Node]bool{}
	for node := first; node != nil; node = node.Parent {
		ancestors[node] = true
	}

	for node := second; node != nil; node = node.Parent {
		if ancestors[node] {
			return node
		}
	}

	return nil
}
