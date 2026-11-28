package library

import (
	"slices"
	"strings"
	"unicode"
)

// SearchWords retains combining marks with their letters. Unspaced scripts
// remain complete runs; punctuation separates query words.
func SearchWords(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
}

// HasUnspacedScript reports whether value contains runes from scripts that do
// not separate words with spaces (Han, Hiragana, Katakana, Hangul, Thai, Lao,
// Khmer, Myanmar).
func HasUnspacedScript(value string) bool {
	for _, r := range value {
		if isUnspacedScriptRune(r) {
			return true
		}
	}

	return false
}

// UnspacedScriptTokens returns overlapping two-cluster bigrams (and single
// clusters at run boundaries) for contiguous runs of unspaced scripts so FTS5
// unicode61 indexes match substring queries of any length without altering
// Latin or space-delimited scripts.
func UnspacedScriptTokens(value string) []string {
	var tokens []string

	var clusters []string

	flush := func() {
		if len(clusters) == 0 {
			return
		}

		if len(clusters) == 1 {
			tokens = append(tokens, clusters[0])
		} else {
			for i := 0; i+1 < len(clusters); i++ {
				tokens = append(tokens, clusters[i]+clusters[i+1])
			}
			// Include the trailing cluster so single-character queries match at
			// the end of a run as well as prefixes of bigrams.
			tokens = append(tokens, clusters[len(clusters)-1])
		}

		clusters = clusters[:0]
	}

	for _, r := range value {
		switch {
		case isUnspacedScriptRune(r):
			clusters = append(clusters, string(r))
		case unicode.IsMark(r) && len(clusters) > 0:
			clusters[len(clusters)-1] += string(r)
		default:
			flush()
		}
	}

	flush()

	return tokens
}

// UnspacedQueryBigrams returns the overlapping two-cluster bigrams for an
// unspaced-script query term, or nil when the term has fewer than three
// clusters.
func UnspacedQueryBigrams(term string) []string {
	var clusters []string

	for _, r := range term {
		switch {
		case isUnspacedScriptRune(r):
			clusters = append(clusters, string(r))
		case unicode.IsMark(r) && len(clusters) > 0:
			clusters[len(clusters)-1] += string(r)
		default:
			return nil
		}
	}

	if len(clusters) < 3 {
		return nil
	}

	bigrams := make([]string, 0, len(clusters)-1)
	for i := 0; i+1 < len(clusters); i++ {
		bigrams = append(bigrams, clusters[i]+clusters[i+1])
	}

	return bigrams
}

func isUnspacedScriptRune(r rune) bool {
	return r == 'ー' || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// NameSearchTerms indexes eligible title and author runs without recipe body text.
func NameSearchTerms(value string) []string {
	terms := []string{}

	for _, word := range SearchWords(value) {
		term := NormalizeAuthorName(word)
		if fuzzyAuthorLength([]rune(AuthorAccentName(term))) {
			terms = append(terms, term)
		}
	}

	slices.Sort(terms)

	return slices.Compact(terms)
}
