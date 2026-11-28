package importer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/savorum/savorum/internal/recipe"
)

var melaNativeFields = nativeFieldSet(
	"id", "title", "text", "yield", "prepTime", "cookTime", "totalTime",
	"ingredients", "instructions", "notes", "link", "categories", "favorite",
	"images", "nutrition", "date", "wantToCook",
)

type melaAdapter struct{}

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

	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return false
	}

	_, hasTitle := obj["title"].(string)
	_, hasIngredients := obj["ingredients"].(string)
	_, hasInstructions := obj["instructions"].(string)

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

func zipContainsExtension(data []byte, ext string) bool {
	found := false
	_ = readNativeZip(data, 5000, func(name string, _ []byte) error {
		if strings.HasSuffix(strings.ToLower(name), ext) {
			found = true
			return errStopProbe
		}

		return nil
	})

	return found
}

var errStopProbe = fmt.Errorf("probe matched")

func (melaAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	var out ImportBatch

	budget := options.workBudget(nativeMaxArchive)
	trimmed := bytes.TrimSpace(in.Data)

	if bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) {
		err := readNativeZipBudget(trimmed, 5000, budget, func(name string, data []byte) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			if !strings.HasSuffix(strings.ToLower(name), ".melarecipe") {
				return nil
			}

			item, parseErr := parseMelaRecipe(data, name)
			if parseErr != nil {
				return parseErr
			}

			out.Recipes = append(out.Recipes, item)

			return nil
		})
		if err != nil {
			return ImportBatch{}, err
		}

		if len(out.Recipes) == 0 {
			return ImportBatch{}, fmt.Errorf("archive contains no Mela recipes")
		}

		return out, nil
	}

	item, err := parseMelaRecipe(trimmed, in.Name)
	if err != nil {
		return ImportBatch{}, err
	}

	out.Recipes = append(out.Recipes, item)

	return out, nil
}

func parseMelaRecipe(data []byte, fallbackName string) (ImportedRecipe, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return ImportedRecipe{}, fmt.Errorf("decode Mela recipe: %w", err)
	}

	title := strings.TrimSpace(firstString(raw, "title"))
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName))
	}

	sourceID := strings.TrimSpace(firstString(raw, "id"))
	if sourceID == "" {
		sourceID = title
	}

	doc := sourceDoc("Mela", sourceID, title)
	doc.Description = strings.TrimSpace(firstString(raw, "text"))

	if yieldText := strings.TrimSpace(firstString(raw, "yield")); yieldText != "" {
		doc.Yields = []recipe.Yield{{Text: yieldText}}
	}

	if link := strings.TrimSpace(firstString(raw, "link")); link != "" {
		if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
			doc.Source.URL = link
		} else {
			doc.Source.Attribution = link
		}
	}

	setTimes(&doc, raw["prepTime"], raw["cookTime"], raw["totalTime"])

	if ingText := firstString(raw, "ingredients"); ingText != "" {
		addNativeLines(&doc, splitHashGroups(ingText), ReadingLocale(doc))
	}

	if instText := firstString(raw, "instructions"); instText != "" {
		addDirections(&doc, splitHashGroups(instText))
	}

	if notes := strings.TrimSpace(firstString(raw, "notes")); notes != "" {
		doc.Notes = append(doc.Notes, notes)
	}

	item := ImportedRecipe{
		Document:  doc,
		SourceKey: sourceID,
	}

	if fav, ok := raw["favorite"].(bool); ok && fav {
		item.LibraryMetadata.Favorite = &fav
	}

	for _, category := range stringSlice(raw["categories"]) {
		name := strings.TrimSpace(category)
		if name != "" {
			item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(name), Name: name})
		}
	}

	if want, ok := raw["wantToCook"].(bool); ok && want {
		item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: "want-to-cook", Name: "Want to Cook"})
	}

	if nutrition := strings.TrimSpace(firstString(raw, "nutrition")); nutrition != "" {
		addUnsupported(&item, "nutrition", nutrition)
	}

	if assets := melaBase64Images(raw["images"]); len(assets) > 0 {
		attachEmbedded(&item.Document, assets)
		item.EmbeddedAssets = assets
		item.PortableAssetReferences = true
	}

	if targets := unresolvedIngredientTargets(item.Document); len(targets) > 0 {
		count := len(targets)
		item.Diagnostics = append(item.Diagnostics, Diagnostic{
			Code: "ingredient-review-required", Class: DiagnosticActionable,
			Severity: SeverityWarning, Area: "ingredients", Count: count, Targets: targets,
			Message: fmt.Sprintf("Review %d ambiguous ingredient %s.", count, plural(count, "amount", "amounts")),
		})
	}

	addUnknownNativeFields(&item, raw, melaNativeFields)

	return item, nil
}

// splitHashGroups splits Mela's newline-delimited sections where headings
// begin with "# ".
func splitHashGroups(text string) []nativeLineGroup {
	var groups []nativeLineGroup

	current := nativeLineGroup{}

	flush := func() {
		if len(current.lines) > 0 {
			groups = append(groups, current)
		}

		current = nativeLineGroup{}
	}

	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "#") {
			heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if heading != "" {
				flush()

				current.title = heading

				continue
			}
		}

		current.lines = append(current.lines, trimmed)
	}

	flush()

	return groups
}

func melaBase64Images(v any) []EmbeddedAsset {
	rawList, ok := v.([]any)
	if !ok {
		return nil
	}

	var assets []EmbeddedAsset

	for i, entry := range rawList {
		encoded, ok := entry.(string)
		if !ok || strings.TrimSpace(encoded) == "" {
			continue
		}

		if _, after, hasComma := strings.Cut(encoded, ","); hasComma && strings.HasPrefix(encoded, "data:") {
			encoded = after
		}

		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil || len(decoded) == 0 {
			continue
		}

		media := sniffImageMedia(decoded)
		sum := sha256.Sum256(decoded)
		id := fmt.Sprintf("image-%d", i+1)
		assets = append(assets, EmbeddedAsset{
			ID:        id,
			Path:      "assets/" + id,
			MediaType: media,
			SHA256:    fmt.Sprintf("%x", sum),
			Bytes:     decoded,
		})
	}

	return assets
}
