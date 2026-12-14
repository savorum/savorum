package ingredientparser

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
	"github.com/savorum/savorum/internal/units"
)

type dialect struct {
	locale           string
	nameFirst        bool
	unspaced         bool
	attachedMeasures bool

	connective      *regexp.Regexp
	approximate     *regexp.Regexp
	approximateTail *regexp.Regexp
	modifier        *regexp.Regexp
	modifierAfter   *regexp.Regexp
	inflectedAfter  *regexp.Regexp
	modifiers       []string
	articles        []string
	orWords         []string
	plusWords       []string
	rangeWords      []string
	between         []string
	fractionOf      []string

	numberWords     map[string]string
	wordedAmounts   *regexp.Regexp
	mixedFractions  map[string]recipe.Rational
	fractionPhrases []string
	opaque          []string
	prefixUnits     []string
	sizes           []string

	lines     lineGrammar
	steps     stepGrammar
	relations stepRelations
	roles     compiledStepRoles
}

type lineGrammar struct {
	amount         *regexp.Regexp
	mixedNumber    *regexp.Regexp
	prefixUnit     *regexp.Regexp
	prefixUnitTail *regexp.Regexp
	optional       *regexp.Regexp
	unmeasuredNote *regexp.Regexp
	unmeasuredRun  *regexp.Regexp

	impliedOne   []string
	multipliers  map[string]string
	bounds       []string
	minusWords   []string
	vague        []string
	vagueAfter   []string
	distributive []string

	parts        map[string]string
	descriptors  []string
	portionWords []string
	liquids      []string
	compounds    []string
	senses       []sense
}

type stepGrammar struct {
	partialNumber    *regexp.Regexp
	mixedFigure      *regexp.Regexp
	rangeJoin        *regexp.Regexp
	approximation    *regexp.Regexp
	hundreds         []string
	implicitMeasures []string
	implicitValues   map[string]recipe.Rational
	postposedOne     []string

	unitForms            map[string]string
	singularMeasures     []string
	instrumentalMeasures []string
	pairedUnits          []string
	containerWords       map[string]bool
	remainders           map[string]remainderWording

	foodNames       []ingredientCandidate
	ingredientCases map[string][]string
	shortNames      map[string][]string
	modifiers       []string
	batchActions    []string
	objectEndings   []string

	coordinatedComplement *regexp.Regexp
	nextPredicate         *regexp.Regexp
	postposedAction       *regexp.Regexp
	surfaceBefore         *regexp.Regexp
	surfaceAfter          *regexp.Regexp
	sharedPortion         *regexp.Regexp
	perServing            *regexp.Regexp
	perMeasure            *regexp.Regexp

	ratioBefore           *regexp.Regexp
	ratioAfter            *regexp.Regexp
	portionBefore         *regexp.Regexp
	portionAfter          *regexp.Regexp
	packageSize           *regexp.Regexp
	previousPairedMeasure *regexp.Regexp
	rateBefore            []string
	rateWords             []string
}

type sense struct {
	words []string
	unit  string
	name  *regexp.Regexp
}

type senseSpec struct {
	Words []string `json:"words"`
	Unit  string   `json:"unit"`
	Name  string   `json:"name"`
}

type remainderWording struct {
	Before []string `json:"before"`
	Units  []string `json:"units"`
	After  []string `json:"after,omitempty"`
}

type stepUnitForms struct {
	Aliases      []string `json:"aliases,omitempty"`
	One          []string `json:"one,omitempty"`
	Instrumental []string `json:"instrumental,omitempty"`
	Two          []string `json:"two,omitempty"`
	Half         []string `json:"half,omitempty"`
}

