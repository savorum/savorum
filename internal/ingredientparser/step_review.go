package ingredientparser

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/recipetext"
)

// Recognition for review never assigns a value, physical unit or batch role.
func compileReviewUnits(spec dialectSpec) *regexp.Regexp {
	if spec.Locale == "" {
		return nil
	}

	forms := slices.Concat(spec.Opaque, spec.PairedUnits, spec.Roles.ReviewUnits)
	for name, words := range spec.StepUnitForms {
		forms = append(forms, name)
		forms = append(forms, slices.Concat(words.Aliases, words.One, words.Two, words.Half)...)
	}

	for _, set := range catalog.AliasSets() {
		base, _, _ := strings.Cut(set.Language, "-")
		if base == spec.Locale && (strings.HasPrefix(set.UnitID, "mass.") || strings.HasPrefix(set.UnitID, "volume.")) {
			forms = append(forms, set.Forms...)
		}
	}

	literal := map[string]bool{}

	for _, name := range forms {
		name = strings.TrimRight(strings.ToLower(name), ".")
		if utf8.RuneCountInString(name) < 2 && (!recipetext.Unspaced(name) || strings.ContainsRune("两兩合斤", firstRune(name))) {
			continue
		}

		pattern := regexp.QuoteMeta(name)
		if recipetext.Unspaced(name) {
			letters := strings.Split(name, "")
			for i, letter := range letters {
				letters[i] = regexp.QuoteMeta(letter)
			}

			pattern = strings.Join(letters, `\s*`)
		}

		literal[pattern] = true
	}

	units := slices.Sorted(maps.Keys(literal))
	if len(units) == 0 {
		return nil
	}

	slices.SortStableFunc(units, func(a, b string) int { return len(b) - len(a) })

	numbers := slices.Concat(spec.Articles, slices.Sorted(maps.Keys(spec.NumberWords)))
	number := stepSingleNumber + `(?:\s*[-–—]\s*` + stepSingleNumber + `)?[;；]?\s*`

	gap := `\s+`
	if spec.Unspaced || spec.AttachedMeasures {
		gap = `\s*`
	}

	if spec.Locale == "ja" || spec.Locale == "zh" {
		number += "|" + hanNumberChars + "(?:の" + hanNumberChars + ")?" + gap
	}

	if len(numbers) > 0 {
		number += "|(?:" + alternation(numbers) + ")" + gap
	}

	return regexp.MustCompile(`(?i)((?:` + number + `)(?:[\pL\pM]+\s+){0,2}?)?(` + strings.Join(units, "|") + `)`)
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// Flattened ingredient lists can lose the boundary between a symbol and the next name.
var joinedListMeasure = regexp.MustCompile(`(?i)(` + stepSingleNumber + `\s*(?:kg|g|ml|cl|dl|l))(?-i:\p{Lu}\p{Ll})`)

func (r stepReading) reviewGaps(text string, groups []measurementExpression, offsets *stepOffsets, ranges []StepAmountRange) []StepAmountRange {
	re := r.grammar.roles.reviewUnits
	if re == nil || r.perServing {
		return ranges
	}

	var panels [][]int
	if panelHint.MatchString(text) {
		panels = fixedAmounts.FindAllStringIndex(text, -1)
	}

	// An unresolved phrase cannot borrow a number or unit from an
	// adjacent expression.
	start := 0
	for _, group := range groups {
		ranges = r.inspectGap(text, start, group.start, panels, offsets, ranges)
		start = group.end
	}

	ranges = r.inspectGap(text, start, len(text), panels, offsets, ranges)
	slices.SortFunc(ranges, func(a, b StepAmountRange) int { return a.Start - b.Start })

	result := ranges[:0]
	for _, span := range ranges {
		if n := len(result); n > 0 && result[n-1].End > span.Start {
			result[n-1].End = max(result[n-1].End, span.End)
		} else {
			result = append(result, span)
		}
	}

	return result
}

func overlapsAny(panels [][]int, start, end int) bool {
	for _, panel := range panels {
		if panel[0] < end && start < panel[1] {
			return true
		}
	}

	return false
}

func (r stepReading) inspectGap(text string, start, end int, panels [][]int, offsets *stepOffsets, ranges []StepAmountRange) []StepAmountRange {
	if end-start < 2 || len(ranges) >= maxStepSpans {
		return ranges
	}

	gap := text[start:end]
	for _, m := range joinedListMeasure.FindAllStringSubmatchIndex(gap, maxStepSpans-len(ranges)) {
		left, right := start+m[2], start+m[3]
		if !overlapsAny(panels, left, right) {
			if a, b, ok := offsets.sourceSpan(left, right); ok {
				ranges = append(ranges, StepAmountRange{Start: a, End: b})
			}
		}
	}

	for _, m := range r.grammar.roles.reviewUnits.FindAllStringSubmatchIndex(gap, maxStepSpans-len(ranges)) {
		left, right := start+m[0], start+m[1]
		if !overlapsAny(panels, left, right) && r.unclaimedMeasure(text, left, right, start+m[4]) {
			if a, b, ok := offsets.sourceSpan(left, right); ok {
				ranges = append(ranges, StepAmountRange{Start: a, End: b})
			}
		}
	}

	return ranges
}

func (r stepReading) unclaimedMeasure(text string, start, end, unit int) bool {
	d := r.grammar
	before, after := takeLastRunes(text[:start], 96), takeFirstRunes(text[end:], 96)
	left, _ := utf8.DecodeLastRuneInString(before)

	right, _ := utf8.DecodeRuneInString(after)
	first, _ := utf8.DecodeRuneInString(text[start:])

	attachedNumber := start != unit && unicode.IsNumber(first)
	if (!d.unspaced && !attachedNumber && (unicode.IsLetter(left) || unicode.IsMark(left)) && !d.validStepStart(before, first)) || unicode.IsNumber(left) || !d.validMeasureEnd(after) || unicode.Is(unicode.Latin, right) {
		return false
	}

	if d.steps.partialNumber.MatchString(before) || stepProduct.MatchString(after) || d.followedByContainer(after) || matchRegex(d.roles.sizedVessel, after) || matchRegex(d.roles.packageBefore, before) || matchRegex(d.roles.instrumentalBefore, before) || matchRegex(d.roles.vesselBefore, before) {
		return false
	}

	if d.precededByRate(before) || d.followedByRate(after) {
		return false
	}

	form := text[unit:end]

	lowerForm := strings.ToLower(form)
	if matchRegex(d.roles.sizedVessel, form) || d.steps.containerWords[lowerForm] {
		return false
	}

	// Check utensil/vessel modifiers between an article/number and the unit ("a measuring cup", "un grand verre").
	if unit > start {
		lead := strings.TrimSpace(text[start:unit])
		if matchRegex(d.roles.utensilMaterial, lead) || matchRegex(d.roles.sizedVessel, lead) {
			return false
		}
	}

	extra := slices.Contains(d.roles.bareReview, lowerForm)
	if extra && d.connective != nil && !d.connective.MatchString(strings.TrimSpace(after)) && !d.batchAction(before, after) {
		return false
	}

	// Non-numeric forms (bare units or indefinite articles like "un cucchiaio", "un vaso",
	// "a cup", "einem Esslöffel") need culinary food evidence rather than vessel/utensil prose.
	leadWord := ""
	if unit > start {
		leadWord = strings.ToLower(leadingWord(text[start:unit]))
	}

	articleLead := unit > start && !unicode.IsNumber(first) &&
		(slices.Contains(d.articles, leadWord) || slices.Contains(d.relations.Articles, leadWord))

	if unit == start || articleLead {
		return r.unclaimedArticleOrBare(before, after, lowerForm, unit == start, extra)
	}

	return true
}

func (r stepReading) unclaimedArticleOrBare(before, after, lowerForm string, bare, extra bool) bool {
	d := r.grammar
	if d.nameFirst && r.hasPrecedingIngredientOrFood(before) {
		return true
	}

	phrase := d.ingredientPhrase(after)
	if phrase == "" || matchRegex(d.roles.utensilMaterial, phrase) || matchRegex(d.roles.nonFoodStart, phrase) || bare && d.attachedMeasures {
		return false
	}

	_, _, listed := r.followingIngredient(after)
	foods := stepReading{grammar: d, candidates: d.steps.foodNames}
	_, _, food := foods.followingIngredient(after)

	if listed || food {
		return true
	}

	if slices.Contains(d.opaque, lowerForm) || extra {
		return false
	}

	if !bare && d.connective != nil && d.connective.MatchString(strings.TrimSpace(after)) {
		return true
	}

	return d.batchAction(before, after)
}

func (r stepReading) hasPrecedingIngredientOrFood(before string) bool {
	head := r.grammar.beforeMeasure(before)
	if _, _, priorListed := r.precedingIngredient(head); priorListed {
		return true
	}

	foods := stepReading{grammar: r.grammar, candidates: r.grammar.steps.foodNames}
	_, _, priorFood := foods.precedingIngredient(head)

	return priorFood
}

// An unresolved plural assignment can describe the portions of one dish
// or the amounts of several ingredients.
func (r stepReading) reviewDistributions(text string, groups []measurementExpression, offsets *stepOffsets, kept []StepAmountRange) []StepAmountRange {
	if r.perServing {
		return kept
	}

	d := r.grammar

	for i, group := range groups {
		if group.scalable() {
			_, end := expressionWindow(text, groups, i)
			kept = r.reviewEllipsis(group, text, end, offsets, kept)

			continue
		}

		if group.scope != ratioScope && group.scope != itemScope {
			continue
		}

		lo, hi := sentenceBounds(text, group.start, group.end)
		start, end := expressionWindow(text, groups, i)
		before := text[max(lo, start):group.start]
		after := text[group.end:min(hi, end)]

		left, marked := d.beforeMarker(before, d.relations.EachBefore)
		if !marked {
			continue
		}

		_, suffix := d.afterMarker(after, d.relations.EachAfter)
		if suffix && containsSeparator(left, d.relations.And) || containsSeparator(after, d.relations.And) && !d.newPredicate(after) {
			kept = r.appendUnresolved(kept, group, offsets)
		}
	}

	return kept
}

func containsSeparator(text string, words []string) bool {
	for pos, ch := range text {
		for _, word := range words {
			if word != "" && strings.HasPrefix(text[pos:], word) && (!unicode.IsLetter(ch) || hasWordBoundaries(text, pos, pos+len(word))) {
				return true
			}
		}
	}

	return false
}

// An omitted unit may follow a parallel predicate or a second measured ingredient.
func (r stepReading) reviewEllipsis(group measurementExpression, text string, end int, offsets *stepOffsets, kept []StepAmountRange) []StepAmountRange {
	if len(group.parts) != 1 || !spoonUnit(group.parts[0].quantity.Unit) {
		return kept
	}

	tail := takeFirstRunes(text[group.end:end], 96)

	first := leadingWord(strings.TrimSpace(tail))
	if first == "" {
		return kept
	}

	for pos, ch := range tail {
		if strings.ContainsRune(clauseStops, ch) {
			break
		}

		if pos == 0 || !unicode.IsNumber(ch) && !unicode.IsLetter(ch) || !r.grammar.validStepStart(tail[:pos], ch) {
			continue
		}

		bridge := strings.TrimSpace(tail[:pos])

		coordinated := r.grammar.endsWithWord(bridge, r.grammar.relations.And)
		if !coordinated && !strings.HasSuffix(bridge, ",") && !strings.HasSuffix(bridge, "+") {
			continue
		}

		n, ok := r.grammar.stepNumberAt(tail, pos)
		if !ok || n.determined || n.value == "" {
			continue
		}

		after := strings.TrimSpace(tail[n.end:])

		word := leadingWord(after)
		if word == "" || r.measureLabel(word) || recipetext.IsDurationUnit(word) {
			continue
		}

		if !r.implicitUnit(first, word, after, n) {
			continue
		}

		if a, b, ok := offsets.sourceSpan(group.end+pos, group.end+n.end); ok {
			return append(kept, StepAmountRange{Start: a, End: b})
		}
	}

	return kept
}

func (r stepReading) implicitUnit(first, word, after string, n stepNumber) bool {
	if r.grammar.connective != nil && r.grammar.connective.MatchString(after) && r.grammar.ingredientPhrase(after) != "" {
		return true
	}

	if n.value == "1" && n.worded {
		return false
	}

	item, _, listed := r.followingIngredient(after)
	if listed {
		return measuredQuantity(item.quantity)
	}

	return strings.EqualFold(first, word)
}
