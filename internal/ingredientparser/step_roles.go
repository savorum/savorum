package ingredientparser

import (
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
)

const (
	wordStart = `(?:^|[^\pL\pM])`
	wordStop  = `(?:$|[^\pL\pM])`
)

type applicationWords struct {
	Soak      []string `json:"soak"`
	Fill      []string `json:"fill"`
	Cycle     []string `json:"cycle"`
	With      []string `json:"with"`
	Layer     []string `json:"layer"`
	Wrapper   []string `json:"wrapper"`
	Center    []string `json:"center"`
	Close     []string `json:"close"`
	Serve     []string `json:"serve"`
	Condition []string `json:"condition"`
	Brine     []string `json:"brine"`
	Pan       []string `json:"pan"`
	Heat      []string `json:"heat"`
	Fat       []string `json:"fat"`
}

type stepRolesSpec struct {
	DrainActions       []string         `json:"drain_actions,omitempty"`
	VesselModifiers    []string         `json:"vessel_modifiers,omitempty"`
	ReviewUnits        []string         `json:"review_units,omitempty"`
	Application        applicationWords `json:"application"`
	UtensilMaterials   []string         `json:"utensil_materials,omitempty"`
	NonFoodStarts      []string         `json:"non_food_starts,omitempty"`
	InstrumentalBefore []string         `json:"instrumental_before,omitempty"`
	VesselAfter        []string         `json:"vessel_after,omitempty"`
	ServingOption      []string         `json:"serving_option,omitempty"`
	Mixtures           []string         `json:"mixtures,omitempty"`
	Doughs             []string         `json:"doughs,omitempty"`
	MixtureExcludes    []string         `json:"mixture_excludes,omitempty"`
	Vessels            []string         `json:"vessels,omitempty"`
	VesselConnectors   []string         `json:"vessel_connectors,omitempty"`
	FromVessel         string           `json:"from_vessel,omitempty"`
	PackageContainers  []string         `json:"package_containers,omitempty"`
	Water              []string         `json:"water,omitempty"`
	WaterModifiers     []string         `json:"water_modifiers,omitempty"`
	BathAdditives      []string         `json:"bath_additives,omitempty"`
	SteamBathCues      []string         `json:"steam_bath_cues,omitempty"`
	AbsorbedLiquids    []string         `json:"absorbed_liquids,omitempty"`
	BoilCues           []string         `json:"boil_cues,omitempty"`
	DrainFoods         []string         `json:"drain_foods,omitempty"`
	Pots               []string         `json:"pots,omitempty"`
	ReserveLiquid      []string         `json:"reserve_liquid,omitempty"`
	RepeatActions      []string         `json:"repeat_actions,omitempty"`
	Portioned          []string         `json:"portioned,omitempty"`
	FlourWells         []string         `json:"flour_wells,omitempty"`
}

type compiledStepRoles struct {
	drainAction                                    *regexp.Regexp
	soak, coating, surface                         *regexp.Regexp
	fill, cycle                                    *regexp.Regexp
	bareReview                                     []string
	reviewUnits, instrument, layer                 *regexp.Regexp
	closeWrapper, condition, brine, pan, heat, fat *regexp.Regexp

	utensilMaterial    *regexp.Regexp
	nonFoodStart       *regexp.Regexp
	instrumentalBefore *regexp.Regexp

	vesselAfter      *regexp.Regexp
	servingOption    *regexp.Regexp
	dimensionsBefore *regexp.Regexp
	preparedMixture  *regexp.Regexp
	mixtureExclude   *regexp.Regexp
	vesselBefore     *regexp.Regexp
	sizedVessel      *regexp.Regexp
	fromVessel       *regexp.Regexp
	packageBefore    *regexp.Regexp
	waterStart       *regexp.Regexp
	waterEnd         *regexp.Regexp
	waterAny         *regexp.Regexp
	additiveAny      *regexp.Regexp
	additiveStart    *regexp.Regexp
	ovenSteamBath    *regexp.Regexp
	absorbedLiquid   *regexp.Regexp
	bringToBoil      *regexp.Regexp
	boilDrainFood    *regexp.Regexp
	potWord          *regexp.Regexp
	reserveWater     *regexp.Regexp
	repeatAction     *regexp.Regexp
	portioned        *regexp.Regexp
	perItemTarget    *regexp.Regexp
	centerPlacement  *regexp.Regexp
	flourWell        *regexp.Regexp
	servingGarnish   *regexp.Regexp
}

