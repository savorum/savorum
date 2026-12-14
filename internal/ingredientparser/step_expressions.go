package ingredientparser

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/recipe"
)

type measurementScope uint8

const (
	batchScope measurementScope = iota
	fixedScope
	itemScope
	ratioScope
)

type measurementExpression struct {
	members       []string
	start, end    int
	parts         []byteSpan
	scope         measurementScope
	resolved      bool
	hasIngredient bool
	grounded      bool
	continuesList bool
	total         bool
}

func (m measurementExpression) scalable() bool {
	return m.resolved && m.scope == batchScope
}

func (r stepReading) unresolvedMeasure(text string, start int, number stepNumber) (byteSpan, int, bool) {
	tail := strings.TrimLeftFunc(text[number.end:], unicode.IsSpace)
	if r.grammar.locale == "ro" && r.grammar.connective != nil {
		tail = strings.TrimPrefix(tail, r.grammar.connective.FindString(tail))
	}

	candidates := r.unitCandidates(tail)
	for _, c := range slices.Backward(candidates) {
		if r.measureLabel(c.form) {
			end := len(text) - len(tail) + c.byteLen
			if isAbbreviationPeriod(text[end:]) {
				end++
			}

			return byteSpan{start: start, end: end, unitForm: c.form}, end, true
		}
	}

	word := leadingWord(tail)

	rest := strings.TrimLeftFunc(tail[len(word):], unicode.IsSpace)
	if !number.determined && r.grammar.startsJoin(rest) {
		end := len(text) - len(tail) + len(word)
		return byteSpan{start: start, end: end}, end, true
	}

	return byteSpan{}, number.end, false
}

func nonoverlappingSpans(spans []byteSpan) []byteSpan {
	unique := spans[:0]
	for _, span := range spans {
		if n := len(unique); n > 0 && span.start < unique[n-1].end {
			if span.end > unique[n-1].end {
				unique[n-1].end = span.end
				unique[n-1].quantity = recipe.Quantity{}
			}

			continue
		}

		unique = append(unique, span)
	}

	return unique
}

func (d *dialect) expressions(text string, spans []byteSpan) []measurementExpression {
	spans = nonoverlappingSpans(spans)

	var groups []measurementExpression

	for len(spans) > 0 {
		expr := d.nextExpression(text, spans)
		groups = append(groups, expr)
		spans = spans[len(expr.parts):]
	}

	return groups
}

func (d *dialect) nextExpression(text string, spans []byteSpan) measurementExpression {
	size := 1
	end := spans[0].end
	boundary, _ := utf8.DecodeLastRuneInString(strings.TrimRightFunc(text[:spans[0].start], unicode.IsSpace))
	nested := boundary == '(' || boundary == '（'
	scope := batchScope

parts:
	for size < len(spans) {
		next := spans[size]

		prev := spans[size-1]

		join, linked := d.expressionJoin(text, prev, next)
		if !linked {
			break
		}

		switch join {
		case "×", "x", "*", "＊", "÷", "=", "＝":
			scope = fixedScope
		case "/":
			if d.fixedSlashPair(prev.quantity, next.quantity, text[next.end:]) {
				scope = fixedScope
			}
		case "(", "（":
			nested = true

			bridge := text[end:next.start]
			if _, rate := d.beforeMarker(bridge, d.relations.PerMeasure); rate || d.steps.ratioBefore != nil && d.steps.ratioBefore.MatchString(bridge) {
				scope = ratioScope
			}
		case ",", "，", "·", "・":
			if !nested {
				break parts
			}
		case "":
			if !nested && (spans[size-1].quantity.Unit == "" || next.quantity.Unit == "") {
				break parts
			}
		default:
			if !d.joinsMeasures(join) {
				break parts
			}
		}

		end = next.end
		size++
	}

	if nested {
		end = closingParenEnd(text, end)
	}

	return measurementExpression{start: spans[0].start, end: end, parts: spans[:size:size], scope: scope}
}

