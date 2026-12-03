package library

import (
	"errors"
	"reflect"
	"testing"
	"unicode/utf8"
)

// FuzzParseSearchQuery checks that any query either parses deterministically
// or is refused as an invalid search, never with another error.
func FuzzParseSearchQuery(f *testing.F) {
	for _, seed := range []string{
		`soup tag:winter -cuisine:"south indian" time:<30m`,
		`rating:>=4 made:never missing:photo favorite:true`,
		`"unterminated tag:`,
		`-time:5 lang:fr-CA language:日本語 ratio 1:1`,
		`active:1h-2h review:due import:abc`,
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, query string) {
		if len(query) > 4<<10 || !utf8.ValidString(query) {
			return
		}

		first, err := ParseSearchQuery(query)
		if err != nil {
			if !errors.Is(err, ErrInvalidSearch) {
				t.Fatalf("query %q failed with %v, want ErrInvalidSearch", query, err)
			}

			return
		}

		second, err := ParseSearchQuery(query)
		if err != nil || !reflect.DeepEqual(first, second) {
			t.Fatalf("query %q parsed differently on a second pass: %v", query, err)
		}
	})
}
