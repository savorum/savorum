package webrecipe

import (
	"regexp"
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"
)

// Nutrition is one Schema.org NutritionInformation block as the page wrote it.
type Nutrition struct {
	ServingSize string
	Values      []NutrientValue
}

// NutrientValue is one property of a NutritionInformation block.
type NutrientValue struct {
	Property string
	Text     string
}

// ImageProvenance is what an ImageObject states about the file itself.
type ImageProvenance struct {
	Creator    string
	Credit     string
	Rights     string
	License    string
	LicenseURL string
}

var nutritionProperties = []string{
	"calories", "fatContent", "saturatedFatContent", "transFatContent", "unsaturatedFatContent",
	"cholesterolContent", "carbohydrateContent", "sugarContent", "fiberContent", "proteinContent",
	"sodiumContent",
}

func normalizeNutrition(value *jsonvalue.Value) []Nutrition {
	var result []Nutrition

	for _, entry := range oneOrMany(value) {
		node, ok := entry.AsObject()
		if !ok {
			continue
		}

		block := nutritionBlock(node)
		if len(block.Values) > 0 {
			result = append(result, block)
		}
	}

	return result
}

func nutritionBlock(node jsonvalue.Object) Nutrition {
	result := Nutrition{ServingSize: collapseSpace(firstString(node["servingSize"]))}
	for _, property := range nutritionProperties {
		if text := collapseSpace(firstString(node[property])); text != "" {
			result.Values = append(result.Values, NutrientValue{Property: property, Text: text})
		}
	}

	return result
}

func normalizeDiets(value *jsonvalue.Value) []string {
	var result []string

	seen := map[string]bool{}

	for _, item := range flatStrings(value) {
		for part := range strings.SplitSeq(item, ",") {
			part = strings.TrimSpace(part)

			name := part[strings.LastIndexAny(part, "/#:")+1:]
			if name != "" && !seen[name] {
				seen[name] = true
				result = append(result, name)
			}
		}
	}

	return result
}

func (d structuredExtractor) normalizeImageProvenance(value *jsonvalue.Value) map[string]ImageProvenance {
	result := map[string]ImageProvenance{}

	var visit func(*jsonvalue.Value)

	visit = func(value *jsonvalue.Value) {
		switch {
		case value.IsArray():
			typed := value.Elements
			for _, item := range typed {
				visit(item)
			}
		case value.IsObject():
			typed := value.Members

			provenance := ImageProvenance{
				Creator:    collapseSpace(personName(d.resolveAll(typed["creator"]))),
				Credit:     collapseSpace(firstString(typed["creditText"])),
				Rights:     collapseSpace(firstString(typed["copyrightNotice"])),
				LicenseURL: strings.TrimSpace(firstString(typed["license"])),
			}
			if !looksLikeAddress(provenance.LicenseURL) {
				provenance.License, provenance.LicenseURL = provenance.LicenseURL, ""
			}

			if provenance != (ImageProvenance{}) {
				for _, key := range []string{"url", "contentUrl"} {
					for _, address := range structuredURLs(typed[key]) {
						if resolved := pageImageURL(address, d.pageURL); resolved != "" {
							result[resolved] = provenance
						}
					}
				}
			}
		}
	}
	visit(value)

	return result
}

func personName(value *jsonvalue.Value) string {
	switch {
	case value.IsObject():
		typed := value.Members
		if name := firstString(typed["name"]); name != "" {
			return name
		}

		return postText(typed["@value"])
	case value.IsArray():
		typed := value.Elements

		var names []string

		for _, item := range typed {
			if name := personName(item); name != "" {
				names = append(names, name)
			}
		}

		return strings.Join(names, ", ")
	}

	return firstString(value)
}

func normalizeYields(value *jsonvalue.Value) []Yield {
	list, ok := value.AsArray()
	if !ok {
		if single := normalizeYield(value); single.Text != "" {
			return []Yield{single}
		}

		return nil
	}

	var candidates []Yield

	for _, item := range list {
		if single := normalizeYield(item); single.Text != "" {
			candidates = append(candidates, single)
		}
	}

	var result []Yield

	for index, candidate := range candidates {
		redundant := false

		for other, kept := range candidates {
			if other == index {
				continue
			}

			longer := len(kept.Text) > len(candidate.Text) || (len(kept.Text) == len(candidate.Text) && other < index)
			if longer && (kept.Text == candidate.Text || strings.HasPrefix(kept.Text, candidate.Text+" ") ||
				bareNumber.MatchString(candidate.Text) && slices.Equal(yieldNumbers(kept.Text), yieldNumbers(candidate.Text))) {
				redundant = true
				break
			}
		}

		if !redundant {
			result = append(result, candidate)
		}
	}

	return result
}

var (
	bareNumber  = regexp.MustCompile(`^\d+(?:[.,/]\d+)?$`)
	yieldNumber = regexp.MustCompile(`\d+(?:[.,/]\d+)?`)
)

func yieldNumbers(text string) []string { return yieldNumber.FindAllString(text, -1) }
