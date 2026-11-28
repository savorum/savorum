package library_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/library"
)

func TestParseSearchQueryQualifiersAndNegation(t *testing.T) {
	t.Parallel()

	criteria, err := library.ParseSearchQuery(`soup -ingredient:peanuts -tag:dessert time:<=30m active:15m lang:fr -lang:en made:>=2 made:after:2026-01-01 -cuisine:American`)
	if err != nil {
		t.Fatalf("ParseSearchQuery failed: %v", err)
	}

	if criteria.Text != "soup" {
		t.Errorf("Text = %q, want soup", criteria.Text)
	}

	if !reflect.DeepEqual(criteria.ExcludeIngredients, []string{"peanuts"}) {
		t.Errorf("ExcludeIngredients = %v", criteria.ExcludeIngredients)
	}

	if !reflect.DeepEqual(criteria.ExcludeTags, []string{"dessert"}) {
		t.Errorf("ExcludeTags = %v", criteria.ExcludeTags)
	}

	if !reflect.DeepEqual(criteria.Languages, []string{"fr"}) || !reflect.DeepEqual(criteria.ExcludeLanguages, []string{"en"}) {
		t.Errorf("Languages = %v / Exclude = %v", criteria.Languages, criteria.ExcludeLanguages)
	}

	if !reflect.DeepEqual(criteria.ExcludeFacets[library.FacetCuisine], []string{"American"}) {
		t.Errorf("ExcludeFacets[cuisine] = %v", criteria.ExcludeFacets[library.FacetCuisine])
	}

	if len(criteria.TotalTime) != 1 || criteria.TotalTime[0].Op != "<=" || criteria.TotalTime[0].Duration != 30*time.Minute {
		t.Errorf("TotalTime = %+v", criteria.TotalTime)
	}

	if len(criteria.ActiveTime) != 1 || criteria.ActiveTime[0].Op != "<=" || criteria.ActiveTime[0].Duration != 15*time.Minute {
		t.Errorf("ActiveTime = %+v", criteria.ActiveTime)
	}

	if criteria.MinCookCount == nil || *criteria.MinCookCount != 2 || criteria.MadeAfter != "2026-01-01" {
		t.Errorf("Made = min:%v after:%q", criteria.MinCookCount, criteria.MadeAfter)
	}

	// Hyphenated words without a known qualifier remain ordinary text.
	plain, err := library.ParseSearchQuery(`stir-fry -18C`)
	if err != nil {
		t.Fatalf("plain query failed: %v", err)
	}

	if plain.Text != "stir-fry -18C" {
		t.Errorf("plain.Text = %q", plain.Text)
	}
}

func TestParseSearchQueryRejectsInvalidNewQualifiers(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{
		"time:0m",
		"time:nonsense",
		"active:-5m",
		"-time:30m",
		"made:before:not-a-date",
		"made:<0",
		"made:maybe",
	} {
		if _, err := library.ParseSearchQuery(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestUnspacedScriptTokensAndBigrams(t *testing.T) {
	t.Parallel()

	if !library.HasUnspacedScript("白味噌") || library.HasUnspacedScript("miso soup") {
		t.Fatal("HasUnspacedScript mismatch")
	}

	tokens := library.UnspacedScriptTokens("なすの味噌炒め")

	want := []string{"なす", "すの", "の味", "味噌", "噌炒", "炒め", "め"}
	if !reflect.DeepEqual(tokens, want) {
		t.Fatalf("UnspacedScriptTokens = %v, want %v", tokens, want)
	}

	bigrams := library.UnspacedQueryBigrams("味噌炒め")

	wantBigrams := []string{"味噌", "噌炒", "炒め"}
	if !reflect.DeepEqual(bigrams, wantBigrams) {
		t.Fatalf("UnspacedQueryBigrams = %v, want %v", bigrams, wantBigrams)
	}
}
