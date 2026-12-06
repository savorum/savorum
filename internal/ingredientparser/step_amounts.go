package ingredientparser

import (
	"regexp"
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
type StepAmount struct {
	Start         int
	End           int
	Quantity      recipe.Quantity
	IngredientRef string
}

// stepSingleNumber matches one number: mixed number, fraction, vulgar fraction,
// decimal (dot, comma, or Arabic decimal separator), or integer in any decimal script.
const stepSingleNumber = `(?:[\p{Nd}]+\s+[\p{Nd}]+\s*/\s*[\p{Nd}]+|[\p{Nd}]+\s*[¼½¾⅓⅔⅛⅜⅝⅞]|[\p{Nd}]+\s*/\s*[\p{Nd}]+|[¼½¾⅓⅔⅛⅜⅝⅞]|[\p{Nd}]+(?:[.,٫][\p{Nd}]{1,3})?)`

var (
	stepSuffixRangePattern = regexp.MustCompile(`(?i)(` + stepSingleNumber + `)(?:\s*(?:-|–|—|~|〜|～|\b(?:to|bis|à|a|al|tot|til|till|do)\b)\s*(` + stepSingleNumber + `))?`)
	stepPrefixRangePattern = regexp.MustCompile(`(?i)^[\s\p{Zs}]*(` + stepSingleNumber + `)(?:\s*(?:-|–|—|~|〜|～|\b(?:to|bis|à|a|al|tot|til|till|do)\b)\s*(` + stepSingleNumber + `))?`)
	stepRangeWordPattern   = regexp.MustCompile(`^(?:to|bis|à|a|al|tot|til|till|do)$`)
)

// packageContainers names container words that turn a preceding measure into a
// package size ("14 oz can", "400 g Dose"), which scaling must not alter.
var packageContainers = map[string]bool{
	"can": true, "cans": true, "tin": true, "tins": true,
	"jar": true, "jars": true, "package": true, "packages": true, "pkg": true,
	"box": true, "boxes": true, "bag": true, "bags": true,
	"bottle": true, "bottles": true, "packet": true, "packets": true,
	"pouch": true, "pouches": true, "block": true, "blocks": true,
	"stick": true, "sticks": true, "bar": true, "bars": true,
	"tube": true, "tubes": true, "carton": true, "cartons": true,
	"container": true, "containers": true,
	"dose": true, "dosen": true, "packung": true, "packungen": true,
	"becher": true, "glas": true, "gläser": true, "päckchen": true,
	"boîte": true, "boîtes": true, "boite": true, "boites": true,
	"sachet": true, "sachets": true, "paquet": true, "paquets": true,
	"lata": true, "latas": true, "bote": true, "botes": true,
	"paquete": true, "paquetes": true, "tarro": true, "tarros": true,
	"barattolo": true, "barattoli": true, "confezione": true, "confezioni": true,
	"lattina": true, "lattine": true,
}

var unspacedPackageContainers = []string{"パック", "缶", "袋", "本", "箱", "瓶"}

// ExtractStepAmounts finds explicit, unambiguous mass and volume amounts stated
// in step prose, keyed by step ID. It abstains when the recipe has no declared
// language or locale, or when a unit alias cannot be resolved safely.
func ExtractStepAmounts(document recipe.Document) map[string][]StepAmount {
	locale := documentLocale(document)
	if locale == "" {
		return nil
	}

	volumeUnits := documentVolumeUnits(document)
	convention := catalog.MeasurementConventionOf(volumeUnits)

	recipeUnits := make(map[string]bool, len(volumeUnits))
	for _, unitID := range volumeUnits {
		recipeUnits[unitID] = true
	}

	grammar := dialectFor(locale)
	candidates := uniqueIngredientCandidates(document)

	var result map[string][]StepAmount

	for _, section := range document.InstructionSections {
		for _, step := range section.Steps {
			amounts := extractStepAmountsFromText(step.Text, locale, convention, recipeUnits, grammar, candidates)
			if len(amounts) == 0 {
				continue
			}

			if result == nil {
				result = make(map[string][]StepAmount)
			}

			result[step.ID] = amounts
		}
	}

	return result
}

// ExtractStepIngredients conservatively links steps without authored
// IngredientUses to ingredients whose normalized name appears verbatim and
// unambiguously in the step prose.
func ExtractStepIngredients(document recipe.Document) map[string][]string {
	candidates := uniqueIngredientCandidates(document)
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

func documentLocale(document recipe.Document) string {
	for _, candidate := range []string{document.SourceLocale, document.Language} {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}

		if tag, err := language.Parse(trimmed); err == nil && !tag.IsRoot() {
			return trimmed
		}
	}

	return ""
}

func documentVolumeUnits(document recipe.Document) []string {
	var out []string

	add := func(unit string) {
		if unit != "" {
			out = append(out, unit)
		}
	}

	for _, section := range document.IngredientSections {
		entries := append([]recipe.Ingredient(nil), section.Ingredients...)
		for _, ingredient := range section.Ingredients {
			entries = append(entries, ingredient.Alternatives...)
		}

		for _, ingredient := range entries {
			if ingredient.Quantity == nil {
				continue
			}

			add(ingredient.Quantity.Unit)

			for _, term := range ingredient.Quantity.Terms {
				add(term.Unit)
			}

			for _, option := range ingredient.Quantity.Options {
				add(option.Unit)

				for _, term := range option.Terms {
					add(term.Unit)
				}
			}
		}
	}

	return out
}

type byteSpan struct {
	start         int
	end           int
	quantity      recipe.Quantity
	ingredientRef string
}

func extractStepAmountsFromText(text, locale string, convention units.Convention, recipeUnits map[string]bool, grammar *dialect, candidates []ingredientCandidate) []StepAmount {
	if strings.TrimSpace(text) == "" {
		return nil
	}

	var found []byteSpan

	if len(grammar.prefixUnits) > 0 {
		found = append(found, extractPrefixStepAmounts(text, locale, convention, recipeUnits, grammar)...)
	}

	found = append(found, extractSuffixStepAmounts(text, locale, convention, recipeUnits, grammar)...)
	if len(found) == 0 {
		return nil
	}

	sort.Slice(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}

		return found[i].end > found[j].end
	})

	// Keep non-overlapping spans in document order.
	var kept []byteSpan

	lastEnd := -1
	for _, span := range found {
		if span.start < lastEnd {
			continue
		}

		if len(candidates) > 0 {
			span.ingredientRef = adjacentIngredientRef(text, span.start, span.end, candidates)
		}

		kept = append(kept, span)
		lastEnd = span.end
	}

	byteToRune := buildByteToRuneTable(text)
	result := make([]StepAmount, 0, len(kept))

	for _, span := range kept {
		startRune, okStart := byteToRune[span.start]

		endRune, okEnd := byteToRune[span.end]
		if !okStart || !okEnd || startRune >= endRune {
			continue
		}

		result = append(result, StepAmount{
			Start:         startRune,
			End:           endRune,
			Quantity:      span.quantity,
			IngredientRef: span.ingredientRef,
		})
	}

	return result
}

