package webrecipe

import (
	"errors"
	"fmt"
	"io"
	"net/mail"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/ingredientparser"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/language"
)

// normalize turns one selected Recipe node into the intermediate model,
// tolerating the shapes real pages emit: a single object for an array, a
// number for a string, a step with no text, nested sections, and references
// standing in for nodes.
func (d structuredExtractor) normalize(warnings *[]Warning, chosen candidate) (*Recipe, error) {
	node := chosen.node
	result := d.recipeMetadata(warnings, node)

	var err error

	result.IngredientGroups, err = d.normalizeIngredients(recipeIngredients(node), result)
	if err != nil {
		return nil, err
	}

	var method InstructionSection
	if err := d.readInstructions(&method, node["recipeInstructions"], result, 0); err != nil {
		return nil, err
	}

	if len(method.Steps) > 0 {
		result.Sections = append(result.Sections, InstructionSection{Steps: method.Steps})
	}

	result.Sections = append(result.Sections, method.Sections...)
	result.Equipment = mergeEquipment(result.Equipment, toolsInSections(result.Sections))

	return result, nil
}

func (d structuredExtractor) recipeMetadata(warnings *[]Warning, node jsonvalue.Object) *Recipe {
	structuredID := firstString(node["@id"])
	result := &Recipe{
		Name:        collapseSpace(firstString(node["name"])),
		Description: collapseSpace(firstString(node["description"])),
		Language:    d.recipeLanguage(warnings, node),
		Warnings:    append([]Warning(nil), (*warnings)...),
	}
	// A URL-shaped @id is a provenance candidate, not an application-scoped
	// identifier. Non-URL identifiers remain useful to deterministic import
	// identity, but are never persisted as recipe.SourceID without an
	// application namespace.
	if !looksLikeAddress(structuredID) {
		result.SourceID = strings.TrimSpace(structuredID)
	}

	provenanceCandidates := []string{firstString(node["url"])}
	if looksLikeAddress(structuredID) {
		provenanceCandidates = append(provenanceCandidates, structuredID)
	}

	provenanceCandidates = append(provenanceCandidates, d.canonicalURL(), d.pageURL)
	for _, candidate := range provenanceCandidates {
		if result.URL = safeProvenanceURL(candidate, d.pageURL); result.URL != "" {
			break
		}
	}

	result.Authors = normalizeAuthors(d.DOMIndex, node["author"])
	// Schema.org models all three as lists; publishers often write one
	// delimited string.
	result.Keywords = splitDelimitedList(flatStrings(node["keywords"]))
	result.Cuisines = splitDelimitedList(flatStrings(node["recipeCuisine"]))
	result.Categories = splitDelimitedList(flatStrings(node["recipeCategory"]))
	result.CookingMethods = trimmedList(flatStrings(node["cookingMethod"]))
	result.Published = firstString(node["datePublished"])
	result.Modified = firstString(node["dateModified"])
	result.Equipment = trimmedList(flatStrings(d.resolveAll(node["tool"])))
	result.Yields = normalizeYields(d.resolveAll(node["recipeYield"]))
	result.Nutrition = normalizeNutrition(d.resolveAll(node["nutrition"]))
	result.Diets = normalizeDiets(node["suitableForDiet"])
	result.ImageProvenance = d.normalizeImageProvenance(d.resolveAll(node["image"]))
	result.Times = Times{
		Prep:  firstString(node["prepTime"]),
		Cook:  firstString(node["cookTime"]),
		Total: firstString(node["totalTime"]),
	}

	result.Images = normalizeImages(d.resolveAll(node["image"]), d.pageURL)
	for _, note := range flatStrings(node["recipeNotes"]) {
		if note = collapseSpace(note); note != "" {
			result.Notes = append(result.Notes, note)
		}
	}

	return result
}