func matchRegex(re *regexp.Regexp, s string) bool {
	return re != nil && re.MatchString(s)
}

const koreanParticleTail = `(?:에서|에게|마다|에|을|를|와|과|의|로|으로|은|는|이|가)?`

func splitScriptPatterns(patterns []string) (spaced, korean, unspaced []string) {
	for _, p := range patterns {
		switch {
		case recipetext.Unspaced(p):
			unspaced = append(unspaced, p)
		case strings.ContainsFunc(p, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }):
			korean = append(korean, p)
		default:
			spaced = append(spaced, p)
		}
	}

	return spaced, korean, unspaced
}

func compileWordPatterns(patterns []string) *regexp.Regexp {
	if len(patterns) == 0 {
		return nil
	}

	spaced, korean, unspaced := splitScriptPatterns(patterns)

	var branches []string
	if len(spaced) > 0 {
		branches = append(branches, wordStart+`(?:`+strings.Join(spaced, "|")+`)`+wordStop)
	}

	if len(korean) > 0 {
		branches = append(branches, wordStart+`(?:`+strings.Join(korean, "|")+`)`)
	}

	if len(unspaced) > 0 {
		branches = append(branches, strings.Join(unspaced, "|"))
	}

	return regexp.MustCompile(`(?i)` + strings.Join(branches, "|"))
}

func compileStartPatterns(prefix string, patterns []string) *regexp.Regexp {
	if len(patterns) == 0 {
		return nil
	}

	spaced, korean, unspaced := splitScriptPatterns(patterns)

	var branches []string
	if len(spaced) > 0 {
		branches = append(branches, `(?:`+strings.Join(spaced, "|")+`)`+wordStop)
	}

	if len(korean) > 0 {
		branches = append(branches, `(?:`+strings.Join(korean, "|")+`)`)
	}

	if len(unspaced) > 0 {
		branches = append(branches, strings.Join(unspaced, "|"))
	}

	return regexp.MustCompile(`(?i)^` + prefix + `(?:` + strings.Join(branches, "|") + `)`)
}

func compileEndPatterns(suffix string, patterns []string) *regexp.Regexp {
	if len(patterns) == 0 {
		return nil
	}

	spaced, korean, unspaced := splitScriptPatterns(patterns)

	var branches []string
	if len(spaced) > 0 {
		branches = append(branches, wordStart+`(?:`+strings.Join(spaced, "|")+`)`)
	}

	if len(korean) > 0 {
		branches = append(branches, wordStart+`(?:`+strings.Join(korean, "|")+`)`+koreanParticleTail)
	}

	if len(unspaced) > 0 {
		branches = append(branches, strings.Join(unspaced, "|"))
	}

	return regexp.MustCompile(`(?i)(?:` + strings.Join(branches, "|") + `)` + suffix + `$`)
}

func quotedTerms(forms []string) []string {
	terms := make([]string, len(forms))
	for i, form := range forms {
		if form == "" || len(strings.Fields(form)) > 3 || strings.ContainsFunc(form, func(ch rune) bool {
			return !unicode.IsLetter(ch) && !unicode.IsMark(ch) && ch != ' ' && ch != '-' && ch != '’'
		}) {
			panic("invalid culinary term: " + form)
		}

		terms[i] = strings.ReplaceAll(regexp.QuoteMeta(form), " ", `\s+`)
	}

	return terms
}

// Application terms are literal lexical forms. The same combinations and
// scope rules apply in every language.
func (d *dialect) terms(forms []string) *regexp.Regexp {
	if len(forms) == 0 {
		return nil
	}

	left, right := `(?:^|[^\pL\pM\pN])`, wordStop
	if d.unspaced {
		left, right = "", ""
	} else if d.locale == "ko" {
		right = `(?:에서|에게|마다|에|을|를|와|과|의|로|으로|은|는|이|가)?` + wordStop
	}

	return regexp.MustCompile(`(?i)` + left + `(?:` + strings.Join(quotedTerms(forms), "|") + `)` + right)
}

