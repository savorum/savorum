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

// SingularVolumeFractionLocales use a singular volume label for positive amounts below one.
func SingularVolumeFractionLocales() []string {
	return []string{"de", "el", "es", "it", "nb", "nl", "pt-PT", "ro", "sv"}
}

var localizedLabelVersion = func() string {
	separators := map[string]string{}
	for _, locale := range labelLocales {
		separators[locale] = AmountSeparator(locale)
	}

	data, err := json.Marshal(struct {
		Labels     any      `json:"labels"`
		Separators any      `json:"separators"`
		Fractions  []string `json:"singular_volume_fractions"`
	}{localizedLabels, separators, SingularVolumeFractionLocales()})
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

			forms := families[id]
			if forms == nil && (!strings.HasSuffix(id, ".legal") || parts[1] == "cup") {
				forms = families[parts[1]]
			}

			if forms == nil {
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

	matched := labelLocales[index]
	if label, found := localizedLabels[matched][id]; found {
		form := PluralCategory(amount, locale)
		if amount != nil && amount.Sign() > 0 && amount.Num().Cmp(amount.Denom()) < 0 &&
			strings.HasPrefix(id, "volume.") && slices.Contains(SingularVolumeFractionLocales(), matched) {
			form = "one"
		}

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
	tag := language.Make(locale)

	// The CLDR 32 tables in x/text omit the Hebrew singular for fractions below one.
	if base, _ := tag.Base(); base.String() == "he" && whole == "0" && fraction != "" {
		return "one"
	}

	digits := []byte(whole + fraction)
	for i := range digits {
		digits[i] -= '0'
	}

	form := plural.Cardinal.MatchDigits(tag, digits, len(whole), len(fraction))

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
