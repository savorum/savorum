package ingredientparser

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
)

// ExtractStepIngredients conservatively links steps without authored
// IngredientUses to ingredients whose normalized name appears verbatim and
// unambiguously in the step prose.
func ExtractStepIngredients(document recipe.Document) map[string][]string {
	candidates := ingredientCandidates(document, nil, nil)
	if len(candidates) == 0 {
		return nil
	}

	var result map[string][]string

	for _, section := range document.InstructionSections {
		for _, step := range section.Steps {
			if len(step.IngredientUses) > 0 || strings.TrimSpace(step.Text) == "" {
				continue
			}

			refs := matchStepIngredients(step.Text, candidates)
			if len(refs) == 0 {
				continue
			}

			if result == nil {
				result = make(map[string][]string)
			}

			result[step.ID] = refs
		}
	}

	return result
}

func (d *dialect) ingredientComplement(text string) string {
	rest := strings.TrimLeftFunc(text, unicode.IsSpace)
	if connective := d.connective; connective != nil {
		if prefix := connective.FindString(rest); prefix != "" {
			rest = rest[len(prefix):]
			if d.locale == "en" {
				if tail, found := cutLeadingWord(rest, "the"); found {
					rest = tail
				}
			}
		}
	}

	return rest
}

func (r stepReading) followingIngredient(text string) (ingredientCandidate, int, bool) {
	rest := r.grammar.ingredientComplement(text)
	if candidate, length, found := r.ingredientAt(rest); found {
		return candidate, len(text) - len(rest) + length, true
	}

	cur := rest
	for range 3 {
		next, ok := r.grammar.stripIngredientPrefix(cur)
		if !ok || next == "" {
			break
		}

		cur = next
		if candidate, length, found := r.ingredientAt(cur); found {
			return candidate, len(text) - len(cur) + length, true
		}
	}

	// Try closed-world morphological/proclitic match against this recipe's declared ingredients.
	if candidate, length, found := r.inflectedIngredientAt(rest); found {
		return candidate, len(text) - len(rest) + length, true
	}

	if cur != rest {
		if candidate, length, found := r.inflectedIngredientAt(cur); found {
			return candidate, len(text) - len(cur) + length, true
		}
	}

	// Head-of-phrase match: skip arbitrary unknown modifiers inside the short local
	// ingredient phrase (e.g. "freshly squeezed lemon juice" -> "lemon juice").
	if candidate, length, found := r.phraseHeadIngredient(rest); found {
		return candidate, len(text) - len(rest) + length, true
	}

	return ingredientCandidate{}, 0, false
}

func (r stepReading) phraseHeadIngredient(rest string) (ingredientCandidate, int, bool) {
	d := r.grammar
	if d == nil || d.unspaced || len(r.candidates) == 0 {
		return ingredientCandidate{}, 0, false
	}

	phrase := d.ingredientPhrase(rest)
	if phrase == "" {
		return ingredientCandidate{}, 0, false
	}

	words := strings.Fields(phrase)
	if len(words) < 2 || len(words) > 5 {
		return ingredientCandidate{}, 0, false
	}

	if matchRegex(d.roles.nonFoodStart, phrase) || matchRegex(d.roles.utensilMaterial, phrase) {
		return ingredientCandidate{}, 0, false
	}

	if d.headInitial() {
		// Try skipping one leading adjective (e.g. "de buen aceite de oliva").
		tail := strings.TrimLeftFunc(rest[len(words[0]):], unicode.IsSpace)
		if candidate, length, found := r.ingredientAt(tail); found && candidate.id != "" {
			return candidate, len(rest) - len(tail) + length, true
		}

		return ingredientCandidate{}, 0, false
	}

	return r.phraseFinalHead(rest, phrase, words)
}

func (r stepReading) phraseFinalHead(rest, phrase string, words []string) (ingredientCandidate, int, bool) {
	// Head-final: skip up to 2 leading adjective modifiers (never crossing a preposition or
	// food noun, so "water to the sugar" does not match "sugar").
	pos := 0

	limit := min(2, len(words)-1)
	for i := range limit {
		if r.grammar.blocksHeadSkip(words[i]) {
			break
		}

		idx := strings.Index(rest[pos:], words[i])
		if idx < 0 {
			break
		}

		pos += idx + len(words[i])

		tail := strings.TrimLeftFunc(rest[pos:], unicode.IsSpace)
		if tail == "" {
			break
		}

		if candidate, length, found := r.ingredientAt(tail); found && candidate.id != "" {
			endPos := len(rest) - len(tail) + length
			if endPos >= len(phrase) || strings.TrimSpace(phrase[min(endPos, len(phrase)):]) == "" {
				return candidate, endPos, true
			}
		}

		if i == len(words)-2 {
			if candidate, length, found := r.inflectedIngredientAt(tail); found && candidate.id != "" {
				return candidate, len(rest) - len(tail) + length, true
			}
		}
	}

	return ingredientCandidate{}, 0, false
}

