package ingredientparser

import (
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
	"github.com/savorum/savorum/internal/units"
)

// StepAmount locates one explicit scalable mass or volume quantity inside step
// prose. Start and End are Unicode code point (rune) offsets into Step.Text.
// Approximate marks wording that remains outside the replacement span.
type StepAmount struct {
	GroupSize       int             `json:"group_size,omitempty" minimum:"2" doc:"On the first span of a compound measurement, the number of consecutive spans to display together, including this one. Keep the original group if any member cannot be displayed."`
	PreserveWording bool            `json:"preserve_wording,omitempty" doc:"When true, keep the original span and append the formatted quantity in parentheses. Otherwise replace the span with the formatted quantity."`
	Start           int             `json:"start" minimum:"0"`
	End             int             `json:"end" minimum:"1"`
	Quantity        recipe.Quantity `json:"quantity"`
	IngredientRef   string          `json:"ingredient_ref,omitempty" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`
}

// A package size stays fixed when a step is scaled. Some packaging words
// identify packages in prose without denoting a registry unit.
var packageContainers = func() map[string]map[string]bool {
	words := map[string]map[string]bool{
		"en": {
			"pouch": true, "pouches": true, "block": true, "blocks": true, "stick": true, "sticks": true,
			"bar": true, "bars": true, "tube": true, "tubes": true, "container": true, "containers": true,
		},
		"de": {"becher": true, "glas": true, "gläser": true},
		"fr": {"boîte": true, "boîtes": true, "boite": true, "boites": true},
	}

	for _, set := range catalog.AliasSets() {
		if !containers(set.UnitID) {
			continue
		}

		base := grammarLanguage(set.Language)
		if words[base] == nil {
			words[base] = make(map[string]bool)
		}

		for _, form := range set.Forms {
			words[base][strings.ToLower(form)] = true
		}
	}

	return words
}()

var unspacedPackageContainers = []string{"パック", "缶", "袋", "箱", "瓶", "ボトル"}

type stepReading struct {
	locale           string
	convention       units.Convention
	recipeUnits      map[string]bool
	grammar          *dialect
	candidates       []ingredientCandidate
	ingredientCount  int
	listedQuantities []recipe.SimpleQuantity
	authored         bool
	perServing       bool
	surrounding      stepContext
}

// StepAmountRange identifies a recognized measure left in the original wording.
// Offsets count Unicode code points and exclude End.
type StepAmountRange struct {
	Start int `json:"start" minimum:"0"`
	End   int `json:"end" minimum:"1"`
}

// StepMeasurements contains independent projections keyed by step ID.
type StepMeasurements struct {
	Scalable  map[string][]StepAmount
	AsWritten map[string][]StepAmountRange
}

// ExtractStepAmounts finds unambiguous mass and volume amounts in step prose,
// keyed by step ID. It abstains without a declared language or locale, for an
// unresolved unit alias, and for a rate or an increment.
func ExtractStepAmounts(document recipe.Document) map[string][]StepAmount {
	return AnalyzeStepAmounts(document).Scalable
}

// AnalyzeStepAmounts separates scalable expressions from unresolved measures.
// Known fixed quantities such as rates do not need review.
func AnalyzeStepAmounts(document recipe.Document) StepMeasurements {
	var result StepMeasurements

	locale := documentLocale(document)
	if locale == "" {
		return result
	}

	grammar := dialectFor(locale)
	if grammarLanguage(locale) == "" {
		grammar = numericStepDialect
	}

	ingCount, listedQtys := documentIngredientQuantities(document)

	read := stepReading{
		locale:           locale,
		grammar:          grammar,
		candidates:       ingredientCandidates(document, grammar, nil),
		ingredientCount:  ingCount,
		listedQuantities: listedQtys,
	}.withUnits(document.IngredientUnits())

	for _, section := range document.InstructionSections {
		portion := read.servingHeading(section.Title)
		for i, step := range section.Steps {
			context := read.withUses(document, step.IngredientUses)
			context.perServing = portion || read.servingHeading(step.Title)
			context.surrounding = grammar.surrounding(section.Steps, i, locale)

			amounts, unresolved := context.amounts(step.Text)
			if len(amounts) > 0 {
				if result.Scalable == nil {
					result.Scalable = make(map[string][]StepAmount)
				}

				result.Scalable[step.ID] = amounts
			}

			if len(unresolved) > 0 {
				if result.AsWritten == nil {
					result.AsWritten = make(map[string][]StepAmountRange)
				}

				result.AsWritten[step.ID] = unresolved
			}
		}
	}

	return result
}

