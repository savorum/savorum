package webrecipe

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

// Accept visible rows only when they account for the structured list in order.
func (d *document) reconcileIngredientLists(root *html.Node, groups []IngredientGroup) []IngredientGroup {
	if len(groups) != 1 || groups[0].Title != "" || len(groups[0].Ingredients) < 2 {
		return groups
	}

	rows := groups[0].Ingredients

	var result []IngredientGroup

	next := 0

	seen := map[*html.Node]bool{}
	for row := range d.descendants(root) {
		if !ingredientListRow(row) || seen[row.Parent] {
			continue
		}

		list := row.Parent

		seen[list] = true
		if !d.visibleRecipeField(list, root) {
			continue
		}

		if !d.canRead(list) {
			return groups
		}

		matched, consumed, err := d.matchIngredientRows(list, rows[next:])
		if err != nil {
			return groups
		}

		if consumed == 0 {
			continue
		}

		result = append(result, matched...)

		next += consumed
		if next == len(rows) {
			if len(result) == 1 {
				result[0].Title = ""
			}

			return result
		}
	}

	if titled := d.reconcileTitledIngredientSections(root, rows); len(titled) > 0 {
		return titled
	}

	return groups
}

// reconcileTitledIngredientSections recovers ingredient groups when structured
// data lists only group headings (with no amounts) and the visible page has a
// matching heading + measured rows for every entry in order.
func (d *document) reconcileTitledIngredientSections(root *html.Node, titles []Ingredient) []IngredientGroup {
	if slices.ContainsFunc(titles, func(item Ingredient) bool { return item.hasParts() || semanticStatesAmount(item.Text) }) {
		return nil
	}

	var result []IngredientGroup

	next := 0
	amounts := 0

	for node := range d.descendants(root) {
		if headingLevel(node) == 0 || !d.visibleRecipeField(node, root) {
			continue
		}

		label := strings.TrimSuffix(d.text(node), ":")
		if textKey(label) != textKey(titles[next].Text) {
			continue
		}

		content := nextElement(node)
		if content == nil || !d.canRead(content) {
			continue
		}

		items, itemAmounts := d.titledSectionItems(content)
		if len(items) == 0 {
			continue
		}

		amounts += itemAmounts

		result = append(result, IngredientGroup{Title: label, Ingredients: items})
		next++

		if next == len(titles) {
			if amounts > 0 {
				return result
			}

			return nil
		}
	}

	return nil
}

func (d *document) titledSectionItems(content *html.Node) ([]Ingredient, int) {
	var (
		items   []Ingredient
		amounts int
	)

	add := func(node *html.Node) {
		if line := ingredientRowText(node); line != "" && !semanticLong(line) {
			items = append(items, Ingredient{Text: line})
			if semanticStatesAmount(line) {
				amounts++
			}
		}
	}

	switch content.Data {
	case "ul", "ol":
		for _, li := range d.tags(content, "li") {
			add(li)
		}
	case "div", "section":
		for child := content.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && child.Data == "p" && !semanticExcluded(child) {
				add(child)
			}
		}
	}

	return items, amounts
}

func ingredientListRow(node *html.Node) bool {
	if node.Type != html.ElementNode {
		return false
	}

	switch node.Data {
	case "li", "tr", "dt":
		return true
	case "label", "div":
		if checkboxIngredientContent(node) != nil {
			return true
		}

		for class := range strings.FieldsSeq(attribute(node, "class")) {
			if strings.EqualFold(class, "ingredient") || class == "ingredient-container" || strings.HasSuffix(class, "-ingredient-row") || (strings.Contains(class, "ingredients-list") && strings.HasSuffix(class, "-item")) || strings.HasSuffix(class, "__ingredient") {
				return true
			}
		}
	}

	return false
}

// checkboxIngredientContent returns the single content element paired with a
// leading <input type="checkbox"> inside a checklist row.
func checkboxIngredientContent(node *html.Node) *html.Node {
	if node.Type != html.ElementNode || (node.Data != "div" && node.Data != "li") {
		return nil
	}

	first := firstElementChild(node)
	if first == nil || first.Data != "input" || !strings.EqualFold(attribute(first, "type"), "checkbox") {
		return nil
	}

	content := nextElement(first)
	if content == nil || nextElement(content) != nil {
		return nil
	}

	switch content.Data {
	case "label", "div", "span", "p":
		return content
	default:
		return nil
	}
}