func (d *dialect) compileRoles(spec dialectSpec) {
	r := spec.Roles
	out := &d.roles

	a := r.Application

	out.soak = d.terms(a.Soak)
	if len(spec.Relations.Coat) > 0 && spec.Relations.Surface != "" {
		out.surface = compileWordPatterns([]string{spec.Relations.Surface})
		out.coating = compileWordPatterns([]string{alternation(spec.Relations.Coat)})
	}

	out.fill = d.terms(a.Fill)
	out.cycle = d.terms(a.Cycle)
	out.perItemTarget = d.terms(a.Wrapper)
	out.centerPlacement = d.terms(a.Center)
	out.closeWrapper = d.terms(a.Close)
	out.servingGarnish = d.terms(a.Serve)
	out.instrument = compileEndPatterns(`\s*`, quotedTerms(a.With))
	out.layer = d.terms(a.Layer)
	out.reviewUnits = compileReviewUnits(spec)
	out.bareReview = r.ReviewUnits
	out.condition = d.terms(a.Condition)
	out.brine = d.terms(a.Brine)
	out.pan = d.terms(a.Pan)
	out.heat = d.terms(a.Heat)
	out.fat = d.terms(a.Fat)
	out.utensilMaterial = compileStartPatterns("", r.UtensilMaterials)
	out.nonFoodStart = compileStartPatterns("", r.NonFoodStarts)
	out.instrumentalBefore = compileEndPatterns(`\s*`, r.InstrumentalBefore)
	out.vesselAfter = compileStartPatterns(`\s*`, r.VesselAfter)

	if len(r.ServingOption) > 0 {
		out.servingOption = regexp.MustCompile(`(?i)^\s*(?:` + strings.Join(r.ServingOption, "|") + `)`)
	}

	d.compileMixtureRoles(spec)
	d.compileVesselAndRuleRoles(spec)
	d.compileBathRoles(spec)

	out.repeatAction = compileWordPatterns(r.RepeatActions)
	out.portioned = compileWordPatterns(r.Portioned)
	out.flourWell = compileWordPatterns(r.FlourWells)
}

func (d *dialect) compileMixtureRoles(spec dialectSpec) {
	r := spec.Roles
	out := &d.roles

	var articleWords []string

	for _, word := range slices.Concat(spec.Articles, spec.Relations.Articles) {
		if word != "" && !recipetext.Unspaced(word) {
			articleWords = append(articleWords, regexp.QuoteMeta(word))
		}
	}

	articlePrefix := ""
	if len(articleWords) > 0 {
		articlePrefix = `(?:(?:` + strings.Join(articleWords, "|") + `)\s+)*`
	}

	if spec.Connective != "" {
		articlePrefix = `(?:(?:` + spec.Connective + `)|` + articlePrefix + `)*`
		if len(articleWords) == 0 {
			articlePrefix = `(?:` + spec.Connective + `)*`
		}
	}

	var mixBranches []string
	if len(r.Mixtures) > 0 {
		mixBranches = append(mixBranches, `(?:\pL+\s+)?(?:`+strings.Join(r.Mixtures, "|")+`)`)
	}

	if len(r.Doughs) > 0 {
		mixBranches = append(mixBranches, `(?:`+strings.Join(r.Doughs, "|")+`)`)
	}

	if len(mixBranches) > 0 {
		out.preparedMixture = regexp.MustCompile(`(?i)^` + articlePrefix + `(?:` + strings.Join(mixBranches, "|") + `)` + wordStop)
	}

	out.mixtureExclude = compileStartPatterns(articlePrefix, r.MixtureExcludes)
}

func (d *dialect) vesselModifiers(words []string) string {
	if len(words) == 0 {
		return ""
	}

	gap := `\s+`
	if d.unspaced {
		gap = `\s*`
	}

	return `(?:(?:` + strings.Join(quotedTerms(words), "|") + `)` + gap + `){0,2}`
}

