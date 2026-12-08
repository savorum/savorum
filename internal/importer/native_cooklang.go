package importer

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"
)

type cooklangAdapter struct{}

func (a cooklangAdapter) AvailableFormat() (Format, bool) { return a.Format(), true }

func (cooklangAdapter) Format() Format {
	return Format{
		InputKinds: []string{"file"},
		MediaTypes: []string{"text/plain", "application/zip"},
		ID:         "cooklang",
		Name:       "Cooklang",
		Version:    "1",
		Extensions: []string{".cook"},
		Capabilities: Capabilities{
			Collection: true, Images: true, StructuredIngredients: true, StructuredInstructions: true, SourceIdentity: true, Organization: true,
		},
	}
}

var (
	cooklangBlockComment = regexp.MustCompile(`\[-[\s\S]*?-\]`)
	cooklangImageTypes   = []string{".jpg", ".jpeg", ".png", ".webp"}
)

func (cooklangAdapter) Probe(ctx context.Context, in Input) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{}
	}

	lowerName := strings.ToLower(in.Name)
	trimmed := bytes.TrimSpace(in.Data)

	if bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) && zipContainsExtension(trimmed, ".cook") {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Cooklang archive"}
	}

	if strings.HasSuffix(lowerName, ".cook") {
		return ProbeResult{Confidence: ConfidenceExact, Reason: "Cooklang .cook file"}
	}

	if looksLikeCooklang(string(trimmed)) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Cooklang markup syntax"}
	}

	return ProbeResult{}
}

func looksLikeCooklang(text string) bool {
	if len(text) == 0 || strings.HasPrefix(text, "{") || strings.HasPrefix(text, "<") {
		return false
	}

	hasMetadata := strings.Contains(text, "\n>>") || strings.HasPrefix(text, ">>")
	hasIngredientBraces := strings.Contains(text, "@") && strings.Contains(text, "{") && strings.Contains(text, "}")
	hasCookwareOrTimer := (strings.Contains(text, "#") || strings.Contains(text, "~")) && strings.Contains(text, "{")

	return (hasIngredientBraces && (hasMetadata || hasCookwareOrTimer || strings.Contains(text, "%")))
}

func (cooklangAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	trimmed := bytes.TrimSpace(in.Data)
	if !bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) {
		return ImportBatch{Recipes: []ImportedRecipe{parseCooklangRecipe(string(in.Data), filepath.Base(in.Name), nil)}}, nil
	}

	var recipes []string

	files := map[string][]byte{}
	images := map[string]string{}

	err := readNativeZipBudget(trimmed, 5000, options.workBudget(nativeMaxArchive), func(name string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		lower := strings.ToLower(name)

		switch {
		case strings.HasSuffix(lower, ".cook"):
			recipes = append(recipes, name)
		case slices.Contains(cooklangImageTypes, path.Ext(lower)):
			images[lower] = name
		default:
			return nil
		}

		files[name] = data

		return nil
	})
	if err != nil {
		return ImportBatch{}, err
	}

	if len(recipes) == 0 {
		return ImportBatch{}, fmt.Errorf("archive contains no .cook files")
	}

	var out ImportBatch
	for _, name := range recipes {
		out.Recipes = append(out.Recipes, parseCooklangRecipe(string(files[name]), name, cooklangImages(name, images, files)))
	}

	return out, nil
}

// cooklangImages finds the photographs Cooklang keeps beside a recipe file:
// "Name.jpg" for the recipe and "Name.N.jpg" for its steps.
func cooklangImages(recipePath string, images map[string]string, files map[string][]byte) []EmbeddedAsset {
	stem := strings.ToLower(strings.TrimSuffix(recipePath, path.Ext(recipePath)))

	var names []string

	for _, extension := range cooklangImageTypes {
		if name, ok := images[stem+extension]; ok {
			names = append(names, name)
		}
	}

	type stepImage struct {
		number int
		name   string
	}

	var steps []stepImage

	for lower, name := range images {
		suffix, found := strings.CutPrefix(strings.TrimSuffix(lower, path.Ext(lower)), stem+".")
		if number, err := strconv.Atoi(suffix); found && err == nil && number >= 0 {
			steps = append(steps, stepImage{number, name})
		}
	}

	slices.SortFunc(steps, func(left, right stepImage) int {
		return cmp.Or(cmp.Compare(left.number, right.number), strings.Compare(left.name, right.name))
	})

	for _, step := range steps {
		names = append(names, step.name)
	}

	var assets []EmbeddedAsset

	for _, name := range names {
		id := fmt.Sprintf("image-%d", len(assets)+1)
		if asset := embeddedAsset(id, "assets/"+id, files[name]); strings.HasPrefix(asset.MediaType, "image/") {
			assets = append(assets, asset)
		}
	}

	return assets
}

func parseCooklangRecipe(raw, filePath string, images []EmbeddedAsset) ImportedRecipe {
	cleaned := strings.ReplaceAll(raw, "\r\n", "\n")
	cleaned = cooklangBlockComment.ReplaceAllString(cleaned, "")

	metadata, body := extractCooklangMetadata(cleaned)

	item := ImportedRecipe{}
	buildCooklangDocument(&item, metadata, filePath)
	parseCooklangBody(&item, body)

	for _, tag := range metadata.values("tags") {
		item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(tag), Name: tag})
	}

	attachImages(&item, images)

	fields := make(jsonvalue.Object, len(metadata))
	for key, values := range metadata {
		texts := make([]string, len(values))
		for i, value := range values {
			texts[i] = value.text
		}

		fields[key] = jsonvalue.FromString(strings.Join(texts, ", "))
	}

	addUnknownNativeFields(&item, fields, cooklangMetadataKeys)
	appendUnresolvedDiagnostic(&item)

	return item
}
