package importer

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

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

func (a croutonAdapter) AvailableFormat() (Format, bool) { return a.Format(), true }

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

	obj, err := decodeNativeFields(data, jsonvalue.Float64Numbers)
	if err != nil {
		return false
	}

	hasUUID := obj["uuid"].Kind() == '"'
	hasName := obj["name"].Kind() == '"'
	hasSteps := obj["steps"].Kind() == '['
	_, hasCookingDuration := obj["cookingDuration"]
	_, hasWebLink := obj["webLink"]

	return hasUUID && hasName && (hasSteps || hasCookingDuration || hasWebLink)
}

func (croutonAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	return importNativeRecipes(ctx, in, options, ".crumb", parseCroutonRecipe)
}

func parseCroutonRecipe(data []byte, fallbackName string) (ImportedRecipe, error) {
	raw, err := decodeNativeFields(data, jsonvalue.Float64Numbers)
	if err != nil {
		return ImportedRecipe{}, fmt.Errorf("decode Crouton recipe: %w", err)
	}

	var item ImportedRecipe

	title := strings.TrimSpace(item.firstString(raw, "name"))
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName))
	}

	sourceID := strings.TrimSpace(item.firstString(raw, "uuid"))
	if sourceID == "" {
		sourceID = title
	}

	doc := sourceDoc("Crouton", sourceID, title)

	if serves, ok := nativeField(&item, raw, "serves", (*jsonvalue.Value).AsFloat64); ok && serves > 0 {
		doc.Yields = []recipe.Yield{{Text: strconv.FormatFloat(serves, 'f', -1, 64) + " servings"}}
	}

	if webLink := strings.TrimSpace(item.firstString(raw, "webLink")); webLink != "" {
		if strings.HasPrefix(webLink, "http://") || strings.HasPrefix(webLink, "https://") {
			doc.Source.URL = webLink
		} else {
			doc.Source.Attribution = webLink
		}
	}

	setTimes(&doc, raw["duration"].Native(), raw["cookingDuration"].Native(), nil)

	if ingGroups := item.croutonIngredientGroups(raw["ingredients"]); len(ingGroups) > 0 {
		addNativeLines(&doc, ingGroups, ReadingLocale(doc))
	}

	if stepGroups := item.croutonStepGroups(raw["steps"]); len(stepGroups) > 0 {
		addDirections(&doc, stepGroups)
	}

	if notes := strings.TrimSpace(item.firstString(raw, "notes")); notes != "" {
		doc.Notes = append(doc.Notes, notes)
	}

	item.Document = doc
	item.SourceKey = sourceID

	for _, tag := range item.stringList("tags", raw["tags"]) {
		name := strings.TrimSpace(tag)
		if name != "" {
			item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(name), Name: name})
		}
	}

	attachBase64Images(&item, raw["images"])

	appendUnresolvedDiagnostic(&item)

	addUnknownNativeFields(&item, raw, croutonNativeFields)

	return item, nil
}

func (item *ImportedRecipe) croutonIngredientGroups(v *jsonvalue.Value) []nativeLineGroup {
	var groups nativeLineGroups

	for _, entry := range item.croutonOrdered("ingredients", v, "name") {
		name := item.croutonIngredientName(entry)
		if isSection, _ := nativeField(item, entry, "isSection", (*jsonvalue.Value).AsBool); isSection {
			if name != "" {
				groups.heading(name)
			}

			continue
		}

		if name != "" {
			groups.line(item.formatCroutonIngredientLine(entry, name))
		}
	}

	return groups.done()
}

// croutonOrdered sorts entries by their "order" field.
func (item *ImportedRecipe) croutonOrdered(field string, v *jsonvalue.Value, textKey string) []jsonvalue.Object {
	items := item.objectList(field, v, textKey)
	positioned := true

	for _, entry := range items {
		if _, ok := nativeField(item, entry, "order", (*jsonvalue.Value).AsFloat64); !ok {
			positioned = false
		}
	}

	if !positioned {
		return items
	}

	sort.SliceStable(items, func(i, j int) bool {
		oi, _ := items[i]["order"].AsFloat64()
		oj, _ := items[j]["order"].AsFloat64()

		return oi < oj
	})

	return items
}

func (item *ImportedRecipe) croutonIngredientName(entry jsonvalue.Object) string {
	if name, ok := entry["ingredient"].AsString(); ok && strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}

	ingObj, _ := nativeField(item, entry, "ingredient", (*jsonvalue.Value).AsObject)
	if name := strings.TrimSpace(item.firstString(ingObj, "name")); name != "" {
		return name
	}

	return strings.TrimSpace(item.firstString(entry, "name"))
}

func (item *ImportedRecipe) formatCroutonIngredientLine(entry jsonvalue.Object, name string) string {
	var parts []string

	if qtyObj, ok := nativeField(item, entry, "quantity", (*jsonvalue.Value).AsObject); ok {
		if text, ok := qtyObj["amount"].AsString(); ok {
			parts = append(parts, strings.TrimSpace(text))
		} else if amount, ok := nativeField(item, qtyObj, "amount", (*jsonvalue.Value).AsFloat64); ok && amount > 0 {
			parts = append(parts, strconv.FormatFloat(amount, 'f', -1, 64))
		}

		if unit := croutonUnitText(item.firstString(qtyObj, "quantityType")); unit != "" {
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

func (item *ImportedRecipe) croutonStepGroups(v *jsonvalue.Value) []nativeLineGroup {
	var groups nativeLineGroups

	for _, entry := range item.croutonOrdered("steps", v, "step") {
		text := strings.TrimSpace(item.firstString(entry, "step", "text"))
		if isSection, _ := nativeField(item, entry, "isSection", (*jsonvalue.Value).AsBool); isSection && text != "" {
			groups.heading(text)
		} else if text != "" {
			groups.line(text)
		}
	}

	return groups.done()
}