func (d *dialect) compileVesselAndRuleRoles(spec dialectSpec) {
	r := spec.Roles
	out := &d.roles

	approxForms := make([]string, 0, len(spec.Approximate)+len(spec.ApproximateAttached))
	for _, word := range slices.Concat(spec.Approximate, spec.ApproximateAttached) {
		approxForms = append(approxForms, regexp.QuoteMeta(word))
	}

	approxPrefix := `[(（]\s*`
	if len(approxForms) > 0 {
		approxPrefix += `(?:(?:` + strings.Join(approxForms, "|") + `)\s*)?`
	}

	out.dimensionsBefore = regexp.MustCompile(`(?i)` + dimensions + `[, ]*` + approxPrefix + `$`)

	vesselSuffix := `(?:\s*(?:` + approxPrefix + `)(?:[\pL\pM]+\s+){0,2}`

	if len(r.VesselConnectors) > 0 {
		gap := `\s+`
		if spec.Unspaced {
			gap = `\s*`
		}

		vesselSuffix += `|(?:\s+[\pL\pM’'-]+){0,2}` + gap + `(?:` + strings.Join(r.VesselConnectors, "|") + `)`
	}

	vesselSuffix += `)\s*`
	out.vesselBefore = compileEndPatterns(vesselSuffix, r.Vessels)
	prefix := `\s*(?:(?:の|짜리|的)\s*)?` + d.vesselModifiers(r.VesselModifiers)
	out.sizedVessel = compileStartPatterns(prefix, r.Vessels)

	if r.FromVessel != "" {
		out.fromVessel = regexp.MustCompile(`(?i)` + wordStart + r.FromVessel + wordStop)
	}

	out.packageBefore = compileLocalePackageBefore(spec.Locale, r.PackageContainers)
}

func compileLocalePackageBefore(locale string, extra []string) *regexp.Regexp {
	names := make(map[string]bool, len(extra))
	for _, form := range extra {
		names[form] = true
	}

	for name := range packageContainers[locale] {
		if !recipetext.Unspaced(name) && utf8.RuneCountInString(name) > 2 {
			names[regexp.QuoteMeta(name)] = true
		}
	}

	if len(names) == 0 {
		return nil
	}

	forms := slices.Sorted(maps.Keys(names))

	return regexp.MustCompile(`(?i)` + wordStart + `(?:` + strings.Join(forms, "|") + `)\s*[(（]\s*$`)
}

func (d *dialect) compileBathRoles(spec dialectSpec) {
	r := spec.Roles
	out := &d.roles

	waterMod := ""
	if len(r.WaterModifiers) > 0 {
		waterMod = `(?:(?:` + strings.Join(r.WaterModifiers, "|") + `)\s+)*`
	}

	out.waterStart = compileStartPatterns(waterMod, r.Water)

	allApprox := slices.Concat(spec.Approximate, spec.ApproximateAttached)

	endApprox := `\s*(?:[(（]\s*`
	if len(allApprox) > 0 {
		endApprox += `(?:` + alternation(allApprox) + `\s*)?`
	}

	endApprox += `)?`
	out.waterEnd = compileEndPatterns(endApprox, r.Water)
	out.waterAny = compileWordPatterns(r.Water)

	out.additiveAny = compileWordPatterns(r.BathAdditives)
	out.additiveStart = compileStartPatterns("", r.BathAdditives)

	out.ovenSteamBath = compileWordPatterns(r.SteamBathCues)
	out.absorbedLiquid = compileWordPatterns(r.AbsorbedLiquids)
	out.bringToBoil = compileWordPatterns(r.BoilCues)
	out.boilDrainFood = compileWordPatterns(r.DrainFoods)
	out.drainAction = compileWordPatterns(r.DrainActions)
	out.potWord = compileWordPatterns(r.Pots)
	out.reserveWater = compileWordPatterns(r.ReserveLiquid)
}

func startsNewSentence(next rune) bool {
	if unicode.IsUpper(next) {
		return true
	}

	return unicode.IsLetter(next) && !unicode.Is(unicode.Latin, next) && !unicode.Is(unicode.Cyrillic, next) && !unicode.Is(unicode.Greek, next)
}

