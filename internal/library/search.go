package library

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/savorum/savorum/internal/recipe"
)

// SearchQualifier is one structured filter of the query language.
type SearchQualifier struct {
	Name      string
	Aliases   []string
	Negatable bool
}

// SearchQualifiers is the closed set of structured filters the query language
// understands, published to the web client. A colon that does not follow one of
// these names is ordinary text, so a search for "ratio 1:1" or "note: keep the
// zest" behaves the way a search box is expected to behave.
var SearchQualifiers = []SearchQualifier{
	{Name: "active"},
	{Name: "author", Negatable: true},
	{Name: "book", Negatable: true},
	{Name: "course", Negatable: true},
	{Name: "cuisine", Negatable: true},
	{Name: "dietary", Negatable: true},
	{Name: "favorite", Negatable: true},
	{Name: "free", Negatable: true},
	{Name: "import"},
	{Name: "ingredient", Negatable: true},
	{Name: "lang", Aliases: []string{"language"}, Negatable: true},
	{Name: "made", Negatable: true},
	{Name: "method", Negatable: true},
	{Name: "missing"},
	{Name: "rating"},
	{Name: "review", Negatable: true},
	{Name: "source", Negatable: true},
	{Name: "stated", Negatable: true},
	{Name: "tag", Negatable: true},
	{Name: "time"},
}

var searchQualifierNames = func() map[string]SearchQualifier {
	names := map[string]SearchQualifier{}

	for _, qualifier := range SearchQualifiers {
		names[qualifier.Name] = qualifier
		for _, alias := range qualifier.Aliases {
			names[alias] = qualifier
		}
	}

	return names
}()

// ParseSearchQuery converts the public query language into canonical repository
// criteria after service-level validation.
func ParseSearchQuery(query string) (SearchCriteria, error) {
	result, err := parseSearchQuery(query)
	if err != nil {
		return result, fmt.Errorf("%w: %w", err, ErrInvalidSearch)
	}

	return result, nil
}

func parseSearchQuery(query string) (SearchCriteria, error) {
	result := SearchCriteria{
		Facets:        map[FacetKind][]string{},
		ExcludeFacets: map[FacetKind][]string{},
	}

	tokens, err := searchTokens(query)
	if err != nil {
		return result, err
	}

	plain := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token.field == "" {
			plain = append(plain, token.text)
			continue
		}

		if err := applySearchQualifier(&result, token); err != nil {
			return result, err
		}
	}

	result.Text = strings.Join(plain, " ")

	return result, nil
}

func applySearchQualifier(result *SearchCriteria, token searchToken) error {
	field := token.field

	value := strings.TrimSpace(token.value)
	if value == "" {
		return fmt.Errorf("search qualifier %q requires a value", field)
	}

	if token.negated && !searchQualifierNames[field].Negatable {
		return fmt.Errorf("%s search cannot be negated", field)
	}

	if applyListQualifier(result, field, value, token.negated) {
		return nil
	}

	switch field {
	case "time":
		return applyTimeQualifier(&result.TotalTime, value)
	case "active":
		return applyTimeQualifier(&result.ActiveTime, value)
	case "favorite":
		parsed, parseErr := strconv.ParseBool(value)
		if parseErr != nil {
			return fmt.Errorf("favorite search value must be true or false")
		}

		if token.negated {
			parsed = !parsed
		}

		result.Favorite = &parsed
	case "rating":
		return applyRatingQualifier(result, value)
	case "made":
		return applyMadeQualifier(result, value, token.negated)
	case "missing":
		return applyMissingQualifier(result, value)
	case "import":
		result.Imports = append(result.Imports, value)
	case "review":
		return applyReviewQualifier(result, value, token.negated)
	}

	return nil
}

func appendSigned(positive, negative *[]string, value string, negated bool) {
	if negated {
		*negative = append(*negative, value)
		return
	}

	*positive = append(*positive, value)
}

