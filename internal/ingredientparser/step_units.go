package ingredientparser

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
	"github.com/savorum/savorum/internal/units"
)

type stepUnitCandidate struct {
	form    string
	byteLen int
}

func (r stepReading) leadingUnit(rest string) (string, int, bool) {
	if rest == "" || r.grammar.namesCompound(rest) {
		return "", 0, false
	}

	candidates := r.unitCandidates(rest)
	for _, c := range slices.Backward(candidates) {
		next, _ := utf8.DecodeRuneInString(rest[c.byteLen:])
		if unicode.Is(unicode.Latin, next) || slices.Contains(r.grammar.rangeWords, strings.ToLower(c.form)) {
			continue
		}

		if (c.form == "ก" || c.form == "ล") && !thaiUnitBoundary(rest[c.byteLen:]) {
			continue
		}

		if unitID, ok := r.resolveUnit(c.form); ok {
			return unitID, c.byteLen, true
		}

		if slices.Contains(r.grammar.opaque, strings.ToLower(c.form)) {
			return "", 0, false
		}
	}

	return "", 0, false
}

func thaiUnitBoundary(tail string) bool {
	next, _ := utf8.DecodeRuneInString(strings.TrimPrefix(tail, "."))
	return !unicode.Is(unicode.Thai, next)
}

func (r stepReading) unitCandidates(rest string) []stepUnitCandidate {
	if r.grammar.attachedMeasures || startsUnspaced(rest) {
		return unspacedUnitCandidates(rest, r.grammar.locale == "ko")
	}

	return spacedUnitCandidates(rest)
}

func unspacedUnitCandidates(rest string, korean bool) []stepUnitCandidate {
	var candidates []stepUnitCandidate

	limit := 0
	gap := -1

	for index, r := range rest {
		if korean && gap < 0 && r == ' ' && (rest[:index] == "큰" || rest[:index] == "작은") {
			gap = index
			continue
		}

		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsDigit(r) {
			break
		}

		limit++
		end := index + utf8.RuneLen(r)

		form := rest[:end]
		if gap >= 0 {
			form = form[:gap] + form[gap+1:]
		}

		candidates = append(candidates, stepUnitCandidate{form: form, byteLen: end})

		if limit >= 16 {
			break
		}
	}

	return candidates
}

func unitWordLength(text string) int {
	for pos, char := range text {
		if char == '.' {
			// A period glued to a capitalized word ends the unit.
			upper, size := utf8.DecodeRuneInString(text[pos+1:])
			if lower, _ := utf8.DecodeRuneInString(text[pos+1+size:]); unicode.IsUpper(upper) && unicode.IsLower(lower) {
				return pos
			}

			continue
		}

		if unicode.IsLetter(char) || unicode.IsMark(char) {
			continue
		}

		if pos > 0 && (char == '\'' || char == '׳') {
			prev, _ := utf8.DecodeLastRuneInString(text[:pos])
			if unicode.Is(unicode.Hebrew, prev) {
				return pos + utf8.RuneLen(char)
			}
		}

		if pos > 0 && (char == '"' || char == '״') {
			next, _ := utf8.DecodeRuneInString(text[pos+utf8.RuneLen(char):])
			if unicode.Is(unicode.Hebrew, next) {
				continue
			}
		}

		return pos
	}

	return len(text)
}

func spacedUnitCandidates(rest string) []stepUnitCandidate {
	var candidates []stepUnitCandidate

	pos := 0

	for words := 0; words < 3 && pos < len(rest); words++ {
		if words > 0 {
			ws := len(rest[pos:]) - len(strings.TrimLeftFunc(rest[pos:], unicode.IsSpace))
			if ws == 0 {
				break
			}

			pos += ws
		}

		wordStart := pos
		if words > 0 && strings.HasPrefix(rest[pos:], "(") {
			label := leadingWord(rest[pos+1:])

			end := pos + 1 + len(label)
			if label != "" && strings.HasPrefix(rest[end:], ")") {
				candidates = append(candidates, stepUnitCandidate{form: rest[:end+1], byteLen: end + 1})
			}

			break
		}

		pos += unitWordLength(rest[wordStart:])
		if pos == wordStart {
			break
		}

		form := rest[:pos]

		trimmedForm := strings.TrimRight(form, ".")
		if trimmedForm != "" {
			candidates = append(candidates, stepUnitCandidate{form: trimmedForm, byteLen: len(trimmedForm)})
		}

		if form != trimmedForm && isAbbreviationPeriod(rest[len(trimmedForm):]) {
			candidates = append(candidates, stepUnitCandidate{form: form, byteLen: len(form)})
		}
	}

	return candidates
}

func startsUnspaced(value string) bool {
	r, _ := utf8.DecodeRuneInString(value)
	return r != 0 && recipetext.Unspaced(string(r))
}

func (r stepReading) bindEquivalent(text string, expr *measurementExpression, after string) (string, bool) {
	if len(expr.parts) != 2 || expr.end == expr.parts[1].end {
		return after, false
	}

	a, b := &expr.parts[0], &expr.parts[1]

	join := text[a.end:b.start]

	name, pair := strings.CutSuffix(strings.TrimSpace(join), "(")
	if !pair {
		rest, opened := strings.CutPrefix(strings.TrimLeftFunc(join, unicode.IsSpace), "(")
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)

		return after, opened && a.worded && !b.worded && rest != "" && r.grammar.approximate.FindString(rest) == rest
	}

	if name != "" {
		after = name + " " + after
	}

	return after, r.resolveEquivalent(a, b) || a.worded && !b.worded
}

