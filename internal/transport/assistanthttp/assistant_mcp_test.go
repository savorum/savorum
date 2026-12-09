package assistanthttp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAPISearchAndSuggestions(t *testing.T) {
	t.Parallel()

	raw := `{
		"paths": {
			"/api/v1/recipes": {"get": {"summary": "List recipes"}, "post": {"summary": "Create recipe"}},
			"/api/v1/bulk/recipes/facets": {"post": {"summary": "Bulk facets recipes"}}
		},
		"components": {
			"schemas": {
				"RecipeDocument": {},
				"FacetSummary": {}
			}
		}
	}`

	var spec openAPIIndex
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatal(err)
	}

	got := formatOpenAPISearch(spec, "facet")
	if !strings.Contains(got, "/api/v1/bulk/recipes/facets [POST]") || !strings.Contains(got, "FacetSummary") {
		t.Fatalf("formatOpenAPISearch(facet) = %q", got)
	}

	all := formatOpenAPISearch(spec, "*")
	if !strings.Contains(all, "/api/v1/recipes [GET, POST]") || !strings.Contains(all, "/api/v1/bulk/recipes/facets [POST]") {
		t.Fatalf("formatOpenAPISearch(*) = %q", all)
	}

	suggestions := suggestSpecMatches(spec.Paths, "/api/v1/facets")
	if len(suggestions) != 1 || suggestions[0] != "/api/v1/bulk/recipes/facets" {
		t.Fatalf("suggestSpecMatches = %v", suggestions)
	}
}