func extractPrefixStepAmounts(text, locale string, convention units.Convention, recipeUnits map[string]bool, grammar *dialect) []byteSpan {
	var spans []byteSpan

	for index := 0; index < len(text); {
		if index > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:index])
			if !grammar.unspaced && (unicode.IsLetter(prev) || unicode.IsDigit(prev)) {
				_, size := utf8.DecodeRuneInString(text[index:])
				index += size

				continue
			}
		}

		matchedUnit := ""

		for _, candidate := range grammar.prefixUnits {
			if strings.HasPrefix(text[index:], candidate) {
				matchedUnit = candidate
				break
			}
		}

		if matchedUnit == "" {
			_, size := utf8.DecodeRuneInString(text[index:])
			index += size

			continue
		}

		unitStart := index
		unitEnd := index + len(matchedUnit)

		unitID, ok := resolveStepUnit(matchedUnit, locale, convention, recipeUnits)
		if !ok {
			_, size := utf8.DecodeRuneInString(text[index:])
			index += size

			continue
		}

		numMatch := stepPrefixRangePattern.FindStringSubmatchIndex(text[unitEnd:])
		if numMatch == nil {
			_, size := utf8.DecodeRuneInString(text[index:])
			index += size

			continue
		}

		end := unitEnd + numMatch[1]
		if !validAfterStepUnit(text[end:], grammar.unspaced) || followedByContainer(text[end:]) {
			_, size := utf8.DecodeRuneInString(text[index:])
			index += size

			continue
		}

		amount, valid := parseStepAmountPair(
			text[unitEnd+numMatch[2]:unitEnd+numMatch[3]],
			sliceSubmatch(text[unitEnd:], numMatch[4], numMatch[5]),
		)
		if !valid {
			_, size := utf8.DecodeRuneInString(text[index:])
			index += size

			continue
		}

		spans = append(spans, byteSpan{
			start: unitStart,
			end:   end,
			quantity: recipe.Quantity{
				Kind:   recipe.QuantitySimple,
				Amount: &amount,
				Unit:   unitID,
			},
		})
		index = end
	}

	return spans
}