type dialectSpec struct {
	Locale           string `json:"locale"`
	NameFirst        bool   `json:"name_first,omitempty"`
	Unspaced         bool   `json:"unspaced,omitempty"`
	AttachedMeasures bool   `json:"attached_measures,omitempty"`

	Connective          string                     `json:"connective,omitempty"`
	Approximate         []string                   `json:"approximate,omitempty"`
	ApproximateAttached []string                   `json:"approximate_attached,omitempty"`
	Modifiers           []string                   `json:"modifiers,omitempty"`
	ModifiersAfter      []string                   `json:"modifiers_after,omitempty"`
	InflectedAfter      []string                   `json:"inflected_modifiers_after,omitempty"`
	Articles            []string                   `json:"articles,omitempty"`
	OrWords             []string                   `json:"or_words,omitempty"`
	PlusWords           []string                   `json:"plus_words,omitempty"`
	RangeWords          []string                   `json:"range_words,omitempty"`
	Between             []string                   `json:"between,omitempty"`
	FractionOf          []string                   `json:"fraction_of,omitempty"`
	NumberWords         map[string]string          `json:"number_words,omitempty"`
	MixedJoiner         string                     `json:"mixed_joiner,omitempty"`
	MixedFractions      map[string]recipe.Rational `json:"mixed_fractions,omitempty"`
	Opaque              []string                   `json:"opaque,omitempty"`
	PrefixUnits         []string                   `json:"prefix_units,omitempty"`
	Sizes               []string                   `json:"sizes,omitempty"`

	Optional        []string          `json:"optional,omitempty"`
	UnmeasuredNotes []string          `json:"unmeasured_notes,omitempty"`
	ImpliedOne      []string          `json:"implied_one,omitempty"`
	Multipliers     map[string]string `json:"multipliers,omitempty"`
	Bounds          []string          `json:"bounds,omitempty"`
	MinusWords      []string          `json:"minus_words,omitempty"`
	Vague           []string          `json:"vague,omitempty"`
	VagueAfter      []string          `json:"vague_after,omitempty"`
	Distributive    []string          `json:"distributive,omitempty"`
	Parts           map[string]string `json:"parts,omitempty"`
	Descriptors     []string          `json:"descriptors,omitempty"`
	PortionWords    []string          `json:"portion_words,omitempty"`
	Liquids         []string          `json:"liquids,omitempty"`
	Compounds       []string          `json:"compounds,omitempty"`
	Senses          []senseSpec       `json:"senses,omitempty"`

	StepMixedJoiner  string                   `json:"step_mixed_joiner,omitempty"`
	StepHundreds     []string                 `json:"step_hundreds,omitempty"`
	NumberParts      []string                 `json:"number_parts,omitempty"`
	NumberLinks      []string                 `json:"number_links,omitempty"`
	StepUnitForms    map[string]stepUnitForms `json:"step_unit_forms,omitempty"`
	SingularMeasures []string                 `json:"singular_measures"`
	PostposedOne     []string                 `json:"postposed_one,omitempty"`
	UnitDeterminers  []string                 `json:"unit_determiners,omitempty"`
	PairedUnits      []string                 `json:"paired_units,omitempty"`
	Remainders       []remainderWording       `json:"remainders,omitempty"`
	FoodNames        []string                 `json:"food_names,omitempty"`
	IngredientCases  map[string][]string      `json:"ingredient_cases,omitempty"`
	ShortNames       map[string][]string      `json:"short_names,omitempty"`
	StepModifiers    []string                 `json:"step_modifiers,omitempty"`
	BatchActions     []string                 `json:"batch_actions,omitempty"`
	RatioBefore      []string                 `json:"ratio_before,omitempty"`
	RatioAfter       []string                 `json:"ratio_after,omitempty"`
	PortionMarkers   []string                 `json:"portion_markers,omitempty"`
	PortionPrefixes  []string                 `json:"portion_prefixes,omitempty"`
	RateBefore       []string                 `json:"rate_before,omitempty"`
	RateWords        []string                 `json:"rate_words,omitempty"`

	Relations stepRelations `json:"step_relations"`
	Roles     stepRolesSpec `json:"step_roles,omitzero"`
}

var (
	dialects   = map[string]*dialect{}
	dialectsMu sync.Mutex
)

func dialectFor(locale string) *dialect {
	base := cmp.Or(grammarLanguage(locale), "en")

	dialectsMu.Lock()
	defer dialectsMu.Unlock()

	if built, found := dialects[base]; found {
		return built
	}

	spec, known := dialectSpecs[base]
	if !known {
		base, spec = "en", dialectSpecs["en"]
	}

	built := compileDialect(spec)
	dialects[base] = built

	return built
}

func alternation(words []string) string {
	sorted := append([]string(nil), words...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })

	quoted := make([]string, len(sorted))
	for index, word := range sorted {
		quoted[index] = regexp.QuoteMeta(word)
	}

	return strings.Join(quoted, "|")
}

func (d *dialect) addStepUnits(unit string, forms []string, value recipe.Rational) {
	for _, form := range forms {
		if form != unit {
			d.steps.unitForms[form] = unit
		}

		if value != "" {
			d.steps.implicitValues[form] = value
		}
	}
}