func (d *document) matchIngredientRows(list *html.Node, source []Ingredient) ([]IngredientGroup, int, error) {
	var groups []IngredientGroup

	group := IngredientGroup{Title: listTitle(list)}
	consumed := 0

	for row := list.FirstChild; row != nil; row = row.NextSibling {
		if row.Type != html.ElementNode || semanticExcluded(row) {
			continue
		}

		if title := groupHeading(row); title != "" {
			if len(group.Ingredients) > 0 {
				groups = append(groups, group)
			}

			group = IngredientGroup{Title: title}
			if consumed < len(source) && textKey(source[consumed].Text) == textKey(title) {
				consumed++
			}

			continue
		}

		if !ingredientListRow(row) {
			continue
		}

		if consumed == len(source) {
			return nil, 0, nil
		}

		line := ingredientRowText(row)
		if err := d.budget.spend(1 + len(line)); err != nil {
			return nil, 0, err
		}

		item, ok := matchIngredientLine(source[consumed], line)
		if !ok {
			item, ok = namedIngredientRow(source[consumed], row, line)
		}

		if !ok {
			return nil, 0, nil
		}

		group.Ingredients = append(group.Ingredients, item)
		consumed++
	}

	if len(group.Ingredients) == 0 {
		return nil, 0, nil
	}

	groups = append(groups, group)
	if consumed < len(source) && groups[0].Title == "" {
		return nil, 0, nil
	}

	return groups, consumed, nil
}

func namedIngredientRow(source Ingredient, row *html.Node, line string) (Ingredient, bool) {
	if source.hasParts() {
		return source, false
	}

	for n := range row.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}

		if !slices.ContainsFunc(n.Attr, func(attr html.Attribute) bool { return attr.Key == "data-ingredient-name" }) {
			continue
		}

		name := textContent(n)
		if !containsWords(source.Text, name) && !wordsPreserved(source.Text, line) {
			return source, false
		}

		return compatibleIngredient(source, line), true
	}

	return source, false
}