func (r stepReading) withUses(document recipe.Document, uses []recipe.IngredientUse) stepReading {
	if len(uses) == 0 {
		return r
	}

	r.authored = true
	r.candidates = ingredientCandidates(document, r.grammar, uses)

	var local []string

	for _, candidate := range r.candidates {
		if candidate.quantity != nil {
			local = append(local, candidate.quantity.Units()...)
		}
	}

	if slices.ContainsFunc(local, func(id string) bool { return strings.HasPrefix(id, "volume.") }) {
		return r.withUnits(local)
	}

	return r
}

func documentIngredientQuantities(document recipe.Document) (int, []recipe.SimpleQuantity) {
	var (
		count int
		out   []recipe.SimpleQuantity
	)

	for _, section := range document.IngredientSections {
		for _, ingredient := range section.Ingredients {
			if len(ingredient.Alternatives) > 0 {
				for _, branch := range ingredient.Alternatives {
					count++
					out = appendSimpleQuantities(out, branch.Quantity)
				}

				continue
			}

			count++
			out = appendSimpleQuantities(out, ingredient.Quantity)
		}
	}

	return count, out
}

func appendSimpleQuantities(out []recipe.SimpleQuantity, q *recipe.Quantity) []recipe.SimpleQuantity {
	if q == nil {
		return out
	}

	if q.Amount != nil && q.Unit != "" {
		out = append(out, recipe.SimpleQuantity{Amount: *q.Amount, Unit: q.Unit})
	}

	for _, term := range q.Terms {
		if term.Unit != "" {
			out = append(out, term)
		}
	}

	for _, opt := range q.Options {
		if opt.Amount != nil && opt.Unit != "" {
			out = append(out, recipe.SimpleQuantity{Amount: *opt.Amount, Unit: opt.Unit})
		}

		for _, term := range opt.Terms {
			if term.Unit != "" {
				out = append(out, term)
			}
		}
	}

	return out
}

func (r stepReading) withUnits(ids []string) stepReading {
	r.convention = catalog.MeasurementConventionOf(ids)

	r.recipeUnits = make(map[string]bool, len(ids))
	for _, id := range ids {
		r.recipeUnits[id] = true
	}

	return r
}

func documentLocale(document recipe.Document) string {
	for _, candidate := range []string{document.SourceLocale, document.Language} {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}

		if tag, err := language.Parse(trimmed); err == nil && !tag.IsRoot() {
			return strings.ReplaceAll(trimmed, "_", "-")
		}
	}

	return ""
}

type byteSpan struct {
	worded        bool
	implicit      bool
	determiner    string
	start         int
	end           int
	quantity      recipe.Quantity
	unitForm      string
	ingredientRef string
}

var numericStepDialect = compileDialect(dialectSpec{})

func foldRadical(r rune) rune {
	if !unicode.Is(unicode.Radical, r) {
		return r
	}

	folded := norm.NFKC.String(string(r))
	if char, size := utf8.DecodeRuneInString(folded); size == len(folded) {
		return char
	}

	return r
}

func foldLocaleRune(r rune, arabic, romanian, turkish bool) rune {
	if arabic {
		switch r {
		case 'ـ':
			return -1
		case 'ی':
			return 'ي'
		}
	}

	if romanian {
		switch r {
		case 'ţ':
			return 'ț'
		case 'Ţ':
			return 'Ț'
		case 'ş':
			return 'ș'
		case 'Ş':
			return 'Ș'
		}
	}

	if turkish && (r == 'İ' || r == 'I') {
		return unicode.TurkishCase.ToLower(r)
	}

	return r
}

// A removed character at a span boundary belongs to neither adjacent quantity.
type sourceBoundary struct {
	offset, start, end int
}

type stepOffsets struct {
	text            string
	boundaries      []sourceBoundary
	position, runes int
}

func (o *stepOffsets) sourceSpan(start, end int) (int, int, bool) {
	if start < 0 || start >= end || end > len(o.text) {
		return 0, 0, false
	}

	if len(o.boundaries) > 0 {
		a := sort.Search(len(o.boundaries), func(i int) bool { return o.boundaries[i].offset >= start })
		b := sort.Search(len(o.boundaries), func(i int) bool { return o.boundaries[i].offset >= end })
		left, right := o.boundaries[a], o.boundaries[b]

		return left.start, right.end, left.offset == start && right.offset == end && left.start < right.end
	}

	if !utf8.RuneStart(o.text[start]) || end < len(o.text) && !utf8.RuneStart(o.text[end]) {
		return 0, 0, false
	}

	// Consecutive spans normally visit each byte once.
	if start < o.position {
		o.position, o.runes = 0, 0
	}

	first := o.runes + utf8.RuneCountInString(o.text[o.position:start])
	o.runes = first + utf8.RuneCountInString(o.text[start:end])
	o.position = end

	return first, o.runes, true
}

