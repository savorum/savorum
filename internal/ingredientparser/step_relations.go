package ingredientparser

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type stepRelations struct {
	Sequence         []string `json:"sequence,omitempty"`
	PostposedAction  string   `json:"postposed_action,omitempty"`
	Coat             []string `json:"coat,omitempty"`
	Surface          string   `json:"surface"`
	SurfaceParts     []string `json:"surface_parts,omitempty"`
	Instrument       []string `json:"instrument,omitempty"`
	And              []string `json:"and"`
	AttachedAnd      bool     `json:"attached_and,omitempty"`
	Articles         []string `json:"articles,omitempty"`
	NounPrefixes     []string `json:"noun_prefixes,omitempty"`
	ObjectEndings    []string `json:"object_endings,omitempty"`
	PostModifiers    []string `json:"post_modifiers,omitempty"`
	IngredientNouns  []string `json:"ingredient_nouns,omitempty"`
	EachBefore       []string `json:"each_before,omitempty"`
	EachAfter        []string `json:"each_after,omitempty"`
	ApproximateAfter []string `json:"approximate_after,omitempty"`
	PerMeasure       []string `json:"per_measure,omitempty"`
	PerServing       []string `json:"per_serving"`
	Total            []string `json:"total"`
}

func (d *dialect) compilePredicates() {
	if d.relations.PostposedAction != "" {
		d.steps.postposedAction = regexp.MustCompile("(?i)^(?:" + d.relations.PostposedAction + ")")
	}

	var clauses []string

	if len(d.relations.Sequence) > 0 {
		sequence := strings.ReplaceAll(alternation(d.relations.Sequence), " ", `[\s\p{Zs}]+`)
		if d.unspaced {
			d.steps.nextPredicate = regexp.MustCompile("(?i)" + sequence)
			return
		}

		clauses = append(clauses, sequence)
	}

	if len(d.relations.And) > 0 && len(d.steps.batchActions) > 0 {
		gap := `[\s\p{Zs}]+`
		if d.relations.AttachedAnd {
			gap = `[\s\p{Zs}]*`
		}

		clauses = append(clauses, "(?:"+alternation(d.relations.And)+")"+gap+"(?:"+alternation(d.steps.batchActions)+")")
	}

	if len(clauses) > 0 {
		patterns := []string{"(?:" + strings.Join(clauses, "|") + ")" + wordStop}

		for _, marker := range d.relations.Sequence {
			if strings.HasSuffix(marker, "’") || strings.HasSuffix(marker, "'") {
				patterns = append(patterns, regexp.QuoteMeta(marker))
			}
		}

		d.steps.nextPredicate = regexp.MustCompile("(?i)" + wordStart + "(?:" + strings.Join(patterns, "|") + ")")
	}
}

func (d *dialect) compileRelations(spec dialectSpec) {
	d.compilePredicates()
	d.steps.objectEndings = append([]string{""}, d.relations.ObjectEndings...)
	links := slices.Concat(d.plusWords, d.relations.And)

	left, right := `(?:^|[^\pL\pM\pN])`, `(?:$|[^\pL\pM])`
	if d.unspaced {
		left, right = "", ""
	}

	article := ""
	if articles := slices.Concat(d.articles, d.relations.Articles); len(articles) > 0 {
		article = `(?:(?:` + alternation(articles) + `)\s+)?`
	}

	target := article + d.vesselModifiers(spec.Roles.VesselModifiers) + "(?:" + d.relations.Surface + ")"
	if len(d.relations.SurfaceParts) > 0 && spec.Connective != "" {
		part := article + "(?:" + alternation(d.relations.SurfaceParts) + ")"
		parts := part + `(?:\s+(?:` + alternation(d.relations.And) + `)\s+` + part + `)*`
		target = `(?:` + parts + `\s+(?:` + spec.Connective + `))?` + target
	}

	if d.relations.Surface != "" {
		d.steps.surfaceBefore = regexp.MustCompile("(?i)" + left + target + "$")
		d.steps.surfaceAfter = regexp.MustCompile("(?i)^" + target + right)
	}

	d.steps.sharedPortion = regexp.MustCompile(`(?i)^\s*(?:[\pL\pM’']+[，,،]?\s+)*(?:[\pL\pM’']*[+＋]|` + alternation(links) + `)\s*$`)
	if spec.Connective != "" && len(d.relations.And) > 0 {
		d.steps.coordinatedComplement = regexp.MustCompile(`(?i)^(?:` + spec.Connective + `)(?:[\pL\pM’'-]+[,،]?\s+)+(?:` + alternation(d.relations.And) + `)\s+\pL`)
	}

	if len(d.relations.PerServing) == 0 {
		return
	}

	if d.attachedMeasures {
		left = `(?:^|[^\pN` + hanNumerals + `])`
		right = ""
	}

	for _, phrase := range spec.Relations.PerServing {
		words := strings.Fields(phrase)
		for i, word := range words {
			if d.numberWords[word] == "1" || slices.Contains(d.articles, word) {
				words[i] = "1"
				d.relations.PerServing = append(d.relations.PerServing, strings.Join(words, " "))

				break
			}
		}
	}

	forms := strings.ReplaceAll(alternation(d.relations.PerServing), " ", `[\s\p{Zs}]+`)

	d.steps.perServing = regexp.MustCompile(`(?i)` + left + "(?:" + forms + ")" + right)
	if preps := slices.Concat(spec.RatioBefore, d.relations.PerMeasure); len(preps) > 0 {
		d.steps.perMeasure = regexp.MustCompile(`(?i)` + left + `(?:` + alternation(preps) + `)\s*` + stepSingleNumber + `\s*`)
	}
}