func (d structuredExtractor) recipeLanguage(warnings *[]Warning, node jsonvalue.Object) string {
	invalid := map[string]bool{}
	valid := func(value string) bool {
		if value == "" {
			return false
		}

		if _, err := language.Parse(value); err != nil {
			if invalid[value] {
				return false
			}

			invalid[value] = true
			*warnings = append(*warnings, Warning{
				Code:    "invalid-language-tag",
				Message: fmt.Sprintf("The page states an invalid language tag %q; review the recipe language.", value),
			})

			return false
		}

		return true
	}

	if stated := strings.TrimSpace(firstString(node["inLanguage"])); valid(stated) {
		return normalizeIngestLocale(stated)
	}

	for _, block := range d.blocks {
		if stated := languageInGraph(block.value, valid); stated != "" {
			return normalizeIngestLocale(stated)
		}
	}

	if stated := strings.TrimSpace(d.language); valid(stated) {
		return normalizeIngestLocale(stated)
	}

	return ""
}

// normalizeIngestLocale maps generic Norwegian ("no") from web metadata to
// Bokmal ("nb") at the ingest boundary so SREF alias lookup stays strict.
func normalizeIngestLocale(tag string) string {
	if strings.EqualFold(tag, "no") {
		return "nb"
	}

	if len(tag) > 3 && strings.EqualFold(tag[:3], "no-") {
		return "nb" + tag[2:]
	}

	return tag
}

func languageInGraph(value *jsonvalue.Value, valid func(string) bool) string {
	switch {
	case value.IsObject():
		typed := value.Members
		if language := strings.TrimSpace(firstString(typed["inLanguage"])); valid(language) {
			return language
		}

		return languageInGraph(typed["@graph"], valid)
	case value.IsArray():
		typed := value.Elements
		for _, member := range typed {
			if language := languageInGraph(member, valid); language != "" {
				return language
			}
		}
	}

	return ""
}

func toolsInSections(sections []InstructionSection) []string {
	var result []string

	for _, section := range sections {
		for _, step := range section.Steps {
			result = append(result, step.Tools...)
		}

		result = append(result, toolsInSections(section.Sections)...)
	}

	return result
}

func mergeEquipment(groups ...[]string) []string {
	var result []string

	seen := map[string]bool{}

	for _, group := range groups {
		for _, value := range group {
			value = collapseSpace(value)
			if value == "" || seen[value] {
				continue
			}

			seen[value] = true
			result = append(result, value)
		}
	}

	return result
}

func validAuthorName(name string) bool {
	if name == "" || looksLikeAddress(name) {
		return false
	}

	if strings.Contains(name, "@") {
		address, err := mail.ParseAddress(name)
		return err != nil || address.Address != name
	}

	return true
}

func normalizeAuthors(d *DOMIndex, value *jsonvalue.Value) []Author {
	var (
		result []Author
		visit  func(*jsonvalue.Value)
	)

	visit = func(value *jsonvalue.Value) {
		switch {
		case value.IsText():
			typed := value.Text

			name := collapseSpace(typed)
			if validAuthorName(name) {
				result = append(result, Author{Name: name})
			}
		case value.IsArray():
			typed := value.Elements
			for _, item := range typed {
				visit(item)
			}
		case value.IsObject():
			typed := value.Members
			resolved := d.resolveObject(typed)

			name := collapseSpace(firstString(resolved["name"]))
			if name == "" {
				name = collapseSpace(postText(resolved["@value"]))
			}

			if !validAuthorName(name) {
				return
			}

			author := Author{Name: name}
			person := hasType(resolved["@type"], "Person")

			organization := hasType(resolved["@type"], "Organization")
			switch {
			case person && !organization:
				author.Kind = "person"
			case organization && !person:
				author.Kind = "organization"
			}

			author.URL = safeProvenanceURL(firstString(resolved["url"]), d.pageURL)
			if author.URL == "" {
				author.URL = safeProvenanceURL(firstString(resolved["@id"]), d.pageURL)
			}

			result = append(result, author)
		}
	}
	visit(d.resolveAll(value))

	return result
}