func (d *dialect) fixedSlashPair(a, b recipe.Quantity, after string) bool {
	return a.Unit == b.Unit || measureSizesDisagree(a.Amount, a.Unit, b.Amount, b.Unit) && d.ingredientPhrase(after) != ""
}

func closingParenEnd(text string, end int) int {
	tail := strings.TrimLeftFunc(text[end:], unicode.IsSpace)
	if ch, width := utf8.DecodeRuneInString(tail); ch == ')' || ch == '）' {
		return len(text) - len(tail) + width
	}

	return end
}

func (d *dialect) expressionJoin(text string, prev, next byteSpan) (string, bool) {
	if d.namedEquivalent(text, prev, next) {
		return "(", true
	}

	rest := text[prev.end:]
	if prev.implicit && !nextPairedMeasure.MatchString(rest) && !d.startsJoin(strings.TrimLeftFunc(rest, unicode.IsSpace)) {
		return "", false
	}

	join := d.measureJoin(text[prev.end:next.start])
	if slices.Contains(d.relations.And, join) && matchRegex(d.roles.packageBefore, takeLastRunes(text[:prev.start], 96)) {
		return "", false
	}

	return join, true
}

func (d *dialect) namedEquivalent(text string, prev, next byteSpan) bool {
	if prev.quantity.Unit != "" && !strings.HasPrefix(prev.quantity.Unit, "volume.cup.") {
		return false
	}

	if !strings.HasPrefix(strings.TrimSpace(text[next.end:]), ")") {
		return false
	}

	name, ok := strings.CutSuffix(strings.TrimSpace(text[prev.end:next.start]), "(")
	if !ok {
		return false
	}

	name = d.ingredientComplement(strings.TrimSpace(name))

	return name != "" && name == d.ingredientPhrase(name) && !d.newPredicate(name)
}

func (d *dialect) measureJoin(text string) string {
	text = strings.TrimLeftFunc(d.afterUnitEnding(text), unicode.IsSpace)

	first, size := utf8.DecodeRuneInString(text)
	if first == '(' || first == '（' || first == '/' || first == '+' || first == '＋' {
		rest := strings.TrimLeftFunc(text[size:], unicode.IsSpace)
		if d.approximate.FindString(rest) == rest {
			return string(first)
		}

		if (first == '(' || first == '（') && leadingWord(rest) == strings.TrimSpace(rest) {
			return string(first)
		}
	}

	return strings.ToLower(strings.TrimSpace(text))
}

func (d *dialect) startsJoin(rest string) bool {
	if _, ok := d.cutPlus(rest); ok {
		return true
	}

	if _, ok := d.cutOr(rest); ok {
		return true
	}

	first, _ := utf8.DecodeRuneInString(rest)

	return strings.ContainsRune("+＋/×*＊÷=＝", first)
}

func (d *dialect) joinsMeasures(join string) bool {
	return join == "+" || join == "＋" || join == "/" || slices.Contains(d.plusWords, join) || slices.Contains(d.orWords, join)
}

type measureEvidence struct {
	members    []string
	ambiguous  bool
	ref        string
	matched    bool
	declared   bool
	head, tail string
	scalable   bool
	food       bool
	action     bool
	argument   bool
}