func (d *dialect) blocksHeadSkip(word string) bool {
	w := strings.ToLower(word)

	return slices.Contains(d.relations.Articles, w) || slices.Contains(d.articles, w) ||
		d.connective != nil && d.connective.MatchString(w+" ") ||
		matchRegex(d.roles.nonFoodStart, w) || matchRegex(d.roles.instrument, w) ||
		slices.ContainsFunc(d.steps.foodNames, func(c ingredientCandidate) bool { return c.normalized == w })
}

func (d *dialect) stripIngredientPrefix(rest string) (string, bool) {
	if _, plain, ok := cutAnyWord(rest, d.steps.modifiers); ok {
		return plain, true
	}

	if _, plain, ok := cutAnyWord(rest, d.articles); ok {
		return plain, true
	}

	if _, plain, ok := cutAnyWord(rest, d.relations.Articles); ok {
		return plain, true
	}

	if d.locale == "ar" {
		if plain, ok := strings.CutPrefix(rest, "ال"); ok {
			return plain, true
		}
	}

	if d.locale == "he" {
		if plain, ok := strings.CutPrefix(rest, "ה"); ok {
			return plain, true
		}
	}

	return rest, false
}

func (r stepReading) inflectedIngredientAt(rest string) (ingredientCandidate, int, bool) {
	d := r.grammar
	if d == nil || d.unspaced || len(r.candidates) == 0 {
		return ingredientCandidate{}, 0, false
	}

	raw := leadingWord(rest)
	if raw == "" {
		return ingredientCandidate{}, 0, false
	}

	// If the word immediately following raw is itself an exact candidate (e.g. "salted butter"),
	// treat raw as a modifier rather than an inflected stem of another ingredient ("salt").
	tail := strings.TrimLeftFunc(rest[len(raw):], unicode.IsSpace)
	if tail != "" {
		if _, _, nextExact := r.ingredientAt(tail); nextExact {
			return ingredientCandidate{}, 0, false
		}
	}

	word := strings.ToLower(raw)
	if d.isDerivedStopword(word) {
		return ingredientCandidate{}, 0, false
	}

	var matched ingredientCandidate

	found := false

	for _, c := range r.candidates {
		if c.unspaced || c.id == "" || strings.Contains(c.normalized, " ") {
			continue
		}

		if !closedWorldStemMatch(d.locale, word, c.normalized) {
			continue
		}

		if found && matched.id != c.id {
			return ingredientCandidate{}, 0, false
		}

		matched = c
		found = true
	}

	if !found || !d.ingredientEnd(matched.normalized, rest[len(raw):]) {
		return ingredientCandidate{}, 0, false
	}

	if matched.derived && !d.derivedPhraseTerminates(rest, len(raw), matched.normalized) {
		return ingredientCandidate{}, 0, false
	}

	return matched, len(raw), true
}

func (d *dialect) derivedPhraseTerminates(text string, end int, name string) bool {
	phrase := d.ingredientPhrase(text)
	if phrase == "" || strings.EqualFold(phrase, strings.TrimSpace(text[:end])) || strings.EqualFold(phrase, name) {
		return true
	}

	rest := strings.TrimLeftFunc(text[end:], unicode.IsSpace)
	if rest == "" {
		return true
	}

	first, _ := utf8.DecodeRuneInString(rest)

	return !unicode.IsLetter(first) || d.startsFollowingClause(rest)
}

func closedWorldStemMatch(locale, word, candidate string) bool {
	if word == candidate {
		return true
	}

	if locale == "ar" {
		for _, p := range []string{"وال", "بال", "ال", "و", "ب"} {
			if stripped, ok := strings.CutPrefix(word, p); ok && stripped == candidate && utf8.RuneCountInString(stripped) >= 2 {
				return true
			}
		}

		return false
	}

	if locale == "he" {
		for _, p := range []string{"וה", "ה", "ו", "מ"} {
			if stripped, ok := strings.CutPrefix(word, p); ok && stripped == candidate && utf8.RuneCountInString(stripped) >= 2 {
				return true
			}
		}

		return false
	}

	if locale == "tr" && utf8.RuneCountInString(candidate) >= 2 && utf8.RuneCountInString(candidate) <= 3 {
		return turkishShortStemMatch(word, candidate)
	}

	wr, cr := []rune(word), []rune(candidate)

	minLen, maxLen := min(len(wr), len(cr)), max(len(wr), len(cr))
	if minLen < 4 {
		return false
	}

	maxDelta := 4
	if locale == "fi" || locale == "hu" || locale == "tr" {
		maxDelta = 5
	}

	if maxLen-minLen > maxDelta {
		return false
	}

	prefix := 0
	for prefix < minLen && wr[prefix] == cr[prefix] {
		prefix++
	}

	minPrefix := 4
	if minLen == 4 && maxLen <= 6 {
		minPrefix = 3
	}

	return prefix == minLen || prefix >= minPrefix && prefix*3 >= maxLen*2
}