func wordKey(s string) string {
	return strings.Join(strings.FieldsFunc(textKey(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

func containsWords(text, phrase string) bool {
	key := wordKey(phrase)
	return key != "" && strings.Contains(" "+wordKey(text)+" ", " "+key+" ")
}

func wordsPreserved(source, line string) bool {
	present := make(map[string]bool)
	for word := range strings.FieldsSeq(wordKey(line)) {
		present[word] = true
	}

	for word := range strings.FieldsSeq(wordKey(source)) {
		if !present[word] {
			return false
		}
	}

	return true
}

func compatibleIngredient(source Ingredient, line string) Ingredient {
	original, visible := strings.Fields(textKey(source.Text)), strings.Fields(textKey(line))
	if len(visible) < len(original) || !wordsPreserved(ingredientWording(source.Text), ingredientWording(line)) {
		return source
	}

	if len(original) > 0 && semanticAmount.MatchString(textKey(source.Text)) {
		if len(visible) < 2 || original[0] != visible[0] {
			return source
		}

		if len(original) > 1 && singularUnit(original[1]) != singularUnit(visible[1]) {
			return source
		}
	}

	source.Text = line

	return source
}

var ingredientSpelling = strings.NewReplacer("(s)", "s", "-", "")

func ingredientWording(text string) string {
	words := strings.Fields(ingredientSpelling.Replace(textKey(text)))
	if len(words) > 1 {
		words[1] = singularUnit(words[1])
	}

	return strings.Join(words, " ")
}

func singularUnit(unit string) string {
	return strings.TrimSuffix(strings.TrimSuffix(unit, "(s)"), "s")
}

func matchIngredientLine(item Ingredient, line string) (Ingredient, bool) {
	original, visible := textKey(item.Text), textKey(line)
	if original == "" {
		return item, false
	}

	if original == visible {
		return item, true
	}

	// Column layouts may join adjacent words or put the amount after the name.
	if sameIngredientParts(original, visible) {
		moreWords := len(strings.Fields(visible)) > len(strings.Fields(original))
		sameOrder := strings.ReplaceAll(original, " ", "") == strings.ReplaceAll(visible, " ", "")

		quantityFirst := semanticAmount.MatchString(visible) && !semanticAmount.MatchString(original)
		if item.Amount == "" && moreWords && (sameOrder || quantityFirst || !strings.Contains(original, " ")) {
			item.Text = line
		}

		return item, true
	}

	if updated, ok := matchAnnotatedIngredient(item, line, original, visible); ok {
		return updated, true
	}

	if !strings.Contains(" "+visible+" ", " "+original+" ") && !strings.Contains(" "+visible, " "+original+",") {
		if visible == original+"s" || visible == original+"es" {
			if item.Amount == "" {
				item.Text = line
			}

			return item, true
		}

		// Accept a visible row scaled to a different serving size when the unit
		// and ingredient text after the leading quantity match, keeping the
		// structured amount intact unless the visible row adds a metric conversion
		// or preparation note.
		return matchScaledIngredient(item, line, original, visible)
	}

	if semanticAmount.MatchString(original) && !strings.HasPrefix(visible, original) {
		return item, false
	}

	if item.Amount == "" && (semanticStatesAmount(line) || strings.Contains(" "+visible, " "+original+",") || shortLeadingQualifier(visible, original)) {
		item.Text = line
	}

	return item, true
}

func matchAnnotatedIngredient(item Ingredient, line, original, visible string) (Ingredient, bool) {
	if before, rest, ok := strings.Cut(visible, "("); ok {
		amount, after, closed := strings.Cut(rest, ")")
		if closed && semanticStatesAmount(amount) && ingredientWording(collapseSpace(before+" "+after)) == ingredientWording(original) {
			if item.Amount == "" {
				item.Text = line
			}

			return item, true
		}
	}

	// Keep annotations and quantities the page supplies around the complete source line.
	if before, _, ok := strings.Cut(visible, " ("); ok && sameIngredientParts(original, before) && item.Amount == "" {
		item.Text = line
		return item, true
	}

	return item, false
}

func matchScaledIngredient(item Ingredient, line, original, visible string) (Ingredient, bool) {
	if !semanticAmount.MatchString(original) || !semanticAmount.MatchString(visible) {
		return item, false
	}

	origAmt, origRest, ok1 := strings.Cut(original, " ")

	visAmt, visRest, ok2 := strings.Cut(visible, " ")
	if !ok1 || !ok2 || origRest == "" || origAmt == visAmt {
		return item, false
	}

	// Strip optional parenthetical metric conversion and trailing prep note on the visible side.
	visCore := visRest
	hasExtra := false

	if before, rest, ok := strings.Cut(visCore, "("); ok {
		if amount, after, closed := strings.Cut(rest, ")"); closed && semanticStatesAmount(amount) {
			visCore = collapseSpace(before + " " + after)
			hasExtra = true
		}
	}

	if before, _, ok := strings.Cut(visCore, ","); ok {
		visCore = strings.TrimSpace(before)
		hasExtra = true
	}

	if ingredientWording("1 "+origRest) != ingredientWording("1 "+visCore) {
		return item, false
	}

	if item.Amount == "" && hasExtra {
		item.Text = line
	}

	return item, true
}

func shortLeadingQualifier(visible, original string) bool {
	if semanticStatesAmount(original) {
		return false
	}

	prefix, ok := strings.CutSuffix(visible, " "+original)
	if !ok {
		return false
	}

	words := strings.Fields(prefix)

	return len(words) >= 1 && len(words) <= 2
}

func sameIngredientParts(original, visible string) bool {
	compact := strings.ReplaceAll(original, " ", "")

	fields := strings.Fields(visible)
	if len(fields) < 2 || len(fields) > 32 {
		return false
	}

	if compact == strings.Join(fields, "") {
		return true
	}

	for i := 1; i < len(fields); i++ {
		if compact == strings.Join(fields[i:], "")+strings.Join(fields[:i], "") {
			return true
		}
	}

	return false
}

var typographicPunctuation = strings.NewReplacer("’", "'", "‘", "'", "–", "-", "—", "-", "⁄", "/")

func textKey(text string) string {
	return normalizeTitle(typographicPunctuation.Replace(norm.NFKC.String(text)))
}

func listTitle(list *html.Node) string {
	for node := list; node != nil; node = node.Parent {
		for prev := node.PrevSibling; prev != nil; prev = prev.PrevSibling {
			if prev.Type != html.ElementNode || prev.Data == "style" || prev.Data == "script" {
				continue
			}

			return groupHeading(prev)
		}

		if node.Parent == nil || node.Parent.Data != "div" {
			break
		}
	}

	return ""
}

func groupHeading(node *html.Node) string {
	switch {
	case headingLevel(node) > 0, node.Data == "strong", node.Data == "b":
	case node.Data == "p":
		value := textContent(node)
		if !strings.HasSuffix(value, ":") && !semanticEmphasized(semanticBlock{node: node, text: value}) {
			return ""
		}
	case node.Data == "li" && hasClass(node, "ingredient-section"):
	default:
		return ""
	}

	title := strings.TrimSuffix(textContent(node), ":")
	if len(title) > 100 {
		return ""
	}

	return title
}

func ingredientRowText(row *html.Node) string {
	if content := checkboxIngredientContent(row); content != nil {
		return trimRowFurniture(strings.Join(markupLines(content, lineOptions{divisions: true}), " "))
	}

	if first := firstElementChild(row); first != nil {
		if row.Data == "li" && hasClass(first, "ingredient-container") {
			return trimRowFurniture(textContent(first))
		}
	}

	if row.Data == "dt" {
		var parts []string

		for child := row.FirstChild; child != nil; child = child.NextSibling {
			if text := textContent(child); text != "" {
				parts = append(parts, text)
			}
		}

		return strings.Join(parts, " ")
	}

	return trimRowFurniture(textContent(row))
}

func (d *document) parallelMeasures(root *html.Node) []IngredientGroup {
	var found []IngredientGroup

	for node := range d.descendants(root) {
		if node.Data == "button" || attribute(node, "data-unit") != "metric" || !d.visibleRecipeField(node, root) {
			continue
		}

		other := nextElement(node)
		if other == nil || attribute(other, "data-unit") != "imperial" {
			continue
		}

		if !d.canRead(node) || !d.canRead(other) {
			return nil
		}

		rows := d.tags(other, "li")
		index := 0
		valid := true

		lists := d.cardLists(node, func(n *html.Node) bool { return n.Data == "li" }, func(row *html.Node) string {
			if index >= len(rows) {
				valid = false
				return ""
			}

			alt := rows[index]
			index++

			primary, secondary := ingredientRowText(row), ingredientRowText(alt)
			if primary == secondary {
				return primary
			}

			amount, equiv := d.text(firstElementChild(row)), d.text(firstElementChild(alt))
			name, ok := strings.CutPrefix(primary, amount+" ")

			otherName, paired := strings.CutPrefix(secondary, equiv+" ")
			if !ok || !paired || name != otherName || !semanticStatesAmount(amount) || !semanticStatesAmount(equiv) {
				valid = false
				return ""
			}

			return amount + " (" + equiv + ") " + name
		})
		if valid && index == len(rows) && len(lists) > 0 {
			groups := ingredientGroups(lists)
			if found != nil && !slices.EqualFunc(groups, found, func(a, b IngredientGroup) bool {
				return a.Title == b.Title && slices.Equal(a.Ingredients, b.Ingredients)
			}) {
				return nil
			}

			found = groups
		}
	}

	return found
}

func (d *document) mergeVisibleIngredients(groups, existing []IngredientGroup) []IngredientGroup {
	if len(groups) == 0 {
		return existing
	}

	if countIngredients(existing) == 0 {
		if improvesIngredients(groups, existing) {
			return groups
		}

		return existing
	}

	candidateCount := countIngredients(groups)
	if structuredLines(existing) > 0 || candidateCount < countIngredients(existing) || namedGroups(groups) < namedGroups(existing) {
		return existing
	}

	var source []Ingredient
	for _, group := range existing {
		source = append(source, group.Ingredients...)
	}

	used := make([]bool, len(source))
	matched, amounts := 0, 0

	merged := slices.Clone(groups)
	for g, group := range merged {
		if candidateCount == len(source) {
			merged[g].Ingredients = slices.Clone(group.Ingredients)
		}

		for i, row := range group.Ingredients {
			if semanticStatesAmount(row.Text) {
				amounts++
			}

			index, item, limited := d.matchUnusedIngredient(source, used, row.Text)
			if limited {
				return existing
			}

			if index < 0 {
				continue
			}

			if candidateCount == len(source) {
				merged[g].Ingredients[i] = item
			}

			used[index] = true
			matched++
		}
	}

	if matched == len(source) && amounts > 0 {
		return merged
	}

	return existing
}

func (d *document) matchUnusedIngredient(rows []Ingredient, used []bool, line string) (int, Ingredient, bool) {
	for i, row := range rows {
		if used[i] {
			continue
		}

		if d.budget.spend(1+len(row.Text)+len(line)) != nil {
			return -1, Ingredient{}, true
		}

		if item, ok := matchIngredientLine(row, line); ok {
			return i, item, false
		}
	}

	return -1, Ingredient{}, false
}