// safeProvenanceURL is the only route from a fetch or page-authored address to
// durable recipe provenance. Queries and fragments are never persisted: they
// are commonly bearer material and there is no general way to distinguish a
// secret from a legitimate query-semantic key. Relative canonical and author
// links are resolved against the fetched page before the same policy applies.
func safeProvenanceURL(value, base string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil {
		return ""
	}

	if !parsed.IsAbs() {
		baseURL, baseErr := url.Parse(strings.TrimSpace(base))
		if baseErr != nil || baseURL.User != nil || baseURL.Hostname() == "" ||
			(!strings.EqualFold(baseURL.Scheme, "http") && !strings.EqualFold(baseURL.Scheme, "https")) {
			return ""
		}

		parsed = baseURL.ResolveReference(parsed)
	}

	if strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https") {
		if parsed.Hostname() == "" || parsed.User != nil {
			return ""
		}

		parsed.RawQuery = ""
		parsed.ForceQuery = false
		parsed.Fragment = ""
		parsed.RawFragment = ""

		return parsed.String()
	}

	return ""
}

// resolveAll follows bare @id references inside a value so that an author or a
// tool written once and referenced here still yields its content.
func (d *DOMIndex) resolveAll(value *jsonvalue.Value) *jsonvalue.Value {
	switch {
	case value.IsArray():
		typed := value.Elements

		result := make([]*jsonvalue.Value, 0, len(typed))
		for _, item := range typed {
			result = append(result, d.resolveAll(item))
		}

		return jsonvalue.FromArray(result)
	case value.IsObject():
		typed := value.Members
		return jsonvalue.FromObject(d.resolveObject(typed))
	}

	return value
}

// normalizeYield accepts text, QuantitativeValue, bare numbers, and arrays,
// keeping the source wording because "makes 12 rolls" says more than 12 does.
func normalizeYield(value *jsonvalue.Value) Yield {
	switch {
	case value.IsObject():
		typed := value.Members
		if hasType(typed["@type"], "QuantitativeValue") || typed["unitText"] != nil || typed["value"] != nil {
			amount := firstString(typed["value"])

			unit := firstString(typed["unitText"])
			if unit == "" {
				unit = firstString(typed["unitCode"])
			}

			text := collapseSpace(strings.TrimSpace(amount + " " + unit))
			if name := firstString(typed["name"]); text == "" && name != "" {
				text = name
			}

			return Yield{Text: text, Value: amount, Unit: unit}
		}
	case value.IsArray():
		typed := value.Elements
		// A list of yields is usually the same yield said twice: ["12", "12
		// rolls"]. The most descriptive member is the one worth keeping.
		best := ""
		for _, item := range flatStrings(jsonvalue.FromArray(typed)) {
			if len(collapseSpace(item)) > len(best) {
				best = collapseSpace(item)
			}
		}

		return Yield{Text: best}
	}

	return Yield{Text: collapseSpace(firstString(value))}
}

func normalizeImages(value *jsonvalue.Value, base string) []string {
	var result []string

	seen := map[string]bool{}
	add := func(address string) {
		if strings.TrimSpace(address) == "" {
			return
		}

		address = pageImageURL(address, base)
		if address != "" && !seen[address] {
			seen[address] = true
			result = append(result, address)
		}
	}

	var visit func(*jsonvalue.Value)

	visit = func(value *jsonvalue.Value) {
		switch {
		case value.IsText():
			typed := value.Text
			add(typed)
		case value.IsArray():
			typed := value.Elements
			for _, item := range typed {
				visit(item)
			}
		case value.IsObject():
			typed := value.Members
			if referenceOnly(typed) {
				for _, address := range structuredURLs(jsonvalue.FromObject(typed)) {
					add(address)
				}
			}

			for _, key := range []string{"url", "contentUrl"} {
				for _, address := range structuredURLs(typed[key]) {
					add(address)
				}
			}
		}
	}
	visit(value)

	return result
}