func turkishShortStemMatch(word, candidate string) bool {
	if !strings.HasPrefix(word, candidate) {
		return false
	}

	suffix := word[len(candidate):]
	switch suffix {
	case "ı", "i", "u", "ü", "a", "e", "ın", "in", "un", "ün", "la", "le", "dan", "den", "da", "de",
		"yı", "yi", "yu", "yü", "ya", "ye", "yun", "yün", "yın", "yin", "yla", "yle", "unu", "ünü", "ını", "ini":
		return true
	}

	return false
}

func compileIngredientCases(groups map[string][]string) map[string][]string {
	cases := make(map[string][]string, len(groups))
	for base, inflections := range groups {
		family := append([]string{base}, inflections...)
		for _, name := range family {
			if _, shared := cases[name]; shared {
				cases[name] = nil
			} else {
				cases[name] = family
			}
		}
	}

	return cases
}

func (d *dialect) ingredientForms(name string) []string {
	if forms := d.steps.ingredientCases[name]; len(forms) > 0 {
		return forms
	}

	return []string{name}
}

func (d *dialect) inflected(name string) bool {
	forms := d.steps.ingredientCases[name]

	return len(forms) > 1 && forms[0] != name
}

func (d *dialect) compileFoodNames(names []string) []ingredientCandidate {
	foods := map[string]ingredientCandidate{}

	for _, forms := range d.steps.shortNames {
		for _, form := range forms {
			foods[form] = ingredientCandidate{}
		}
	}

	known := ingredientCandidate{scalable: true}
	for _, name := range names {
		foods[name] = known
	}

	for name := range d.steps.shortNames {
		foods[name] = known
	}

	for name := range d.steps.ingredientCases {
		foods[name] = known
	}

	return sortedIngredientCandidates(foods)
}

func (r stepReading) measureIngredient(before, after string) (ingredientCandidate, string, string) {
	d := r.grammar
	next, n, named := r.followingIngredient(after)

	head := d.beforeMeasure(before)
	if d.nameFirst || strings.ContainsAny(before[len(head):], "(（") || !named && strings.ContainsAny(before[len(head):], ":：—–") {
		if prior, prefix, ok := r.precedingIngredient(head); ok {
			if !named {
				return prior, prefix, after
			}

			if prior.id != next.id {
				next.id = ""
				next.scalable = next.scalable && prior.scalable
			}
		}
	}

	return next, before, after[n:]
}

func (r stepReading) coordinatedFood(before string, vocabulary stepReading) bool {
	left, joined := r.grammar.beforeMarker(before, r.grammar.relations.And)
	if !joined || left == "" {
		return false
	}

	left = strings.TrimRight(left, listSeparators)
	if prior, _, ok := r.precedingIngredient(left); ok {
		return prior.scalable
	}

	_, _, ok := vocabulary.precedingIngredient(left)

	return ok
}

func (d *dialect) matchesListedName(item ingredientCandidate, phrase, food string, span byteSpan) bool {
	if item.quantity == nil || phrase == "" {
		return false
	}

	name := item.normalized

	head, base, qualified := strings.Cut(name, " ")
	if qualified && d.inflected(phrase) && slices.Contains(d.steps.ingredientCases[phrase], head) && !d.startsJoin(base) {
		return true
	}

	if item.quantity.Unit != span.quantity.Unit {
		return false
	}

	if qualified && !span.implicit && span.determiner == "" && strings.HasPrefix(span.quantity.Unit, "mass.") && strings.HasPrefix(phrase, base+" ") {
		return true
	}

	if strings.HasSuffix(name, " "+phrase) {
		return true
	}

	rest, found := strings.CutPrefix(name, phrase+" ")
	if !found {
		return false
	}

	if _, alternative := d.cutOr(rest); alternative {
		return true
	}

	return spoonUnit(span.quantity.Unit) && span.determiner == "" && (!span.implicit || food == phrase) && !d.startsJoin(rest) &&
		item.quantity.Amount != nil && isOne(*item.quantity.Amount) && span.quantity.Amount != nil && isOne(*span.quantity.Amount)
}