func (r stepReading) evidence(before, after string, span byteSpan) measureEvidence {
	d := r.grammar

	candidate, head, tail := r.measureIngredient(before, after)
	if candidate.normalized != "" {
		q := candidate.quantity

		if !r.authored && candidate.id == "" && !candidate.scalable && d.inflected(candidate.normalized) {
			candidate.scalable = slices.ContainsFunc(r.candidates, func(item ingredientCandidate) bool {
				return item.scalable && item.quantity != nil && item.quantity.Unit == span.quantity.Unit &&
					d.matchesListedName(item, candidate.normalized, candidate.normalized, span)
			})
		}

		if candidate.derived && span.determiner != "" && q != nil && q.Unit != "" && span.quantity.Unit != "" && q.Unit != span.quantity.Unit {
			candidate.scalable = false
		}

		return measureEvidence{
			ref: candidate.id, matched: true, head: head, tail: tail,
			scalable: candidate.scalable,
			argument: !r.authored && candidate.id == "",
			action:   candidate.scalable && d.batchAction(head, tail),
			declared: candidate.id != "" && q != nil && q.Unit == span.quantity.Unit && q.Amount != nil && isOne(*q.Amount),
		}
	}

	vocabulary := stepReading{grammar: d, candidates: d.steps.foodNames}

	food, head, tail := vocabulary.measureIngredient(before, after)
	if r.authored {
		return measureEvidence{head: head, tail: after}
	}

	found := food.normalized != ""
	phrase := d.ingredientPhrase(after)

	unit := span.quantity.Unit
	action := d.batchAction(head, tail)

	instrumental := span.implicit && slices.Contains(d.steps.instrumentalMeasures, strings.ToLower(span.unitForm))
	countedSpoon := span.worded && span.determiner == "" && food.scalable && spoonUnit(unit) && !instrumental
	scalable := countedSpoon || found && r.coordinatedFood(before, vocabulary) || r.listedMeasure(food, phrase, span)

	return measureEvidence{
		head: head, tail: tail, food: found, argument: phrase != "",
		action: action, scalable: scalable,
	}
}

func (d *dialect) omittedUnit(tail string) bool {
	rest, ok := d.afterMarker(tail, d.orWords)
	if !ok {
		return false
	}

	number := stepFigure.FindString(rest)
	if form, _, found := cutAnyWord(rest, d.steps.hundreds); found {
		number = form
	} else if number == "" {
		number = leadingWord(rest)
		if d.numberWords[strings.ToLower(number)] == "" {
			return false
		}
	}

	end, _ := utf8.DecodeRuneInString(strings.TrimSpace(rest[len(number):]))

	return end == 0 || strings.ContainsRune(clauseStops+",،，)）", end)
}

func (r stepReading) resolveExpression(text string, expr *measurementExpression, evidence measureEvidence) bool {
	d := r.grammar

	expr.members = evidence.members

	expr.hasIngredient = evidence.matched || evidence.food

	expr.grounded = evidence.matched && evidence.scalable || len(evidence.members) > 0
	if evidence.ambiguous || d.omittedUnit(evidence.tail) {
		return false
	}

	for i := range expr.parts {
		span := &expr.parts[i]
		if span.quantity.Amount == nil || span.quantity.Unit == "" || span.worded && !r.writtenMeasure(text, expr.end, span, evidence) {
			return false
		}

		tail := strings.TrimLeftFunc(text[span.end:], unicode.IsSpace)
		if d.inflectedAfter != nil && d.inflectedAfter.MatchString(tail) || span.implicit && d.modifier != nil && d.modifier.MatchString(tail) {
			return false
		}

		span.ingredientRef = evidence.ref
		_, postposed := d.afterMarker(tail, d.relations.ApproximateAfter)
		span.quantity.Amount.Approximate = span.quantity.Amount.Approximate || postposed || d.steps.approximation.MatchString(takeLastRunes(text[:span.start], 96))
	}

	return true
}