// ingredientHeading recognizes a group heading ("For the frosting") that a page
// put into recipeIngredient as though it were food.
var ingredientHeading = regexp.MustCompile(`(?i)^(?:for\s+(?:the\s+|your\s+)?\S.*|.*:)$`)

func looksLikeIngredientHeading(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 60 {
		return false
	}

	if strings.ContainsAny(text, "0123456789") {
		return false
	}

	return ingredientHeading.MatchString(text)
}

func (d structuredExtractor) appendIngredientLines(lines []Ingredient, source, locale string) []Ingredient {
	start := len(lines)

	for line := range strings.SplitSeq(d.recipeProse(source), "\n") {
		text := collapseSpace(line)
		if text == "" {
			continue
		}

		if len(lines) > start {
			previous := &lines[len(lines)-1]
			if bareNumber.MatchString(previous.Text) || ingredientparser.MeasureOnly(previous.Text, locale) {
				previous.Text += " " + text
				continue
			}
		}

		lines = append(lines, Ingredient{Text: text})
	}

	return lines
}

// normalizeIngredients reads recipeIngredient as Text, PropertyValue, ItemList,
// arrays, or single objects. A structured interpretation is recorded only when
// the page itself supplied one.
func (d structuredExtractor) normalizeIngredients(value *jsonvalue.Value, into *Recipe) ([]IngredientGroup, error) {
	var (
		flat  []Ingredient
		visit func(*jsonvalue.Value, int) error
	)

	visit = func(value *jsonvalue.Value, depth int) error {
		if err := d.visitRecipeMember(depth); err != nil {
			return err
		}

		switch {
		case value.IsText():
			typed := value.Text
			flat = d.appendIngredientLines(flat, typed, into.Language)
		case value.IsNumber():
			typed := value.Float64
			flat = append(flat, Ingredient{Text: trimNumber(typed)})
		case value.IsArray():
			typed := value.Elements
			for _, item := range typed {
				if err := visit(item, depth+1); err != nil {
					return err
				}
			}
		case value.IsObject():
			typed := value.Members

			typed = d.resolveObject(typed)
			if literal, ok := typed["@value"].AsString(); ok {
				return visit(jsonvalue.FromString(literal), depth+1)
			}

			if list, ok := typed["@list"]; ok {
				return visit(list, depth+1)
			}

			if inner := typed["itemListElement"]; inner != nil {
				return visit(jsonvalue.FromArray(sortedListElements(inner)), depth+1)
			}

			ingredient := propertyIngredient(typed)
			if ingredient.Text != "" {
				flat = append(flat, ingredient)
			}
		}

		return nil
	}
	if err := visit(value, 0); err != nil {
		return nil, err
	}

	groups, recovered := groupIngredientLines(flat, "")
	if recovered {
		into.warn("ingredient-headings-recovered",
			"This page listed its ingredient group headings among the ingredients. Savorum read them as headings.")
	}

	return groups, nil
}

func groupIngredientLines(flat []Ingredient, title string) ([]IngredientGroup, bool) {
	if len(flat) == 0 {
		return nil, false
	}

	groups := []IngredientGroup{{Title: title}}
	recovered := false

	for index, ingredient := range flat {
		if ingredient.Amount == "" && looksLikeIngredientHeading(ingredient.Text) && followedByContent(flat, index) {
			title := strings.TrimSuffix(strings.TrimSpace(ingredient.Text), ":")
			groups = append(groups, IngredientGroup{Title: collapseSpace(title)})
			recovered = true

			continue
		}

		groups[len(groups)-1].Ingredients = append(groups[len(groups)-1].Ingredients, ingredient)
	}

	result := groups[:0]
	for _, group := range groups {
		if len(group.Ingredients) > 0 || group.Title != "" {
			result = append(result, group)
		}
	}

	return result, recovered
}

