package importer

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
)

var mealieNativeFields = nativeFieldSet(
	"id", "slug", "name", "description", "org_url", "notes", "recipe_ingredient",
	"recipe_instructions", "prep_time", "cook_time", "total_time", "recipe_yield_quantity",
	"recipe_yield", "recipe_servings", "assets", "image", "rating", "recipe_category",
	"tags", "tools", "nutrition", "export_version", "format_version", "schema_version", "version",
)

type mealieAdapter struct{}

func (a mealieAdapter) AvailableFormat() (Format, bool) { return a.Format(), true }

func (mealieAdapter) Format() Format {
	return Format{InputKinds: []string{"file"}, MediaTypes: []string{"application/zip"}, ID: "mealie", Name: "Mealie", Version: "3", Extensions: []string{".zip"}, Capabilities: Capabilities{Collection: true, Images: true, SourceIdentity: true, Organization: true, Refresh: true}}
}

func (mealieAdapter) Probe(_ context.Context, in Input) ProbeResult {
	if zipContainsJSONKey(in.Data, `"recipe_ingredient"`) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Mealie recipe export"}
	}

	return ProbeResult{}
}

func (mealieAdapter) Import(_ context.Context, in Input, options Options) (ImportBatch, error) {
	out := ImportBatch{Source: ImportSource{Format: mealieAdapter{}.Format()}}
	sidecars := map[string]EmbeddedAsset{}

	var imageIDs []string

	err := readNativeZipBudget(in.Data, 1000, options.workBudget(nativeMaxArchive), func(name string, data []byte) error {
		if !strings.HasSuffix(name, ".json") {
			if asset := embeddedAsset(filepath.Base(name), name, data); strings.HasPrefix(asset.MediaType, "image/") {
				sidecars[asset.ID] = asset
			}

			return nil
		}

		fields, err := decodeNativeFields(data, jsonvalue.Float64Numbers)
		if err != nil {
			return fmt.Errorf("decode Mealie recipe %q: %w", name, err)
		}

		item, imageID := mealieRecipe(fields)
		imageIDs = append(imageIDs, imageID)
		out.Recipes = append(out.Recipes, item)

		return nil
	})

	for i := range out.Recipes {
		item := &out.Recipes[i]

		item.EmbeddedAssets = append(item.EmbeddedAssets, matchingSidecars(imageIDs[i], sidecars)...)
		if len(item.EmbeddedAssets) > 0 {
			attachEmbedded(&item.Document, item.EmbeddedAssets)
		}
	}

	return out, err
}

func mealieRecipe(fields jsonvalue.Object) (ImportedRecipe, string) {
	var item ImportedRecipe

	imageID := item.firstString(fields, "image")
	id := item.firstString(fields, "id", "slug")
	doc := sourceDoc("Mealie", id, item.firstString(fields, "name"))
	doc.Description = item.firstString(fields, "description")
	doc.Source.URL = item.firstString(fields, "org_url")
	doc.Source.Name = "Mealie"
	doc.Notes = item.stringList("notes", fields["notes"])
	addNativeLines(&doc, item.mealieIngredientGroups(fields["recipe_ingredient"]), "")
	addDirections(&doc, item.mealieInstructionGroups(fields["recipe_instructions"]))
	setTimes(&doc, fields["prep_time"].Native(), fields["cook_time"].Native(), fields["total_time"].Native())
	item.setMealieYield(&doc, fields)
	item.addMealieEquipment(&doc, fields["tools"])

	item.Document = doc
	item.SourceKey = id
	item.ImporterMetadata = map[string]any{"slug": fields["slug"].Native(), "image_id": imageID}
	item.EmbeddedAssets = item.embeddedFromValue(fields["assets"])
	addExportVersionMetadata(item.ImporterMetadata, fields)
	addMealieMetadata(&item, fields)
	addUnknownNativeFields(&item, fields, mealieNativeFields)

	return item, imageID
}

func (item *ImportedRecipe) mealieIngredientGroups(value *jsonvalue.Value) []nativeLineGroup {
	groups := make([]nativeLineGroup, 0)

	for _, ingredient := range item.objectList("recipe_ingredient", value, "display") {
		groups = append(groups, nativeLineGroup{
			title: item.firstString(ingredient, "title", "group"),
			lines: []string{item.firstString(ingredient, "display", "original_text", "note")},
		})
	}

	return groups
}

func (item *ImportedRecipe) mealieInstructionGroups(value *jsonvalue.Value) []nativeLineGroup {
	groups := make([]nativeLineGroup, 0)

	for _, instruction := range item.objectList("recipe_instructions", value, "text") {
		groups = append(groups, nativeLineGroup{
			title: item.firstString(instruction, "title"),
			lines: []string{item.firstString(instruction, "text", "summary")},
		})
	}

	return groups
}

func (item *ImportedRecipe) setMealieYield(doc *recipe.Document, fields jsonvalue.Object) {
	quantity, hasQuantity := nativeField(item, fields, "recipe_yield_quantity", (*jsonvalue.Value).AsFloat64)
	label := item.firstString(fields, "recipe_yield")
	servings, hasServings := nativeField(item, fields, "recipe_servings", (*jsonvalue.Value).AsFloat64)

	switch {
	case hasQuantity && quantity != 0:
		doc.Yields = append(doc.Yields, recipe.Yield{Text: strings.TrimSpace(strconv.FormatFloat(quantity, 'f', -1, 64) + " " + label)})
	case label != "":
		doc.Yields = append(doc.Yields, recipe.Yield{Text: label})
	}

	if hasServings && servings != 0 {
		doc.Yields = append(doc.Yields, recipe.Yield{Text: strconv.FormatFloat(servings, 'f', -1, 64) + " servings"})
	}
}

func (item *ImportedRecipe) addMealieEquipment(doc *recipe.Document, value *jsonvalue.Value) {
	for _, tool := range item.objectList("tools", value, "name") {
		if name := item.firstString(tool, "name"); name != "" {
			doc.Equipment = append(doc.Equipment, recipe.Equipment{Name: name})
		}
	}
}

func addMealieMetadata(item *ImportedRecipe, fields jsonvalue.Object) {
	importedRating(item, fields, "rating")

	for _, category := range item.stringList("recipe_category", fields["recipe_category"]) {
		item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "category", Name: category, SourceKey: category})
	}

	for _, tag := range item.objectList("tags", fields["tags"], "name") {
		if name := item.firstString(tag, "name"); name != "" {
			item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", Name: name, SourceKey: name})
		}
	}

	if nutrition, ok := fields["nutrition"]; ok && !absentNativeField(nutrition) {
		addUnsupported(item, "nutrition", fmt.Sprint(nutrition.Native()))
	}
}

func matchingSidecars(imageID string, sidecars map[string]EmbeddedAsset) []EmbeddedAsset {
	var matches []EmbeddedAsset

	if imageID == "" {
		return matches
	}

	for _, key := range slices.Sorted(maps.Keys(sidecars)) {
		if strings.HasPrefix(key, imageID) {
			matches = append(matches, sidecars[key])
		}
	}

	return matches
}