func (r stepReading) listedMeasure(food ingredientCandidate, phrase string, span byteSpan) bool {
	unit := span.quantity.Unit

	if food.normalized == "" && phrase == "" {
		return false
	}

	phrase = normalizeIngredientName(phrase)

	for _, candidate := range r.candidates {
		if !candidate.scalable {
			continue
		}

		if r.grammar.matchesListedName(candidate, phrase, food.normalized, span) {
			return true
		}

		if food.normalized == "" && !strings.HasSuffix(candidate.normalized, phrase) {
			continue
		}

		listed, end, ok := r.suffixAmountAt(candidate.normalized, 0)
		if !ok || listed.quantity.Unit == "" || listed.implicit && listed.quantity.Unit != unit {
			continue
		}

		name := r.grammar.ingredientComplement(candidate.normalized[end:])
		if listed.quantity.Unit == unit && phrase != "" && name == phrase {
			return true
		}

		if food.normalized != "" && (r.grammar.namePrefixLength(name, food) > 0 || slices.Contains(r.grammar.steps.ingredientCases[name], food.normalized)) {
			return true
		}
	}

	return false
}

func (d *dialect) ingredientPhrase(after string) string {
	text := d.ingredientComplement(after)
	if leadingWord(text) == "" {
		return ""
	}

	if _, joined := d.followingSeparator(text); joined {
		return ""
	}

	for i, c := range text {
		if strings.ContainsRune(clauseStops+",，،、+＋", c) {
			return strings.TrimSpace(text[:i])
		}

		if unicode.IsSpace(c) {
			if _, joined := d.followingSeparator(text[i:]); joined {
				return text[:i]
			}
		}
	}

	return strings.TrimSpace(text)
}

func (d *dialect) batchAction(before, after string) bool {
	if d.steps.postposedAction != nil {
		after, _ = d.afterMarker(after, d.relations.ApproximateAfter)
		after, _ = d.afterMarker(after, d.relations.ObjectEndings)

		return d.steps.postposedAction.MatchString(after)
	}

	if match := d.steps.approximation.FindStringIndex(before); match != nil {
		before = before[:match[0]]
	}

	return d.endsWithWord(before, d.steps.batchActions)
}

func (r stepReading) ingredientAt(rest string) (ingredientCandidate, int, bool) {
	for _, candidate := range r.candidates {
		if length := r.grammar.namePrefixLength(rest, candidate); length > 0 {
			return candidate, length, true
		}
	}

	return ingredientCandidate{}, 0, false
}

func (d *dialect) ingredientEnd(name, tail string) bool {
	if len(d.steps.shortNames[name]) > 0 && d.connective != nil && d.connective.MatchString(strings.TrimSpace(tail)) {
		return false
	}

	if d.locale == "ja" {
		return d.japaneseMeasureEnd(tail)
	}

	if d.locale != "zh" {
		return true
	}

	next, _ := utf8.DecodeRuneInString(tail)
	prefix := func(word string) bool { return strings.HasPrefix(tail, word) }

	return tail == "" || unicode.IsSpace(next) || unicode.IsPunct(next) || next == '+' || next == '＋' ||
		slices.ContainsFunc(d.relations.And, prefix) || slices.ContainsFunc(d.orWords, prefix) ||
		slices.ContainsFunc(d.steps.batchActions, prefix) || slices.ContainsFunc(d.relations.Coat, prefix) ||
		slices.ContainsFunc([]string{"并", "並", "拌匀", "拌勻", "搅拌", "攪拌"}, prefix)
}

func (r stepReading) precedingIngredient(text string) (ingredientCandidate, string, bool) {
	d := r.grammar

	text = strings.ToLower(strings.TrimSpace(text))
	for _, particle := range d.steps.objectEndings {
		noun, ok := strings.CutSuffix(text, particle)
		if !ok {
			continue
		}

		for _, candidate := range r.candidates {
			head, found := strings.CutSuffix(noun, candidate.normalized)
			if found && d.nounBoundary(head) {
				return candidate, strings.TrimSpace(head), true
			}
		}
	}

	return ingredientCandidate{}, text, false
}

func (d *dialect) nounBoundary(head string) bool {
	last, _ := utf8.DecodeLastRuneInString(head)
	if !unicode.IsLetter(last) && !unicode.IsDigit(last) {
		return true
	}

	return d.unspaced && (d.endsWithWord(head, d.relations.And) || d.endsWithWord(head, d.relations.NounPrefixes) || matchRegex(d.steps.surfaceBefore, head))
}

