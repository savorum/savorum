package ingredientparser

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/recipetext"
)

const stepFractionRunes = "¼½¾⅐⅑⅒⅓⅔⅕⅖⅗⅘⅙⅚⅛⅜⅝⅞"

const stepSingleNumber = `(?:\p{Nd}+(?:\s+|-)\p{Nd}+\s*/\s*\p{Nd}+|\p{Nd}+\s*[` + stepFractionRunes + `]|\p{Nd}+\s*/\s*\p{Nd}+|[` + stepFractionRunes + `]|\p{Nd}{1,3}(?:٬\p{Nd}{3})+(?:[.,٫]\p{Nd}+)?|\p{Nd}+(?:[.,٫]\p{Nd}+)?)`

const listItemName = `[\pL\pM][\pL\pM ’'–-]*`

var (
	stepFigure       = regexp.MustCompile(`^` + stepSingleNumber)
	previousListItem = regexp.MustCompile(`\pN\s+(` + listItemName + `)$`)
	nextListItem     = regexp.MustCompile(`^\s+(` + listItemName + `)\pN`)
	listItemGap      = regexp.MustCompile(`^\s+` + listItemName + `$`)
	stepProduct      = regexp.MustCompile(`^\s*(?:[(（]\s*)?[×xX*＊÷]\s*\pN`)
	prefixAddition   = regexp.MustCompile(`^\s*[+＋]\s*(` + stepSingleNumber + `)`)
)

type stepNumber struct {
	value              recipe.Rational
	end                int
	worded, determined bool
	valueEnd           int
}

const hanNumerals = "一二两兩三四五六七八九十百千萬万億亿零〇"

const hanNumberChars = `[` + hanNumerals + `半几幾数數点點分之又]+`

var hanNumberRun = regexp.MustCompile(`^` + hanNumberChars + `(?:の` + hanNumberChars + `)?`)

var hanDigits = map[string]int{"一": 1, "二": 2, "两": 2, "兩": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9}

func hanInteger(text string) int {
	tens, ones, compound := strings.Cut(text, "十")
	if !compound {
		return hanDigits[text]
	}

	high, low := hanDigits[tens], hanDigits[ones]
	if (high == 0 && tens != "") || (low == 0 && ones != "") {
		return 0
	}

	return max(1, high)*10 + low
}

func hanStepNumber(text, locale string) (wordedAmount, bool) {
	run := hanNumberRun.FindString(text)
	if run == "" {
		return wordedAmount{}, false
	}

	separator := "分之"
	if locale == "ja" {
		separator = "分の"
	}

	word := wordedAmount{length: len(run)}
	if run == "半" || run == "半分" {
		word.value = "1/2"
	} else if denominator, numerator, fraction := strings.Cut(run, separator); fraction {
		n, d := hanInteger(numerator), hanInteger(denominator)
		if n > 0 && n < d {
			word.value = strconv.Itoa(n) + "/" + strconv.Itoa(d)
		}
	} else if high, ok := strings.CutSuffix(run, "百"); ok {
		if n := hanDigits[high]; n != 0 || high == "" && locale == "ja" {
			word.value = strconv.Itoa(max(n, 1) * 100)
		}
	} else if value := hanInteger(run); value > 0 {
		word.value = strconv.Itoa(value)
	}

	return word, true
}

var thaiNumberRun = regexp.MustCompile(`^(?:หนึ่ง|สอง|สาม|สี่|ห้า|หก|เจ็ด|แปด|เก้า|สิบ|เอ็ด|ยี่|ร้อย|พัน|หมื่น|แสน|ล้าน|จุด|ครึ่ง)+`)

func (d *dialect) thaiStepNumber(text string) (wordedAmount, bool) {
	run := thaiNumberRun.FindString(text)
	if run == "" {
		return wordedAmount{}, false
	}

	word := wordedAmount{length: len(run), value: d.numberWords[run]}
	if word.value != "" {
		return word, true
	}

	if high, ok := strings.CutSuffix(run, "ร้อย"); ok {
		if n, _ := strconv.Atoi(d.numberWords[high]); n > 0 && n < 10 {
			word.value = strconv.Itoa(n * 100)
		}

		return word, true
	}

	before, after, found := strings.Cut(run, "สิบ")
	if !found {
		return word, true
	}

	tens, _ := strconv.Atoi(d.numberWords[before])
	ones, _ := strconv.Atoi(d.numberWords[after])

	if before == "ยี่" {
		tens = 2
	}

	if after == "เอ็ด" {
		ones = 1
	}

	if (before == "" || tens > 0 && tens < 10) && (after == "" || ones > 0 && ones < 10) {
		word.value = strconv.Itoa(max(1, tens)*10 + ones)
	}

	return word, true
}