func applyListQualifier(result *SearchCriteria, field, value string, negated bool) bool {
	switch field {
	case "tag":
		appendSigned(&result.Tags, &result.ExcludeTags, value, negated)
	case "course":
		appendFacetQualifier(result, FacetCourse, value, negated)
	case "cuisine":
		appendFacetQualifier(result, FacetCuisine, value, negated)
	case "method":
		appendFacetQualifier(result, FacetMethod, value, negated)
	case "dietary":
		appendFacetQualifier(result, FacetDietary, value, negated)
	case "book":
		appendSigned(&result.Books, &result.ExcludeBooks, value, negated)
	case "source":
		appendSigned(&result.Sources, &result.ExcludeSources, value, negated)
	case "author":
		appendSigned(&result.Authors, &result.ExcludeAuthors, value, negated)
	case "ingredient":
		appendSigned(&result.Ingredients, &result.ExcludeIngredients, value, negated)
	case "lang":
		appendSigned(&result.Languages, &result.ExcludeLanguages, value, negated)
	case "stated":
		appendSigned(&result.StatedDiets, &result.ExcludeStatedDiets, value, negated)
	case "free":
		appendSigned(&result.StatedFreeFrom, &result.ExcludeStatedFreeFrom, value, negated)
	default:
		return false
	}

	return true
}

func applyTimeQualifier(dest *[]TimeFilter, value string) error {
	parsed, err := parseTimeFilter(value)
	if err != nil {
		return err
	}

	*dest = append(*dest, parsed)

	return nil
}

func applyRatingQualifier(result *SearchCriteria, value string) error {
	value = strings.TrimPrefix(value, ">=")

	parsed, parseErr := strconv.ParseUint(value, 10, 8)
	if parseErr != nil || parsed < 1 || parsed > 5 {
		return fmt.Errorf("rating search value must be between 1 and 5")
	}

	rating := uint8(parsed)
	result.MinRating = &rating

	return nil
}

func applyMissingQualifier(result *SearchCriteria, value string) error {
	switch value {
	case "ingredients", "instructions", "either", "both":
		result.MissingContent = value
		return nil
	default:
		return fmt.Errorf("missing search must be ingredients, instructions, either, or both")
	}
}

func applyReviewQualifier(result *SearchCriteria, value string, negated bool) error {
	switch strings.ToLower(value) {
	case "required":
		required := !negated
		result.ReviewRequired = &required

		return nil
	case "clear":
		required := negated
		result.ReviewRequired = &required

		return nil
	default:
		return fmt.Errorf("review search must be required or clear")
	}
}

func appendFacetQualifier(result *SearchCriteria, kind FacetKind, value string, negated bool) {
	if negated {
		result.ExcludeFacets[kind] = append(result.ExcludeFacets[kind], value)
		return
	}

	result.Facets[kind] = append(result.Facets[kind], value)
}

func applyMadeQualifier(result *SearchCriteria, raw string, negated bool) error {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch lower {
	case "never":
		if negated {
			result.MadeEver = true
		} else {
			result.MadeNever = true
		}

		return nil
	case "yes", "ever":
		if negated {
			result.MadeNever = true
		} else {
			result.MadeEver = true
		}

		return nil
	}

	if negated {
		return fmt.Errorf("made search negation supports only never, yes, or ever")
	}

	if date, ok := strings.CutPrefix(lower, "before:"); ok {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return fmt.Errorf("made before date must be YYYY-MM-DD")
		}

		result.MadeBefore = date

		return nil
	}

	if date, ok := strings.CutPrefix(lower, "after:"); ok {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return fmt.Errorf("made after date must be YYYY-MM-DD")
		}

		result.MadeAfter = date

		return nil
	}

	for _, prefix := range []string{">=", ">", "<=", "<"} {
		if rest, ok := strings.CutPrefix(lower, prefix); ok {
			return applyCookCount(result, prefix, rest)
		}
	}

	return fmt.Errorf("made search supports never, yes, ever, counts (>=N, >N, <=N, <N), or before:YYYY-MM-DD / after:YYYY-MM-DD")
}