func extractSuffixStepAmounts(text, locale string, convention units.Convention, recipeUnits map[string]bool, grammar *dialect) []byteSpan {
	var spans []byteSpan

	for _, match := range stepSuffixRangePattern.FindAllStringSubmatchIndex(text, -1) {
		numStart, numEnd := match[0], match[1]
		if !validBeforeStepNumber(text[:numStart]) {
			continue
		}

		// Skip hyphenated modifier compounds such as "14-oz can" or "200-g block".
		rest := text[numEnd:]
		if rest == "" || strings.HasPrefix(rest, "-") || strings.HasPrefix(rest, "–") || strings.HasPrefix(rest, "—") {
			continue
		}

		trimmedRest := strings.TrimLeftFunc(rest, unicode.IsSpace)
		wsLen := len(rest) - len(trimmedRest)
		unitStart := numEnd + wsLen

		unitID, unitByteLen, ok := matchLeadingStepUnit(trimmedRest, locale, convention, recipeUnits, grammar)
		if !ok {
			continue
		}

		end := unitStart + unitByteLen
		after := text[end:]

		// Preserve sentence-ending periods; only include an abbreviation dot when
		// the sentence clearly continues with a non-uppercase token.
		if strings.HasPrefix(after, ".") && isAbbreviationPeriod(after) {
			end++
			after = text[end:]
		}

		if !validAfterStepUnit(after, grammar.unspaced) || followedByContainer(after) {
			continue
		}

		amount, valid := parseStepAmountPair(
			text[match[2]:match[3]],
			sliceSubmatch(text, match[4], match[5]),
		)
		if !valid {
			continue
		}

		spans = append(spans, byteSpan{
			start: numStart,
			end:   end,
			quantity: recipe.Quantity{
				Kind:   recipe.QuantitySimple,
				Amount: &amount,
				Unit:   unitID,
			},
		})
	}

	return spans
}

func validBeforeStepNumber(prefix string) bool {
	if prefix == "" {
		return true
	}

	prev, _ := utf8.DecodeLastRuneInString(prefix)
	if unicode.IsDigit(prev) {
		return false
	}

	if unicode.IsLetter(prev) && !recipetext.Unspaced(string(prev)) {
		return false
	}

	if strings.ContainsRune("/.,٫٬-–—+−'’$€£¥¼½¾⅓⅔⅛⅜⅝⅞", prev) {
		return false
	}

	return true
}