func (d *dialect) namePrefixLength(text string, candidate ingredientCandidate) int {
	name := candidate.normalized
	end := 0

	for range utf8.RuneCountInString(name) {
		if end >= len(text) {
			return 0
		}

		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}

	if !strings.EqualFold(text[:end], name) || !d.ingredientEnd(name, text[end:]) {
		return 0
	}

	if candidate.derived && !d.derivedPhraseTerminates(text, end, name) {
		return 0
	}

	if candidate.unspaced {
		return end
	}

	for _, particle := range d.steps.objectEndings {
		if strings.HasPrefix(text[end:], particle) && hasWordBoundaries(text, 0, end+len(particle)) {
			return end + len(particle)
		}
	}

	return 0
}

func (d *dialect) startsFollowingClause(rest string) bool {
	if _, joined := d.followingSeparator(rest); joined {
		return true
	}

	if _, ok := d.cutOr(rest); ok {
		return true
	}

	if _, ok := d.cutPlus(rest); ok {
		return true
	}

	word := strings.ToLower(leadingWord(rest))
	if word == "" {
		return true
	}

	return slices.Contains(d.relations.PostModifiers, word) || slices.Contains(d.steps.batchActions, word)
}

func measuredQuantity(quantity *recipe.Quantity) bool {
	if quantity == nil {
		return false
	}

	for _, unitID := range quantity.Units() {
		switch unitID {
		case "count.pinch", "count.handful", "count.dash", "count.drop", "count.splash":
			return true
		}

		if unit, found := catalog.Lookup(unitID); found && (unit.Dimension == recipe.DimensionVolume || unit.Dimension == recipe.DimensionMass) {
			return true
		}
	}

	return false
}

type ingredientCandidate struct {
	id         string
	normalized string
	quantity   *recipe.Quantity
	unspaced   bool
	scalable   bool
	derived    bool
}

var ingredientPercentage = regexp.MustCompile(`\s+\p{Nd}+(?:[.,]\p{Nd}+)?\s*[%٪％]$`)

func ingredientBase(name string) string {
	for _, separator := range []string{" + ", " – ", " — ", " & "} {
		name, _, _ = strings.Cut(name, separator)
	}

	if base, _, ok := strings.Cut(name, " ("); ok && strings.HasSuffix(name, ")") {
		name = base
	}

	return strings.TrimRight(strings.TrimSuffix(name, ingredientPercentage.FindString(name)), " :")
}

func (d *dialect) stepNames(name string, ambiguous map[string]bool) []string {
	if d == nil {
		return []string{name}
	}

	var names []string

	add := func(form string) {
		names = append(names, d.ingredientForms(form)...)
	}
	add(name)

	base := ingredientBase(name)
	if marker, rest, ok := strings.Cut(base, " "); ok && (marker == "-" || marker == "•" || marker == "–") {
		base = rest
	}

	if base != "" && base != name {
		add(base)
	}

	if d.lines.unmeasuredNote != nil {
		if stripped, _ := d.splitUnmeasured(base); stripped != "" && stripped != base {
			base = strings.TrimRight(stripped, " :")
			add(base)
		}
	}

	// Recover the ingredient name from unparsed ingredient lines that still carry
	// a leading quantity and unit (e.g. "100 g ζάχαρη", "רבע כוס שמן זית").
	if d.lines.amount != nil {
		if stripped := d.stripLeadingIngredientMeasure(base); stripped != "" && stripped != base {
			base = stripped
			add(base)
		}
	}

	if _, plain, found := cutAnyWord(base, d.steps.modifiers); found && plain != "" {
		base = plain
		add(base)
	}

	if plain, ok := d.beforeMarker(base, d.relations.PostModifiers); ok && plain != "" {
		base = plain
		add(base)
	}

	variants := d.ingredientForms(base)
	for short, forms := range d.steps.shortNames {
		if slices.ContainsFunc(variants, func(v string) bool {
			return slices.ContainsFunc(forms, func(f string) bool { return v == f || strings.HasPrefix(v, f+" ") })
		}) {
			add(short)
			continue
		}

		shortForms := d.ingredientForms(short)
		if slices.ContainsFunc(shortForms, func(form string) bool {
			return strings.HasSuffix(base, " "+form) || strings.HasPrefix(base, form+" ")
		}) {
			for _, form := range shortForms {
				ambiguous[form] = true
			}
		}
	}

	return names
}