type stepContext struct {
	previousBath, drainNext, boilNext, assembly, repeatNext bool
	nextStepFirst                                           string
}

func firstSentence(text string) string {
	text = strings.TrimLeftFunc(takeFirstRunes(text, 384), unicode.IsSpace)
	_, hi := sentenceBounds(text, 0, 0)

	return text[:hi]
}

func lastSentence(text string) string {
	text = strings.TrimRight(takeLastRunes(text, 384), clauseStops+" \t")
	lo, _ := sentenceBounds(text, len(text), len(text))

	return text[lo:]
}

func (roles *compiledStepRoles) hasAbsorbedLiquid(sentence string) bool {
	if roles.absorbedLiquid == nil {
		return false
	}

	if roles.potWord != nil {
		sentence = roles.potWord.ReplaceAllString(sentence, " ")
	}

	return roles.absorbedLiquid.MatchString(sentence)
}

func (roles *compiledStepRoles) drains(sentence string) bool {
	return !roles.hasAbsorbedLiquid(sentence) && (matchRegex(roles.drainAction, sentence) || matchRegex(roles.boilDrainFood, sentence))
}

func (roles *compiledStepRoles) precedingContext(sentence string, context *stepContext) {
	context.previousBath = matchRegex(roles.waterAny, sentence) && matchRegex(roles.bringToBoil, sentence) && !roles.hasAbsorbedLiquid(sentence)
	context.assembly = matchRegex(roles.perItemTarget, sentence) || matchRegex(roles.portioned, sentence) || matchRegex(roles.layer, sentence)
}

func (roles *compiledStepRoles) followingContext(next, last string, context *stepContext) {
	context.drainNext = roles.drains(next)
	context.boilNext = matchRegex(roles.bringToBoil, next) && !roles.hasAbsorbedLiquid(next)

	context.repeatNext = matchRegex(roles.repeatAction, next) || matchRegex(roles.cycle, next)
	if last == "" || roles.hasAbsorbedLiquid(next) || matchRegex(roles.reserveWater, next) {
		return
	}

	if context.assembly && matchRegex(roles.closeWrapper, next) {
		context.repeatNext = context.repeatNext || matchRegex(roles.repeatAction, last) || matchRegex(roles.cycle, last)
	}

	if matchRegex(roles.additiveAny, next) && !matchRegex(roles.waterAny, next) {
		context.drainNext = context.drainNext || roles.drains(last)
	}
}

// Context follows sentence boundaries within a section, including steps
// that contain several instructions.
func (d *dialect) surrounding(steps []recipe.Step, index int, locale string) stepContext {
	var context stepContext

	if index > 0 {
		prev, _ := stepMatchingText(steps[index-1].Text, locale)
		d.roles.precedingContext(lastSentence(prev), &context)
	}

	if index+1 < len(steps) {
		nextText, _ := stepMatchingText(steps[index+1].Text, locale)
		next := strings.TrimSpace(takeFirstRunes(nextText, 384))
		first := firstSentence(next)
		context.nextStepFirst = first

		rest := strings.TrimSpace(next[len(first):])

		last := firstSentence(rest)
		if last == "" && index+2 < len(steps) {
			step2, _ := stepMatchingText(steps[index+2].Text, locale)
			last = firstSentence(step2)
		}

		d.roles.followingContext(first, last, &context)
	}

	return context
}

func (r stepReading) sentenceContext(text string, lo, hi int) stepContext {
	c := r.surrounding

	roles := &r.grammar.roles
	if lo > 0 {
		roles.precedingContext(lastSentence(text[:lo]), &c)
	}

	if hi < len(text) {
		tail := strings.TrimSpace(takeFirstRunes(text[hi:], 384))
		if tail != "" {
			next := firstSentence(tail)

			second := firstSentence(strings.TrimSpace(tail[len(next):]))
			if second == "" {
				second = c.nextStepFirst
			}

			roles.followingContext(next, second, &c)

			if lo == 0 && c.assembly && r.surrounding.repeatNext {
				c.repeatNext = true
			}
		}
	}

	return c
}