func stepMatchingText(source, locale string) (string, stepOffsets) {
	source = markDigitGroups(source, locale)

	base, _, _ := strings.Cut(locale, "-")
	arabic := strings.EqualFold(base, "ar")
	romanian := strings.EqualFold(base, "ro")
	turkish := strings.EqualFold(base, "tr")

	fold := func(r rune) rune {
		if r == '\u00ad' {
			return -1
		}

		if mapped := foldLocaleRune(r, arabic, romanian, turkish); mapped != r {
			return mapped
		}

		if r == '⁄' || r == '∕' || r == '／' {
			return '/'
		}

		if r == '‐' || r == '‑' || r == '－' {
			return '-'
		}

		if r >= 'Ａ' && r <= 'Ｚ' || r >= 'ａ' && r <= 'ｚ' {
			return r - 'Ａ' + 'A'
		}

		if unicode.Is(unicode.Zs, r) {
			return ' '
		}

		return foldRadical(r)
	}

	if norm.NFC.IsNormalString(source) && !strings.ContainsRune(source, '\u00ad') && (!arabic || !strings.ContainsRune(source, 'ـ')) {
		text := strings.Map(fold, source)
		return text, stepOffsets{text: text}
	}

	var segments norm.Iter
	segments.InitString(norm.NFC, source)

	var text strings.Builder

	offsets := []sourceBoundary{{}}
	runes := 0

	for !segments.Done() {
		start := segments.Pos()
		text.WriteString(strings.Map(fold, string(segments.Next())))
		runes += utf8.RuneCountInString(source[start:segments.Pos()])

		last := &offsets[len(offsets)-1]
		if text.Len() == last.offset {
			last.start = runes
		} else {
			offsets = append(offsets, sourceBoundary{offset: text.Len(), start: runes, end: runes})
		}
	}

	return text.String(), stepOffsets{text: text.String(), boundaries: offsets}
}

func (r stepReading) amounts(source string) ([]StepAmount, []StepAmountRange) {
	// Keep pathological input intact, including any connected expressions.
	if len(source) > 32*1024 || !utf8.ValidString(source) {
		return nil, nil
	}

	text, offsets := stepMatchingText(source, r.locale)
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}

	var found []byteSpan

	if len(r.grammar.prefixUnits) > 0 {
		found = append(found, r.prefixAmounts(text)...)
	}

	found = append(found, r.suffixAmounts(text)...)

	if len(found) > maxStepSpans {
		return nil, nil
	}

	sort.Slice(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}

		return found[i].end > found[j].end
	})

	expressions := r.grammar.expressions(text, found)
	r.classify(text, expressions)

	scaled, kept := r.projectExpressions(text, expressions, &offsets)
	if len(scaled) > 0 {
		kept = r.reviewDistributions(text, expressions, &offsets, kept)
	}

	kept = r.reviewGaps(text, expressions, &offsets, kept)

	return scaled, kept
}

func (r stepReading) projectExpressions(text string, expressions []measurementExpression, offsets *stepOffsets) ([]StepAmount, []StepAmountRange) {
	var (
		result     []StepAmount
		unresolved []StepAmountRange
	)

	for len(expressions) > 0 {
		expr := expressions[0]

		expressions = expressions[1:]
		if r.restates(text, expr, expressions) {
			for i, member := range expressions[:len(expr.members)] {
				member.parts[0].ingredientRef = expr.members[i]
				expr.resolved = expr.resolved && member.scalable()
				expr.parts = append(expr.parts, member.parts...)
			}

			expressions = expressions[len(expr.members):]
		}

		if !expr.scalable() {
			if expr.scope == batchScope {
				unresolved = r.appendUnresolved(unresolved, expr, offsets)
			}

			continue
		}

		first := len(result)

		for _, span := range expr.parts {
			start, end, ok := offsets.sourceSpan(span.start, span.end)
			if !ok {
				result = result[:first]
				break
			}

			result = append(result, StepAmount{
				Start: start, End: end, Quantity: span.quantity,
				IngredientRef: span.ingredientRef, PreserveWording: span.determiner != "",
			})
		}

		if size := len(result) - first; size > 1 {
			result[first].GroupSize = size
		}
	}

	return result, unresolved
}