func propertyIngredient(value jsonvalue.Object) Ingredient {
	ingredient := Ingredient{
		Amount: firstString(value["value"]),
		Name:   collapseSpace(firstString(value["name"])),
		Note:   collapseSpace(firstString(value["description"])),
	}

	ingredient.Unit = firstString(value["unitText"])
	if ingredient.Unit == "" {
		ingredient.Unit = firstString(value["unitCode"])
	}

	ingredient.Text = collapseSpace(strings.Join(nonEmpty(ingredient.Amount, ingredient.Unit, ingredient.Name), " "))
	if ingredient.Text == "" {
		ingredient.Text = collapseSpace(firstString(value["text"]))
	}

	return ingredient
}

func followedByContent(list []Ingredient, index int) bool {
	for _, later := range list[index+1:] {
		if !looksLikeIngredientHeading(later.Text) {
			return true
		}
	}

	return false
}

func (d structuredExtractor) visitRecipeMember(depth int) error {
	if depth > maximumJSONNesting {
		return controlledExtractionError(errExtractionLimited)
	}

	if err := d.budget.spend(128); err != nil {
		return controlledExtractionError(err)
	}

	return nil
}

// Loose steps after a nested section belong to the parent and keep their position.
func (section *InstructionSection) appendStep(step Step) {
	if len(section.Sections) == 0 {
		section.Steps = append(section.Steps, step)
		return
	}

	last := &section.Sections[len(section.Sections)-1]
	if last.Title != "" || len(last.Sections) > 0 {
		section.Sections = append(section.Sections, InstructionSection{Steps: []Step{step}})
		return
	}

	last.Steps = append(last.Steps, step)
}

func (d structuredExtractor) readInstructions(section *InstructionSection, value *jsonvalue.Value, into *Recipe, depth int) error {
	if err := d.visitRecipeMember(depth); err != nil {
		return err
	}

	switch {
	case value.IsText():
		typed := value.Text
		for _, text := range splitInstructionText(d.recipeProse(typed)) {
			section.appendStep(Step{Text: text})
		}
	case value.IsArray():
		typed := value.Elements
		for _, item := range sortedListElements(jsonvalue.FromArray(typed)) {
			if err := d.readInstructions(section, item, into, depth+1); err != nil {
				return err
			}
		}
	case value.IsObject():
		typed := value.Members
		return d.readInstructionObject(section, d.resolveObject(typed), into, depth)
	}

	return nil
}

func (d structuredExtractor) readInstructionObject(section *InstructionSection, node jsonvalue.Object, into *Recipe, depth int) error {
	if literal, ok := node["@value"].AsString(); ok {
		return d.readInstructions(section, jsonvalue.FromString(literal), into, depth+1)
	}

	if list, ok := node["@list"]; ok {
		return d.readInstructions(section, list, into, depth+1)
	}

	inner := node["itemListElement"]
	if hasType(node["@type"], "HowToSection") {
		child := InstructionSection{Title: collapseSpace(d.recipeProse(firstString(node["name"])))}
		if inner == nil {
			inner = node["steps"]
		}

		if err := d.readInstructions(&child, inner, into, depth+1); err != nil {
			return err
		}

		if text := collapseSpace(firstString(node["text"])); text != "" && len(child.Steps) == 0 && len(child.Sections) == 0 {
			child.appendStep(Step{Text: text})
		}

		if child.Title != "" || len(child.Steps) > 0 || len(child.Sections) > 0 {
			section.Sections = append(section.Sections, child)
		}
	} else if inner != nil && (hasType(node["@type"], "ItemList") || hasType(node["@type"], "CreativeWork")) {
		return d.readInstructions(section, inner, into, depth+1)
	} else if step, ok := d.normalizeStep(node, into); ok {
		section.appendStep(step)
	}

	return nil
}