func stepCandidate(ingredient recipe.Ingredient, refs map[string]*recipe.Quantity, measure bool) (ingredientCandidate, bool) {
	quantity, referenced := refs[ingredient.ID]
	if len(refs) > 0 && !referenced {
		return ingredientCandidate{}, false
	}

	if quantity == nil {
		quantity = ingredient.Quantity
	}

	name := normalizeIngredientName(ingredient.Name)

	initial, _ := utf8.DecodeRuneInString(name)
	if !recipetext.Unspaced(name) && !unicode.Is(unicode.Hangul, initial) && utf8.RuneCountInString(name) < 2 {
		return ingredientCandidate{}, false
	}

	return ingredientCandidate{id: ingredient.ID, normalized: name, quantity: quantity, scalable: measure && (quantity == nil || measuredQuantity(quantity))}, true
}

func (d *dialect) sameMeasure(name string, a, b ingredientCandidate) bool {
	if d == nil || !a.scalable || !b.scalable {
		return false
	}

	left, right := ingredientBase(a.normalized), ingredientBase(b.normalized)
	forms := d.steps.shortNames[name]

	return left == right || (name == left || slices.Contains(forms, left)) && (name == right || slices.Contains(forms, right))
}

func (d *dialect) stripLeadingIngredientMeasure(base string) string {
	read := stepReading{locale: d.locale, grammar: d}
	rest := base

	for range 2 {
		listed, end, ok := read.suffixAmountAt(rest, 0)
		if !ok || listed.implicit || listed.quantity.Unit == "" && listed.unitForm == "" {
			break
		}

		next := strings.TrimSpace(d.ingredientComplement(rest[end:]))
		if next == "" || next == rest {
			break
		}

		rest = next
		if tail, found := strings.CutPrefix(rest, "+"); found {
			rest = strings.TrimSpace(tail)
			continue
		}

		break
	}

	if rest == base || stepFigure.MatchString(rest) {
		return ""
	}

	return rest
}

func (d *dialect) headInitial() bool {
	switch d.locale {
	case "es", "fr", "it", "pt", "ro", "ar", "he", "vi", "id", "th":
		return true
	default:
		return false
	}
}

func (d *dialect) isDerivedStopword(word string) bool {
	if word == "" || utf8.RuneCountInString(word) < 3 && !recipetext.Unspaced(word) && d.locale != "ar" && d.locale != "he" {
		return true
	}

	if d.steps.containerWords[word] || catalog.RecognizesAlias(word) ||
		slices.Contains(d.articles, word) || slices.Contains(d.relations.Articles, word) ||
		slices.Contains(d.steps.modifiers, word) || slices.Contains(d.relations.And, word) ||
		slices.Contains(d.orWords, word) || slices.Contains(d.opaque, word) {
		return true
	}

	return d.connective != nil && d.connective.MatchString(word+" ")
}

func (d *dialect) derivedHeadPhrases(base string) []string {
	if d == nil || base == "" {
		return nil
	}

	if comma, _, cut := strings.Cut(base, ","); cut && strings.TrimSpace(comma) != "" {
		base = strings.TrimSpace(comma)
	}

	// Do not derive heads from unparsed quantity strings ("1 cucharada de pesto rojo"),
	// pan-coating lines, or compound "X plus/or Y" ingredient names.
	if stepFigure.MatchString(base) {
		return nil
	}

	if d.steps.surfaceAfter != nil && d.steps.surfaceAfter.MatchString(base) || d.steps.surfaceBefore != nil && d.steps.surfaceBefore.MatchString(base) {
		return nil
	}

	if d.unspaced {
		return d.derivedUnspacedHeads(base)
	}

	words := strings.Fields(base)
	if len(words) < 2 || d.hasCompoundJoiner(words) {
		return nil
	}

	if d.headInitial() {
		return d.derivedInitialHeads(words)
	}

	return d.derivedFinalHeads(words)
}

func (d *dialect) derivedUnspacedHeads(base string) []string {
	runes := []rune(base)
	if len(runes) < 3 {
		return nil
	}

	var out []string

	for k := 1; k < len(runes); k++ {
		sub := string(runes[k:])
		if len(runes)-k >= 2 || slices.ContainsFunc(d.steps.foodNames, func(c ingredientCandidate) bool { return c.normalized == sub }) {
			out = append(out, sub)
		}
	}

	return out
}

func (d *dialect) hasCompoundJoiner(words []string) bool {
	for _, w := range words {
		if slices.Contains(d.plusWords, w) || slices.Contains(d.orWords, w) {
			return true
		}
	}

	return false
}