func compileDialect(spec dialectSpec) *dialect {
	built := &dialect{
		locale:           spec.Locale,
		nameFirst:        spec.NameFirst,
		unspaced:         spec.Unspaced,
		attachedMeasures: spec.Unspaced || spec.AttachedMeasures,

		modifiers:       lowerAll(spec.Modifiers),
		articles:        lowerAll(spec.Articles),
		orWords:         lowerAll(spec.OrWords),
		plusWords:       append([]string{"plus"}, lowerAll(spec.PlusWords)...),
		between:         lowerAll(spec.Between),
		fractionOf:      lowerAll(spec.FractionOf),
		numberWords:     spec.NumberWords,
		mixedFractions:  spec.MixedFractions,
		fractionPhrases: slices.Sorted(maps.Keys(spec.MixedFractions)),
		opaque:          lowerAll(spec.Opaque),
		sizes:           lowerAll(spec.Sizes),

		lines: lineGrammar{
			impliedOne:   lowerAll(spec.ImpliedOne),
			multipliers:  spec.Multipliers,
			bounds:       lowerAll(spec.Bounds),
			minusWords:   lowerAll(spec.MinusWords),
			vague:        lowerAll(spec.Vague),
			vagueAfter:   lowerAll(spec.VagueAfter),
			distributive: lowerAll(spec.Distributive),
			parts:        spec.Parts,
			descriptors:  lowerAll(spec.Descriptors),
			portionWords: lowerAll(spec.PortionWords),
			liquids:      lowerAll(spec.Liquids),
			compounds:    lowerAll(spec.Compounds),
		},

		steps: stepGrammar{
			hundreds:         spec.StepHundreds,
			implicitValues:   make(map[string]recipe.Rational),
			postposedOne:     lowerAll(spec.PostposedOne),
			unitForms:        make(map[string]string),
			singularMeasures: lowerAll(spec.SingularMeasures),
			pairedUnits:      lowerAll(spec.PairedUnits),
			containerWords:   packageContainers[spec.Locale],
			remainders:       make(map[string]remainderWording),
			ingredientCases:  compileIngredientCases(spec.IngredientCases),
			shortNames:       spec.ShortNames,
			modifiers:        lowerAll(spec.StepModifiers),
			batchActions:     lowerAll(spec.BatchActions),
			rateBefore:       slices.Concat(lowerAll(spec.RateBefore), lowerAll(spec.RateWords)),
			rateWords:        lowerAll(spec.RateWords),
		},

		relations: spec.Relations,
	}

	for unit, forms := range spec.StepUnitForms {
		built.addStepUnits(unit, forms.Aliases, "")
		built.addStepUnits(unit, forms.One, "1")
		built.addStepUnits(unit, forms.Instrumental, "1")
		built.steps.instrumentalMeasures = append(built.steps.instrumentalMeasures, forms.Instrumental...)
		built.addStepUnits(unit, forms.Two, "2")
		built.addStepUnits(unit, forms.Half, "1/2")
	}

	built.steps.implicitMeasures = slices.Sorted(maps.Keys(built.steps.implicitValues))
	slices.Reverse(built.steps.implicitMeasures)
	built.steps.foodNames = built.compileFoodNames(spec.FoodNames)

	for _, rule := range spec.Remainders {
		for _, form := range rule.Before {
			built.steps.remainders[form] = rule
		}

		spec.UnitDeterminers = append(spec.UnitDeterminers, rule.Before...)
	}

	built.wordedAmounts = compileWordedAmount(spec)
	built.compilePortions(spec)
	built.compileRoles(spec)

	spec.StepMixedJoiner = cmp.Or(spec.StepMixedJoiner, spec.MixedJoiner)
	if spec.StepMixedJoiner != "" {
		joiner := regexp.QuoteMeta(spec.StepMixedJoiner)
		switch {
		case built.attachedMeasures:
			joiner = `\s*` + joiner + `\s*`
		case spec.Relations.AttachedAnd:
			joiner = `\s+` + joiner + `[-־]?\s*`
		default:
			joiner = `\s+` + joiner + `\s+`
		}

		built.steps.mixedFigure = regexp.MustCompile(`(?i)^` + joiner + `(` + stepSingleNumber + `)`)
	}

	sort.Slice(built.fractionPhrases, func(i, j int) bool { return len(built.fractionPhrases[i]) > len(built.fractionPhrases[j]) })

	if len(spec.UnmeasuredNotes) > 0 {
		built.lines.unmeasuredNote = regexp.MustCompile(`(?i)^(?:` + alternation(spec.UnmeasuredNotes) + `)` + wordEnd)
		built.lines.unmeasuredRun = regexp.MustCompile(`(?i)^(?:` + alternation(spec.UnmeasuredNotes) + `)(?:\s+(?:` + alternation(spec.UnmeasuredNotes) + `))*$`)
	}

	for _, contextual := range spec.Senses {
		built.lines.senses = append(built.lines.senses, sense{
			words: lowerAll(contextual.Words), unit: contextual.Unit,
			name: regexp.MustCompile(`(?i)^(?:` + contextual.Name + `)`),
		})
	}

	approximate := `~\s+`
	if len(spec.Approximate) > 0 {
		approximate = `(?:` + alternation(spec.Approximate) + `|~)\s+`
	}

	if len(spec.ApproximateAttached) > 0 {
		approximate = `(?:` + alternation(spec.ApproximateAttached) + `)\s*|` + approximate
		built.approximateTail = regexp.MustCompile(`(?i)\s*(?:` + alternation(spec.ApproximateAttached) + `)\s*$`)
	}

	built.approximate = regexp.MustCompile(`(?i)^(?:` + approximate + `)`)

	boundary := `(?:^|[^\pL\pM])`
	if built.attachedMeasures {
		boundary = ""
	}

	for _, word := range spec.Approximate {
		if strings.HasSuffix(word, ".") {
			approximate += "|" + regexp.QuoteMeta(word)
		}
	}

	built.steps.approximation = regexp.MustCompile(`(?i)(?:` + boundary + `(?:` + approximate + `)|[~≈]\s*)$`)

	if spec.MixedJoiner != "" {
		built.lines.mixedNumber = regexp.MustCompile(`(?i)(\pN)\s*` + regexp.QuoteMeta(spec.MixedJoiner) + `\s*(\pN+/\pN+)`)
	}

	if len(spec.Modifiers) > 0 {
		built.modifier = regexp.MustCompile(`(?i)^(` + alternation(spec.Modifiers) + `)\s+`)
	}

	if len(spec.InflectedAfter) > 0 {
		built.inflectedAfter = regexp.MustCompile(`(?i)^(` + alternation(spec.InflectedAfter) + `)` + wordEnd)
	}

	if after := slices.Concat(spec.ModifiersAfter, spec.InflectedAfter); len(after) > 0 {
		built.modifierAfter = regexp.MustCompile(`(?i)^(` + alternation(after) + `)` + wordEnd)
	}

	if spec.Connective != "" {
		built.connective = regexp.MustCompile(`(?i)^(?:` + spec.Connective + `)`)
	}

	optional := "optional"
	if len(spec.Optional) > 0 {
		optional = alternation(append([]string{"optional"}, spec.Optional...))
	}

	built.lines.optional = regexp.MustCompile(`(?i)^\s*(?:` + optional + `)\s*[:\-–—]\s*` +
		`|\s*[\(\[（［]\s*(?:` + optional + `)\s*[\)\]）］]` +
		`|\s*[,;，、；\-–—]\s*(?:` + optional + `)\s*$` +
		`|\s+(?:` + optional + `)\s*$`)

	built.rangeWords = slices.Clone(spec.RangeWords)
	if spec.Locale == "en" {
		built.rangeWords = append(built.rangeWords, "to")
	}

	built.steps.partialNumber = built.compilePartialNumber(spec)
	space := `[\s\p{Zs}]`

	join := space + `*[-–—~〜～]` + space + `*`
	if len(built.rangeWords) > 0 {
		gap := space + "+"
		if built.attachedMeasures {
			gap = space + "*"
		}

		join += "|" + gap + "(?:" + alternation(built.rangeWords) + ")" + gap
	}

	built.steps.rangeJoin = regexp.MustCompile(`(?i)^(?:` + join + `)`)

	separators := `\s*(?:-|–|—|〜|～|~|to)\s*`
	if len(spec.RangeWords) > 0 {
		separators += `|\s+(?:` + alternation(spec.RangeWords) + `)\s+`
	}

	built.lines.amount = regexp.MustCompile(`^(` + amountPattern + `)(?:(?:` + separators + `)(` + amountPattern + `))?(?:\s+|$)(.*)$`)

	if len(spec.PrefixUnits) > 0 {
		built.prefixUnits = append([]string(nil), spec.PrefixUnits...)
		sort.Slice(built.prefixUnits, func(i, j int) bool { return len(built.prefixUnits[i]) > len(built.prefixUnits[j]) })

		units := alternation(spec.PrefixUnits)
		amounts := `(?:` + amountPattern + `)(?:(?:` + separators + `)(?:` + amountPattern + `))?`
		built.lines.prefixUnit = regexp.MustCompile(`^(` + units + `)\s*(` + amounts + `)(?:\s+(.*))?$`)
		built.lines.prefixUnitTail = regexp.MustCompile(`^(.*?)\s*(` + units + `)\s*(` + amounts + `)$`)
	}

	return built
}

