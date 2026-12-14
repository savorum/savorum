package ingredientparser

import (
	"regexp"
	"strings"
	"unicode/utf8"

	lru "github.com/hashicorp/golang-lru/v2"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/savorum/savorum/internal/recipetext"
)

var digitGroups = regexp.MustCompile(`\p{Nd}+(?:[.,\x{2009}\x{202F}\x{00A0}]\p{Nd}{3,})+(?:[.,٫]\p{Nd}+)?`)

type separators struct {
	group, decimal string
}

var numberSeparators = func() *lru.Cache[string, separators] {
	cache, err := lru.New[string, separators](128)
	if err != nil {
		panic(err)
	}

	return cache
}()

func separatorsFor(locale string) separators {
	if cached, found := numberSeparators.Get(locale); found {
		return cached
	}

	s := separators{decimal: "."}

	if tag, err := language.Parse(locale); err == nil && !tag.IsRoot() {
		formatted := message.NewPrinter(tag).Sprintf("%.1f", 1234567.5)
		_, size := utf8.DecodeLastRuneInString(formatted)
		whole := formatted[:len(formatted)-size]
		decimal, width := utf8.DecodeLastRuneInString(whole)
		s.decimal = string(decimal)

		if i := strings.IndexAny(whole[:len(whole)-width], ".,"); i >= 0 {
			s.group = whole[i : i+1]
		}
	}

	numberSeparators.Add(strings.Clone(locale), s)

	return s
}

// Use distinct, single-rune marks for grouping and long decimals until source
// offsets are mapped. A lone comma before three digits is ambiguous in bare en.
func markDigitGroups(value, locale string) string {
	if !digitGroups.MatchString(value) {
		return value
	}

	s := separatorsFor(locale)

	return digitGroups.ReplaceAllStringFunc(value, func(group string) string {
		whole, fraction, decimal := strings.Cut(group, s.decimal)
		if decimal && strings.ContainsAny(fraction, ".,٫\u2009\u202f\u00a0") {
			return group
		}

		if start := strings.IndexAny(whole, ".,\u2009\u202f\u00a0"); start >= 0 {
			first, _ := utf8.DecodeRuneInString(whole)
			if utf8.RuneCountInString(whole[:start]) > 3 || recipetext.ASCIIDigit(first) == '0' {
				return group
			}

			sep, width := utf8.DecodeRuneInString(whole[start:])
			if (sep == ',' || sep == '.') && (string(sep) != s.group || !decimal && strings.EqualFold(locale, "en")) {
				return group
			}

			for part := range strings.SplitSeq(whole[start+width:], string(sep)) {
				if utf8.RuneCountInString(part) != 3 || strings.ContainsAny(part, ".,\u2009\u202f\u00a0") {
					return group
				}
			}

			whole = strings.ReplaceAll(whole, string(sep), "٬")
		}

		if decimal {
			return whole + "٫" + fraction
		}

		return whole
	})
}

func validDecimal(value string) bool {
	_, fraction, comma := strings.Cut(value, ",")
	return !comma || utf8.RuneCountInString(fraction) <= 2
}