func (d *dialect) derivedInitialHeads(words []string) []string {
	var out []string

	for k := len(words) - 1; k >= 1; k-- {
		if d.isDerivedStopword(words[k-1]) {
			continue
		}

		phrase := strings.Join(words[:k], " ")
		if k == 1 && d.isDerivedStopword(phrase) {
			continue
		}

		out = append(out, phrase)
	}

	return out
}

func (d *dialect) derivedFinalHeads(words []string) []string {
	var out []string

	for k := 1; k < len(words); k++ {
		if d.isDerivedStopword(words[k]) {
			continue
		}

		phrase := strings.Join(words[k:], " ")
		if len(words)-k == 1 && d.isDerivedStopword(phrase) {
			continue
		}

		out = append(out, phrase)
	}

	// Slavic and Greek often postpose relational adjectives ("oleju kokosowego", "γάλα αγελαδινό").
	switch d.locale {
	case "pl", "cs", "ru", "uk", "el":
		first := words[0]
		if !d.isDerivedStopword(first) && (len(d.steps.ingredientCases[first]) > 0 || len(d.steps.shortNames[first]) > 0) {
			out = append(out, first)
		}
	}

	return out
}

type candidateIndex struct {
	grammar          *dialect
	refs             map[string]*recipe.Quantity
	byName           map[string]ingredientCandidate
	ambiguous        map[string]bool
	derived          map[string]ingredientCandidate
	derivedAmbiguous map[string]bool
	tokenOwner       map[string]string
}

func (idx *candidateIndex) visit(ingredient recipe.Ingredient) {
	source, ok := stepCandidate(ingredient, idx.refs, idx.grammar != nil)
	if !ok {
		return
	}

	base := cleanCandidateBase(source.normalized, idx.grammar)
	if idx.grammar != nil {
		idx.recordTokens(base, ingredient.ID)
	}

	for _, name := range idx.grammar.stepNames(source.normalized, idx.ambiguous) {
		if name == "" {
			continue
		}

		candidate := source
		if existing, found := idx.byName[name]; found && existing.id != ingredient.ID {
			if !idx.grammar.sameMeasure(name, existing, candidate) {
				idx.ambiguous[name] = true
			}

			candidate.id = ""
			candidate.quantity = nil
		}

		idx.byName[name] = candidate
	}

	if idx.grammar != nil {
		idx.recordDerived(base, source, ingredient.ID)
	}
}

func cleanCandidateBase(normalized string, grammar *dialect) string {
	base := ingredientBase(normalized)
	if marker, rest, ok := strings.Cut(base, " "); ok && (marker == "-" || marker == "•" || marker == "–") {
		base = rest
	}

	if grammar != nil && grammar.lines.amount != nil && !stepFigure.MatchString(base) {
		if stripped := grammar.stripLeadingIngredientMeasure(base); stripped != "" && stripped != base {
			base = stripped
		}
	}

	return base
}

func (idx *candidateIndex) recordTokens(base, ingredientID string) {
	for tok := range strings.FieldsSeq(base) {
		tok = strings.Trim(tok, ",.;:()[]")
		if tok == "" {
			continue
		}

		if prev, seen := idx.tokenOwner[tok]; !seen {
			idx.tokenOwner[tok] = ingredientID
		} else if prev != ingredientID {
			idx.tokenOwner[tok] = ""
		}
	}
}

func (idx *candidateIndex) recordDerived(base string, source ingredientCandidate, ingredientID string) {
	for _, phrase := range idx.grammar.derivedHeadPhrases(base) {
		for _, form := range idx.grammar.ingredientForms(phrase) {
			if existing, found := idx.derived[form]; found && existing.id != ingredientID {
				idx.derivedAmbiguous[form] = true
				continue
			}

			idx.derived[form] = source
		}
	}
}

func (idx *candidateIndex) mergeDerived() {
	if idx.grammar == nil {
		return
	}

	for phrase, candidate := range idx.derived {
		if idx.derivedAmbiguous[phrase] || idx.ambiguous[phrase] {
			continue
		}

		if _, exists := idx.byName[phrase]; exists {
			continue
		}

		// A single-word derived head must be unique across all ingredients in this recipe.
		if !strings.Contains(phrase, " ") {
			if owner, seen := idx.tokenOwner[phrase]; seen && owner != candidate.id {
				continue
			}
		}

		candidate.derived = true
		idx.byName[phrase] = candidate
	}
}