func lowerAll(values []string) []string {
	lowered := make([]string, len(values))
	for index, value := range values {
		lowered[index] = strings.ToLower(value)
	}

	return lowered
}

// cutWord removes a leading word and the space after it, ignoring case.
func cutWord(value, word string) (string, bool) {
	if len(value) <= len(word) || value[len(word)] != ' ' || !strings.EqualFold(value[:len(word)], word) {
		return "", false
	}

	return strings.TrimSpace(value[len(word)+1:]), true
}

func (d *dialect) cutOr(value string) (string, bool) {
	for _, word := range d.orWords {
		if rest, ok := cutWord(value, word); ok {
			return rest, true
		}
	}

	return "", false
}

func (d *dialect) cutPlus(value string) (string, bool) {
	for _, word := range d.plusWords {
		if rest, ok := cutWord(value, word); ok {
			return rest, true
		}
	}

	return "", false
}

func (d *dialect) isOpaqueMeasure(value string) bool {
	lowered := strings.ToLower(strings.TrimSpace(value))

	for _, word := range d.opaque {
		rest, found := strings.CutPrefix(lowered, word)
		if !found {
			continue
		}

		runes := []rune(rest)
		if len(runes) == 0 || !unicode.IsLetter(runes[0]) || isUnspacedScript([]rune(word)[len([]rune(word))-1]) {
			return true
		}
	}

	return false
}

func (d *dialect) describesOpaqueMeasure(line string) bool {
	lowered := strings.ToLower(line)

	for _, word := range d.opaque {
		if utf8.RuneCountInString(word) > 1 && strings.Contains(lowered, word) {
			return true
		}
	}

	return false
}

// isUnspacedScript reports a script written without spaces between words.
func isUnspacedScript(character rune) bool {
	return unicode.In(character, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai)
}

var asciiForms = strings.NewReplacer(
	"٫", ".", "٬", "", "،", ",", "／", "/", "．", ".", "，", ",", "－", "-", "＋", "+", "～", "〜",
	"、", ",", "（", "(", "）", ")",
)

func asciiDigits(value string) string {
	return strings.Map(recipetext.ASCIIDigit, asciiForms.Replace(value))
}

var (
	digitThenLetter = regexp.MustCompile(`(\d)(\p{L})`)
	letterThenDigit = regexp.MustCompile(`(\p{L})(\d)`)
)