func takeFirstRunes(text string, n int) string {
	for i := range text {
		if n == 0 {
			return text[:i]
		}

		n--
	}

	return text
}

func trailingWord(text string) string {
	text = strings.TrimRightFunc(text, unicode.IsSpace)
	return text[len(strings.TrimRightFunc(text, unicode.IsLetter)):]
}

func sentenceStop(text string, i int) bool {
	ch, width := utf8.DecodeRuneInString(text[i:])
	if ch != '.' {
		return strings.ContainsRune(clauseStops, ch)
	}

	if !strings.HasPrefix(text[i+width:], " ") {
		return false
	}

	next, _ := utf8.DecodeRuneInString(strings.TrimLeft(text[i+width:], " "))
	if !startsNewSentence(next) {
		return false
	}

	word := trailingWord(takeLastRunes(text[:i], 8))
	if word != "" && catalog.RecognizesAlias(word) {
		return false
	}

	switch strings.ToLower(word) {
	case "ca", "bzw", "evtl", "ggf", "essl", "teel", "msp", "pck", "pkg", "z", "b":
		return false
	}

	first, _ := utf8.DecodeRuneInString(word)

	return !unicode.Is(unicode.Arabic, first) || utf8.RuneCountInString(word) > 3
}

func sentenceBounds(text string, start, end int) (int, int) {
	left := takeLastRunes(text[:start], 384)

	lo := start - len(left)
	for i := start; i > lo; {
		_, width := utf8.DecodeLastRuneInString(text[:i])

		i -= width
		if sentenceStop(text, i) {
			lo = i + width
			break
		}
	}

	hi := end
	for range takeFirstRunes(text[end:], 384) {
		stop := sentenceStop(text, hi)
		_, width := utf8.DecodeRuneInString(text[hi:])
		hi += width

		if stop {
			break
		}
	}

	return lo, hi
}

func (r stepReading) nonBatchRole(text string, group *measurementExpression, evidence measureEvidence) measurementScope {
	if group.total {
		return batchScope
	}

	lo, hi := sentenceBounds(text, group.start, group.end)
	r.surrounding = r.sentenceContext(text, lo, hi)
	sentence := text[lo:hi]
	sentBefore := text[lo:group.start]
	sentAfter := text[group.end:hi]

	if r.vesselOrRuleContext(sentBefore, sentAfter, group, evidence) {
		return fixedScope
	}

	if r.discardedCookingLiquid(sentence, sentBefore, sentAfter, group, evidence) {
		return fixedScope
	}

	if group.resolved && r.preparedMixture(sentBefore, sentAfter, evidence) {
		if evidence.ref == "" && !r.surrounding.assembly && !r.surrounding.repeatNext && !matchRegex(r.grammar.roles.perItemTarget, sentence) {
			group.resolved = false
			return batchScope
		}

		return itemScope
	}

	before, after := r.grammar.afterLastAction(sentBefore), r.grammar.beforeNextAction(sentAfter)
	if len(before) != len(sentBefore) {
		r.surrounding.assembly = false
	}

	if r.perItemAssembly(before, after) {
		return itemScope
	}

	if group.resolved && r.questionableUse(sentence, before, after, text[hi:], group, evidence) {
		group.resolved = false
	}

	return batchScope
}

func (r stepReading) preparedMixture(sentBefore, sentAfter string, evidence measureEvidence) bool {
	roles := &r.grammar.roles
	if evidence.ref != "" && !r.surrounding.assembly && !r.surrounding.repeatNext {
		return false
	}

	complement := r.grammar.ingredientComplement(sentAfter)
	if matchRegex(roles.preparedMixture, complement) && !matchRegex(roles.mixtureExclude, complement) {
		return true
	}

	if comma := strings.LastIndexAny(sentBefore, ",،，"); comma >= 0 && matchRegex(roles.preparedMixture, trailingWord(sentBefore[:comma])) {
		_, width := utf8.DecodeRuneInString(sentBefore[comma:])
		if r.grammar.beforeMeasure(sentBefore[comma+width:]) == "" {
			return true
		}
	}

	if r.grammar.nameFirst {
		head := strings.TrimSpace(r.grammar.beforeMeasure(sentBefore))
		if idx := strings.LastIndexAny(head, " ,、،:："); idx >= 0 {
			_, width := utf8.DecodeRuneInString(head[idx:])
			head = strings.TrimSpace(head[idx+width:])
		}

		if matchRegex(roles.preparedMixture, head) && !evidence.food {
			return true
		}
	}

	return false
}

