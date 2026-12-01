package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/recipe"
)

var croutonNativeFields = nativeFieldSet(
	"uuid", "name", "serves", "duration", "cookingDuration", "webLink", "notes",
	"tags", "ingredients", "steps", "images", "defaultScale", "nutritionalInfo",
	"folderIDs", "isPublicRecipe",
)

var croutonUnitNames = map[string]string{
	"CUP":         "cup",
	"TABLESPOON":  "tbsp",
	"TEASPOON":    "tsp",
	"GRAM":        "g",
	"KILOGRAM":    "kg",
	"MILLILITER":  "ml",
	"LITER":       "l",
	"OUNCE":       "oz",
	"POUND":       "lb",
	"PINCH":       "pinch",
	"FLUID_OUNCE": "fl oz",
	"PINT":        "pint",
	"QUART":       "quart",
	"GALLON":      "gallon",
	"ITEM":        "",
}

type croutonAdapter struct{}

func (croutonAdapter) Format() Format {
	return Format{
		InputKinds: []string{"file"},
		MediaTypes: []string{"application/json", "application/zip"},
		ID:         "crouton",
		Name:       "Crouton",
		Version:    "native",
		Extensions: []string{".crumb"},
		Capabilities: Capabilities{
			Collection: true, Images: true, SourceIdentity: true, Organization: true, Refresh: true,
		},
	}
}

func (croutonAdapter) Probe(ctx context.Context, in Input) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{}
	}

	lowerName := strings.ToLower(in.Name)
	trimmed := bytes.TrimSpace(in.Data)

	if bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) && zipContainsExtension(trimmed, ".crumb") {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Crouton recipe archive"}
	}

	if isCroutonJSON(trimmed) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Crouton recipe fields"}
	}

	if strings.HasSuffix(lowerName, ".crumb") {
		return ProbeResult{Confidence: ConfidenceExtension, Reason: "Crouton .crumb extension"}
	}

	return ProbeResult{}
}

func isCroutonJSON(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("{")) {
		return false
	}

	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return false
	}

	_, hasUUID := obj["uuid"].(string)
	_, hasName := obj["name"].(string)
	_, hasSteps := obj["steps"].([]any)
	_, hasCookingDuration := obj["cookingDuration"]
	_, hasWebLink := obj["webLink"]

	return hasUUID && hasName && (hasSteps || hasCookingDuration || hasWebLink)
}

func (croutonAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	return importNativeRecipes(ctx, in, options, ".crumb", parseCroutonRecipe)
}

func parseCroutonRecipe(data []byte, fallbackName string) (ImportedRecipe, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return ImportedRecipe{}, fmt.Errorf("decode Crouton recipe: %w", err)
	}

	title := strings.TrimSpace(firstString(raw, "name"))
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName))
	}

	sourceID := strings.TrimSpace(firstString(raw, "uuid"))
	if sourceID == "" {
		sourceID = title
	}

	doc := sourceDoc("Crouton", sourceID, title)

	if serves, ok := raw["serves"].(float64); ok && serves > 0 {
		doc.Yields = []recipe.Yield{{Text: strconv.FormatFloat(serves, 'f', -1, 64) + " servings"}}
	}

	if webLink := strings.TrimSpace(firstString(raw, "webLink")); webLink != "" {
		if strings.HasPrefix(webLink, "http://") || strings.HasPrefix(webLink, "https://") {
			doc.Source.URL = webLink
		} else {
			doc.Source.Attribution = webLink
		}
	}

	setTimes(&doc, raw["duration"], raw["cookingDuration"], nil)

	if ingGroups := croutonIngredientGroups(raw["ingredients"]); len(ingGroups) > 0 {
		addNativeLines(&doc, ingGroups, ReadingLocale(doc))
	}

	if stepGroups := croutonStepGroups(raw["steps"]); len(stepGroups) > 0 {
		addDirections(&doc, stepGroups)
	}

	if notes := strings.TrimSpace(firstString(raw, "notes")); notes != "" {
		doc.Notes = append(doc.Notes, notes)
	}

	item := ImportedRecipe{
		Document:  doc,
		SourceKey: sourceID,
	}

	for _, tag := range stringSlice(raw["tags"]) {
		name := strings.TrimSpace(tag)
		if name != "" {
			item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(name), Name: name})
		}
	}

	attachImages(&item, melaBase64Images(raw["images"]))

	appendUnresolvedDiagnostic(&item)

	addUnknownNativeFields(&item, raw, croutonNativeFields)

	return item, nil
}

func croutonIngredientGroups(v any) []nativeLineGroup {
	var groups nativeLineGroups

	for _, entry := range croutonOrdered(v) {
		name := croutonIngredientName(entry)
		if isSection, _ := entry["isSection"].(bool); isSection {
			if name != "" {
				groups.heading(name)
			}

			continue
		}

		if name != "" {
			groups.line(formatCroutonIngredientLine(entry, name))
		}
	}

	return groups.done()
}

// croutonOrdered sorts entries by their "order" field.
func croutonOrdered(v any) []map[string]any {
	items := arrayMaps(v)
	sort.SliceStable(items, func(i, j int) bool {
		oi, _ := items[i]["order"].(float64)
		oj, _ := items[j]["order"].(float64)

		return oi < oj
	})

	return items
}

func croutonIngredientName(entry map[string]any) string {
	ingObj, _ := entry["ingredient"].(map[string]any)
	if name := strings.TrimSpace(firstString(ingObj, "name")); name != "" {
		return name
	}

	return strings.TrimSpace(firstString(entry, "name"))
}

func formatCroutonIngredientLine(entry map[string]any, name string) string {
	var parts []string

	if qtyObj, ok := entry["quantity"].(map[string]any); ok {
		if amount, ok := qtyObj["amount"].(float64); ok && amount > 0 {
			parts = append(parts, strconv.FormatFloat(amount, 'f', -1, 64))
		}

		if unit := croutonUnitText(firstString(qtyObj, "quantityType")); unit != "" {
			parts = append(parts, unit)
		}
	}

	parts = append(parts, name)

	return strings.Join(parts, " ")
}

func croutonUnitText(rawUnit string) string {
	trimmed := strings.TrimSpace(rawUnit)
	if trimmed == "" {
		return ""
	}

	if mapped, ok := croutonUnitNames[strings.ToUpper(trimmed)]; ok {
		return mapped
	}

	return strings.ToLower(strings.ReplaceAll(trimmed, "_", " "))
}

func croutonStepGroups(v any) []nativeLineGroup {
	var groups nativeLineGroups

	for _, entry := range croutonOrdered(v) {
		text := strings.TrimSpace(firstString(entry, "step", "text"))
		if isSection, _ := entry["isSection"].(bool); isSection && text != "" {
			groups.heading(text)
		} else if text != "" {
			groups.line(text)
		}
	}

	return groups.done()
}