func ingredientCandidates(document recipe.Document, grammar *dialect, uses []recipe.IngredientUse) []ingredientCandidate {
	refs := make(map[string]*recipe.Quantity, len(uses))
	for _, use := range uses {
		refs[use.IngredientRef] = use.Quantity
	}

	idx := &candidateIndex{
		grammar:          grammar,
		refs:             refs,
		byName:           make(map[string]ingredientCandidate),
		ambiguous:        make(map[string]bool),
		derived:          make(map[string]ingredientCandidate),
		derivedAmbiguous: make(map[string]bool),
		tokenOwner:       make(map[string]string),
	}

	for _, section := range document.IngredientSections {
		for _, ingredient := range section.Ingredients {
			if len(ingredient.Alternatives) > 0 {
				for _, branch := range ingredient.Alternatives {
					idx.visit(branch)
				}

				continue
			}

			idx.visit(ingredient)
		}
	}

	idx.mergeDerived()

	byName := idx.byName
	ambiguous := idx.ambiguous

	return grammar.unambiguousCandidates(byName, ambiguous)
}

func (d *dialect) unambiguousCandidates(byName map[string]ingredientCandidate, ambiguous map[string]bool) []ingredientCandidate {
	for name := range ambiguous {
		if d == nil {
			delete(byName, name)
		} else {
			byName[name] = ingredientCandidate{}
		}
	}

	if d != nil {
		for short, forms := range d.steps.shortNames {
			source, ok := byName[short]
			if !ok || source.id == "" || !source.scalable || !slices.Contains(d.ingredientForms(short), source.normalized) {
				continue
			}

			for _, form := range forms {
				for _, variant := range d.ingredientForms(form) {
					if _, exists := byName[variant]; !exists {
						byName[variant] = source
					}
				}
			}
		}
	}

	return sortedIngredientCandidates(byName)
}

func sortedIngredientCandidates(byName map[string]ingredientCandidate) []ingredientCandidate {
	result := make([]ingredientCandidate, 0, len(byName))
	for name, candidate := range byName {
		candidate.normalized = name
		candidate.unspaced = recipetext.Unspaced(name)
		result = append(result, candidate)
	}

	// Longest names match first so "brown sugar" claims its span before "sugar".
	sort.Slice(result, func(i, j int) bool {
		li := utf8.RuneCountInString(result[i].normalized)

		lj := utf8.RuneCountInString(result[j].normalized)
		if li != lj {
			return li > lj
		}

		return result[i].id < result[j].id
	})

	return result
}

func normalizeIngredientName(name string) string {
	cleaned := strings.TrimSpace(norm.NFC.String(name))
	if cleaned == "" {
		return ""
	}

	return strings.ToLower(strings.Join(strings.Fields(cleaned), " "))
}

func matchStepIngredients(text string, candidates []ingredientCandidate) []string {
	folded := strings.ToLower(norm.NFC.String(text))
	claimed := make([]bool, len(folded))

	type hit struct {
		pos int
		id  string
	}

	var hits []hit

	seen := make(map[string]bool)

	for _, candidate := range candidates {
		if seen[candidate.id] {
			continue
		}

		if pos := findUnclaimedMatch(folded, candidate, claimed); pos >= 0 {
			seen[candidate.id] = true
			hits = append(hits, hit{pos: pos, id: candidate.id})

			for i := pos; i < pos+len(candidate.normalized); i++ {
				claimed[i] = true
			}
		}
	}

	sort.Slice(hits, func(i, j int) bool { return hits[i].pos < hits[j].pos })

	refs := make([]string, len(hits))
	for i, h := range hits {
		refs[i] = h.id
	}

	return refs
}

func findUnclaimedMatch(folded string, candidate ingredientCandidate, claimed []bool) int {
	offset := 0
	for offset < len(folded) {
		index := strings.Index(folded[offset:], candidate.normalized)
		if index < 0 {
			return -1
		}

		start := offset + index
		end := start + len(candidate.normalized)
		_, size := utf8.DecodeRuneInString(folded[start:])
		offset = start + max(size, 1)

		if !candidate.unspaced && !hasWordBoundaries(folded, start, end) {
			continue
		}

		overlaps := false

		for i := start; i < end; i++ {
			if claimed[i] {
				overlaps = true
				break
			}
		}

		if !overlaps {
			return start
		}
	}

	return -1
}

func hasWordBoundaries(text string, start, end int) bool {
	if start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || unicode.IsMark(prev) {
			return false
		}
	}

	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) || unicode.IsMark(next) {
			return false
		}
	}

	return true
}

func takeLastRunes(value string, limit int) string {
	end := len(value)
	for count := 0; count < limit && end > 0; count++ {
		_, size := utf8.DecodeLastRuneInString(value[:end])
		end -= size
	}

	return value[end:]
}