func applyCookCount(result *SearchCriteria, comparison, value string) error {
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return fmt.Errorf("made search count must be a non-negative integer")
	}

	switch comparison {
	case ">=":
		result.MinCookCount = &n
	case ">":
		if n == math.MaxUint64 {
			return fmt.Errorf("made search count is too large")
		}

		next := n + 1
		result.MinCookCount = &next
	case "<=":
		result.MaxCookCount = &n
	case "<":
		if n == 0 {
			return fmt.Errorf("made search count cannot be less than zero")
		}

		previous := n - 1
		result.MaxCookCount = &previous
	}

	return nil
}

func parseTimeFilter(raw string) (TimeFilter, error) {
	trimmed := strings.TrimSpace(raw)
	op := "<="

	for _, candidate := range []string{"<=", ">=", "<", ">"} {
		if rest, ok := strings.CutPrefix(trimmed, candidate); ok {
			op = candidate
			trimmed = strings.TrimSpace(rest)

			break
		}
	}

	duration, ok := parseSearchDuration(trimmed)
	if !ok || duration <= 0 {
		return TimeFilter{}, fmt.Errorf("time search value %q must be a positive duration such as 30m, 1h30m, or 45", raw)
	}

	return TimeFilter{Op: op, Duration: duration}, nil
}

func parseSearchDuration(raw string) (time.Duration, bool) {
	if raw == "" {
		return 0, false
	}

	if strings.HasPrefix(strings.ToUpper(raw), "P") {
		return recipe.ParseDuration(strings.ToUpper(raw))
	}

	if mins, err := strconv.ParseUint(raw, 10, 32); err == nil {
		return time.Duration(mins) * time.Minute, mins > 0 && mins <= uint64(math.MaxInt64/int64(time.Minute))
	}

	d, err := time.ParseDuration(strings.ToLower(raw))
	if err != nil || d <= 0 {
		return 0, false
	}

	return d, true
}

// searchToken is one whitespace-separated element of a query. A token carries a
// qualifier only when a recognized qualifier name (optionally prefixed with '-')
// was followed by an unquoted colon before any quoting began.
type searchToken struct {
	text    string
	field   string
	value   string
	negated bool
}

func searchTokens(value string) ([]searchToken, error) {
	var (
		result  []searchToken
		current strings.Builder
	)

	field := ""
	qualified := false
	negated := false
	// Quoting anywhere in the leading run suppresses qualifier interpretation,
	// so "tag":something searches for that text instead of filtering by tag.
	quotedRun := false
	quoted := false
	escaped := false

	flush := func() {
		if current.Len() == 0 && !qualified {
			quotedRun = false
			return
		}

		token := searchToken{text: current.String()}
		if qualified {
			token.field = field
			token.value = current.String()
			token.negated = negated

			prefix := ""
			if negated {
				prefix = "-"
			}

			token.text = prefix + field + ":" + current.String()
		}

		result = append(result, token)

		current.Reset()

		field = ""
		qualified = false
		negated = false
		quotedRun = false
	}

	for _, r := range value {
		switch {
		case escaped:
			current.WriteRune(r)

			escaped = false
		case r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
			quotedRun = true
		case unicode.IsSpace(r) && !quoted:
			flush()
		case r == ':' && !quoted && !qualified && !quotedRun:
			name, isNegated, ok := parseQualifierPrefix(current.String())
			if ok {
				field = name
				negated = isNegated

				current.Reset()

				qualified = true
			} else {
				current.WriteRune(r)
			}
		default:
			current.WriteRune(r)
		}
	}

	if quoted {
		return nil, fmt.Errorf("search query contains an unterminated quote")
	}

	if escaped {
		current.WriteRune('\\')
	}

	flush()

	return result, nil
}

func parseQualifierPrefix(raw string) (string, bool, bool) {
	if raw == "" {
		return "", false, false
	}

	negated := false

	candidate := raw
	if strings.HasPrefix(candidate, "-") {
		negated = true
		candidate = candidate[1:]
	}

	qualifier, known := searchQualifierNames[strings.ToLower(candidate)]
	if !known {
		return "", false, false
	}

	return qualifier.Name, negated, true
}