func (r stepReading) appendUnresolved(ranges []StepAmountRange, expr measurementExpression, offsets *stepOffsets) []StepAmountRange {
	for _, part := range expr.parts {
		if !r.reviewable(offsets.text[:part.start], part, offsets.text[part.end:], expr.hasIngredient || len(expr.parts) > 1) {
			continue
		}

		if start, end, ok := offsets.sourceSpan(part.start, part.end); ok {
			ranges = append(ranges, StepAmountRange{Start: start, End: end})
		}
	}

	return ranges
}

func (r stepReading) reviewable(before string, part byteSpan, after string, hasIngredient bool) bool {
	if part.unitForm == "" && part.quantity.Amount == nil {
		return false
	}

	before = takeLastRunes(before, 96)
	after = takeFirstRunes(after, 96)

	if part.implicit && part.determiner == "" && !hasIngredient && (slices.Contains(r.grammar.steps.instrumentalMeasures, strings.ToLower(part.unitForm)) || r.grammar.ingredientPhrase(after) == "") {
		return false
	}

	if part.quantity.Unit != "" {
		return r.reviewableUnitSpan(before, part, after, hasIngredient)
	}

	return r.reviewableOpaqueOrAlias(part, after, hasIngredient)
}

func (r stepReading) reviewableUnitSpan(before string, part byteSpan, after string, hasIngredient bool) bool {
	if part.worded && !hasIngredient && (spoonUnit(part.quantity.Unit) || strings.HasPrefix(part.quantity.Unit, "volume.cup.")) {
		if matchRegex(r.grammar.roles.instrumentalBefore, before) || !r.grammar.nameFirst && r.grammar.ingredientPhrase(after) == "" {
			return false
		}
	}

	return !matchRegex(r.grammar.roles.utensilMaterial, r.grammar.ingredientPhrase(after)) || hasIngredient
}

func (r stepReading) reviewableOpaqueOrAlias(part byteSpan, after string, hasIngredient bool) bool {
	form := r.unitForm(part.unitForm)
	if strings.EqualFold(strings.TrimSuffix(form, "."), "c") || stepProduct.MatchString(after) || r.grammar.followedByContainer(after) {
		return false
	}

	if slices.Contains(r.grammar.opaque, strings.ToLower(form)) {
		if !hasIngredient && matchRegex(r.grammar.roles.sizedVessel, form) {
			return false
		}

		fraction := part.quantity.Amount != nil && !isWholeCount(*part.quantity.Amount)

		return hasIngredient || !part.implicit && (!part.worded || r.grammar.ingredientPhrase(after) != "" || fraction || strings.Contains(form, " "))
	}

	descriptor, known := catalog.DescribeAlias(form)
	if !known || !aliasMatchesBaseLanguage(form, r.locale) && (part.implicit || utf8.RuneCountInString(form) < 3) {
		return slices.Contains(r.grammar.steps.pairedUnits, strings.ToLower(form))
	}

	for _, id := range descriptor.CandidateUnitIDs {
		if strings.HasPrefix(id, "volume.") || strings.HasPrefix(id, "mass.") {
			return true
		}
	}

	return false
}

const maxStepSpans = 128

func (r stepReading) prefixAmounts(text string) []byteSpan {
	var spans []byteSpan

	endOfMatch := 0
	for index := range text {
		if index < endOfMatch {
			continue
		}

		if index > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:index])
			if !r.grammar.unspaced && (unicode.IsLetter(prev) || unicode.IsDigit(prev)) {
				continue
			}
		}

		matchedUnit := ""

		for _, candidate := range r.grammar.prefixUnits {
			if strings.HasPrefix(text[index:], candidate) {
				matchedUnit = candidate
				break
			}
		}

		if matchedUnit == "" {
			continue
		}

		if span, ok := r.prefixAmountAt(text, index, matchedUnit); ok {
			spans = append(spans, span)
			if len(spans) > maxStepSpans {
				break
			}

			endOfMatch = span.end
		}
	}

	return spans
}