func (d *dialect) coatsSurface(before string, evidence measureEvidence, previous bool) bool {
	if d.steps.surfaceBefore == nil {
		return false
	}

	if strings.ContainsAny(before, "(（") {
		before = measureNote.ReplaceAllString(before, " ")
	}

	words := &d.relations
	if previous && d.joinsIngredients(before) {
		return true
	}

	head, linked := d.beforeMarker(d.beforeMeasure(before), words.Instrument)

	if target := d.steps.surfaceBefore.FindStringIndex(head); target != nil && d.endsWithWord(head[:target[0]], words.Coat) {
		return true
	}

	tail, _ := d.afterMarker(evidence.tail, words.ObjectEndings)

	if prefix, verb := d.beforeMarker(head, words.Coat); verb {
		if previous && linked && !strings.ContainsAny(prefix, clauseStops) && (d.endsWithWord(prefix, words.And) || d.newPredicate(prefix)) {
			return true
		}

		return d.steps.surfaceBefore.MatchString(prefix) || d.steps.surfaceAfter.MatchString(tail)
	}

	if rest, verb := d.afterMarker(tail, words.Coat); verb {
		if d.nameFirst {
			head = d.beforeMeasure(evidence.head)
		}

		return d.steps.surfaceAfter.MatchString(rest) || d.steps.surfaceBefore.MatchString(head)
	}

	if d.steps.surfaceBefore.MatchString(head) {
		clauseTail := tail
		if idx := strings.IndexAny(clauseTail, clauseStops+",،"); idx >= 0 {
			clauseTail = clauseTail[:idx]
		}

		if d.endsWithWord(clauseTail, words.Coat) {
			return true
		}

		if first := leadingWord(strings.TrimLeftFunc(clauseTail, unicode.IsSpace)); first != "" {
			if _, verb := d.afterMarker(strings.TrimLeftFunc(clauseTail, unicode.IsSpace)[len(first):], words.Coat); verb {
				return true
			}
		}
	}

	if target := d.steps.surfaceAfter.FindStringIndex(tail); target != nil {
		_, verb := d.afterMarker(tail[target[1]:], words.Coat)
		return verb
	}

	return false
}

func (r stepReading) servingHeading(title string) bool {
	d := r.grammar
	if title == "" || d.steps.perServing == nil {
		return false
	}

	title = norm.NFC.String(title)
	if d.steps.perServing.MatchString(title) {
		return true
	}

	if d.steps.perMeasure != nil {
		if prefix := d.steps.perMeasure.FindStringIndex(title); prefix != nil {
			_, _, ok := r.leadingUnit(title[prefix[1]:])
			return ok
		}
	}

	return false
}

func (d *dialect) beforeMarker(text string, words []string) (string, bool) {
	original := text

	text = strings.TrimRightFunc(text, unicode.IsSpace)
	for _, word := range words {
		start := len(text) - len(word)
		if start >= 0 && strings.EqualFold(text[start:], word) && (d.unspaced || hasWordBoundaries(text, start, len(text))) {
			return strings.TrimSpace(text[:start]), true
		}
	}

	return original, false
}

func (d *dialect) endsWithWord(text string, words []string) bool {
	_, found := d.beforeMarker(text, words)

	return found
}