// Reorder quantities as amount, unit, then ingredient; report any removed approximation marker.
func (d *dialect) reorder(line string, read reading) (string, bool) {
	if !d.nameFirst && len(d.lines.impliedOne) != 0 && !d.lines.amount.MatchString(line) {
		if first, rest, found := strings.Cut(line, " "); found && strings.TrimSpace(rest) != "" && d.impliesOne(first) {
			return "1 " + line, false
		}
	}

	if !d.lines.amount.MatchString(line) {
		if rewritten, approximate, found := d.reorderSeparated(line, read); found {
			return rewritten, approximate
		}

		if leadingMeasure(line, read) {
			if match := trailingBareAmount.FindStringSubmatch(line); match != nil {
				return match[2] + " " + match[1], false
			}

			return "1 " + line, false
		}
	}

	if d.lines.prefixUnit != nil {
		if match := d.lines.prefixUnit.FindStringSubmatch(line); match != nil && strings.TrimSpace(match[3]) != "" {
			return match[2] + " " + match[1] + " " + strings.TrimSpace(match[3]), false
		}
	}

	if d.lines.amount.MatchString(line) {
		return line, false
	}

	body, note := splitTrailingNote(line)

	rewritten, approximate, found := d.reorderBody(body, read)
	if !found {
		// Retry the full line when the comma separates the ingredient from its quantity.
		if rewritten, approximate, found = d.reorderBody(line, read); found && note != "" {
			return rewritten, approximate
		}

		return line, false
	}

	if note != "" {
		rewritten += ", " + note
	}

	return rewritten, approximate
}

var trailingParenthesis = regexp.MustCompile(`^(.*?)\s*\(([^()]*)\)$`)

func splitTrailingNote(line string) (string, string) {
	body, note := splitNote(line)

	if match := trailingParenthesis.FindStringSubmatch(body); match != nil && strings.TrimSpace(match[1]) != "" {
		body = strings.TrimSpace(match[1])
		note = strings.TrimSpace(strings.Join([]string{match[2], note}, ", "))
		note = strings.Trim(note, ", ")
	}

	return body, note
}

// reorderBody moves the quantity at the end of a line to its front.
func (d *dialect) reorderBody(line string, read reading) (string, bool, bool) {
	if d.lines.prefixUnitTail != nil {
		if match := d.lines.prefixUnitTail.FindStringSubmatch(line); match != nil {
			if head, approximate := d.splitApproximate(trimLeader(match[1])); head != "" {
				return match[3] + " " + match[2] + " " + head, approximate, true
			}
		}
	}

	spaced := letterThenDigit.ReplaceAllString(digitThenLetter.ReplaceAllString(line, "$1 $2"), "$1 $2")
	tokens := strings.Fields(spaced)

	probe := read
	probe.walk = nil
	probe.discovering = false

	for take := 1; take <= 3 && take < len(tokens); take++ {
		tail := strings.Join(tokens[len(tokens)-take:], " ")

		// Keep mixed-number components together when splitting the quantity.
		head, approximate := d.splitApproximate(trimLeader(strings.Join(tokens[:len(tokens)-take], " ")))
		if head == "" || beginsAmount(tokens[len(tokens)-take-1]) {
			continue
		}

		rewritten := tail + " " + head
		if d.impliesOne(tail) {
			rewritten = "1 " + rewritten
		}

		if !d.lines.amount.MatchString(rewritten) {
			continue
		}

		// Reject splits that leave quantity text in the ingredient name.
		parsed := parseStatedAs(rewritten, "probe", rewritten, probe)
		if parsed.Quantity != nil && parsed.Name != head && strings.HasSuffix(parsed.Name, head) {
			continue
		}

		// Require a unit to avoid reordering names such as "Vitamin B 12".
		if !d.nameFirst && !d.endsInUnit(tail, read) {
			continue
		}

		if parsed.Quantity != nil || parsed.Normalization != nil && parsed.Normalization.Method == recipe.NormalizationUnresolved {
			return rewritten, approximate, true
		}
	}

	return line, false, false
}

var trailingBareAmount = regexp.MustCompile(`^(.*\S)\s+(\pN+(?:[.,/]\pN+)?)$`)

var separator = regexp.MustCompile(`\s+[-–—]+\s*|\s*[-–—]+\s+|\s*[:：]\s*|\s*(?:[・‥…]{2,}|…|\.{3,})\s*`)

func (d *dialect) reorderSeparated(line string, read reading) (string, bool, bool) {
	at := separator.FindStringIndex(line)
	if at == nil {
		return "", false, false
	}

	head := strings.TrimSpace(line[:at[0]])

	tail, approximate := d.takeApproximate(strings.TrimSpace(line[at[1]:]))
	if head == "" || strings.ContainsAny(head, "0123456789") || !beginsAmount(tail) {
		return "", false, false
	}

	probe := read
	probe.walk, probe.discovering = nil, false

	rewritten := normalizeAmounts(tail, read.locale) + " " + head
	parsed := parseStatedAs(rewritten, "probe", rewritten, probe)

	if parsed.Quantity == nil || parsed.Name == "" || !strings.Contains(head, parsed.Name) {
		return "", false, false
	}

	return rewritten, approximate, true
}