func (r stepReading) prefixAmountAt(text string, start int, unit string) (byteSpan, bool) {
	unitID, ok := r.resolveUnit(unit)
	if !ok {
		return byteSpan{}, false
	}

	numberStart := len(text) - len(strings.TrimLeftFunc(text[start+len(unit):], unicode.IsSpace))

	first, found := r.grammar.stepNumberAt(text, numberStart)
	if !found {
		return byteSpan{}, false
	}

	amount, last, valid := r.grammar.stepRangeAfter(text, numberStart, first, false)
	if !valid {
		return byteSpan{}, false
	}

	end := last.end
	if strings.HasPrefix(text[end:], "杯") {
		end += len("杯")
	}

	if mixed, length := r.grammar.mixedStepAmount(amount, text[end:]); length > 0 {
		amount, end = mixed, end+length
	}

	if mixed, length := withFigureFraction(amount, text[end:], prefixAddition); length > 0 {
		amount, end = mixed, end+length
	}

	after := text[end:]
	if strings.HasPrefix(after, "と") && stepFigure.MatchString(strings.TrimPrefix(after, "と")) || stepProduct.MatchString(after) || prefixAddition.MatchString(after) {
		return byteSpan{}, false
	}

	_, approximate := r.grammar.afterMarker(after, r.grammar.relations.ApproximateAfter)
	if last.worded && approximate && !r.grammar.batchAction("", after) {
		if _, _, found := r.precedingIngredient(r.grammar.beforeMeasure(text[:start])); !found {
			return byteSpan{}, false
		}
	}

	if (last.worded && !approximate && !r.grammar.japaneseMeasureEnd(after)) || strings.HasPrefix(after, "分の") || !validAfterStepUnit(after, r.grammar.unspaced) || r.grammar.followedByContainer(after) {
		return byteSpan{}, false
	}

	return byteSpan{start: start, end: end, quantity: recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &amount, Unit: unitID}}, true
}

func (d *dialect) japaneseMeasureEnd(tail string) bool {
	next, _ := utf8.DecodeRuneInString(tail)

	return tail == "" || unicode.IsSpace(next) || unicode.IsPunct(next) ||
		strings.ContainsRune("のをとでにはもが", next) ||
		matchRegex(d.steps.postposedAction, tail) || slices.ContainsFunc(d.relations.EachAfter, func(word string) bool { return strings.HasPrefix(tail, word) })
}

func (d *dialect) suffixStart(text string, start int, char rune, spans []byteSpan) bool {
	if d.validStepStart(text[:start], char) || d.locale == "he" && d.attachedFraction(text, start) {
		return true
	}

	if len(spans) > 0 && text[spans[len(spans)-1].end:start] == "/" {
		return true
	}

	prev, _ := utf8.DecodeLastRuneInString(text[:start])

	return unicode.IsLetter(char) && (prev == '\'' || prev == '’')
}

func (r stepReading) suffixAmounts(text string) []byteSpan {
	var spans []byteSpan

	consumed := 0
	for start, char := range text {
		if start < consumed || (!unicode.IsLetter(char) && !unicode.IsNumber(char)) {
			continue
		}

		validStart := r.grammar.suffixStart(text, start, char, spans)
		if unicode.IsLetter(char) && !validStart {
			continue
		}

		span, next, found := r.suffixAmountAt(text, start)
		consumed = next

		if !found && next > start && len(spans) > 0 {
			join := r.grammar.measureJoin(text[spans[len(spans)-1].end:start])
			if r.grammar.joinsMeasures(join) {
				span, found = byteSpan{start: start, end: next}, true
			}
		}

		if !found {
			continue
		}

		before := takeLastRunes(text[:start], 96)
		if (validStart || r.listMeasure(text, before, spans, span)) && !r.grammar.steps.partialNumber.MatchString(before) {
			spans = append(spans, span)
			if len(spans) > maxStepSpans {
				break
			}
		}
	}

	return spans
}

// In flattened lists a new measure can touch the preceding ingredient name.
func (r stepReading) listMeasure(text, before string, spans []byteSpan, span byteSpan) bool {
	prev, _ := utf8.DecodeLastRuneInString(before)
	if span.quantity.Unit == "" || span.worded || !unicode.IsLower(prev) {
		return false
	}

	head := strings.TrimRightFunc(before, unicode.IsLetter)
	left, _ := utf8.DecodeLastRuneInString(head)

	word := before[len(head):]
	if unicode.IsNumber(left) || word == "x" || word == "х" {
		return false
	}

	after := text[span.end:]
	if first, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(after, unicode.IsSpace)); !unicode.IsLetter(first) {
		return false
	}

	if len(spans) > 0 {
		last := spans[len(spans)-1]
		if last.quantity.Unit != "" && listItemGap.MatchString(text[last.end:span.start]) {
			return true
		}
	}

	next := nextListItem.FindStringSubmatch(after)
	if next == nil {
		return false
	}

	previous := previousListItem.FindStringSubmatch(before)
	if previous == nil {
		_, _, named := r.followingIngredient(next[1])

		return named
	}

	_, _, measured := r.leadingUnit(previous[1])

	return !measured && !r.measureLabel(previous[1])
}