func (r stepReading) resolveEquivalent(metric, other *byteSpan) bool {
	if metric.quantity.Unit == "" || strings.HasPrefix(metric.quantity.Unit, "volume.cup.") {
		metric, other = other, metric
	}

	q := metric.quantity
	if q.Unit != "volume.milliliter" && q.Unit != "volume.liter" {
		return false
	}

	if q.Amount == nil || q.Amount.Value == nil || other.quantity.Amount == nil || other.quantity.Amount.Value == nil {
		return false
	}

	choices := catalog.AliasCandidates(r.unitForm(other.unitForm), r.locale)
	if len(choices) < 2 {
		return false
	}

	var match string

	for _, id := range choices {
		converted, err := catalog.Convert(*other.quantity.Amount.Value, id, q.Unit)
		if err == nil && converted.String() == q.Amount.Value.String() {
			if match != "" {
				return false
			}

			match = id
		}
	}

	if r.authored && other.quantity.Unit != "" && other.quantity.Unit != match {
		match = ""
	}

	other.quantity.Unit = match

	return match != ""
}

func (r stepReading) unitForm(form string) string {
	if r.grammar.locale == "ko" && (form == "Ts" || form == "TS") {
		return "큰술"
	}

	if r.grammar.locale == "ar" {
		form = stripArabicTanwin(form)
	}

	key := strings.ToLower(form)
	if alias, found := r.grammar.steps.unitForms[key]; found {
		return alias
	}

	if stem, dot := strings.CutSuffix(key, "."); dot {
		if alias, found := r.grammar.steps.unitForms[stem]; found {
			return alias
		}
	}

	return form
}

func stripArabicTanwin(form string) string {
	if !strings.ContainsAny(form, "\u064b\u064c\u064d") {
		return form
	}

	cleaned := strings.Map(func(r rune) rune {
		if r >= '\u064b' && r <= '\u064d' {
			return -1
		}

		return r
	}, form)
	if stem, ok := strings.CutSuffix(cleaned, "ا"); ok && (strings.HasSuffix(stem, "رام") || strings.HasSuffix(stem, "تر") || stem == "كوب") {
		return stem
	}

	return cleaned
}

func (r stepReading) resolveUnit(form string) (string, bool) {
	form = r.unitForm(strings.TrimSpace(norm.NFC.String(form)))
	if form == "" {
		return "", false
	}

	unitID, resolution := catalog.ResolveExplicitAlias(form)
	if resolution == units.AliasUnknown {
		unitID, resolution = catalog.ResolveAlias(form, r.locale)
	}

	if resolution == units.AliasUnknown && r.grammar == numericStepDialect {
		unitID, resolution = units.MetricSymbol(form)
	}

	if resolution != units.AliasResolved {
		unitID, resolution = r.resolveUnitFallback(form, resolution)
	}

	if resolution != units.AliasResolved {
		return "", false
	}

	unit, ok := catalog.Lookup(unitID)
	if !ok {
		return "", false
	}

	if unit.Dimension != recipe.DimensionMass && unit.Dimension != recipe.DimensionVolume {
		return "", false
	}

	return unitID, true
}

func (r stepReading) resolveUnitFallback(form string, resolution units.AliasResolution) (string, units.AliasResolution) {
	descriptor, found := catalog.DescribeAlias(form)
	if !found || !aliasMatchesBaseLanguage(form, r.locale) {
		return "", units.AliasUnknown
	}

	candidates := descriptor.CandidateUnitIDs
	if resolution == units.AliasAmbiguous {
		candidates = catalog.AliasCandidates(form, r.locale)
	}

	var matched string

	for _, candidate := range candidates {
		if r.recipeUnits[candidate] {
			if matched != "" {
				return "", units.AliasAmbiguous
			}

			matched = candidate
		}
	}

	if matched != "" {
		return matched, units.AliasResolved
	}

	if r.convention != units.ConventionNone && r.convention != units.ConventionImperial {
		if resolution == units.AliasAmbiguous {
			return catalog.ResolveAliasForConvention(form, r.convention)
		}

		if profile, ok := catalog.ConventionProfileFor(r.convention); ok {
			if selected, ok := profile.Select(descriptor.CandidateUnitIDs); ok {
				return selected, units.AliasResolved
			}
		}
	}

	return "", units.AliasUnknown
}

// aliasMatchesBaseLanguage ensures convention fallback never crosses languages
// (for example, bare "en" may consult en-US/en-AU aliases, never "de" aliases).
func aliasMatchesBaseLanguage(form, locale string) bool {
	tag, err := language.Parse(locale)
	if err != nil || tag.IsRoot() {
		return false
	}

	base, _ := tag.Base()

	return baseLanguageForms[base][aliasLanguageKey(form)]
}

func aliasLanguageKey(form string) string {
	return strings.ToLower(strings.TrimRight(norm.NFC.String(form), "."))
}

var baseLanguageForms = func() map[language.Base]map[string]bool {
	result := make(map[language.Base]map[string]bool)

	for _, set := range catalog.AliasSets() {
		tag := language.MustParse(set.Language)

		base, _ := tag.Base()
		if result[base] == nil {
			result[base] = make(map[string]bool)
		}

		for _, form := range set.Forms {
			result[base][aliasLanguageKey(form)] = true
		}
	}

	return result
}()