func leadingMeasure(line string, read reading) bool {
	for _, split := range unitSplits(line, read) {
		// Require a word boundary to avoid interpreting prefixes of ingredient names as units.
		if next, _ := utf8.DecodeRuneInString(line[len(split.form):]); !unicode.IsSpace(next) {
			continue
		}

		descriptor, found := catalog.DescribeAlias(split.form)
		if !found || beginsAmount(split.rest) {
			continue
		}

		if _, resolution := catalog.ResolveOccurrence(units.Occurrence{Form: descriptor.AuthoredForm}, read.locale, units.Decisions{}); resolution == units.AliasUnknown {
			continue
		}

		for _, id := range descriptor.CandidateUnitIDs {
			if !impliesOneMeasure(id) {
				return false
			}
		}

		return true
	}

	return false
}

func impliesOneMeasure(id string) bool {
	switch id {
	case "count.pinch", "count.handful", "count.dash", "count.drop", "count.splash", "count.bunch", "count.sprig":
		return true
	}

	return strings.HasPrefix(id, "volume.")
}

func (d *dialect) endsInUnit(tail string, read reading) bool {
	match := d.lines.amount.FindStringSubmatch(tail)
	if match == nil {
		return false
	}

	descriptor, found := catalog.DescribeAlias(strings.TrimSpace(match[len(match)-1]))
	if !found {
		return false
	}

	_, resolution := catalog.ResolveOccurrence(units.Occurrence{Form: descriptor.AuthoredForm}, read.locale, units.Decisions{})

	return resolution != units.AliasUnknown
}

func trimLeader(name string) string {
	return strings.TrimRightFunc(name, func(character rune) bool {
		return unicode.IsSpace(character) || strings.ContainsRune("…‥・.．:：-–—,，、", character)
	})
}

func (d *dialect) namesCompound(value string) bool {
	lowered := strings.ToLower(strings.TrimSpace(value))

	for _, name := range d.lines.compounds {
		if rest, found := strings.CutPrefix(lowered, name); found && (rest == "" || rest[0] == ' ' || rest[0] == ',') {
			return true
		}
	}

	return false
}

func (d *dialect) senseOf(value string) (string, string, bool) {
	for _, contextual := range d.lines.senses {
		for _, word := range contextual.words {
			if len(value) < len(word) || !strings.EqualFold(value[:len(word)], word) {
				continue
			}

			after := value[len(word):]

			last, _ := utf8.DecodeLastRuneInString(word)
			if after != "" && !isUnspacedScript(last) && after[0] != ' ' {
				continue
			}

			name := strings.TrimSpace(after)
			if d.connective != nil {
				name = strings.TrimSpace(d.connective.ReplaceAllString(name, ""))
			}

			if contextual.name.MatchString(name) {
				return contextual.unit, strings.TrimSpace(after), true
			}
		}
	}

	return "", "", false
}

func (d *dialect) takeApproximate(value string) (string, bool) {
	prefix := d.approximate.FindString(value)
	if prefix == "" {
		return value, false
	}

	return strings.TrimSpace(strings.TrimPrefix(value, prefix)), true
}

// RE2's \b is ASCII-only; use Unicode word boundaries.
const wordEnd = `(?:$|[^\pL\pN])`

func (d *dialect) takeModifierAfter(value string) (string, string) {
	if d.modifierAfter == nil {
		return "", value
	}

	match := d.modifierAfter.FindStringSubmatch(value)
	if match == nil {
		return "", value
	}

	return match[1], strings.TrimLeft(strings.TrimSpace(value[len(match[1]):]), ", ")
}

func (d *dialect) takeModifier(value string) (string, string) {
	if d.modifier == nil {
		return "", value
	}

	match := d.modifier.FindStringSubmatch(value)
	if match == nil {
		return "", value
	}

	return match[1], strings.TrimSpace(value[len(match[0]):])
}

func compileWordedAmount(spec dialectSpec) *regexp.Regexp {
	determiners, articles := alternation(spec.UnitDeterminers), alternation(spec.Articles)
	numbers := alternation(slices.Collect(maps.Keys(spec.NumberWords)))

	var forms []string

	if len(spec.StepHundreds) > 0 {
		forms = append(forms, `(?P<hundreds>`+alternation(spec.StepHundreds)+`)`)
	}

	if determiners != "" {
		forms = append(forms, `(?P<determiner>`+determiners+`)`)
	}

	if numbers != "" {
		article := ""
		if articles != "" {
			article = `(?:[\s\p{Zs}]+(?:` + articles + `))?`
		}

		forms = append(forms, `(?P<number>`+numbers+`)`+article)
	}

	if articles != "" {
		if numbers != "" {
			forms = append(forms, `(?:`+articles+`)[\s\p{Zs}]+(?P<article_number>`+numbers+`)`)
		}

		forms = append(forms, `(?:`+articles+`)`)
	}

	if len(forms) == 0 {
		return nil
	}

	boundary := `(?:$|[\s\p{Zs}–—~〜～-])`
	if spec.Unspaced || spec.AttachedMeasures {
		boundary = ""
	}

	return regexp.MustCompile(`(?i)^(` + strings.Join(forms, "|") + `)` + boundary)
}

type wordedAmount struct {
	value  string
	length int
	// The determiner stays in the text, so the unit alone is the amount.
	determined bool
}