func (d *dialect) compilePartialNumber(spec dialectSpec) *regexp.Regexp {
	parts := slices.Concat(spec.NumberParts, spec.StepHundreds, slices.Collect(maps.Keys(spec.NumberWords)))
	if len(d.steps.implicitMeasures) > 0 {
		parts = append(parts, spec.Vague...)
		parts = append(parts, spec.Modifiers...)
	}

	pattern := `(?:^|[^\pL\pN])\pN+`
	if d.attachedMeasures || spec.Locale == "ar" || spec.Locale == "he" {
		pattern = `(?:^|[^%٪\pN])\pN+`
	}

	if len(parts) > 0 {
		boundary := `(?:^|[^\pL\pM])`
		if d.unspaced {
			boundary = ""
		}

		pattern += "|" + boundary + "(?:" + alternation(parts) + ")"
	}

	links := slices.Concat(spec.NumberLinks, d.rangeWords, d.orWords, d.plusWords, d.fractionOf)
	if spec.StepMixedJoiner != "" {
		links = append(links, spec.StepMixedJoiner)
		if spec.Relations.AttachedAnd {
			links = append(links, spec.StepMixedJoiner+"-", spec.StepMixedJoiner+"־")
		}
	}

	link := `[-+＋−–—×x*＊/~〜～÷:⁄,٫]|` + alternation(links)

	return regexp.MustCompile(`(?i)(?:` + pattern + `)\x{2069}?\s*(?:(?:` + link + `)\s*)?$`)
}

func (d *dialect) mixedStepAmount(amount recipe.Amount, tail string) (recipe.Amount, int) {
	if d.steps.mixedFigure != nil {
		if mixed, length := withFigureFraction(amount, tail, d.steps.mixedFigure); length > 0 {
			return mixed, length
		}
	}

	return d.mixedAmount(amount, tail)
}

func withFigureFraction(amount recipe.Amount, tail string, join *regexp.Regexp) (recipe.Amount, int) {
	if !isWholeCount(amount) {
		return amount, 0
	}

	match := join.FindStringSubmatch(tail)
	if match == nil {
		return amount, 0
	}

	part, valid := parseStepNumber(match[1])
	if !valid {
		return amount, 0
	}

	if order, err := part.Value.Cmp("1"); err != nil || order >= 0 {
		return amount, 0
	}

	return addStepFraction(amount, *part.Value, len(match[0]))
}

func (d *dialect) stepNumberAt(text string, start int) (stepNumber, bool) {
	tail := text[start:]

	var (
		word   wordedAmount
		worded bool
	)

	switch d.locale {
	case "th":
		word, worded = d.thaiStepNumber(tail)
	case "zh", "ja":
		word, worded = hanStepNumber(tail, d.locale)
		if worded && strings.HasSuffix(text[:start], "第") {
			word.value = ""
		}
	default:
		if first, _ := utf8.DecodeRuneInString(tail); unicode.IsLetter(first) {
			word, worded = d.leadingWordedAmount(tail)
		}
	}

	value, length := word.value, word.length

	if !worded {
		figure := stepFigure.FindString(tail)
		if figure == "" {
			return stepNumber{}, false
		}

		// Zero before a dash starts a range, never a mixed fraction.
		zero, size := utf8.DecodeRuneInString(figure)
		if recipetext.ASCIIDigit(zero) == '0' && strings.HasPrefix(tail[size:], "-") {
			return stepNumber{value: "0", end: start + size}, true
		}

		value, length = figure, len(figure)
	}

	amount, ok := parseStepNumber(value)
	if !ok {
		return stepNumber{end: start + length}, true
	}

	amount, extension := d.mixedStepAmount(amount, tail[length:])
	if extension == 0 && !worded {
		amount, extension = withFigureFraction(amount, tail[length:], prefixAddition)
	}

	length += extension

	number := stepNumber{value: *amount.Value, end: start + length, worded: worded, determined: word.determined}
	if strings.Contains(amount.Value.String(), "/") {
		remaining := strings.TrimLeftFunc(tail[length:], unicode.IsSpace)
		if phrase, _, found := cutAnyWord(remaining, d.fractionOf); found {
			number.valueEnd = number.end
			number.end = len(text) - len(remaining) + len(phrase)
		}
	}

	return number, true
}

