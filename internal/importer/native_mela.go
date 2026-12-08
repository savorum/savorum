package importer

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
)

var melaNativeFields = nativeFieldSet(
	"id", "title", "text", "yield", "prepTime", "cookTime", "totalTime",
	"ingredients", "instructions", "notes", "link", "categories", "favorite",
	"images", "nutrition", "date", "wantToCook",
)

type melaAdapter struct{}

func (a melaAdapter) AvailableFormat() (Format, bool) { return a.Format(), true }

func (melaAdapter) Format() Format {
	return Format{
		InputKinds: []string{"file"},
		MediaTypes: []string{"application/json", "application/zip"},
		ID:         "mela",
		Name:       "Mela",
		Version:    "native",
		Extensions: []string{".melarecipes", ".melarecipe"},
		Capabilities: Capabilities{
			Collection: true, Images: true, SourceIdentity: true, Organization: true, Refresh: true,
		},
	}
}

func (melaAdapter) Probe(ctx context.Context, in Input) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{}
	}

	lowerName := strings.ToLower(in.Name)
	trimmed := bytes.TrimSpace(in.Data)

	if strings.HasSuffix(lowerName, ".melarecipes") || (bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) && zipContainsExtension(trimmed, ".melarecipe")) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Mela recipe archive"}
	}

	if isMelaJSON(trimmed) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Mela recipe fields"}
	}

	if strings.HasSuffix(lowerName, ".melarecipe") {
		return ProbeResult{Confidence: ConfidenceExtension, Reason: "Mela extension"}
	}

	return ProbeResult{}
}

func isMelaJSON(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("{")) {
		return false
	}

	obj, err := decodeNativeFields(data, jsonvalue.Float64Numbers)
	if err != nil {
		return false
	}

	hasTitle := obj["title"].Kind() == '"'
	hasIngredients := obj["ingredients"].Kind() == '"'
	hasInstructions := obj["instructions"].Kind() == '"'

	_, hasMelaKey := obj["prepTime"]
	if !hasMelaKey {
		_, hasMelaKey = obj["cookTime"]
	}

	if !hasMelaKey {
		_, hasMelaKey = obj["wantToCook"]
	}

	if !hasMelaKey {
		_, hasMelaKey = obj["totalTime"]
	}

	return hasTitle && (hasIngredients || hasInstructions) && hasMelaKey
}

func (melaAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	return importNativeRecipes(ctx, in, options, ".melarecipe", parseMelaRecipe)
}

func parseMelaRecipe(data []byte, fallbackName string) (ImportedRecipe, error) {
	raw, err := decodeNativeFields(data, jsonvalue.Float64Numbers)
	if err != nil {
		return ImportedRecipe{}, fmt.Errorf("decode Mela recipe: %w", err)
	}

	var item ImportedRecipe

	title := strings.TrimSpace(item.firstString(raw, "title"))
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName))
	}

	sourceID := strings.TrimSpace(item.firstString(raw, "id"))
	if sourceID == "" {
		sourceID = title
	}

	doc := sourceDoc("Mela", sourceID, title)
	doc.Description = strings.TrimSpace(item.firstString(raw, "text"))

	if yieldText := strings.TrimSpace(item.firstString(raw, "yield")); yieldText != "" {
		doc.Yields = []recipe.Yield{{Text: yieldText}}
	}

	if link := strings.TrimSpace(item.firstString(raw, "link")); link != "" {
		if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
			doc.Source.URL = link
		} else {
			doc.Source.Attribution = link
		}
	}

	setTimes(&doc, raw["prepTime"].Native(), raw["cookTime"].Native(), raw["totalTime"].Native())

	if ingText := item.firstString(raw, "ingredients"); ingText != "" {
		addNativeLines(&doc, splitHashGroups(ingText), ReadingLocale(doc))
	}

	if instText := item.firstString(raw, "instructions"); instText != "" {
		addDirections(&doc, splitHashGroups(instText))
	}

	if notes := strings.TrimSpace(item.firstString(raw, "notes")); notes != "" {
		doc.Notes = append(doc.Notes, notes)
	}

	item.Document = doc
	item.SourceKey = sourceID

	if fav, ok := nativeField(&item, raw, "favorite", (*jsonvalue.Value).AsBool); ok {
		item.LibraryMetadata.Favorite = &fav
	}

	for _, category := range item.stringList("categories", raw["categories"]) {
		name := strings.TrimSpace(category)
		if name != "" {
			item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(name), Name: name})
		}
	}

	if want, ok := nativeField(&item, raw, "wantToCook", (*jsonvalue.Value).AsBool); ok && want {
		item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: "want-to-cook", Name: "Want to Cook"})
	}

	if nutrition := strings.TrimSpace(item.firstString(raw, "nutrition")); nutrition != "" {
		addUnsupported(&item, "nutrition", nutrition)
	}

	attachBase64Images(&item, raw["images"])

	appendUnresolvedDiagnostic(&item)

	addUnknownNativeFields(&item, raw, melaNativeFields)

	return item, nil
}

// splitHashGroups splits Mela's newline-delimited sections where headings
// begin with "# ".
func splitHashGroups(text string) []nativeLineGroup {
	var groups nativeLineGroups

	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#")); strings.HasPrefix(trimmed, "#") && heading != "" {
			groups.heading(heading)
			continue
		}

		groups.line(trimmed)
	}

	return groups.done()
}

func attachBase64Images(item *ImportedRecipe, v *jsonvalue.Value) {
	if v.Kind() == '"' {
		v = jsonvalue.FromArray([]*jsonvalue.Value{v})
	}

	rawList, ok := v.AsArray()
	if !ok {
		if !absentNativeField(v) {
			item.unreadable("images", "expected a list of images")
		}

		return
	}

	var assets []EmbeddedAsset

	for i, entry := range rawList {
		encoded, ok := entry.AsString()
		if !ok {
			item.unreadable("images", fmt.Sprintf("image %d is not encoded text", i+1))
			continue
		}

		if strings.TrimSpace(encoded) == "" {
			continue
		}

		if _, after, hasComma := strings.Cut(encoded, ","); hasComma && strings.HasPrefix(encoded, "data:") {
			encoded = after
		}

		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil || len(decoded) == 0 {
			item.unreadable("images", fmt.Sprintf("image %d has invalid base64 data", i+1))
			continue
		}

		id := fmt.Sprintf("image-%d", i+1)
		assets = append(assets, embeddedAsset(id, "assets/"+id, decoded))
	}

	attachImages(item, assets)
}