func (d *dialect) leadingWordedAmount(text string) (wordedAmount, bool) {
	if d.wordedAmounts == nil {
		return wordedAmount{}, false
	}

	match := d.wordedAmounts.FindStringSubmatch(text)
	if match == nil {
		return wordedAmount{}, false
	}

	group := func(name string) string {
		if index := d.wordedAmounts.SubexpIndex(name); index >= 0 {
			return match[index]
		}

		return ""
	}

	value := "1"
	if hundreds := group("hundreds"); hundreds != "" {
		value = strconv.Itoa(100 * (1 + slices.Index(d.steps.hundreds, strings.ToLower(hundreds))))
	} else if number := cmp.Or(group("number"), group("article_number")); number != "" {
		value = d.numberWords[strings.ToLower(number)]
	}

	return wordedAmount{value: value, length: len(match[1]), determined: group("determiner") != ""}, true
}

func (d *dialect) mixedAmount(amount recipe.Amount, text string) (recipe.Amount, int) {
	trimmed := strings.TrimLeftFunc(text, unicode.IsSpace)

	if !isWholeCount(amount) || len(d.fractionPhrases) == 0 {
		return amount, 0
	}

	phrase, _, found := cutAnyWord(trimmed, d.fractionPhrases)
	if !found && d.attachedMeasures {
		for _, form := range d.fractionPhrases {
			if strings.HasPrefix(trimmed, form) {
				phrase, found = form, true
				break
			}
		}
	}

	if !found {
		return amount, 0
	}

	return addStepFraction(amount, d.mixedFractions[strings.ToLower(phrase)], len(text)-len(trimmed)+len(phrase))
}

func addStepFraction(amount recipe.Amount, part recipe.Rational, length int) (recipe.Amount, int) {
	whole, err := amount.Value.Rat()
	if err != nil {
		return amount, 0
	}

	fraction, err := part.Rat()
	if err != nil {
		return amount, 0
	}

	value, err := recipe.ParseRational(whole.Add(whole, fraction).RatString())
	if err != nil {
		return amount, 0
	}

	amount.Value = &value

	return amount, length
}

func (d *dialect) withFractionAfter(amount recipe.Amount, text string) (recipe.Amount, string) {
	mixed, length := d.mixedAmount(amount, text)
	if length == 0 {
		return amount, text
	}

	return mixed, strings.TrimLeft(text[length:], " ,")
}

func (d *dialect) splitHyphenatedNumber(line string, read reading) string {
	if d.wordedAmounts == nil {
		return line
	}

	word, found := d.leadingWordedAmount(line)
	if !found || !strings.HasPrefix(line[word.length:], "-") {
		return line
	}

	probe := read
	probe.walk, probe.discovering = nil, false

	if _, _, resolution := leadingUnitAs(line[word.length+1:], probe); resolution != units.AliasResolved {
		return line
	}

	return line[:word.length] + " " + line[word.length+1:]
}

func (d *dialect) spellNumber(line string, read reading) string {
	line = d.splitHyphenatedNumber(line, read)

	first, rest, found := strings.Cut(line, " ")
	if !found {
		return line
	}

	lowered := strings.ToLower(first)

	if word, after, cut := strings.Cut(rest, " "); cut && slices.Contains(d.articles, lowered) {
		if value, known := d.numberWords[strings.ToLower(word)]; known {
			return value + " " + after
		}
	}

	if value, known := d.numberWords[lowered]; known {
		if article, after, cut := strings.Cut(rest, " "); cut && slices.Contains(d.articles, strings.ToLower(article)) {
			rest = after
		}

		return value + " " + rest
	}

	if slices.Contains(d.articles, lowered) && d.measureFollows(rest, read) {
		if moved, found := d.moveModifier(rest); found {
			return moved
		}

		return "1 " + rest
	}

	if moved, found := d.moveModifier(line); found {
		return moved
	}

	return line
}

func (d *dialect) moveModifier(line string) (string, bool) {
	word, rest, found := cutAnyWord(line, d.modifiers)
	if !found || !beginsAmount(rest) {
		return line, false
	}

	match := d.lines.amount.FindStringSubmatch(rest)
	if len(match) != 4 || match[3] == "" {
		return line, false
	}

	amount := strings.TrimSpace(rest[:len(rest)-len(match[3])])

	return amount + " " + word + " " + strings.TrimSpace(match[3]), true
}

func (d *dialect) splitUnmeasured(line string) (string, string) {
	if d.lines.unmeasuredNote == nil {
		return line, ""
	}

	if name, note := splitNote(line); name != "" && note != "" && d.lines.unmeasuredNote.MatchString(note) {
		return name, note
	}

	for index, character := range line {
		if index == 0 || !unicode.IsSpace(character) {
			continue
		}

		if note := strings.TrimSpace(line[index:]); d.lines.unmeasuredNote.MatchString(note) &&
			(d.lines.unmeasuredNote.FindString(note) == note || d.lines.unmeasuredRun.MatchString(note)) {
			return strings.TrimSpace(line[:index]), note
		}
	}

	return line, ""
}

func (d *dialect) impliesOne(word string) bool {
	return slices.Contains(d.lines.impliedOne, strings.ToLower(word))
}