func (r stepReading) writtenMeasure(text string, end int, span *byteSpan, evidence measureEvidence) bool {
	d := r.grammar
	if d.locale == "ko" {
		if !d.koreanMeasureEnd(text[span.end:]) || d.endsWithWord(text[:span.start], d.opaque) {
			return false
		}

		if span.quantity.Unit == "volume.cup.kr" && evidence.food {
			return true
		}
	}

	if span.implicit {
		if _, _, split := cutAnyWord(strings.TrimLeftFunc(evidence.tail, unicode.IsSpace), d.steps.postposedOne); split {
			return false
		}
	}

	if span.determiner != "" {
		return evidence.scalable && d.singularWording(text, span, evidence)
	}

	if !r.authored && spoonUnit(span.quantity.Unit) {
		if evidence.action && (d.locale == "ko" || evidence.argument && (span.implicit || d.locale == "vi" || d.locale == "id")) {
			return true
		}
	}

	metricUnit := isMetricStepUnit(span.quantity.Unit)
	if evidence.scalable || evidence.food && (span.quantity.Amount.Min != nil || metricUnit) ||
		evidence.action && (evidence.food || evidence.argument && !isOne(*span.quantity.Amount)) {
		return true
	}

	if r.explicitCulinaryMeasure(text[:span.start], span, text[end:], evidence) {
		return true
	}

	return (!span.implicit || !isOne(*span.quantity.Amount) || evidence.food || metricUnit && evidence.argument) && r.explicitMeasure(text[:span.start], span, text[end:])
}

func (r stepReading) conflictsWithListed(phrase string) bool {
	folded := normalizeIngredientName(phrase)
	if folded == "" {
		return false
	}

	if r.grammar.connective != nil {
		raw := leadingWord(phrase)

		word := strings.ToLower(raw)
		if len(r.grammar.steps.shortNames[word]) > 0 && r.grammar.connective.MatchString(strings.TrimSpace(phrase[len(raw):])) {
			if slices.ContainsFunc(r.candidates, func(c ingredientCandidate) bool { return c.normalized == word }) {
				return true
			}
		}
	}

	for _, c := range r.candidates {
		if listed, end, ok := r.suffixAmountAt(c.normalized, 0); ok && listed.quantity.Unit != "" {
			name := r.grammar.ingredientComplement(c.normalized[end:])
			if strings.HasPrefix(name, folded+" ") {
				return true
			}
		}
	}

	return false
}

func (r stepReading) explicitCulinaryMeasure(before string, span *byteSpan, after string, evidence measureEvidence) bool {
	d := r.grammar
	roles := &d.roles

	if r.authored || evidence.matched || span.implicit && slices.Contains(d.steps.instrumentalMeasures, strings.ToLower(span.unitForm)) {
		return false
	}

	unit := span.quantity.Unit
	if !spoonUnit(unit) && (!strings.HasPrefix(unit, "volume.cup.") || !r.recipeUnits[unit] && !evidence.action) {
		return false
	}

	rest := strings.TrimLeftFunc(after, unicode.IsSpace)

	phrase := d.ingredientPhrase(after)
	if phrase == "" || matchRegex(roles.utensilMaterial, phrase) || r.conflictsWithListed(phrase) {
		return false
	}

	if strings.HasPrefix(unit, "volume.cup.") && matchRegex(roles.servingGarnish, before) {
		return false
	}

	if d.connective != nil && d.connective.MatchString(rest) {
		return !matchRegex(roles.nonFoodStart, phrase)
	}

	if d.locale == "ar" || d.locale == "he" {
		if matchRegex(roles.instrumentalBefore, before) {
			return false
		}

		return !matchRegex(roles.nonFoodStart, phrase)
	}

	if d.attachedMeasures {
		return evidence.action || !isOne(*span.quantity.Amount)
	}

	if d.connective == nil && !matchRegex(roles.nonFoodStart, phrase) && !matchRegex(roles.instrumentalBefore, before) {
		return evidence.action || !span.implicit || len(d.articles) == 0
	}

	return false
}

func isMetricStepUnit(unit string) bool {
	if strings.HasSuffix(unit, "liter") {
		return true
	}

	return strings.HasPrefix(unit, "mass.") && strings.HasSuffix(unit, "gram")
}

func spoonUnit(unit string) bool {
	return strings.HasPrefix(unit, "volume.tablespoon.") || strings.HasPrefix(unit, "volume.teaspoon.")
}

