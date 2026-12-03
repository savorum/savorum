package library

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

type grammarToken struct {
	Field   string `json:"field"`
	Value   string `json:"value"`
	Negated bool   `json:"negated"`
}

// TestSearchGrammarCases reads the cases the web client's tokenizer is also
// tested against, so both read a query the same way.
func TestSearchGrammarCases(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("../../testdata/golden/searchgrammar.json")
	if err != nil {
		t.Fatal(err)
	}

	var grammar struct {
		Cases []struct {
			Query  string         `json:"query"`
			Tokens []grammarToken `json:"tokens"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &grammar); err != nil {
		t.Fatal(err)
	}

	for _, test := range grammar.Cases {
		tokens, err := searchTokens(test.Query)
		if err != nil {
			t.Fatalf("%q: %v", test.Query, err)
		}

		got := make([]grammarToken, 0, len(tokens))
		for _, token := range tokens {
			value := token.value
			if token.field == "" {
				value = token.text
			}

			got = append(got, grammarToken{Field: token.field, Value: value, Negated: token.negated})
		}

		if !slices.Equal(got, test.Tokens) {
			t.Errorf("%q reads as %+v, want %+v", test.Query, got, test.Tokens)
		}
	}
}