func (d *dialect) afterMarker(text string, words []string) (string, bool) {
	text = strings.TrimLeftFunc(text, unicode.IsSpace)
	for _, word := range words {
		if len(text) < len(word) || !strings.EqualFold(text[:len(word)], word) {
			continue
		}

		if d.unspaced || strings.HasSuffix(word, "’") || strings.HasSuffix(word, "'") || hasWordBoundaries(text, 0, len(word)) || d.attachedParticle(word, text[len(word):]) {
			return strings.TrimSpace(text[len(word):]), true
		}
	}

	return text, false
}

func (d *dialect) attachedParticle(word, rest string) bool {
	if d.locale != "ko" {
		return false
	}

	if slices.Contains(d.relations.ObjectEndings, word) {
		return matchRegex(d.steps.postposedAction, rest)
	}

	if slices.Contains(d.relations.ApproximateAfter, word) {
		particle := leadingWord(rest)
		return slices.Contains(d.relations.EachAfter, particle) || slices.Contains(d.relations.ObjectEndings, particle)
	}

	return false
}

func (d *dialect) ingredientList(text string) string {
	names := strings.TrimLeft(text, " :：,،")
	if len(d.relations.IngredientNouns) == 0 {
		return names
	}

	rest := names
	if d.connective != nil {
		rest = strings.TrimPrefix(rest, d.connective.FindString(rest))
	}

	for {
		tail, ok := d.afterMarker(rest, d.relations.Articles)
		if !ok {
			break
		}

		rest = tail
	}

	if word, ok := d.leadingWordedAmount(rest); ok {
		rest = strings.TrimSpace(rest[word.length:])
	}

	if tail, ok := d.afterMarker(rest, d.relations.IngredientNouns); ok {
		return strings.TrimLeft(tail, " :：,،")
	}

	return names
}

const listSeparators = ",،、・· "

func (d *dialect) followingSeparator(text string) (string, bool) {
	rest := strings.TrimLeftFunc(text, unicode.IsSpace)
	tail := strings.TrimLeft(rest, listSeparators)

	next, joined := d.afterMarker(tail, d.relations.And)
	if !joined && d.relations.AttachedAnd {
		for _, word := range d.relations.And {
			if rest, ok := strings.CutPrefix(tail, word); ok {
				return rest, true
			}
		}
	}

	return next, joined || tail != rest
}

func (r stepReading) followingList(text string) (string, []string) {
	d := r.grammar

	var members []string

	tail := d.ingredientList(text)
	for {
		name, _ := d.afterMarker(tail, d.relations.Articles)

		term, n, ok := r.followingIngredient(name)
		if !ok || !term.scalable || term.id == "" || slices.Contains(members, term.id) {
			break
		}

		members = append(members, term.id)
		text = name[n:]

		tail, ok = d.followingSeparator(text)
		if !ok {
			break
		}
	}

	return text, members
}

func (d *dialect) beforeMeasure(text string) string {
	if match := d.steps.approximation.FindStringIndex(text); match != nil {
		text = text[:match[0]]
	}

	return strings.TrimRight(text, " ,、،(（:：")
}

func (r stepReading) precedingList(text string) (string, []string) {
	d := r.grammar
	head := d.beforeMeasure(text)

	var members []string

	for {
		term, rest, ok := r.precedingIngredient(head)
		if !ok || !term.scalable || term.id == "" || slices.Contains(members, term.id) {
			break
		}

		members = append(members, term.id)
		text, _ = d.beforeMarker(rest, d.relations.Articles)

		prev, joined := r.beforeConjunction(text)

		head = strings.TrimRight(prev, listSeparators)
		if !joined && head == prev {
			break
		}
	}

	slices.Reverse(members)

	return text, members
}

func (r stepReading) beforeConjunction(text string) (string, bool) {
	d := r.grammar
	if d.locale == "ko" {
		if _, _, named := r.precedingIngredient(text); !named {
			for _, conjunction := range d.relations.And {
				if head, ok := strings.CutSuffix(text, conjunction); ok {
					return strings.TrimSpace(head), true
				}
			}
		}
	}

	return d.beforeMarker(text, d.relations.And)
}