// normalizeStep reads one HowToStep, whose content may be in HowToDirection and
// HowToTip children instead of text, or missing entirely.
func (d structuredExtractor) normalizeStep(node jsonvalue.Object, into *Recipe) (Step, bool) {
	step := Step{
		Name: collapseSpace(firstString(node["name"])),
		Text: collapseSpace(d.recipeProse(strings.Join(rawStrings(node["text"]), ", "))),
		URL:  firstString(node["url"]),
	}
	if step.Text == "" && (hasType(node["@type"], "HowToStep") || hasType(node["@type"], "ListItem")) {
		step.Text = collapseSpace(d.recipeProse(strings.Join(rawStrings(node["description"]), ", ")))
	}

	if hasType(node["@type"], "HowToTip") {
		step.Tips = append(step.Tips, step.Text)
	}

	for _, child := range sortedListElements(node["itemListElement"]) {
		object, ok := d.resolve(child).AsObject()
		if !ok {
			if text := collapseSpace(firstString(child)); text != "" {
				step.Directions = append(step.Directions, text)
			}

			continue
		}

		text := collapseSpace(firstString(object["text"]))
		if text == "" {
			text = collapseSpace(postText(object["@value"]))
		}

		if text == "" {
			text = collapseSpace(firstString(object["name"]))
		}

		if text == "" {
			continue
		}

		if hasType(object["@type"], "HowToTip") {
			step.Tips = append(step.Tips, text)
		} else {
			step.Directions = append(step.Directions, text)
		}
	}

	step.Supply = trimmedList(flatStrings(d.resolveAll(node["supply"])))
	step.Tools = trimmedList(flatStrings(d.resolveAll(node["tool"])))
	step.Images = normalizeImages(d.resolveAll(node["image"]), d.pageURL)

	if step.Text != "" && numberingOnly.MatchString(step.Name) {
		step.Name = ""
	}

	if step.Text == "" && len(step.Directions) == 0 && len(step.Tips) == 0 {
		// A step with a name and nothing else is still something the page said.
		if step.Name == "" {
			into.warn("empty-step", "A step on this page had no text and was left out.")
			return Step{}, false
		}
	}

	return step, true
}

func (d structuredExtractor) recipeProse(text string) string {
	if d.budget.spend(len(text)) != nil {
		return ""
	}

	text = strings.ReplaceAll(text, "Â\u00a0", "\u00a0")

	decoded := !strings.Contains(text, "<")
	if decoded {
		text = decodeEntities(text)
		if !strings.Contains(text, "<") {
			return text
		}
	}

	return d.proseLines(text, decoded)
}

func (d structuredExtractor) proseLines(text string, decoded bool) string {
	tokens := html.NewTokenizer(strings.NewReader(text))
	tokens.SetMaxBuf(maximumHTMLTokenBytes)

	var out strings.Builder

	hidden := ""

	for d.budget.spend(1) == nil {
		kind := tokens.Next()
		switch kind {
		case html.CommentToken, html.DoctypeToken:
			continue
		case html.ErrorToken:
			if !errors.Is(tokens.Err(), io.EOF) {
				d.budget.remaining = -1
				return ""
			}

			return strings.TrimSpace(out.String())
		case html.TextToken:
			if hidden != "" {
				continue
			}

			data := tokens.Raw()
			if !decoded {
				data = tokens.Text()
			}

			out.Write(data)
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			raw := string(tokens.Raw())
			tag, _ := tokens.TagName()

			name := string(tag)
			if hidden != "" {
				if kind == html.EndTagToken && name == hidden {
					hidden = ""
				}

				continue
			}

			if kind == html.StartTagToken && hiddenProseTag(name) {
				hidden = name
				continue
			}

			writeProseTag(&out, tag, raw)
		}
	}

	return ""
}

func writeProseTag(out *strings.Builder, tag []byte, raw string) {
	if proseBoundary(string(tag)) {
		out.WriteByte('\n')
	} else if atom.Lookup(tag) == 0 {
		out.WriteString(raw)
	}
}

func hiddenProseTag(tag string) bool {
	switch tag {
	case "script", "style", "template", "noscript":
		return true
	}

	return false
}