func validAfterStepUnit(after string, unspaced bool) bool {
	if after == "" {
		return true
	}

	next, _ := utf8.DecodeRuneInString(after)
	if next == '/' || next == '-' || next == '–' || next == '—' {
		return false
	}

	if !unspaced && (unicode.IsLetter(next) || unicode.IsDigit(next)) {
		return false
	}

	return true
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

func followedByContainer(after string) bool {
	trimmed := strings.TrimLeftFunc(after, unicode.IsSpace)
	if trimmed == "" {
		return false
	}

	if startsUnspaced(trimmed) {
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

	return packageContainers[strings.ToLower(word)]
}

func leadingWord(value string) string {
	end := 0

	for index, r := range value {
		if unicode.IsLetter(r) {
			end = index + utf8.RuneLen(r)
			continue
		}

		break
	}

	return value[:end]
}

type stepUnitCandidate struct {
	form    string
	byteLen int
}

func matchLeadingStepUnit(rest, locale string, convention units.Convention, recipeUnits map[string]bool, grammar *dialect) (string, int, bool) {
	if rest == "" || grammar.namesCompound(rest) {
		return "", 0, false
	}

	var candidates []stepUnitCandidate
	if grammar.unspaced || startsUnspaced(rest) {
		candidates = unspacedUnitCandidates(rest)
	} else {
		candidates = spacedUnitCandidates(rest)
	}

	for _, c := range slices.Backward(candidates) {
		if stepRangeWordPattern.MatchString(strings.ToLower(c.form)) {
			continue
		}

		if unitID, ok := resolveStepUnit(c.form, locale, convention, recipeUnits); ok {
			return unitID, c.byteLen, true
		}
	}

	return "", 0, false
}

func unspacedUnitCandidates(rest string) []stepUnitCandidate {
	var candidates []stepUnitCandidate

	limit := 0

	for index, r := range rest {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsDigit(r) {
			break
		}

		limit++
		end := index + utf8.RuneLen(r)
		candidates = append(candidates, stepUnitCandidate{form: rest[:end], byteLen: end})

		if limit >= 6 {
			break
		}
	}

	return candidates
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
		for pos < len(rest) {
			r, size := utf8.DecodeRuneInString(rest[pos:])
			if unicode.IsLetter(r) || r == '.' {
				pos += size
				continue
			}

			break
		}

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

func resolveStepUnit(form, locale string, convention units.Convention, recipeUnits map[string]bool) (string, bool) {
	form = strings.TrimSpace(norm.NFC.String(form))
	if form == "" {
		return "", false
	}

	unitID, resolution := catalog.ResolveExplicitAlias(form)
	if resolution == units.AliasUnknown {
		unitID, resolution = catalog.ResolveAlias(form, locale)
	}

	if resolution == units.AliasAmbiguous && convention != units.ConventionNone && convention != units.ConventionImperial {
		unitID, resolution = catalog.ResolveAliasForConvention(form, convention)
	}

	if resolution != units.AliasResolved {
		unitID, resolution = resolveStepUnitFallback(form, locale, convention, recipeUnits)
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

func resolveStepUnitFallback(form, locale string, convention units.Convention, recipeUnits map[string]bool) (string, units.AliasResolution) {
	descriptor, found := catalog.DescribeAlias(form)
	if !found || !aliasMatchesBaseLanguage(form, locale) {
		return "", units.AliasUnknown
	}

	if convention != units.ConventionNone && convention != units.ConventionImperial {
		if profile, ok := catalog.ConventionProfileFor(convention); ok {
			if selected, ok := profile.Select(descriptor.CandidateUnitIDs); ok {
				return selected, units.AliasResolved
			}
		}
	}

	if len(recipeUnits) == 0 {
		return "", units.AliasUnknown
	}

	var matched []string

	for _, candidate := range descriptor.CandidateUnitIDs {
		if recipeUnits[candidate] {
			matched = append(matched, candidate)
		}
	}

	if len(matched) == 1 {
		return matched[0], units.AliasResolved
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
	folded := strings.ToLower(strings.TrimRight(norm.NFC.String(form), "."))

	for _, set := range catalog.AliasSets() {
		setTag, err := language.Parse(set.Language)
		if err != nil {
			continue
		}

		setBase, _ := setTag.Base()
		if setBase != base {
			continue
		}

		for _, candidate := range set.Forms {
			if strings.ToLower(strings.TrimRight(norm.NFC.String(candidate), ".")) == folded {
				return true
			}
		}
	}

	return false
}

func parseStepAmountPair(first, second string) (recipe.Amount, bool) {
	minVal, ok := parseStepRational(first)
	if !ok {
		return recipe.Amount{}, false
	}

	if strings.TrimSpace(second) == "" {
		return recipe.Amount{Value: &minVal}, true
	}

	maxVal, ok := parseStepRational(second)
	if !ok {
		return recipe.Amount{}, false
	}

	minRat, errMin := minVal.Rat()

	maxRat, errMax := maxVal.Rat()
	if errMin != nil || errMax != nil || maxRat.Cmp(minRat) < 0 {
		return recipe.Amount{}, false
	}

	return recipe.Amount{Min: &minVal, Max: &maxVal}, true
}

func parseStepRational(raw string) (recipe.Rational, bool) {
	normalized := strings.TrimSpace(recipetext.NumericText(unicodeFractions.Replace(raw)))

	normalized = strings.Join(strings.Fields(normalized), " ")
	if normalized == "" {
		return "", false
	}

	value, ok := rational(normalized)
	if !ok {
		return "", false
	}

	rat, err := value.Rat()
	if err != nil || rat.Sign() <= 0 {
		return "", false
	}

	return value, true
}

func sliceSubmatch(text string, start, end int) string {
	if start < 0 || end < 0 || start > end || end > len(text) {
		return ""
	}

	return text[start:end]
}

func buildByteToRuneTable(text string) map[int]int {
	table := make(map[int]int, len(text)+1)
	runeIndex := 0

	for byteIndex := range text {
		table[byteIndex] = runeIndex
		runeIndex++
	}

	table[len(text)] = runeIndex

	return table
}

type ingredientCandidate struct {
	id         string
	normalized string
	unspaced   bool
}

func uniqueIngredientCandidates(document recipe.Document) []ingredientCandidate {
	byName := make(map[string]string)
	ambiguous := make(map[string]bool)

	visit := func(ingredient recipe.Ingredient) {
		normalized := normalizeIngredientName(ingredient.Name)
		if normalized == "" {
			return
		}

		unspaced := recipetext.Unspaced(normalized)
		if !unspaced && utf8.RuneCountInString(normalized) < 2 {
			return
		}

		if existing, found := byName[normalized]; found && existing != ingredient.ID {
			ambiguous[normalized] = true
			return
		}

		byName[normalized] = ingredient.ID
	}

	for _, section := range document.IngredientSections {
		for _, ingredient := range section.Ingredients {
			if len(ingredient.Alternatives) > 0 {
				for _, branch := range ingredient.Alternatives {
					visit(branch)
				}

				continue
			}

			visit(ingredient)
		}
	}

	result := make([]ingredientCandidate, 0, len(byName))
	for name, id := range byName {
		if ambiguous[name] {
			continue
		}

		result = append(result, ingredientCandidate{
			id:         id,
			normalized: name,
			unspaced:   recipetext.Unspaced(name),
		})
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
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) {
			return false
		}
	}

	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) {
			return false
		}
	}

	return true
}

func adjacentIngredientRef(text string, start, end int, candidates []ingredientCandidate) string {
	// Look immediately after the measure (within 32 runes, stopping at punctuation).
	after := text[end:]
	if cut := strings.IndexAny(after, ".,;:!?()\n。、；！？（）"); cut >= 0 {
		after = after[:cut]
	}

	after = takeFirstRunes(after, 32)

	if refs := matchStepIngredients(after, candidates); len(refs) == 1 {
		return refs[0]
	}

	// For prefix-unit or object-first scripts (e.g. "醤油を大さじ1"), look just before.
	before := takeLastRunes(text[:start], 32)

	if cut := strings.LastIndexAny(before, ".,;:!?()\n。、；！？（）"); cut >= 0 {
		before = before[cut+1:]
	}

	if refs := matchStepIngredients(before, candidates); len(refs) == 1 {
		return refs[0]
	}

	return ""
}

func takeFirstRunes(value string, limit int) string {
	count := 0
	for index := range value {
		if count == limit {
			return value[:index]
		}

		count++
	}

	return value
}

func takeLastRunes(value string, limit int) string {
	end := len(value)
	for count := 0; count < limit && end > 0; count++ {
		_, size := utf8.DecodeLastRuneInString(value[:end])
		end -= size
	}

	return value[end:]
}