func (r stepReading) suffixAmountAt(text string, start int) (byteSpan, int, bool) {
	d := r.grammar
	offset, paired := d.rangeStart(text, start)

	first, numbered := d.stepNumberAt(text, offset)
	if !numbered && !paired {
		first = d.implicitNumber(text, start)
	}

	if !numbered && first.value == "" {
		return byteSpan{}, offset, false
	}

	amount, last, valid := d.stepRangeAfter(text, offset, first, paired)
	if !valid {
		return r.unresolvedMeasure(text, start, last)
	}

	offset = last.end
	if strings.HasPrefix(text[offset:], "\u2069") {
		opener, width := utf8.DecodeLastRuneInString(text[:start])
		if !d.validIsolate(text[:start-width], opener) {
			return byteSpan{}, offset, false
		}

		start -= width
		offset += len("\u2069")
	}

	if last.worded && strings.HasPrefix(text[offset:], "-") {
		offset++
	}

	quantity, end, found := r.measureAfter(text, offset, amount)
	if !found {
		last.end = offset

		span, next, known := r.unresolvedMeasure(text, start, last)
		if !known || numbered && d.hasInherentCount(text[offset:next]) {
			return span, next, known
		}

		span.unitForm = strings.TrimSpace(text[offset:next])
		span.quantity = recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &amount}
		span.worded = first.worded || last.worded
		span.implicit = !numbered

		return span, next, true
	}

	if numbered && d.hasInherentCount(text[offset:end]) {
		return byteSpan{}, end, false
	}

	span := byteSpan{start: start, end: end, quantity: quantity, implicit: !numbered && isWholeCount(*quantity.Amount)}

	span.unitForm = strings.TrimSpace(text[offset:end])
	if span.implicit && d.qualifyImplicitMeasure(text, &span, first.value) {
		return span, span.end, true
	}

	tail := text[span.end:]
	if join := d.steps.rangeJoin.FindString(tail); join != "" && d.afterUnitEnding(tail) == tail {
		high, finish, valid := r.repeatedMeasure(text, join, &span)
		if !valid || first.determined {
			return byteSpan{}, finish, false
		}

		if high.worded {
			last = high
		}
	}

	span.worded = first.worded || last.worded
	if first.determined {
		span.determiner = strings.ToLower(text[start:first.end])
		span.start = len(text) - len(strings.TrimLeftFunc(text[offset:], unicode.IsSpace))
	}

	return span, span.end, true
}

func (d *dialect) qualifyImplicitMeasure(text string, span *byteSpan, value recipe.Rational) bool {
	if value == "1" {
		end := d.singularEnd(text, span.end)
		if end != span.end {
			span.end = end
			span.implicit = false

			return false
		}
	}

	if d.attachedMeasures || len(d.sizes) == 0 || !spoonUnit(span.quantity.Unit) {
		return false
	}

	before := takeLastRunes(text[:span.start], 96)
	if !d.endsWithWord(before, d.sizes) {
		return false
	}

	trimmed := strings.TrimRightFunc(before, unicode.IsSpace)
	span.start -= len(before) - len(trimmed) + len(trailingWord(trimmed))
	span.quantity.Unit = ""
	span.worded = true

	return true
}

func (r stepReading) repeatedMeasure(text, join string, span *byteSpan) (stepNumber, int, bool) {
	high, found := r.grammar.stepNumberAt(text, span.end+len(join))
	if !found {
		return high, span.end, r.grammar.validMeasureEnd(text[span.end:])
	}

	upper, finish, measured := r.measureAfter(text, high.end, recipe.Amount{Value: &high.value})
	if !measured && high.value != "" && r.grammar.validMeasureEnd(text[span.end:]) {
		// A following count can be a separate argument, as in "add 100 g to 2 eggs".
		rest := strings.TrimLeftFunc(text[high.end:], unicode.IsSpace)
		if r.countedNoun(rest) {
			return stepNumber{}, span.end, true
		}
	}

	if !strings.ContainsAny(join, "-–—~〜～至到") {
		if measured && span.quantity.Unit != upper.Unit && r.grammar.validMeasureEnd(text[span.end:]) {
			// Separate measures joined by a preposition, as in "add 100 g to 200 ml of milk".
			return stepNumber{}, span.end, true
		}

		return high, max(high.end, finish), false
	}

	if !measured || !r.grammar.validMeasureEnd(text[finish:]) || high.determined || high.value == "" {
		return high, max(high.end, finish), false
	}

	return high, finish, combineStepRange(span, upper, finish)
}