// splitInstructionText divides a method given as one string at line breaks and
// explicit step numbering only; splitting on full stops would break "350 F."
func splitInstructionText(value string) []string {
	value = strings.ReplaceAll(value, "\r\n", "\n")

	var result []string

	for line := range strings.SplitSeq(value, "\n") {
		if line = collapseSpace(line); line != "" {
			result = append(result, line)
		}
	}

	if len(result) == 0 {
		return nil
	}

	if len(result) == 1 {
		if numbered := splitNumberedSteps(result[0]); len(numbered) > 1 {
			return numbered
		}
	}

	return result
}

var numberedStep = regexp.MustCompile(`(?:^|\s)(\d{1,2})[.):]\s+`)

var numberingOnly = regexp.MustCompile(`^(?:\p{L}{1,12}\.?\s*)?\p{Nd}{1,3}[.:]?$`)

// splitNumberedSteps recovers steps from a single line that numbers them, but
// only when the numbers run consecutively from one. Anything else is prose
// that happens to contain a number followed by a full stop.
func splitNumberedSteps(value string) []string {
	positions := numberedStep.FindAllStringSubmatchIndex(value, -1)
	if len(positions) < 2 || positions[0][0] != 0 {
		return nil
	}

	expected := 1
	for _, position := range positions {
		if value[position[2]:position[3]] != strconv.Itoa(expected) {
			return nil
		}

		expected++
	}

	var result []string

	for index, position := range positions {
		end := len(value)
		if index+1 < len(positions) {
			end = positions[index+1][0]
		}

		if text := collapseSpace(value[position[1]:end]); text != "" {
			result = append(result, text)
		}
	}

	return result
}

// sortedListElements unwraps ListItem containers and honours an explicit
// position when every member carries one.
func sortedListElements(value *jsonvalue.Value) []*jsonvalue.Value {
	var items []*jsonvalue.Value

	switch {
	case value.IsArray():
		typed := value.Elements
		items = typed
	case value.IsNull():
		return nil
	default:
		items = []*jsonvalue.Value{value}
	}

	unwrapped := make([]*jsonvalue.Value, 0, len(items))
	positions := make([]float64, 0, len(items))
	positioned := true

	for _, item := range items {
		object, ok := item.AsObject()
		if !ok {
			unwrapped = append(unwrapped, item)
			positions = append(positions, 0)
			positioned = false

			continue
		}

		position, hasPosition := object["position"].AsFloat64()
		if text, ok := object["position"].AsString(); ok {
			n, err := strconv.Atoi(strings.TrimSpace(text))
			position, hasPosition = float64(n), err == nil
		}

		if inner, isListItem := object["item"]; isListItem && hasType(object["@type"], "ListItem") {
			unwrapped = append(unwrapped, inner)
		} else {
			unwrapped = append(unwrapped, jsonvalue.FromObject(object))
		}

		positions = append(positions, position)

		if !hasPosition {
			positioned = false
		}
	}

	if !positioned {
		return unwrapped
	}

	order := make([]int, len(unwrapped))
	for index := range order {
		order[index] = index
	}

	sort.SliceStable(order, func(first, second int) bool {
		return positions[order[first]] < positions[order[second]]
	})

	result := make([]*jsonvalue.Value, 0, len(unwrapped))
	for _, index := range order {
		result = append(result, unwrapped[index])
	}

	return result
}

// splitDelimitedList recovers a list a publisher wrote as one string. It splits
// on the separators a serializer uses and nothing else: a value with no
// delimiter comes back exactly as authored, so "Chinese (Sichuan)" stays one
// cuisine.
func splitDelimitedList(values []string) []string {
	var result []string

	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' }) {
			if part = collapseSpace(part); part != "" {
				result = append(result, part)
			}
		}
	}

	return trimmedList(result)
}

func trimmedList(values []string) []string {
	var result []string

	seen := map[string]bool{}
	for _, value := range values {
		if value = collapseSpace(value); value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}

	return result
}

func nonEmpty(values ...string) []string {
	var result []string

	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}

	return result
}

func looksLikeAddress(value string) bool {
	value = strings.TrimSpace(value)
	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "//")
}
