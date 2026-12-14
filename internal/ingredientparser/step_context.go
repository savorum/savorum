package ingredientparser

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
)

const nutritionText = `(?:[^。.!?\n]|\.\p{Nd})`

const energyUnit = `(?:kcal|kj|calories|ккал|千卡|大卡|キロカロリー|كيلو كالوري)`

const nutritionPanel = nutritionText + `{0,80}\p{Nd}\s*` + energyUnit + `(?:\s|[,、.:;|/])` + nutritionText + `{0,100}\p{Nd}+(?:[.,]\p{Nd}+)?\s*(?:g\b|г|克|غ)` + nutritionText + `{0,160}`

const nutritionHeading = `(?:carb(?:ohydrate)?s?|fat|fib(?:er|re|ra)s?|sodium|sugars|kohlenhydrate|ballaststoffe|eiweiß|fett|grassi|grasas|gorduras|glucide|lipide|` +
	`υδατάνθρακες|πρωτεΐνες|λιπαρά|белки|жиры|углеводы|білки|жири|вуглеводи|蛋白质|蛋白質|脂肪|탄수화물|단백질|지방|חלבון|שומן|פחמימות|بروتين|دهون|كربوهيدرات)\s*[:：|]`

var nutritionLabel = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:(?:prote[ií]n(?:a|as|e|es|s)?|koolhydraten|karbohidrat|lemak|glucides|lipides|næringsindhold pr\.)\s*[:：|]?|` + nutritionHeading + `)\s*$`)

const servingChoices = `(?:` + stepSingleNumber + `\s*[\pL\pM.]+\s*)?\[[^\]\n]{0,45}\pN[^\]\n]{0,20}\|[^\]\n]{0,25}\pN[^\]\n]{0,30}\]`

const dimensions = `\d+(?:\s*(?:cm|mm|in|po|["″])?\s*[x×]\s*\d+){1,2}\s*(?:cm|mm|inches|in|po|["″])`

var dimensionsAfter = regexp.MustCompile(`(?i)^\s*[(（/]\s*(?:[\pL\pM.]+\s+)?` + dimensions)

const chineseClassifier = `[个個块塊只隻張张份次片人碗杯盘盤面]`

var chinesePortion = regexp.MustCompile(`每[一1１]?` + chineseClassifier + `(?:面团|麵團)?(?:放|加|加入|重)?$`)

var chineseItem = regexp.MustCompile(`^\s*[一1１]` + chineseClassifier)

var countBeforeWeight = regexp.MustCompile(`(?:^|[\s,;:])\p{Nd}+\s*[(（]\s*$|(?:^|[(（])\s*\p{Nd}+\s*[\pL\pM]+\s*[·・]\s*$`)

var degreeScale = regexp.MustCompile(`(?i)^\s*\.?\s*(?:°\s*)?(?:c|f|celsius|fahrenheit)(?:$|[^\pL\pM])`)

const nutritionTotals = `\d+(?:[.,]\d+)?\s*g\s+(?:eiweiß|eiweiss|fett|kohlenhydrate|ballaststoffe|fat|protein|carbs)[^.!?;\n]{0,100}\d\s*kcal\b`

var panelHint = regexp.MustCompile(`(?i)\[|` + energyUnit)

var fixedAmounts = regexp.MustCompile("(?i)" + nutritionPanel + "|" + nutritionTotals + "|" + servingChoices)

var measureNote = regexp.MustCompile(`[(（][^()（）]*[)）]`)

var listedPortion = regexp.MustCompile(`^[\s\pL\pM’'®™/，,،-]*[,，、،]\s*$`)

var nextPairedMeasure = regexp.MustCompile(`^\s*[(（/／]\s*(` + stepSingleNumber + `)\s*`)

var ratioHeading = regexp.MustCompile(`(?:^|\s)\p{Nd}+\s*[:∶/]\s*\p{Nd}+\s*[-–—=:]\s+[^.!?;。！？؟؛\n]*$`)

func (r stepReading) measureLabel(form string) bool {
	form = r.unitForm(form)

	return catalog.RecognizesAlias(form) || slices.Contains(r.grammar.opaque, strings.ToLower(form)) || slices.Contains(r.grammar.steps.pairedUnits, strings.ToLower(form))
}

func (r stepReading) incompletePair(text string, spans []byteSpan, previousEnd int) bool {
	current := spans[0]
	if previousEnd < current.start {
		before := takeLastRunes(text[previousEnd:current.start], 80)
		if countBeforeWeight.MatchString(before) && strings.HasPrefix(current.quantity.Unit, "mass.") {
			return true
		}

		if m := r.grammar.steps.previousPairedMeasure.FindStringSubmatch(before); m != nil {
			counted := !r.grammar.unspaced && m[1] != "" && (m[3] == "(" || m[3] == "（")
			if counted || r.measureLabel(m[2]) {
				return true
			}
		}
	}

	after := text[current.end:]

	m := nextPairedMeasure.FindStringSubmatchIndex(after)
	if m == nil {
		return false
	}

	if len(spans) > 1 && spans[1].start == current.end+m[2] {
		return false
	}

	unit := after[m[1]:]
	if _, rest, found := cutAnyWord(unit, r.grammar.fractionOf); found {
		unit = rest
	}

	return slices.ContainsFunc(spacedUnitCandidates(unit), func(c stepUnitCandidate) bool { return r.measureLabel(c.form) })
}

func (d *dialect) compilePortions(spec dialectSpec) {
	d.compileRelations(spec)

	boundary := `(?:^|[^\pL\pM])`

	switch {
	case d.unspaced:
		boundary = ""
	case d.relations.AttachedAnd:
		boundary += "(?:" + alternation(d.relations.And) + ")?"
	}

	count := stepSingleNumber
	if len(spec.Articles) > 0 {
		count = `(?:` + count + `|` + boundary + `(?:` + alternation(spec.Articles) + `))`
	}

	d.steps.previousPairedMeasure = regexp.MustCompile(`(?i)` + count + `(\s*)(\pL[\pL\pM.,-]*(?:\s+\pL[\pL\pM.,-]*){0,4})\s*([(（/／])\s*(?:` + approxPrefix(spec) + `)?$`)

	if spec.Connective != "" {
		container := `\p{Nd}+\s+[\pL\pM-]+`
		if names := packageContainers[spec.Locale]; len(names) > 0 {
			container += "|" + alternation(slices.Collect(maps.Keys(names)))
		}

		d.steps.packageSize = regexp.MustCompile(`(?i)` + boundary + `(?:` + container + `)\s+(?:` + spec.Connective + `)$`)
	}

	if len(spec.RatioBefore) > 0 {
		d.steps.ratioBefore = regexp.MustCompile(`(?i)` + boundary + `(?:` + alternation(spec.RatioBefore) + `)\s*$`)
	}

	if len(spec.RatioAfter) > 0 {
		end := ""
		if d.locale == "ko" {
			end = `(?:$|[^\p{Hangul}])`
		}

		d.steps.ratioAfter = regexp.MustCompile(`(?i)^\s*(?:` + alternation(spec.RatioAfter) + `)` + end)
	}

	portions := slices.Concat(spec.PortionMarkers, d.relations.PerServing)

	markers := slices.Concat(portions, spec.PortionPrefixes)
	if len(markers) == 0 {
		return
	}

	forms := alternation(markers)

	marker := `(?i)` + boundary + `(?:` + forms + `)`
	if d.attachedMeasures {
		d.steps.portionBefore = regexp.MustCompile(`(?i)` + portionForms(boundary, markers) + `[\pL\pM\s®™]*$`)
		if len(portions) > 0 {
			d.steps.portionAfter = regexp.MustCompile(`(?i)^[\pL\pM\s]*` + portionForms("", portions))
		}

		return
	}

	d.steps.portionBefore = regexp.MustCompile(marker + `(?:\s+[\pL\pM\pN’'®™–—/-]+){0,5}(?:[,،:：](?:\s+[\pL\pM’'-]+){1,3})?\s*[-–—:]?\s*\(?$`)
	d.steps.rateWords = append(d.steps.rateWords, portions...)
}

func portionForms(boundary string, forms []string) string {
	var counted, ordinary []string

	for _, form := range forms {
		first, _ := utf8.DecodeRuneInString(form)
		if unicode.IsNumber(first) || strings.ContainsRune(hanNumerals, first) {
			counted = append(counted, form)
		} else {
			ordinary = append(ordinary, form)
		}
	}

	base := boundary + "(?:" + alternation(ordinary) + ")"
	if len(counted) == 0 {
		return base
	}

	numeric := `(?:^|[^\pN` + hanNumerals + `])(?:` + alternation(counted) + `)`
	if len(ordinary) == 0 {
		return numeric
	}

	return `(?:` + base + `|` + numeric + `)`
}

const clauseStops = "。.!?;；！？؟؛\n"

func expressionWindow(text string, groups []measurementExpression, i int) (int, int) {
	start, end := 0, len(text)
	if i > 0 {
		start = groups[i-1].end
		if groups[i-1].parts[0].quantity.Unit == "" {
			start = groups[i-1].start
		}
	}

	if i+1 < len(groups) {
		end = groups[i+1].start
	}

	return start, end
}

func (d *dialect) coatingPrefix(text, before string, groups []measurementExpression, i int) string {
	group := groups[i]
	if i > 0 && groups[i-1].scope != batchScope && strings.HasPrefix(groups[i-1].parts[0].quantity.Unit, "volume.") {
		prev := groups[i-1]

		lo, _ := sentenceBounds(text, group.start, group.end)
		if prev.start >= lo {
			head := strings.TrimSpace(text[lo:prev.start])
			if matchRegex(d.roles.vesselBefore, head) {
				head = strings.TrimSpace(strings.TrimSuffix(head, trailingWord(head)))
			}

			return head + " " + strings.TrimSpace(text[prev.end:group.start])
		}
	}

	if strings.ContainsAny(before, ")）") && !strings.ContainsAny(before, "(（") {
		lo, _ := sentenceBounds(text, group.start, group.end)
		return text[lo:group.start]
	}

	return before
}

func (r stepReading) classify(text string, groups []measurementExpression) {
	var panels [][]int
	if panelHint.MatchString(text) {
		panels = fixedAmounts.FindAllStringIndex(text, -1)
	}

	portionList, coating := false, false
	unboundStart := 0

	for i := range groups {
		group := &groups[i]
		start, end := expressionWindow(text, groups, i)
		start = max(start, unboundStart)

		before, after := text[start:group.start], text[group.end:end]
		for len(panels) > 0 && panels[0][1] <= group.start {
			panels = panels[1:]
		}

		if len(panels) > 0 && panels[0][0] < group.end || matchRegex(r.grammar.roles.servingOption, text[group.end:]) || r.grammar.fixedContext(group, before, after) {
			group.scope = fixedScope
		}

		after, equivalent := r.bindEquivalent(text, group, r.grammar.afterUnitEnding(after))

		before, after, evidence, distributed := r.bindMeasure(before, after, group.parts[0])
		if distributed {
			unboundStart = r.grammar.afterDistributor(text[group.end:end], group.end)
		}

		evidence.scalable = evidence.scalable || equivalent && !r.authored && evidence.ref == ""

		r.grammar.bindMeasureList(text, groups, i, &evidence)
		group.resolved = r.resolveExpression(text, group, evidence) && !r.incompletePair(text, group.parts, start)
		r.bindSharedUnit(group, text[group.end:end], &evidence)
		r.markRatio(groups, i, before, after, evidence.tail)

		before = r.grammar.scopePrefix(group, before, evidence.tail, i > 0)
		portionList = r.grammar.portionPrefix(before) ||
			group.parts[0].implicit && r.grammar.portionPrefix(text[start:group.end]) ||
			i > 0 && portionList && !group.total && r.grammar.continuesPortion(text[groups[i-1].end:group.start], groups[i-1])

		coating = group.scope == batchScope && r.grammar.coatsSurface(r.grammar.coatingPrefix(text, before, groups, i), evidence, coating && !group.total)

		each := r.grammar.locale == "zh" && chineseItem.MatchString(text[group.end:])
		if group.scope == batchScope && (r.perServing || portionList || each || coating || r.statesRate(before, after)) {
			group.scope = itemScope

			r.grammar.bindServingList(text, groups[:i+1], after)
		}

		if group.scope == batchScope {
			group.scope = r.nonBatchRole(text, group, evidence)
		}
	}

	r.grammar.shareRateScope(text, groups)
	protectRateExamples(text, groups)
	r.applyGrounding(text, groups)
}

// applyGrounding requires positive recipe-list grounding when a document has a
// structured ingredient list, routing ungrounded batch candidates to review
// instead of scaling unlinked prose measures blindly.
func (r stepReading) applyGrounding(text string, groups []measurementExpression) {
	if r.ingredientCount < 2 || len(r.listedQuantities) == 0 || len(groups) == 0 {
		return
	}

	type sentKey struct{ lo, hi int }

	sentGrounded := make(map[sentKey]bool)
	bounds := make([]sentKey, len(groups))
	stepGrounded := false

	for i := range groups {
		g := &groups[i]
		if !g.scalable() {
			continue
		}

		lo, hi := sentenceBounds(text, g.start, g.end)
		key := sentKey{lo, hi}
		bounds[i] = key

		if r.groundDirect(text[lo:hi], g) {
			sentGrounded[key] = true
			stepGrounded = true
		}
	}

	for i := range groups {
		g := &groups[i]
		if !g.scalable() || g.grounded {
			continue
		}

		// Keep sibling numeric batch amounts in a grounded step together to avoid
		// partial scaling, while requiring same-sentence grounding for written amounts.
		if !g.parts[0].worded && stepGrounded || g.parts[0].worded && sentGrounded[bounds[i]] && g.hasIngredient {
			g.grounded = true
			continue
		}

		g.resolved = false
	}
}

func (r stepReading) groundDirect(sentence string, g *measurementExpression) bool {
	if g.grounded || !g.hasIngredient && !g.parts[0].worded && r.matchesListedQuantity(*g) || r.sentenceMentionsMatchingIngredient(sentence, *g) {
		g.grounded = true
		return true
	}

	if r.authored && !g.hasIngredient {
		if ref, ok := r.uniqueAuthoredCandidate(*g); ok {
			g.grounded = true
			for j := range g.parts {
				if g.parts[j].ingredientRef == "" {
					g.parts[j].ingredientRef = ref
				}
			}

			return true
		}
	}

	return false
}

func approxPrefix(spec dialectSpec) string {
	forms := slices.Concat(spec.Approximate, spec.ApproximateAttached)
	if len(forms) == 0 {
		return `[~≈]`
	}

	return `(?:` + alternation(forms) + `|[~≈])\s*`
}

func (r stepReading) uniqueAuthoredCandidate(expr measurementExpression) (string, bool) {
	if len(expr.parts) == 0 {
		return "", false
	}

	unit := expr.parts[0].quantity.Unit

	dim, _, _ := strings.Cut(unit, ".")
	if dim != "mass" && dim != "volume" {
		return "", false
	}

	var matchedID string

	for _, c := range r.candidates {
		if !c.scalable || c.derived || c.id == "" {
			continue
		}

		if c.quantity != nil {
			sameDim := false

			for _, u := range c.quantity.Units() {
				if strings.HasPrefix(u, dim+".") {
					sameDim = true
					break
				}
			}

			if !sameDim {
				continue
			}
		}

		if matchedID != "" && matchedID != c.id {
			return "", false
		}

		matchedID = c.id
	}

	return matchedID, matchedID != ""
}

func (r stepReading) sentenceMentionsMatchingIngredient(sentence string, expr measurementExpression) bool {
	if len(expr.parts) == 0 || expr.parts[0].worded {
		return false
	}

	unit := expr.parts[0].quantity.Unit

	dim, _, _ := strings.Cut(unit, ".")
	if dim != "mass" && dim != "volume" {
		return false
	}

	folded := strings.ToLower(sentence)

	for _, c := range r.candidates {
		if !c.scalable || c.derived || c.normalized == "" || c.quantity == nil {
			continue
		}

		sameDim := false

		for _, u := range c.quantity.Units() {
			if strings.HasPrefix(u, dim+".") {
				sameDim = true
				break
			}
		}

		if !sameDim {
			continue
		}

		if idx := strings.Index(folded, c.normalized); idx >= 0 {
			if c.unspaced || hasWordBoundaries(folded, idx, idx+len(c.normalized)) {
				return true
			}
		}
	}

	return false
}

func (r stepReading) matchesListedQuantity(expr measurementExpression) bool {
	for _, part := range expr.parts {
		if part.quantity.Amount == nil || part.quantity.Unit == "" {
			continue
		}

		for _, listed := range r.listedQuantities {
			if samePhysicalAmount(part.quantity.Amount, part.quantity.Unit, &listed.Amount, listed.Unit) {
				return true
			}
		}
	}

	return false
}

func samePhysicalAmount(a *recipe.Amount, unitA string, b *recipe.Amount, unitB string) bool {
	if a == nil || b == nil {
		return false
	}

	if unitA == unitB {
		if a.Value != nil && b.Value != nil {
			cmp, err := a.Value.Cmp(*b.Value)
			return err == nil && cmp == 0
		}

		if a.Min != nil && a.Max != nil && b.Min != nil && b.Max != nil {
			c1, e1 := a.Min.Cmp(*b.Min)
			c2, e2 := a.Max.Cmp(*b.Max)

			return e1 == nil && e2 == nil && c1 == 0 && c2 == 0
		}

		return false
	}

	if a.Value == nil || b.Value == nil {
		return false
	}

	converted, err := catalog.Convert(*a.Value, unitA, unitB)
	if err != nil {
		return false
	}

	target, err := b.Value.Rat()
	if err != nil {
		return false
	}

	return converted.Rat().Cmp(target) == 0
}

// A distributor attached to one amount cannot introduce the next one.
func (d *dialect) afterDistributor(text string, start int) int {
	tail, found := d.afterMarker(text, d.relations.EachAfter)
	if !found {
		return start
	}

	return start + len(strings.TrimRightFunc(text, unicode.IsSpace)) - len(tail)
}

func (d *dialect) scopePrefix(group *measurementExpression, before, tail string, hasPrevious bool) string {
	_, total := d.afterMarker(tail, d.relations.Total)
	group.total = total || d.endsWithWord(before, d.relations.Total)

	if group.total && hasPrevious {
		last, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(before))
		if last == '(' || last == '（' || d.steps.sharedPortion.MatchString(before) {
			return ""
		}
	}

	if det := group.parts[0].determiner; det != "" {
		before, _ = d.beforeMarker(before, []string{det})
		before, _ = d.beforeMarker(before, d.relations.Articles)
	}

	return before
}

// A rate and a parenthetical example repeating it stay fixed together.
func protectRateExamples(text string, groups []measurementExpression) {
	if len(groups) < 2 || !strings.ContainsAny(text, "(（") {
		return
	}

	for _, note := range measureNote.FindAllStringIndex(text, -1) {
		for len(groups) > 1 && groups[1].start < note[0] {
			groups = groups[1:]
		}

		if len(groups) < 2 || groups[1].end > note[1] {
			continue
		}

		head := groups[0]
		if head.end > note[0] || head.total || strings.ContainsAny(text[head.end:note[0]], clauseStops) {
			continue
		}

		end := 2
		for end < len(groups) && groups[end].end <= note[1] {
			end++
		}

		example := groups[1:end]
		if slices.ContainsFunc(example, func(m measurementExpression) bool { return m.total }) {
			continue
		}

		if slices.ContainsFunc(example, func(m measurementExpression) bool {
			return (head.scope >= itemScope || m.scope >= itemScope) && head.parts[0].ingredientRef == m.parts[0].ingredientRef &&
				text[head.start:head.end] == text[m.start:m.end]
		}) {
			for i := range groups[:end] {
				groups[i].scope = fixedScope
			}
		}
	}
}

func (d *dialect) bindMeasureList(text string, groups []measurementExpression, i int, evidence *measureEvidence) {
	group := &groups[i]

	if i > 0 && groups[i-1].scalable() && evidence.argument {
		join := text[groups[i-1].end:group.start]
		if d.alternative(join) {
			evidence.scalable = true
		}
	}

	inList := i > 0 && groups[i-1].continuesList
	first := group.parts[0]
	numbered := !first.worded && first.quantity.Unit != "" && evidence.argument

	anchor := inList || evidence.action || evidence.scalable || evidence.food || numbered
	if anchor && i+1 < len(groups) && groups[i+1].parts[0].quantity.Unit != "" {
		next := groups[i+1]
		join := text[group.end:next.start]

		end := len(text)
		if i+2 < len(groups) {
			end = groups[i+2].start
		}

		after := text[next.end:end]
		group.continuesList = (inList || first.worded || next.parts[0].worded) &&
			d.joinsIngredients(join) && d.ingredientPhrase(after) != "" && !d.followedByRate(after)
	}

	if first.implicit && !evidence.food && !evidence.action {
		if !spoonUnit(first.quantity.Unit) || slices.Contains(d.steps.instrumentalMeasures, strings.ToLower(first.unitForm)) {
			return
		}
	}

	if evidence.argument && (inList || group.continuesList && (evidence.action || evidence.food)) {
		evidence.scalable = true
	}
}

func (d *dialect) alternative(join string) bool {
	_, option, ok := strings.Cut(join, "(")
	return ok && slices.Contains(d.orWords, strings.ToLower(strings.TrimSpace(option)))
}

func (d *dialect) joinsIngredients(join string) bool {
	return (listedPortion.MatchString(join) || d.steps.sharedPortion.MatchString(join)) && !d.newPredicate(join)
}

func (d *dialect) continuesPortion(join string, previous measurementExpression) bool {
	if strings.ContainsAny(join, "(（") {
		join = measureNote.ReplaceAllString(join, " ")
	}

	if strings.TrimSpace(join) == "" || d.joinsIngredients(join) {
		return true
	}

	first := previous.parts[0]

	return (first.quantity.Unit != "" || first.implicit) && !strings.ContainsAny(join, clauseStops+",，،") && !d.newPredicate(join)
}

func (d *dialect) fixedContext(group *measurementExpression, before, after string) bool {
	first := group.parts[0]
	if first.quantity.Unit == "" && (d.followedByContainer(after) || len(group.parts) > 1 && d.steps.containerWords[strings.ToLower(first.unitForm)] && (first.quantity.Amount == nil || isWholeCount(*first.quantity.Amount))) {
		return true
	}

	if d.steps.packageSize != nil && d.steps.packageSize.MatchString(before) {
		return true
	}

	unit := group.parts[0].quantity.Unit
	if strings.HasPrefix(unit, "volume.") && !spoonUnit(unit) &&
		matchRegex(d.steps.surfaceBefore, d.beforeMeasure(before)) && d.ingredientPhrase(after) == "" {
		return true
	}

	if unit == "mass.gram" && degreeScale.MatchString(after) {
		return true
	}

	prev, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(before))
	next, _ := utf8.DecodeRuneInString(strings.TrimSpace(after))

	return prev == '=' || prev == '＝' || next == '=' || next == '＝' || unicode.Is(unicode.Sc, next)
}

func (d *dialect) bindServingList(text string, groups []measurementExpression, after string) {
	if len(groups) < 2 || d.steps.perServing == nil {
		return
	}

	if end := strings.IndexAny(after, clauseStops); end >= 0 {
		after = after[:end]
	}

	if !d.steps.perServing.MatchString(d.beforeNextAction(after)) {
		return
	}

	for i := len(groups) - 1; i > 0; i-- {
		left, right := &groups[i-1], groups[i]
		if left.scope != batchScope || left.total || right.total || !d.joinsIngredients(text[left.end:right.start]) {
			break
		}

		left.scope = itemScope
	}
}

func (d *dialect) shareRateScope(text string, groups []measurementExpression) {
	for len(groups) > 0 {
		end := 1

		scope := groups[0].scope
		for end < len(groups) && !groups[0].total && !groups[end].total {
			join := text[groups[end-1].end:groups[end].start]
			left, right := groups[end-1].parts[0].ingredientRef, groups[end].parts[0].ingredientRef

			distinct := left != "" && right != "" && left != right

			list := groups[end-1].continuesList || (scope == ratioScope || distinct || strings.Contains(join, "、")) && listedPortion.MatchString(join)
			if d.nameFirst {
				join = strings.TrimSpace(join)
				tail, prefix := d.followingSeparator(join)
				head, suffix := d.beforeMarker(join, d.relations.And)

				list = list || prefix && leadingWord(tail) == tail || suffix && leadingWord(head) == head
			}

			if d.newPredicate(join) || !d.alternative(join) && !d.steps.sharedPortion.MatchString(join) && !list {
				break
			}

			scope = max(scope, groups[end].scope)
			end++
		}

		if scope == itemScope || scope == ratioScope {
			for j := range end {
				groups[j].scope = scope
			}
		}

		groups = groups[end:]
	}
}

func (r stepReading) markRatio(groups []measurementExpression, i int, before, after, tail string) {
	d := r.grammar

	nextMeasured := i+1 < len(groups) && groups[i+1].parts[0].quantity.Unit != ""
	prefix := d.steps.ratioBefore != nil && d.steps.ratioBefore.MatchString(before)

	if nextMeasured && groups[i].parts[0].quantity.Unit != "" && !strings.ContainsAny(after, clauseStops) {
		if left, per := d.beforeMarker(before, d.relations.PerMeasure); per {
			last, _ := utf8.DecodeLastRuneInString(left)
			prefix = prefix || i == 0 && left == "" || strings.ContainsRune(clauseStops, last)
		}
	}

	if groups[i].parts[0].implicit && ratioHeading.MatchString(before) {
		prefix = true
	}

	suffix := d.steps.ratioAfter != nil && d.steps.ratioAfter.MatchString(after)
	if rest, ok := d.afterMarker(tail, d.relations.PerMeasure); ok {
		if rest == "" && nextMeasured {
			groups[i].scope, groups[i+1].scope = ratioScope, ratioScope
			return
		}

		if _, _, measured := r.leadingUnit(rest); measured {
			groups[i].scope = ratioScope
			return
		}
	}

	if !prefix && !suffix {
		return
	}

	groups[i].scope = ratioScope
	if prefix && i > 0 && !strings.ContainsAny(before, clauseStops+",，،") && !d.newPredicate(before) {
		groups[i-1].scope = ratioScope
		return
	}

	if i+1 < len(groups) && !strings.ContainsAny(after, clauseStops+")）") && !d.newPredicate(after) {
		groups[i+1].scope = ratioScope
	}
}

func (r stepReading) statesRate(before, after string) bool {
	d := r.grammar

	if left, marked := d.beforeMarker(before, d.relations.PerMeasure); marked {
		words := strings.Fields(left)
		if len(words) > 0 && recipetext.IsDurationUnit(words[len(words)-1]) {
			return true
		}
	}

	prefix := strings.TrimSpace(strings.ToLower(before))
	if dimensionsAfter.MatchString(after) || matchRegex(d.roles.dimensionsBefore, prefix) || nutritionLabel.MatchString(prefix) || matchRegex(d.roles.vesselAfter, after) {
		return true
	}

	if d.precededByRate(prefix) {
		return true
	}

	if match := d.steps.approximation.FindStringIndex(before); match != nil && d.precededByRate(strings.TrimSpace(before[:match[0]])) {
		return true
	}

	if _, length, named := r.followingIngredient(after); named {
		if !d.attachedMeasures && d.followedByRate(after[:length]) {
			return true
		}

		after = after[length:]
	}

	return d.followedByRate(after) || strings.ContainsAny(after, "(（") && d.followedByRate(measureNote.ReplaceAllString(after, " "))
}

func (d *dialect) portionPrefix(before string) bool {
	if d.steps.portionBefore == nil {
		return false
	}

	before = d.afterLastAction(before)
	if colon := strings.LastIndexAny(before, ":："); colon >= 0 {
		list := before[colon:]
		if !strings.ContainsAny(list, clauseStops) && d.endsWithWord(before[:colon], d.relations.PerServing) {
			return true
		}
	}

	return d.steps.portionBefore.MatchString(strings.TrimRight(before, " :：,，،"))
}

func (d *dialect) precededByRate(before string) bool {
	before = strings.TrimRight(before, " :：")
	if d.portionPrefix(before) {
		return true
	}

	if d.locale == "zh" && chinesePortion.MatchString(before) {
		return true
	}

	return d.endsWithWord(before, d.steps.rateBefore)
}

func (d *dialect) followedByRate(after string) bool {
	after = strings.TrimLeftFunc(after, unicode.IsSpace)

	if d.attachedMeasures {
		after = d.beforeNextAction(after)
		after, _ = d.afterMarker(after, d.relations.ApproximateAfter)

		return d.steps.portionAfter != nil && d.steps.portionAfter.MatchString(after) || slices.ContainsFunc(d.steps.rateWords, func(word string) bool { return strings.HasPrefix(after, word) })
	}

	if d.steps.nextPredicate != nil {
		if at := d.steps.nextPredicate.FindStringIndex(after); at != nil {
			// A marker in “after each fold” governs the preceding measure.
			if _, _, rate := cutAnyWord(strings.TrimSpace(after[at[1]:]), d.steps.rateWords); !rate {
				after = after[:at[0]]
			}
		}
	}

	for steps := 0; after != "" && steps < 6; steps++ {
		if matched, rest, found := cutAnyWord(after, d.steps.rateWords); found {
			if !d.durationFrequency(matched, rest) {
				return true
			}
		}

		word := leadingWord(after)
		if d.locale == "he" && strings.HasPrefix(word, "ו") {
			if _, found := d.leadingWordedAmount(strings.TrimPrefix(after, "ו")); found {
				break
			}
		}

		if word == "" || d.locale == "nb" && word == "porsjoner" {
			break
		}

		after = strings.TrimLeft(after[len(word):], " ’'(®™-")
	}

	return false
}

func (d *dialect) durationFrequency(marker, rest string) bool {
	if strings.EqualFold(marker, "per") || strings.EqualFold(marker, "pro") || strings.EqualFold(marker, "par") || strings.EqualFold(marker, "por") {
		return false
	}

	tail := strings.TrimLeftFunc(rest, unicode.IsSpace)
	if figure := stepFigure.FindString(tail); figure != "" {
		tail = strings.TrimLeftFunc(tail[len(figure):], unicode.IsSpace)
	}

	raw := leadingWord(tail)

	word := strings.ToLower(raw)
	if word == "" {
		return false
	}

	if recipetext.IsDurationUnit(word) && (word != "time" || d.locale == "da" || d.locale == "nb") || word == "halfuur" || word == "kwartier" {
		return true
	}

	if _, ok := d.numberWords[word]; ok {
		next := leadingWord(strings.TrimLeftFunc(tail[len(raw):], unicode.IsSpace))
		return recipetext.IsDurationUnit(next) && (strings.ToLower(next) != "time" || d.locale == "da" || d.locale == "nb")
	}

	return false
}