func (r stepReading) countedNoun(rest string) bool {
	if leadingWord(rest) == "" {
		return false
	}

	for _, candidate := range slices.Backward(r.unitCandidates(rest)) {
		form := r.unitForm(candidate.form)
		if descriptor, known := catalog.DescribeAlias(form); known {
			for _, id := range descriptor.CandidateUnitIDs {
				if !counts(id) {
					return false
				}
			}

			return true
		}

		if r.measureLabel(form) {
			return false
		}
	}

	return true
}

func combineStepRange(span *byteSpan, upper recipe.Quantity, end int) bool {
	lower := span.quantity.Amount.Value

	higher := upper.Amount.Value
	if lower == nil || higher == nil || span.quantity.Unit != upper.Unit {
		return false
	}

	if order, err := lower.Cmp(*higher); err != nil || order > 0 {
		return false
	}

	span.quantity.Amount = &recipe.Amount{Min: lower, Max: higher}
	span.end = end

	return true
}

func (d *dialect) koreanMeasureEnd(tail string) bool {
	if _, approximate := d.afterMarker(tail, d.relations.ApproximateAfter); approximate {
		return true
	}

	particle := leadingWord(tail)

	return particle == "" || d.batchAction("", tail) ||
		slices.Contains([]string{"을", "를", "만", "에", "로", "으로", "과", "와", "씩"}, particle)
}

func (r stepReading) measureAfter(text string, offset int, amount recipe.Amount) (recipe.Quantity, int, bool) {
	grammar := r.grammar

	rest := strings.TrimLeftFunc(text[offset:], unicode.IsSpace)
	if grammar.locale == "ro" && grammar.connective != nil {
		rest = strings.TrimPrefix(rest, grammar.connective.FindString(rest))
	}

	unitID, unitLength, found := r.leadingUnit(rest)
	if !found {
		return recipe.Quantity{}, 0, false
	}

	end := len(text) - len(rest) + unitLength
	if strings.EqualFold(strings.TrimSuffix(rest[:unitLength], "."), "c") {
		_, _, named := r.followingIngredient(text[end:])

		fractionalCup := rest[0] == 'c' && amount.Value != nil && strings.Contains(amount.Value.String(), "/")
		if len(rest) == len(text)-offset || !named && !fractionalCup {
			return recipe.Quantity{}, 0, false
		}
	}

	// Include an abbreviation dot only when the sentence continues.
	if strings.HasPrefix(text[end:], ".") && r.unitPeriod(rest[:unitLength], text[end:]) {
		end++
	}

	after := text[end:]
	if strings.EqualFold(leadingWord(strings.TrimLeftFunc(after, unicode.IsSpace)), "cup") && unitID == "volume.milliliter" {
		return recipe.Quantity{}, 0, false
	}

	if stepProduct.MatchString(after) || (!grammar.validMeasureEnd(after) && !grammar.steps.rangeJoin.MatchString(after)) || grammar.followedByContainer(after) {
		return recipe.Quantity{}, 0, false
	}

	if mixed, length := grammar.mixedStepAmount(amount, after); length > 0 {
		rest := strings.TrimLeftFunc(after[length:], unicode.IsSpace)
		if _, _, separateMeasure := r.leadingUnit(rest); !separateMeasure {
			if grammar.locale == "en" && leadingWord(rest) != "" && !strings.EqualFold(leadingWord(rest), "of") {
				return recipe.Quantity{}, 0, false
			}

			amount = mixed
			end += length

			if next, _ := utf8.DecodeRuneInString(text[end:]); unicode.IsMark(next) {
				return recipe.Quantity{}, 0, false
			}
		}
	}

	return recipe.Quantity{Kind: recipe.QuantitySimple, Amount: &amount, Unit: unitID}, end, true
}

func (d *dialect) validIsolate(prefix string, opener rune) bool {
	return opener >= '\u2066' && opener <= '\u2068' && d.validStepStart(prefix, opener) && !d.steps.partialNumber.MatchString(takeLastRunes(prefix, 96))
}