func (r stepReading) bindMeasure(before, after string, span byteSpan) (string, string, measureEvidence, bool) {
	d := r.grammar

	left, prefix := d.beforeMarker(before, d.relations.EachBefore)
	if !prefix && d.nameFirst {
		if verb, ok := d.beforeMarker(before, d.steps.batchActions); ok {
			if head, marked := d.beforeMarker(verb, d.relations.EachBefore); marked {
				left, prefix = head, true
			}
		}
	}

	right, suffix := d.afterMarker(after, d.relations.EachAfter)
	if prefix || suffix {
		tail, following := r.followingList(right)

		head, preceding := r.precedingList(left)
		switch {
		case len(following) > 1 && len(preceding) > 1:
			return before, after, measureEvidence{ambiguous: true}, false
		case len(following) > 1:
			return left, tail, measureEvidence{scalable: true, tail: tail, members: following}, suffix
		case len(preceding) > 1:
			return head, right, measureEvidence{scalable: true, tail: right, members: preceding}, suffix
		case suffix && d.steps.coordinatedComplement != nil && d.steps.coordinatedComplement.MatchString(d.beforeNextAction(right)):
			return left, right, measureEvidence{tail: right}, true
		}
	}

	return before, after, r.evidence(before, after, span), false
}

// In “two tablespoons of oil and one of vinegar”, both quantities depend on the same unit.
func (r stepReading) bindSharedUnit(group *measurementExpression, after string, evidence *measureEvidence) {
	d := r.grammar
	if d.connective == nil || !group.scalable() || len(group.parts) != 1 {
		return
	}

	first := strings.TrimSpace(d.connective.FindString(strings.TrimSpace(after)))
	if first == "" {
		return
	}

	end := group.end + len(strings.TrimRightFunc(after, unicode.IsSpace))

	for {
		next, joined := d.followingSeparator(evidence.tail)
		if !joined {
			next, joined = d.afterMarker(evidence.tail, d.orWords)
		}

		if !joined {
			next, joined = d.afterMarker(evidence.tail, d.plusWords)
		}

		if !joined || next == "" {
			return
		}

		next = strings.TrimRightFunc(next, unicode.IsSpace)

		number, found := d.stepNumberAt(next, 0)
		if !found {
			number = stepNumber{value: "1", end: d.singularEnd(next, 0), worded: true}
		}

		if number.end == 0 || number.determined {
			return
		}

		amount, last, valid := d.stepRangeAfter(next, 0, number, false)
		if last.valueEnd > 0 {
			last.end = last.valueEnd
		}

		order, err := number.value.Cmp("1")
		valid = valid && err == nil && order >= 0

		rest := strings.TrimLeftFunc(next[last.end:], unicode.IsSpace)

		link := d.connective.FindString(rest)
		if link == "" {
			return
		}

		name := rest[len(link):]
		if _, definite := d.afterMarker(name, d.relations.Articles); definite {
			return
		}

		item, n, ok := r.sharedUnitIngredient(name)

		tail := strings.TrimLeft(name[n:], listSeparators+"(（")

		if !ok || !item.scalable || !valid || !sameConnective(first, strings.TrimSpace(link)) ||
			d.followedByRate(tail) || d.omittedUnit(tail) {
			group.resolved = false
			return
		}

		start := end - len(next)
		q := group.parts[0].quantity
		q.Amount = &amount
		group.end = start + last.end
		group.parts = append(group.parts, byteSpan{start: start, end: group.end, quantity: q, ingredientRef: item.id})
		evidence.tail = name[n:]
	}
}

func sameConnective(a, b string) bool {
	elided := func(s string) bool {
		return s == "de" || s == "di" || s == "d’" || s == "d'"
	}

	return strings.EqualFold(a, b) || elided(a) && elided(b)
}

func (r stepReading) sharedUnitIngredient(name string) (ingredientCandidate, int, bool) {
	if item, n, ok := r.ingredientAt(name); ok {
		return item, n, true
	}

	head, option, opened := strings.Cut(name, " (")
	if opened {
		choice, _, closed := strings.Cut(option, ")")
		if _, alternative := r.grammar.cutOr(choice); closed && alternative {
			full := head + " " + choice
			if item, n, ok := r.ingredientAt(full); ok && n == len(full) {
				return item, n + 2, true
			}
		}
	}

	if r.authored {
		return ingredientCandidate{}, 0, false
	}

	foods := stepReading{grammar: r.grammar, candidates: r.grammar.steps.foodNames}

	return foods.ingredientAt(name)
}

func (d *dialect) beforeNextAction(after string) string {
	if d.steps.nextPredicate != nil {
		if m := d.steps.nextPredicate.FindStringIndex(after); m != nil {
			return after[:m[0]]
		}
	}

	return after
}

func (d *dialect) afterLastAction(before string) string {
	if d.steps.nextPredicate != nil {
		for {
			m := d.steps.nextPredicate.FindStringIndex(before)
			if m == nil {
				break
			}

			before = before[m[1]:]
		}
	}

	return before
}

func (d *dialect) newPredicate(phrase string) bool {
	return matchRegex(d.steps.nextPredicate, phrase)
}