func (r stepReading) vesselOrRuleContext(sentBefore, sentAfter string, group *measurementExpression, evidence measureEvidence) bool {
	roles := &r.grammar.roles
	unit := group.parts[0].quantity.Unit

	if strings.HasPrefix(unit, "volume.") && !spoonUnit(unit) && matchRegex(roles.sizedVessel, sentAfter) {
		return true
	}

	return matchRegex(roles.vesselBefore, sentBefore) && evidence.ref == "" && !evidence.food && !matchRegex(roles.fromVessel, sentBefore) ||
		matchRegex(roles.packageBefore, sentBefore)
}

func (d *dialect) reservedClause(sentBefore, sentAfter string) bool {
	if idx := strings.LastIndexAny(sentBefore, ",،"); idx >= 0 {
		_, width := utf8.DecodeRuneInString(sentBefore[idx:])
		sentBefore = sentBefore[idx+width:]
	}

	if idx := strings.IndexAny(sentAfter, ",،"); idx >= 0 {
		sentAfter = sentAfter[:idx]
	}

	return matchRegex(d.roles.reserveWater, sentBefore) || matchRegex(d.roles.reserveWater, sentAfter)
}

func (r stepReading) discardedCookingLiquid(sentence, sentBefore, sentAfter string, group *measurementExpression, evidence measureEvidence) bool {
	roles := &r.grammar.roles
	if r.grammar.reservedClause(sentBefore, sentAfter) {
		return false
	}

	complement := strings.TrimSpace(r.grammar.ingredientComplement(sentAfter))
	isWater := matchRegex(roles.waterStart, complement) || matchRegex(roles.waterEnd, strings.TrimSpace(sentBefore))

	isAdditive := matchRegex(roles.additiveStart, complement)
	if !isWater && !isAdditive {
		return false
	}

	if matchRegex(roles.soak, sentence) && matchRegex(roles.waterAny, sentence) && !roles.hasAbsorbedLiquid(sentence) {
		group.resolved = false
		return false
	}

	if isWater && !spoonUnit(group.parts[0].quantity.Unit) && matchRegex(roles.pan, sentBefore) && matchRegex(roles.instrument, sentBefore) && !roles.hasAbsorbedLiquid(sentence) {
		return true
	}

	if (isWater || isAdditive && matchRegex(roles.waterAny, sentence)) && matchRegex(roles.ovenSteamBath, sentence) {
		return true
	}

	if isWater {
		return r.discardedWaterBath(sentence, sentAfter, group, evidence)
	}

	c := r.surrounding

	if roles.hasAbsorbedLiquid(sentence) {
		return false
	}

	boiling := matchRegex(roles.bringToBoil, sentence)
	if (boiling || c.previousBath) && (roles.drains(sentence) || c.drainNext) {
		return true
	}

	if (boiling || c.boilNext) && matchRegex(roles.waterAny, sentence) && (matchRegex(roles.potWord, sentence) || c.previousBath) {
		group.resolved = false
	}

	return false
}

func (r stepReading) discardedWaterBath(sentence, sentAfter string, group *measurementExpression, evidence measureEvidence) bool {
	roles := &r.grammar.roles
	unit := group.parts[0].quantity.Unit

	if !spoonUnit(unit) && !roles.hasAbsorbedLiquid(sentence) {
		if matchRegex(roles.drainAction, sentAfter) || matchRegex(roles.boilDrainFood, sentence) && r.surrounding.drainNext {
			return true
		}

		if matchRegex(roles.bringToBoil, sentence) && (roles.drains(sentence) || r.surrounding.drainNext) {
			return true
		}

		if evidence.ref == "" && matchRegex(roles.potWord, sentence) && largeWaterBath(group.parts[0].quantity) {
			group.resolved = false
		}
	}

	return matchRegex(roles.potWord, sentence) && r.grammar.steps.ratioBefore != nil && r.grammar.steps.ratioBefore.MatchString(sentAfter)
}