func (d *dialect) validStepStart(prefix string, next rune) bool {
	if validBeforeStepNumber(prefix) {
		return true
	}

	if unicode.IsDigit(next) {
		prev, _ := utf8.DecodeLastRuneInString(prefix)
		if prev == '.' && d.steps.approximation.MatchString(takeLastRunes(prefix, 96)) {
			return true
		}

		if d.locale == "ko" && unicode.Is(unicode.Hangul, prev) || d.locale == "ja" && prev == 'ー' {
			return true
		}
	}

	var forms []string

	switch d.locale {
	case "he":
		forms = []string{"ו", "ב", "כ", "ל", "ו-", "וכ", "כ-", "ב-", "ל-"}
	case "ar":
		forms = []string{"و", "وب", "من", "ب", "الـ", "ال", "وال"}
	}

	for _, form := range forms {
		if before, found := strings.CutSuffix(prefix, form); found && validBeforeStepNumber(before) {
			return true
		}
	}

	return false
}

func validBeforeStepNumber(prefix string) bool {
	if prefix == "" {
		return true
	}

	prev, width := utf8.DecodeLastRuneInString(prefix)
	if prev == '+' || prev == '＋' {
		left := strings.TrimRightFunc(prefix[:len(prefix)-width], unicode.IsSpace)
		last, _ := utf8.DecodeLastRuneInString(left)

		return unicode.IsLetter(last) || unicode.IsMark(last)
	}

	if unicode.IsDigit(prev) {
		return false
	}

	if unicode.IsLetter(prev) && !recipetext.Unspaced(string(prev)) {
		return false
	}

	if prev == ',' {
		last, _ := utf8.DecodeLastRuneInString(prefix[:len(prefix)-width])
		return unicode.IsLetter(last) || unicode.IsMark(last)
	}

	if strings.ContainsRune("/.٫٬-–—−'’$€£¥×÷"+stepFractionRunes, prev) {
		return false
	}

	return true
}

func (d *dialect) validMeasureEnd(after string) bool {
	return validAfterStepUnit(d.afterUnitEnding(after), d.attachedMeasures) ||
		d.steps.ratioAfter != nil && d.steps.ratioAfter.MatchString(after)
}

func (d *dialect) afterUnitEnding(after string) string {
	if d.locale == "hu" && strings.HasPrefix(after, "-") {
		ending := leadingWord(after[1:])
		switch ending {
		case "t", "ot", "at", "et", "öt", "ra", "re", "nyi":
			return after[1+len(ending):]
		}
	}

	return after
}

func validAfterStepUnit(after string, unspaced bool) bool {
	if after == "" {
		return true
	}

	next, _ := utf8.DecodeRuneInString(after)
	if unicode.IsNumber(next) || next == '/' || next == '-' || next == '–' || next == '—' {
		return false
	}

	if !unspaced && (unicode.IsLetter(next) || unicode.IsMark(next)) {
		return false
	}

	return true
}

func (r stepReading) unitPeriod(form, after string) bool {
	if isAbbreviationPeriod(after) {
		return true
	}

	// An initialism can precede a capitalized ingredient, as in “EL. Wasser”.
	if !strings.HasPrefix(after, ". ") || len(form) < 2 || strings.ToUpper(form) != form {
		return false
	}

	next := strings.TrimLeftFunc(after[1:], unicode.IsSpace)
	if _, _, known := r.ingredientAt(next); known {
		return true
	}

	foods := stepReading{grammar: r.grammar, candidates: r.grammar.steps.foodNames}
	_, _, known := foods.ingredientAt(next)

	return known
}

func isAbbreviationPeriod(after string) bool {
	if !strings.HasPrefix(after, ".") {
		return false
	}

	rest := after[1:]
	if rest == "" {
		return false
	}

	first, size := utf8.DecodeRuneInString(rest)
	if !unicode.IsSpace(first) {
		return false
	}

	next, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(rest[size:], unicode.IsSpace))

	return next != 0 && !unicode.IsUpper(next)
}

func (d *dialect) followedByContainer(after string) bool {
	trimmed := strings.TrimLeftFunc(after, unicode.IsSpace)
	if trimmed == "" {
		return false
	}

	if startsUnspaced(trimmed) {
		if tail, counter := strings.CutPrefix(trimmed, "本"); counter && d.locale == "ja" {
			return d.japaneseMeasureEnd(tail)
		}

		for _, container := range unspacedPackageContainers {
			if strings.HasPrefix(trimmed, container) {
				return true
			}
		}

		return false
	}

	word := leadingWord(trimmed)
	if word == "" {
		return false
	}

	return d.steps.containerWords[strings.ToLower(word)]
}

func leadingWord(value string) string {
	end := 0

	for index, r := range value {
		if unicode.IsLetter(r) || unicode.IsMark(r) {
			end = index + utf8.RuneLen(r)
			continue
		}

		break
	}

	return value[:end]
}
