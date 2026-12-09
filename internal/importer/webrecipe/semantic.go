package webrecipe

import (
	"regexp"
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

type heuristicExtractor struct{ *DOMIndex }

const (
	maximumSemanticCandidates = 32
	maximumSemanticBlocks     = 10_000
	maximumSemanticText       = 256 << 10
	maximumSemanticEntry      = 64 << 10
)

var (
	semanticAmount         = regexp.MustCompile(`^[\p{N}¼½¾⅓⅔⅛⅜⅝⅞]+(?:[\s.,/–−-]|\p{L})`)
	semanticTrailingAmount = regexp.MustCompile(`[\p{N}¼½¾⅓⅔⅛⅜⅝⅞][\p{N}.,/～〜~–−-]*\s*[\p{L}\p{M}]{0,12}\.?\)?$`)
	// Exclude decimal amounts and quantity ranges from step numbering.
	semanticNumber = regexp.MustCompile(`^\s*(?:\d+\s*(?:[.)]-?|-)|[①-⑳❶-❿]\s*)(?:\s+|(\p{L}))`)

	semanticStepNumber = regexp.MustCompile(`^\d{1,2}$`)
	semanticStepLabel  = regexp.MustCompile(`^(?:\p{L}{1,10}\s*)?(?:\d{1,2}\s*[.:)：、]|[①-⑳❶-❿])`)
)

type semanticBlock struct {
	node  *html.Node
	text  string
	level int
	end   bool
}

type semanticCandidate struct {
	root               *html.Node
	measuredGrid       bool
	title              string
	yield              string
	titleLevel         int
	headings           []semanticBlock
	blocks             []semanticBlock
	groups             []IngredientGroup
	sections           []InstructionSection
	ingredientMarkers  int
	instructionMarkers int
	amounts            int
	procedures         int
	paragraphSteps     bool
	listSteps          bool
	implicitMethod     bool
	uncertain          bool
	unplacedMeasure    bool
	unsupportedTable   bool
	locale             string
}

// semanticRecipe assigns fields only when DOM section boundaries and repeated
// entry evidence agree within one article. Metadata never supplies that evidence.
func (d heuristicExtractor) semanticRecipe(warnings *[]Warning, recipeName string) (*Recipe, error) {
	candidates, err := d.semanticCandidates()
	if err != nil {
		return nil, err
	}

	if len(candidates) == 0 {
		chosen, err := d.headingBoundedRecipe()
		if err != nil {
			return nil, controlledExtractionError(err)
		}

		if chosen == nil {
			if result := d.labelledRecipe(warnings); matchesArticle(result, recipeName) {
				return result, nil
			}

			if result := d.headinglessRecipe(warnings); matchesArticle(result, recipeName) {
				return result, nil
			}

			return nil, nil
		}

		candidates = append(candidates, *chosen)
	}

	distinct := distinctArticles(candidates)
	duplicate := len(distinct) < len(candidates)

	candidates = distinct
	if len(candidates) == 1 && (duplicate || !candidates[0].strong()) {
		if result := d.articleFields(warnings, &candidates[0], recipeName); result != nil {
			return result, nil
		}
	}

	if recipeName != "" && (len(candidates) != 1 || !sameTitle(recipeName, candidates[0].title)) {
		return nil, nil
	}

	var result *Recipe
	if len(candidates) == 1 && candidates[0].strong() {
		result = d.semanticReading(warnings, &candidates[0])
		if !candidates[0].unplacedMeasure {
			return result, nil
		}
	} else {
		result = d.semanticMetadata(warnings, candidates[0].title)
		if len(candidates) == 1 {
			result.Yields = normalizeYields(jsonvalue.FromString(candidates[0].yield))
		}
	}

	result.ExtractionMethod = "semantic-html"

	text, err := d.semanticReviewText(candidates)
	if err != nil {
		return nil, controlledExtractionError(err)
	}

	result.ReviewText = text
	result.Notes = []string{text}
	result.warn("semantic-html-review", "This page's recipe sections are incomplete or ambiguous. Edit the extracted text to choose ingredients and steps before saving.")

	return result, nil
}

func (d heuristicExtractor) articleFields(warnings *[]Warning, c *semanticCandidate, name string) *Recipe {
	result := d.pairedRecipe(warnings, c)
	if !matchesArticle(result, name) {
		if name != "" && !sameTitle(name, c.title) {
			return nil
		}

		result = d.labelledRecipe(warnings)
		if !matchesArticle(result, name) {
			result = d.splitArticleRecipe(warnings, c)
			if !matchesArticle(result, name) {
				return nil
			}
		}
	}

	result.organizeArticleIngredients()

	result.scopedFields = true
	if len(result.Yields) == 0 {
		result.Yields = normalizeYields(jsonvalue.FromString(c.yield))
	}

	return result
}

func (r *Recipe) organizeArticleIngredients() {
	var (
		equipment []string
		groups    []IngredientGroup
	)

	for _, group := range r.IngredientGroups {
		var rows []Ingredient

		for _, row := range group.Ingredients {
			if tools := labelledEquipment(row); tools != "" {
				equipment = append(equipment, tools)
				continue
			}

			rows = append(rows, row)
		}

		parts, _ := groupIngredientLines(rows, group.Title)
		groups = append(groups, parts...)
	}

	r.IngredientGroups = groups
	if len(equipment) > 0 {
		r.Equipment = mergeEquipment(r.Equipment, equipment)
	}
}

func labelledEquipment(row Ingredient) string {
	if row.hasParts() {
		return ""
	}

	return recipetext.EquipmentLine(row.Text)
}

func matchesArticle(r *Recipe, name string) bool {
	return r != nil && (name == "" || sameTitle(name, r.Name))
}

// A nested duplicate ingredient list belongs to the complete article around it.
func distinctArticles(candidates []semanticCandidate) []semanticCandidate {
	if len(candidates) == 2 {
		for i := range candidates {
			article, nested := &candidates[i], &candidates[1-i]
			if article.strong() && withinNode(nested.root, article.root) && len(nested.sections) == 0 &&
				nested.title == article.title && slices.EqualFunc(article.groups, nested.groups, equalIngredientGroup) {
				return candidates[i : i+1]
			}
		}
	}

	return candidates
}

func equalIngredientGroup(a, b IngredientGroup) bool {
	return (a.Title == b.Title || b.Title == "") && slices.EqualFunc(a.Ingredients, b.Ingredients, func(x, y Ingredient) bool { return x.Text == y.Text })
}

func (d heuristicExtractor) semanticCandidates() ([]semanticCandidate, error) {
	roots, err := d.semanticRoots()
	if err != nil {
		return nil, controlledExtractionError(err)
	}

	var candidates []semanticCandidate

	regions := make(map[*html.Node]bool, len(roots))
	for _, root := range roots {
		regions[root] = true
	}

	for _, root := range roots {
		blocks, err := d.semanticBlocks(root, regions)
		if err != nil {
			return nil, controlledExtractionError(err)
		}

		candidate := semanticCandidate{root: root, blocks: blocks}
		if err := candidate.read(d); err != nil {
			return nil, controlledExtractionError(err)
		}

		if candidate.title == "" {
			candidate.title = semanticPlain(d.heading)
		}

		if candidate.recipeLike() {
			candidates = append(candidates, candidate)
			if len(candidates) > maximumSemanticCandidates {
				return nil, controlledExtractionError(errExtractionLimited)
			}
		}
	}

	return candidates, nil
}

func (d heuristicExtractor) semanticReading(warnings *[]Warning, chosen *semanticCandidate) *Recipe {
	result := d.semanticMetadata(warnings, chosen.title)

	result.ExtractionMethod = "semantic-html"
	if len(result.Yields) == 0 {
		result.Yields = normalizeYields(jsonvalue.FromString(chosen.yield))
	}

	result.IngredientGroups = chosen.groups
	result.Sections = chosen.sections
	result.warn("semantic-html", "Ingredients and instructions were read from this page's article. Review the recipe before saving.")

	return result
}

func (c *semanticCandidate) recipeLike() bool {
	return (c.ingredientMarkers > 0 || c.instructionMarkers > 0) &&
		(c.amounts > 0 || c.procedures > 0 || (c.ingredientMarkers > 0 && c.instructionMarkers > 0 && len(c.groups)+len(c.sections) > 0))
}

func (c *semanticCandidate) strong() bool {
	ingredients, steps := countIngredients(c.groups), countSteps(c.sections)
	measured := ingredients >= 3 && c.amounts >= 3 && c.amounts*2 >= ingredients

	method := steps >= 2 && c.procedures >= 2
	if steps == 1 && c.instructionMarkers == 1 && c.procedures == 1 {
		method = semanticLong(c.sections[0].Steps[0].Text)
	}

	return c.title != "" && !c.uncertain && (!c.paragraphSteps || !c.listSteps) &&
		c.ingredientMarkers == 1 && (c.instructionMarkers == 1 || c.instructionMarkers == 0 && c.implicitMethod) &&
		(c.measuredGrid || measured) && method && c.procedures*2 >= steps
}

type semanticReading struct {
	mode          string
	group         string
	section       string
	marker        *html.Node
	stepParagraph *html.Node
	markerLevel   int
	markerText    string
	// Count only headings followed by section content.
	labelled     map[string]int
	groupStart   int
	sectionStart int
	numbered     bool
	listed       bool
	implicit     bool
	implicitFrom semanticProgress
	following    []semanticBlock
}

type semanticProgress struct {
	sections       int
	procedures     int
	paragraphSteps bool
}

func (r *semanticReading) filled(c *semanticCandidate) bool {
	return len(c.groups) > r.groupStart || len(c.sections) > r.sectionStart
}

func (r *semanticReading) part(c *semanticCandidate, title string) {
	if r.mode == "ingredients" {
		for index := r.groupStart; index < len(c.groups); index++ {
			if c.groups[index].Title == "" {
				c.groups[index].Title = r.markerText
			}
		}

		r.group = title
	} else {
		for index := r.sectionStart; index < len(c.sections); index++ {
			if c.sections[index].Title == "" {
				c.sections[index].Title = r.markerText
			}
		}

		r.section = title
	}
}

func (c *semanticCandidate) read(d heuristicExtractor) error {
	c.locale = d.language
	reading := semanticReading{}

	for index, block := range c.blocks {
		if c.yield == "" && len(block.text) <= 256 {
			line := semanticPlain(block.text)
			if kind, value := recipetext.Fact(line); kind == recipetext.FactYield {
				c.yield = value
			} else if recipetext.ServingLine(line) {
				c.yield = line
			}
		}

		reading.following = c.blocks[index+1:]
		if reading.boundary(c, block, reading.following) || reading.mode == "" {
			continue
		}

		if semanticGroupLabel(block, c.blocks, index) {
			title := strings.TrimSuffix(semanticPlain(block.text), ":")
			if reading.mode == "ingredients" {
				reading.group = title
			} else {
				reading.section = title
			}

			continue
		}

		if err := reading.content(c, d, block); err != nil {
			return err
		}
	}

	return nil
}

func (r *semanticReading) boundary(c *semanticCandidate, block semanticBlock, following []semanticBlock) bool {
	if block.end {
		if withinNode(r.marker, block.node) {
			r.mode = ""
		}

		return true
	}

	text := semanticPlain(block.text)

	if r.mode != "" && recipetext.OtherHeading(text) {
		r.mode = ""
		return true
	}

	kind, qualified := blockSection(text, block.level, following)
	if kind != "" && kind == r.mode && !r.implicit && (block.level == 0 || block.level >= r.markerLevel) &&
		(block.node != r.marker || strings.TrimSuffix(text, ":") != r.markerText) {
		r.part(c, strings.TrimSuffix(text, ":"))
		return true
	}

	if qualified && r.implicit && kind == "ingredients" {
		r.mode, r.implicit, r.listed, r.numbered = "ingredients", false, false, false
		r.part(c, strings.TrimSuffix(text, ":"))

		return true
	}

	if kind == "" && block.level > 0 && r.mode == "ingredients" && r.filled(c) && c.instructionMarkers == 0 &&
		(r.markerLevel == 0 || block.level <= r.markerLevel) && semanticNumberedNext(following) {
		kind = "instructions"
	}

	// Prefer labeled instructions over inferred steps.
	if kind == "instructions" && c.implicitMethod {
		c.sections, c.procedures, c.paragraphSteps = c.sections[:r.implicitFrom.sections], r.implicitFrom.procedures, r.implicitFrom.paragraphSteps
		c.implicitMethod = false
	}

	if kind != "" {
		r.begin(c, block, kind, text)
		return true
	}

	c.readTitle(block)

	if block.node.Data == "hr" {
		if r.filled(c) {
			r.mode = ""
		}

		return true
	}

	if block.level > 0 && (r.markerLevel == 0 || block.level <= r.markerLevel) {
		// Stay in ingredients mode when a same-level non-section heading directly
		// precedes another ingredient list (such as "Crosses" or "Glaze").
		if r.mode == "ingredients" && r.filled(c) && block.level == r.markerLevel && len(following) > 0 && following[0].node.Data == "ul" &&
			len(text) <= 60 && !recipetext.OtherHeading(text) {
			r.group = strings.TrimSuffix(text, ":")
			r.listed, r.numbered = false, false

			return true
		}

		r.mode = ""

		return true
	}

	return false
}

func blockSection(text string, level int, following []semanticBlock) (kind string, qualified bool) {
	kind, _, qualified = semanticSection(text, level)
	if kind != "" && semanticDurationNext(following) {
		return "", false
	}

	return kind, qualified
}

func (r *semanticReading) begin(c *semanticCandidate, block semanticBlock, kind, text string) {
	if c.ingredientMarkers+c.instructionMarkers == 0 {
		c.resolveTitle(block.level)
	}

	read := len(c.sections)
	if kind == "ingredients" {
		read = len(c.groups)
	}

	if start, seen := r.labelled[kind]; seen && start == read {
		c.unmark(kind)
	}

	if r.labelled == nil {
		r.labelled = map[string]int{}
	}

	r.labelled[kind] = read

	r.mode, r.marker, r.markerLevel, r.markerText = kind, block.node, block.level, strings.TrimSuffix(text, ":")
	r.group, r.section = "", ""
	r.groupStart, r.sectionStart, r.numbered, r.listed, r.implicit = len(c.groups), len(c.sections), false, false, false

	if kind == "ingredients" {
		c.ingredientMarkers++
	} else {
		c.instructionMarkers++
	}
}

func (c *semanticCandidate) unmark(kind string) {
	if kind == "ingredients" {
		c.ingredientMarkers--
	} else {
		c.instructionMarkers--
	}
}

func (c *semanticCandidate) readTitle(block semanticBlock) {
	plain := semanticPlain(block.text)
	if block.level == 0 || c.ingredientMarkers+c.instructionMarkers != 0 || strings.HasSuffix(plain, ":") || recipetext.ServingLine(plain) {
		return
	}

	c.headings = append(c.headings, block)
	if c.title != "" && block.level > c.titleLevel {
		return
	}

	if c.title != "" && block.level == c.titleLevel && c.title != semanticPlain(block.text) {
		c.uncertain = true
	}

	c.title = semanticPlain(block.text)
	c.titleLevel = block.level
}

func (c *semanticCandidate) resolveTitle(markerLevel int) {
	if !c.uncertain {
		return
	}

	for _, heading := range slices.Backward(c.headings) {
		if markerLevel != 0 && heading.level >= markerLevel {
			continue
		}

		if heading.level > c.titleLevel {
			c.title, c.titleLevel, c.uncertain = semanticPlain(heading.text), heading.level, false
		}

		return
	}
}

func (r *semanticReading) content(c *semanticCandidate, d heuristicExtractor, block semanticBlock) error {
	switch block.node.Data {
	case "ul", "ol":
		if semanticMostlyLinked(block.node) && r.filled(c) {
			r.mode = ""
			return nil
		}

		read := len(c.groups) + len(c.sections)

		var err error
		if r.mode == "ingredients" {
			err = c.readIngredients(d, block.node, r.group)
		} else {
			err = c.readSteps(d, block.node, r.section)
		}

		r.listed = r.listed || len(c.groups)+len(c.sections) > read

		return err
	case "table", "dl":
		switch {
		case r.filled(c):
			r.mode = ""
		case r.mode == "ingredients" && c.readTableIngredients(d, block.node, r.group):
			r.listed = true
		default:
			c.uncertain = true
			c.unsupportedTable = true
		}

		return nil
	case "p", "div", "section":
		return r.paragraphBlock(c, block)
	default:
		if block.text != "" && block.level == 0 {
			return r.paragraphBlock(c, block)
		}

		if block.level > r.markerLevel && r.markerLevel > 0 {
			if r.mode == "ingredients" {
				r.group = semanticPlain(block.text)
			} else {
				r.section = semanticPlain(block.text)
			}

			r.listed, r.numbered = false, false

			return nil
		}

		r.mode = ""

		return nil
	}
}

func (r *semanticReading) paragraphBlock(c *semanticCandidate, block semanticBlock) error {
	if plain := semanticPlain(block.text); plain == "" || semanticStepNumber.MatchString(plain) || semanticDurationText(plain) {
		return nil
	}

	if r.mode == "instructions" && strings.HasSuffix(strings.TrimSpace(block.text), ":") && len(block.text) <= 60 &&
		!semanticMostlyLinked(block.node) && semanticStepNext(r.following) {
		r.section = strings.TrimSuffix(semanticPlain(block.text), ":")
		r.listed, r.numbered = false, false

		return nil
	}

	if r.mode == "instructions" && semanticStepTitle(block.text, r.following) &&
		(semanticNumber.MatchString(block.text) || !r.numbered && (!r.filled(c) || c.sections[len(c.sections)-1].Title != "" ||
			semanticEmphasized(block) || c.namesGroup(block.text))) {
		r.section = strings.TrimSuffix(semanticPlain(semanticNumber.ReplaceAllString(block.text, "$1")), ":")
		r.listed, r.numbered = false, false

		return nil
	}

	if r.mode == "instructions" && semanticLeadIn(block) && (!r.filled(c) || semanticMostlyLinked(block.node) && semanticStepNext(r.following)) {
		return nil
	}

	prose := r.mode == "ingredients" && !r.listed && r.filled(c) && semanticProseParagraph(block)

	if r.mode == "ingredients" && (r.listed || prose) && r.filled(c) && c.instructionMarkers == 0 &&
		semanticProcedure(semanticPlain(block.text)) && !semanticMostlyLinked(block.node) {
		if !c.implicitMethod {
			r.implicitFrom = semanticProgress{sections: len(c.sections), procedures: c.procedures, paragraphSteps: c.paragraphSteps}
		}

		r.mode, r.implicit, r.listed, r.numbered, r.sectionStart = "instructions", true, false, false, len(c.sections)
		c.implicitMethod = true

		return r.paragraph(c, block)
	}

	if prose || r.listed && r.filled(c) || r.mode == "instructions" && r.filled(c) && !semanticNumber.MatchString(block.text) &&
		(r.numbered && !semanticNumberedParagraphNext(r.following) || !semanticProcedure(semanticPlain(block.text)) ||
			semanticMostlyLinked(block.node) || semanticLinkedLine(block)) {
		r.mode = ""
		return nil
	}

	return r.paragraph(c, block)
}

func (r *semanticReading) paragraph(c *semanticCandidate, block semanticBlock) error {
	text := block.text
	plain := semanticPlain(text)
	numbered := semanticNumber.MatchString(text)

	switch {
	case r.mode == "ingredients":
		if c.readParagraphIngredients(text, block.node, r.group) {
			r.mode = ""
		}
	case numbered || semanticProcedure(plain):
		if numbered {
			r.numbered = true
		} else if r.section == "" {
			c.paragraphSteps = true
		}

		if block.node.Data != "p" || block.node != r.stepParagraph || len(c.sections) <= r.sectionStart || c.sections[len(c.sections)-1].Title != r.section {
			c.sections = append(c.sections, InstructionSection{Title: r.section})
		}

		text = semanticNumber.ReplaceAllString(text, "$1")
		section := &c.sections[len(c.sections)-1]
		section.Steps = append(section.Steps, Step{Text: text})
		r.stepParagraph = block.node

		if semanticProcedure(semanticPlain(text)) && !semanticLinkedOnly(block.node) {
			c.procedures++
		}
	case c.statesAmount(plain):
		c.unplacedMeasure = true
	default:
		c.uncertain = true
	}

	return nil
}

func semanticLinkedLine(block semanticBlock) bool {
	if !semanticAddress.MatchString(block.text) {
		return false
	}

	plain := semanticPlain(block.text)
	for _, anchor := range elementsByTag(block.node, "a") {
		if collapseSpace(textContent(anchor)) == plain {
			return true
		}
	}

	return false
}

func (c *semanticCandidate) semanticEntry(node *html.Node) bool {
	if node.Type != html.ElementNode || node.Data != "li" || semanticExcluded(node) {
		return false
	}

	if semanticLinkedOnly(node) {
		c.uncertain = true
		return false
	}

	return true
}

const semanticBullets = "-–—•*·・●▪"

var semanticAddress = regexp.MustCompile(`(?:^|\s)\(https?://[^\s()]*\)`)

func semanticPlain(text string) string {
	return collapseSpace(semanticAddress.ReplaceAllString(text, ""))
}