func (r stepReading) explicitMeasure(before string, span *byteSpan, after string) bool {
	amount := span.quantity.Amount

	unit := span.quantity.Unit
	if unit == "volume.go.jp" {
		return r.grammar.japaneseMeasureEnd(after) || strings.HasPrefix(after, "分の")
	}

	if !span.implicit && isMetricStepUnit(unit) && utf8.RuneCountInString(span.unitForm) > 1 && r.grammar.ingredientPhrase(after) != "" {
		return true
	}

	if span.implicit && isMetricStepUnit(unit) && len(r.grammar.articles) == 0 && r.grammar.ingredientPhrase(after) != "" {
		return true
	}

	if isOne(*amount) || r.grammar.hasInherentCount(span.unitForm) && r.grammar.ingredientPhrase(after) == "" {
		return false
	}

	fraction := amount.Value != nil && strings.Contains(amount.Value.String(), "/")

	if r.grammar.attachedMeasures {
		return (fraction || r.grammar.ingredientPhrase(after) != "") && spoonUnit(unit)
	}

	if fraction || strings.HasPrefix(unit, "mass.") || strings.HasSuffix(unit, "liter") {
		return true
	}

	if strings.HasPrefix(unit, "volume.cup.") && amount.Min == nil && !r.recipeUnits[unit] {
		return false
	}

	rest := strings.TrimLeftFunc(after, unicode.IsSpace)
	if r.grammar.connective != nil && r.grammar.connective.MatchString(rest) {
		return true
	}

	if (r.grammar.connective == nil || r.grammar.hasInherentCount(span.unitForm)) &&
		spoonUnit(unit) && r.grammar.ingredientPhrase(after) != "" && !matchRegex(r.grammar.roles.instrumentalBefore, before) {
		if r.grammar.locale == "cs" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(after)), "do ") {
			return false
		}

		return true
	}

	return false
}

func (d *dialect) singularWording(text string, span *byteSpan, evidence measureEvidence) bool {
	measure := strings.ToLower(text[span.start:span.end])

	rule, found := d.steps.remainders[span.determiner]
	if !found {
		before := strings.TrimRightFunc(text[:span.start], unicode.IsSpace)
		head, _ := d.beforeMarker(before, []string{span.determiner})

		return !d.endsWithWord(head, d.articles) && slices.Contains(d.steps.singularMeasures, measure)
	}

	if !slices.Contains(rule.Units, measure) {
		return false
	}

	if len(rule.After) > 0 && !evidence.declared {
		if _, _, matched := cutAnyWord(strings.TrimLeftFunc(evidence.tail, unicode.IsSpace), rule.After); !matched {
			return false
		}
	}

	return true
}

// A shared amount and its itemized repetition form one display group.
func (r stepReading) restates(text string, shared measurementExpression, next []measurementExpression) bool {
	if len(shared.members) == 0 || len(next) < len(shared.members) || len(shared.parts) != 1 {
		return false
	}

	join := strings.TrimRight(text[shared.end:next[0].start], " \t")

	last, _ := utf8.DecodeLastRuneInString(join)
	if !strings.ContainsRune(clauseStops+":：(（", last) {
		return false
	}

	q := shared.parts[0].quantity
	if q.Amount == nil || q.Amount.Value == nil {
		return false
	}

	for i, id := range shared.members {
		part := next[i]
		if len(part.parts) != 1 {
			return false
		}

		other := part.parts[0].quantity
		if other.Unit != q.Unit || other.Amount == nil || other.Amount.Value == nil || *q.Amount.Value != *other.Amount.Value {
			return false
		}

		name, n, ok := r.followingIngredient(text[part.end:])
		if !ok || name.id != id {
			return false
		}

		if i+1 < len(shared.members) {
			end := next[i+1].start
			if part.end+n > end || strings.Trim(text[part.end+n:end], listSeparators+"\t\n;；") != "" {
				return false
			}
		}
	}

	return true
}
