package units

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math/big"
	"slices"
	"strings"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

//go:embed locales/*.json
var localizedLabelFiles embed.FS

// LocalizedLabel contains cardinal forms for a known unit identity.
type LocalizedLabel struct {
	Forms map[string]string `json:"forms"`
}

var localizedLabels, labelLocales, labelMatcher = readLocalizedLabels()

var localizedLabelVersion = func() string {
	separators := map[string]string{}
	for _, locale := range labelLocales {
		separators[locale] = AmountSeparator(locale)
	}

	data, err := json.Marshal(struct {
		Labels     any `json:"labels"`
		Separators any `json:"separators"`
	}{localizedLabels, separators})
	if err != nil {
		panic(err)
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}()

// LocalizedLabelVersion fingerprints translated forms and spacing for print caches.
func LocalizedLabelVersion() string { return localizedLabelVersion }

func readLocalizedLabels() (map[string]map[string]LocalizedLabel, []string, language.Matcher) {
	files, err := localizedLabelFiles.ReadDir("locales")
	if err != nil {
		panic(err)
	}

	catalogs := map[string]map[string]LocalizedLabel{}
	locales := []string{"en"}

	for _, file := range files {
		data, err := localizedLabelFiles.ReadFile("locales/" + file.Name())
		if err != nil {
			panic(err)
		}

		var families map[string]map[string]string
		if err := json.Unmarshal(data, &families); err != nil {
			panic(err)
		}

		locale := strings.TrimSuffix(file.Name(), ".json")
		locales = append(locales, locale)
		catalog := map[string]LocalizedLabel{}

		for id := range labels {
			parts := strings.Split(id, ".")

			forms := families[parts[1]]
			if forms == nil || (strings.HasSuffix(id, ".legal") && parts[1] != "cup") {
				continue
			}

			catalog[id] = LocalizedLabel{Forms: forms}
		}

		catalogs[locale] = catalog
	}

	slices.Sort(locales[1:])

	tags := make([]language.Tag, len(locales))
	for i, locale := range locales {
		tags[i] = language.Make(locale)
	}

	return catalogs, locales, language.NewMatcher(tags)
}

// LocalizedLabelCatalogs publishes the same forms to generated browser modules.
func LocalizedLabelCatalogs() map[string]map[string]LocalizedLabel {
	result := map[string]map[string]LocalizedLabel{}
	for locale, catalog := range localizedLabels {
		result[locale] = map[string]LocalizedLabel{}

		for id, label := range catalog {
			label.Forms = maps.Clone(label.Forms)
			result[locale][id] = label
		}
	}

	return result
}

// LabelForLocale translates presentation without changing unit identity or scale.
func LabelForLocale(id string, amount *big.Rat, locale string) string {
	_, index, confidence := labelMatcher.Match(language.Make(locale))
	if confidence < language.High {
		index = 0
	}

	if label, found := localizedLabels[labelLocales[index]][id]; found {
		form := PluralCategory(amount, locale)
		if text := label.Forms[form]; text != "" {
			return text
		}

		return label.Forms["other"]
	}

	return LabelFor(id, amount)
}

// AmountSeparator is written between an amount and its unit label: a narrow
// no-break space, which keeps the two on one line, or nothing in Chinese and
// Japanese.
func AmountSeparator(locale string) string {
	switch base, _ := language.Make(locale).Base(); base.String() {
	case "zh", "ja":
		return ""
	default:
		return "\u202f"
	}
}

// PluralCategory uses decimal operands and CLDR cardinal rules.
func PluralCategory(amount *big.Rat, locale string) string {
	if amount == nil {
		return "other"
	}

	value := strings.TrimRight(strings.TrimRight(new(big.Rat).Abs(amount).FloatString(6), "0"), ".")
	whole, fraction, _ := strings.Cut(value, ".")

	digits := []byte(whole + fraction)
	for i := range digits {
		digits[i] -= '0'
	}

	form := plural.Cardinal.MatchDigits(language.Make(locale), digits, len(whole), len(fraction))

	return [...]string{"other", "zero", "one", "two", "few", "many"}[form]
}

// NamedByUnit reports whether an ingredient name matches its count-unit label in any locale.
func NamedByUnit(id, name string) bool {
	if !strings.HasPrefix(id, "count.") {
		return false
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}

	if label, found := labels[id]; found && (strings.EqualFold(name, label.One) || strings.EqualFold(name, label.Many)) {
		return true
	}

	for _, catalog := range localizedLabels {
		for _, form := range catalog[id].Forms {
			if strings.EqualFold(name, form) {
				return true
			}
		}
	}

	return false
}