func largeWaterBath(q recipe.Quantity) bool {
	if q.Amount == nil {
		return false
	}

	value := q.Amount.Value
	if value == nil {
		value = q.Amount.Min
	}

	if value == nil {
		return false
	}

	if strings.HasPrefix(q.Unit, "volume.cup.") {
		cmp, err := value.Cmp("4")
		return err == nil && cmp >= 0
	}

	converted, err := catalog.Convert(*value, q.Unit, "volume.milliliter")
	if err != nil {
		return false
	}

	return converted.Rat().Cmp(big.NewRat(1800, 1)) >= 0
}

func (r stepReading) perItemAssembly(before, after string) bool {
	roles := &r.grammar.roles
	if r.surrounding.assembly && r.surrounding.repeatNext {
		return true
	}

	clause := before + " " + after
	wrapper := matchRegex(roles.perItemTarget, clause)
	center := matchRegex(roles.centerPlacement, clause) && !matchRegex(roles.flourWell, clause)
	closePiece := matchRegex(roles.closeWrapper, clause)
	repeated := r.surrounding.repeatNext || matchRegex(roles.repeatAction, clause)

	return (wrapper || center || matchRegex(roles.layer, clause)) && (closePiece || repeated || wrapper && center)
}

// Context without an explicit distribution target calls for review.
func (r stepReading) questionableUse(sentence, before, after, following string, group *measurementExpression, evidence measureEvidence) bool {
	d := r.grammar
	roles := &d.roles
	clause := before + " " + after
	unit := group.parts[0].quantity.Unit

	if matchRegex(roles.coating, after) && matchRegex(roles.surface, before) && matchRegex(roles.fat, clause) && !evidence.action {
		return true
	}

	if matchRegex(roles.brine, clause) && (matchRegex(roles.waterAny, clause) || matchRegex(roles.additiveStart, d.ingredientComplement(after))) {
		return true
	}

	if matchRegex(roles.perItemTarget, clause) && (r.surrounding.assembly || matchRegex(roles.fill, sentence) || spoonUnit(unit) && !evidence.action || matchRegex(roles.closeWrapper, sentence)) {
		return true
	}

	if matchRegex(roles.cycle, clause) && (spoonUnit(unit) || len(group.parts) > 1) {
		return true
	}

	return spoonUnit(unit) && r.questionableSpoon(sentence, before, after, following, group.parts[0], evidence)
}

func (r stepReading) questionableSpoon(sentence, before, after, following string, part byteSpan, evidence measureEvidence) bool {
	d := r.grammar
	roles := &d.roles

	clause := before + " " + after
	if matchRegex(roles.condition, before) && (matchRegex(roles.waterStart, d.ingredientComplement(after)) || part.determiner != "") {
		return true
	}

	if matchRegex(roles.servingGarnish, before) && part.determiner == "" && !evidence.action {
		return true
	}

	if matchRegex(roles.centerPlacement, clause) && !matchRegex(roles.flourWell, sentence) || matchRegex(roles.layer, sentence) && !evidence.action {
		return true
	}

	if part.determiner == "" && matchRegex(roles.fat, after) && (matchRegex(roles.heat, before) && matchRegex(roles.pan, before) && matchRegex(roles.instrument, before) ||
		matchRegex(roles.heat, after) && matchRegex(roles.pan, after)) {
		return true
	}

	next := takeFirstRunes(following, 160)
	if stop := strings.IndexAny(next, clauseStops); stop >= 0 {
		next = next[:stop]
	}

	return matchRegex(roles.fill, before) && (matchRegex(roles.closeWrapper, next) || matchRegex(roles.instrument, before) || !evidence.food && !evidence.action && evidence.ref == "") ||
		!evidence.action && evidence.ref == "" && matchRegex(roles.cycle, next)
}