func (d *dialect) implicitNumber(text string, start int) stepNumber {
	form, _, found := cutAnyWord(text[start:], d.steps.implicitMeasures)
	if !found {
		return stepNumber{}
	}

	value := d.steps.implicitValues[strings.ToLower(form)]
	if value != "1" && d.endsWithWord(text[:start], d.rangeWords) {
		return stepNumber{}
	}

	return stepNumber{value: value, end: start, worded: true}
}

func (d *dialect) hasInherentCount(unit string) bool {
	if len(d.steps.implicitValues) == 0 {
		return false
	}

	value := d.steps.implicitValues[strings.ToLower(strings.TrimSpace(unit))]

	return value != "" && value != "1"
}

func (d *dialect) singularEnd(text string, end int) int {
	rest := strings.TrimLeftFunc(text[end:], unicode.IsSpace)
	if word, _, ok := cutAnyWord(rest, d.steps.postposedOne); ok {
		return len(text) - len(rest) + len(word)
	}

	return end
}

func (d *dialect) attachedFraction(text string, start int) bool {
	for _, prefix := range []string{"ה", "בכ", "מ"} {
		if before, ok := strings.CutSuffix(text[:start], prefix); ok && validBeforeStepNumber(before) {
			number, found := d.stepNumberAt(text, start)
			return found && number.worded && strings.Contains(string(number.value), "/")
		}
	}

	return false
}

func (d *dialect) rangeStart(text string, start int) (int, bool) {
	if len(d.between) != 2 {
		return start, false
	}

	next := afterStepWord(text, start, d.between[0])

	return next, next > start
}

func (d *dialect) stepRangeAfter(text string, offset int, first stepNumber, paired bool) (recipe.Amount, stepNumber, bool) {
	joinEnd := first.end + len(d.steps.rangeJoin.FindString(text[first.end:]))
	if paired {
		joinEnd = afterStepWord(text, first.end, d.between[1])
		if joinEnd == first.end {
			return recipe.Amount{}, stepNumber{end: offset}, false
		}
	}

	alternative := false

	if joinEnd == first.end {
		for _, word := range d.orWords {
			next := afterStepWord(text, first.end, word)
			if d.attachedMeasures && strings.HasPrefix(text[first.end:], word) {
				next = first.end + len(word)
			}

			if next > first.end {
				joinEnd, alternative = next, true
				break
			}
		}
	}

	if joinEnd > first.end {
		if high, found := d.stepNumberAt(text, joinEnd); found {
			order, err := first.value.Cmp(high.value)
			if alternative || err != nil || order >= 0 || first.determined || high.determined {
				return recipe.Amount{}, high, false
			}

			return recipe.Amount{Min: &first.value, Max: &high.value}, high, true
		}
	}

	return recipe.Amount{Value: &first.value}, first, first.value != "" && first.value != "0"
}

func afterStepWord(text string, offset int, word string) int {
	tail := strings.TrimLeftFunc(text[offset:], unicode.IsSpace)
	if len(tail) <= len(word) || !strings.EqualFold(tail[:len(word)], word) {
		return offset
	}

	after := tail[len(word):]

	rest := strings.TrimLeftFunc(after, unicode.IsSpace)
	if len(after) == len(rest) {
		return offset
	}

	return len(text) - len(rest)
}

func parseStepNumber(value string) (recipe.Amount, bool) {
	value = strings.Replace(value, "-", " ", 1)
	if !validDecimal(value) {
		return recipe.Amount{}, false
	}

	value = numberText(value)
	value = strings.ReplaceAll(strings.ReplaceAll(value, " /", "/"), "/ ", "/")

	amount, ok := measuredAmount("", value, "")
	if !ok || amount.Value == nil || *amount.Value == "0" {
		return recipe.Amount{}, false
	}

	return amount, true
}