func (d *dialect) splitApproximate(head string) (string, bool) {
	if d.approximateTail != nil && d.approximateTail.MatchString(head) {
		return strings.TrimSpace(d.approximateTail.ReplaceAllString(head, "")), true
	}

	return strings.TrimSpace(head), false
}

//go:embed dialects/*.json
var dialectFiles embed.FS

var (
	dialectSpecs                     = readDialects()
	dialectLanguages, dialectMatcher = dialectTags()
)

func grammarLanguage(locale string) string {
	tag := language.Make(strings.TrimSpace(locale))
	if base, _ := tag.Base(); base.String() != "und" {
		if _, known := dialectSpecs[base.String()]; known {
			return base.String()
		}
	}

	// An English fallback match does not establish the source language.
	if _, index, confidence := dialectMatcher.Match(tag); index > 0 && confidence >= language.High {
		return dialectLanguages[index]
	}

	return ""
}

func dialectTags() ([]string, language.Matcher) {
	languages := slices.Sorted(maps.Keys(dialectSpecs))
	languages = append([]string{"en"}, slices.DeleteFunc(languages, func(code string) bool { return code == "en" })...)

	tags := make([]language.Tag, len(languages))
	for index, code := range languages {
		tags[index] = language.Make(code)
	}

	return languages, language.NewMatcher(tags)
}

func readDialects() map[string]dialectSpec {
	entries, err := fs.ReadDir(dialectFiles, "dialects")
	if err != nil {
		panic(err)
	}

	byLocale := make(map[string]dialectSpec, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name()) != ".json" {
			continue
		}

		data, readErr := dialectFiles.ReadFile(path.Join("dialects", entry.Name()))
		if readErr != nil {
			panic(readErr)
		}

		var spec dialectSpec

		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()

		if decodeErr := decoder.Decode(&spec); decodeErr != nil {
			panic(fmt.Errorf("decode %s: %w", entry.Name(), decodeErr))
		}

		wantName := spec.Locale + ".json"
		if spec.Locale == "" || entry.Name() != wantName {
			panic(fmt.Errorf("dialect file %s declares locale %q", entry.Name(), spec.Locale))
		}

		byLocale[spec.Locale] = spec
	}

	return byLocale
}

// Unit names and number words provide candidate languages before grammar scoring.
// Compact scripts have no word boundaries, so each script character is a cue.
var (
	languageCue  = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}\p{Thai}]|[\pL\pM]+`)
	languageCues = sync.OnceValue(func() map[string][]string {
		index := map[string][]string{}
		add := func(locale, phrase string) {
			for _, word := range languageCue.FindAllString(strings.ToLower(phrase), -1) {
				if !slices.Contains(index[word], locale) {
					index[word] = append(index[word], locale)
				}
			}
		}

		for _, aliases := range catalog.AliasSets() {
			base, _, _ := strings.Cut(aliases.Language, "-")
			for _, form := range aliases.Forms {
				add(base, form)
			}
		}

		for locale, spec := range dialectSpecs {
			for _, sense := range spec.Senses {
				for _, word := range sense.Words {
					add(locale, word)
				}
			}

			for word := range spec.NumberWords {
				add(locale, word)
			}

			for _, words := range [][]string{spec.Approximate, spec.Modifiers, spec.Articles, spec.RangeWords, spec.ImpliedOne, spec.PrefixUnits} {
				for _, word := range words {
					add(locale, word)
				}
			}
		}
		// Shared English spellings alone cannot identify another language.
		for word, locales := range index {
			if slices.Contains(locales, AliasLanguage) {
				delete(index, word)
			}
		}

		return index
	})
)

// ReadingLanguage infers the ingredient language when the declaration is English or absent.
func ReadingLanguage(lines []string, stated string) string {
	if base, _ := language.Make(stated).Base(); stated != "" && base.String() != AliasLanguage {
		return stated
	}

	if len(lines) < 3 {
		return stated
	}

	candidates := map[string]bool{}
	cues := languageCues()

	for _, line := range lines {
		for _, word := range languageCue.FindAllString(strings.ToLower(norm.NFC.String(line)), -1) {
			for _, locale := range cues[word] {
				candidates[locale] = true
			}
		}
	}

	if len(candidates) == 0 {
		return stated
	}

	statedScore := measuredLines(lines, cmp.Or(stated, AliasLanguage))
	if 2*statedScore > len(lines) {
		return stated
	}

	best, bestScore := stated, statedScore

	for _, candidate := range dialectLanguages {
		if !candidates[candidate] {
			continue
		}

		if score := measuredLines(lines, candidate); score > bestScore {
			best, bestScore = candidate, score
		}
	}

	if bestScore >= 3 && bestScore >= 2*statedScore && best != stated {
		return best
	}

	return stated
}

func measuredLines(lines []string, locale string) int {
	count := 0

	for _, line := range lines {
		parsed := ParseDetailed(line, "probe", locale)
		quantity := parsed.Ingredient.Quantity

		known := slices.ContainsFunc(parsed.Ambiguities, func(ambiguity Ambiguity) bool { return len(ambiguity.CandidateUnitIDs) > 1 })
		if known || quantity != nil && quantity.Kind == recipe.QuantitySimple && quantity.Unit != "" && quantity.Unit != "count.item" {
			count++
		}
	}

	return count
}
