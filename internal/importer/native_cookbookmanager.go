package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"
)

const (
	cookbookManagerMaxArchiveBytes    = 64 << 20
	cookbookManagerMaxRecipeBytes     = 4 << 20
	cookbookManagerMaxExpandedBytes   = 64 << 20
	cookbookManagerMaxDirectoryBytes  = 8 << 20
	cookbookManagerMaxArchiveEntries  = 1_000
	cookbookManagerMaxArchiveRecipes  = 500
	cookbookManagerMaxCompressionRate = 200
)

type cookbookManagerExport struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Servings    string   `yaml:"servings"`
	Source      string   `yaml:"source"`
	Image       string   `yaml:"image"`
	PrepTime    string   `yaml:"prep_time"`
	CookTime    string   `yaml:"cook_time"`
	Video       string   `yaml:"video"`
	Favorite    string   `yaml:"favorite"`
	OnFavorites string   `yaml:"on_favorites"`
	CookCount   int      `yaml:"cook_count"`
	Images      []string `yaml:"images"`
	Keywords    string   `yaml:"keywords"`
	Tags        []string `yaml:"tags"`
	Nutrition   string   `yaml:"nutrition"`
	Ingredients []string `yaml:"ingredients"`
	Directions  []string `yaml:"directions"`
	ExportedBy  string   `yaml:"exportedBy"`
}

var cookbookManagerSourceIDPattern = regexp.MustCompile(`_([0-9]+)\.(?:ya?ml)$`)

// decodeCookbookManagerRecipe converts one YAML export. The filename supplies CookbookManager's
// stable numeric identity because the YAML body does not include it.
func decodeCookbookManagerRecipe(data []byte, filename string) (recipe.Document, error) {
	source, err := readCookbookManagerExport(data, filename)
	if err != nil {
		return recipe.Document{}, err
	}

	return cookbookManagerDocument(source, filename)
}

func readCookbookManagerExport(data []byte, filename string) (cookbookManagerExport, error) {
	if len(data) == 0 || len(data) > cookbookManagerMaxRecipeBytes {
		return cookbookManagerExport{}, fmt.Errorf("CookbookManager recipe %q is empty or too large", filename)
	}

	var source cookbookManagerExport

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(false)

	if err := decoder.Decode(&source); err != nil {
		return cookbookManagerExport{}, fmt.Errorf("read CookbookManager YAML %q: %w", filename, err)
	}

	return source, nil
}

func cookbookManagerDocument(source cookbookManagerExport, filename string) (recipe.Document, error) {
	title := strings.TrimSpace(source.Name)
	if title == "" {
		return recipe.Document{}, fmt.Errorf("CookbookManager recipe %q has no name", filename)
	}

	sourceID := cookbookManagerSourceID(filename, title, source.Source)

	document := recipe.Document{
		SchemaVersion: recipe.CurrentDocumentSchemaVersion,
		ID:            recipe.RecipeID("cookbook." + sourceID),
		Title:         title,
		Description:   strings.TrimSpace(source.Description),
		Source: &recipe.Source{
			Name:        cookbookManagerSourceName(source.Source),
			URL:         cookbookManagerSourceURL(source.Source),
			Application: "CookbookManager.com",
			SourceID:    sourceID,
			Attribution: strings.TrimSpace(source.ExportedBy),
		},
		Yields:   cookbookManagerYields(source.Servings),
		Times:    cookbookManagerTimes(source.PrepTime, source.CookTime),
		Keywords: cookbookManagerKeywords(source.Keywords, source.Tags),
		Extensions: map[string]any{"x-cookbookmanager": map[string]any{
			"image_url": strings.TrimSpace(source.Image), "video_url": strings.TrimSpace(source.Video),
			"images": source.Images,
		}},
	}
	if nutrition := strings.TrimSpace(source.Nutrition); nutrition != "" {
		document.Notes = []string{"Nutrition (as exported):\n" + nutrition}
	}

	var ingredientSections []recipe.IngredientSection

	currentIngredients := recipe.IngredientSection{}

	for index, line := range source.Ingredients {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if isCookbookManagerHeading(line) {
			if len(currentIngredients.Ingredients) > 0 {
				ingredientSections = append(ingredientSections, currentIngredients)
				currentIngredients = recipe.IngredientSection{}
			}

			currentIngredients.Title = cookbookManagerHeadingText(line)

			continue
		}

		id := "i" + cookbookManagerHash(fmt.Sprintf("%s|ingredient|%d|%s", sourceID, index, line))
		// CookbookManager's YAML vocabulary is English but it does not retain a
		// recipe's regional measurement convention. Language-level aliases such
		// as g, kg, oz, lb, and tsp are therefore safe to resolve; region-bound
		// cup and tablespoon identities remain visibly unresolved for review.
		currentIngredients.Ingredients = append(currentIngredients.Ingredients, ingredientparser.Parse(line, id, ingredientparser.AliasLanguage))
	}

	if len(currentIngredients.Ingredients) > 0 {
		ingredientSections = append(ingredientSections, currentIngredients)
	}

	for index := range ingredientSections {
		ingredientSections[index].ID = "s" + cookbookManagerHash(fmt.Sprintf("%s|ingredients|%d|%s", sourceID, index, ingredientSections[index].Title))
	}

	document.IngredientSections = ingredientSections

	var instructionSections []recipe.InstructionSection

	currentInstructions := recipe.InstructionSection{}

	for index, line := range source.Directions {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if isCookbookManagerHeading(line) {
			if len(currentInstructions.Steps) > 0 {
				instructionSections = append(instructionSections, currentInstructions)
				currentInstructions = recipe.InstructionSection{}
			}

			currentInstructions.Title = cookbookManagerHeadingText(line)

			continue
		}

		currentInstructions.Steps = append(currentInstructions.Steps, recipe.Step{ID: fmt.Sprintf("p%s%d", cookbookManagerHash(sourceID+"|step"), index+1), Text: line})
	}

	if len(currentInstructions.Steps) > 0 {
		instructionSections = append(instructionSections, currentInstructions)
	}

	for index := range instructionSections {
		instructionSections[index].ID = "n" + cookbookManagerHash(fmt.Sprintf("%s|method|%d|%s", sourceID, index, instructionSections[index].Title))
	}

	if len(document.IngredientSections) == 0 || len(instructionSections) == 0 {
		return recipe.Document{}, fmt.Errorf("CookbookManager recipe %q needs at least one ingredient and direction", filename)
	}

	document.InstructionSections = instructionSections

	return recipe.ReconcileTimings(document), nil
}

// cookbookManagerLibraryMetadata reads application-library facts from the export without
// adding them to the portable recipe document. Import adapters own source
// interpretation; the shared import service owns Savorum persistence.
func cookbookManagerLibraryMetadata(data []byte, filename string) (favorite bool, cookCount int, err error) {
	source, err := readCookbookManagerExport(data, filename)
	if err != nil {
		return false, 0, err
	}

	return strings.EqualFold(source.Favorite, "yes") || strings.EqualFold(source.OnFavorites, "yes"), max(source.CookCount, 0), nil
}

// cookbookManagerArchiveRecipe combines a decoded document with CookbookManager library metadata.
type cookbookManagerArchiveRecipe struct {
	Document  recipe.Document
	Favorite  bool
	CookCount int
}

// decodeCookbookManagerArchive applies one aggregate hostile-archive policy
// and observes cancellation before opening or decoding each member.
func decodeCookbookManagerArchive(ctx context.Context, data []byte) ([]cookbookManagerArchiveRecipe, error) {
	if len(data) == 0 || len(data) > cookbookManagerMaxArchiveBytes {
		return nil, fmt.Errorf("CookbookManager ZIP is empty or too large")
	}

	if err := archivepolicy.Preflight(data, cookbookManagerMaxArchiveEntries, cookbookManagerMaxDirectoryBytes); err != nil {
		return nil, fmt.Errorf("CookbookManager ZIP directory exceeds the import policy")
	}

	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("read CookbookManager ZIP: %w", err)
	}

	entries, err := cookbookManagerArchiveMembers(ctx, reader.File)
	if err != nil {
		return nil, err
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	documents := make([]cookbookManagerArchiveRecipe, 0, len(entries))

	var expanded int64

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		name := filepath.ToSlash(entry.Name)

		opened, err := entry.Open()
		if err != nil {
			return nil, fmt.Errorf("open CookbookManager ZIP member %q: %w", name, err)
		}

		body, readErr := io.ReadAll(io.LimitReader(opened, cookbookManagerMaxRecipeBytes+1))

		closeErr := opened.Close()
		if readErr != nil || closeErr != nil || len(body) > cookbookManagerMaxRecipeBytes {
			return nil, fmt.Errorf("read CookbookManager ZIP member %q", name)
		}

		expanded += int64(len(body))
		if expanded > cookbookManagerMaxExpandedBytes {
			return nil, fmt.Errorf("CookbookManager ZIP expands beyond the import policy")
		}

		source, err := readCookbookManagerExport(body, filepath.Base(name))
		if err != nil {
			return nil, err
		}

		document, err := cookbookManagerDocument(source, filepath.Base(name))
		if err != nil {
			return nil, err
		}

		favorite := strings.EqualFold(source.Favorite, "yes") || strings.EqualFold(source.OnFavorites, "yes")
		cookCount := max(source.CookCount, 0)
		documents = append(documents, cookbookManagerArchiveRecipe{Document: document, Favorite: favorite, CookCount: cookCount})
	}

	if len(documents) == 0 {
		return nil, fmt.Errorf("CookbookManager ZIP contains no YAML recipes")
	}

	return documents, nil
}

func cookbookManagerArchiveMembers(ctx context.Context, files []*zip.File) ([]*zip.File, error) {
	entries := make([]*zip.File, 0, min(len(files), cookbookManagerMaxArchiveRecipes))
	seen := make(map[string]struct{}, min(len(files), cookbookManagerMaxArchiveRecipes))

	var declaredExpanded uint64

	for _, entry := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		name := strings.ReplaceAll(entry.Name, "\\", "/")
		lower := strings.ToLower(name)

		if entry.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") || (!strings.HasSuffix(lower, ".yml") && !strings.HasSuffix(lower, ".yaml")) {
			continue
		}

		clean := path.Clean(name)
		if clean != name || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) || strings.ContainsRune(clean, 0) || (len(clean) >= 2 && clean[1] == ':') {
			return nil, fmt.Errorf("unsafe CookbookManager ZIP member path %q", entry.Name)
		}

		key := norm.NFC.String(cases.Fold().String(norm.NFC.String(clean)))
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("duplicate CookbookManager ZIP member %q", entry.Name)
		}

		seen[key] = struct{}{}

		if entry.UncompressedSize64 > cookbookManagerMaxRecipeBytes {
			return nil, fmt.Errorf("CookbookManager ZIP member %q is too large", name)
		}

		if entry.CompressedSize64 > 0 && entry.UncompressedSize64/entry.CompressedSize64 > cookbookManagerMaxCompressionRate {
			return nil, fmt.Errorf("CookbookManager ZIP member %q expands beyond the import policy", name)
		}

		if entry.UncompressedSize64 > uint64(cookbookManagerMaxExpandedBytes)-declaredExpanded {
			return nil, fmt.Errorf("CookbookManager ZIP expands beyond the import policy")
		}

		declaredExpanded += entry.UncompressedSize64
		entries = append(entries, entry)

		if len(entries) > cookbookManagerMaxArchiveRecipes {
			return nil, fmt.Errorf("CookbookManager ZIP contains more than %d recipes", cookbookManagerMaxArchiveRecipes)
		}
	}

	return entries, nil
}

func isCookbookManagerHeading(value string) bool {
	trimmed := strings.TrimSpace(value)
	return len(trimmed) > 1 && len(trimmed) <= 100 && strings.HasSuffix(trimmed, ":") && !strings.ContainsAny(strings.TrimSuffix(trimmed, ":"), ".!?")
}

func cookbookManagerHeadingText(value string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), ":"))
}

func cookbookManagerSourceID(filename, title, source string) string {
	if match := cookbookManagerSourceIDPattern.FindStringSubmatch(filename); len(match) == 2 {
		return match[1]
	}

	return cookbookManagerHash(title + "|" + source)
}

func cookbookManagerHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%x", digest[:8])
}

func cookbookManagerSourceURL(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://") {
		return value
	}

	return ""
}

func cookbookManagerSourceName(value string) string {
	if cookbookManagerSourceURL(value) != "" {
		return "Original recipe"
	}

	return strings.TrimSpace(value)
}

func cookbookManagerYields(value string) []recipe.Yield {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	return []recipe.Yield{{Text: value}}
}

func cookbookManagerTimes(prep, cook string) *recipe.Times {
	prep, cook = strings.TrimSpace(prep), strings.TrimSpace(cook)
	if prep == "" && cook == "" {
		return nil
	}

	times := &recipe.Times{}
	if prep != "" {
		times.Prep = &recipe.DurationExpression{Value: prep}
	}

	if cook != "" {
		times.Cook = &recipe.DurationExpression{Value: cook}
	}

	return times
}

func cookbookManagerKeywords(value string, tags []string) []string {
	seen := map[string]bool{}

	var result []string

	for _, entry := range append(strings.Split(value, ","), tags...) {
		entry = strings.TrimSpace(entry)

		key := strings.ToLower(entry)
		if entry == "" || seen[key] {
			continue
		}

		seen[key] = true

		result = append(result, entry)
	}

	return result
}

type cookbookManagerAdapter struct{}

func (cookbookManagerAdapter) Format() Format {
	return Format{InputKinds: []string{"file"}, MediaTypes: []string{"application/yaml", "application/zip"}, ID: "cookbookmanager-yaml", Name: "CookbookManager.com", Version: "1", Extensions: []string{".yml", ".yaml", ".zip"}, Capabilities: Capabilities{
		Collection: true, Images: true, StructuredIngredients: true, StructuredInstructions: true,
		SourceIdentity: true, Organization: true, Refresh: true,
	}}
}

func (adapter cookbookManagerAdapter) Probe(_ context.Context, input Input) ProbeResult {
	trimmed := bytes.TrimSpace(input.Data)
	if bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) && zipContainsCookbookManagerYAML(trimmed) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "archive contains CookbookManager YAML recipes"}
	}

	if (bytes.Contains(trimmed, []byte("\ningredients:")) || bytes.HasPrefix(trimmed, []byte("ingredients:"))) &&
		(bytes.Contains(trimmed, []byte("\ndirections:")) || bytes.HasPrefix(trimmed, []byte("directions:"))) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "CookbookManager recipe fields are present"}
	}

	return ProbeResult{Confidence: extensionConfidence(adapter.Format(), input.Name), Reason: "filename extension"}
}

func zipContainsCookbookManagerYAML(data []byte) bool {
	if archivepolicy.Preflight(data, 10_000, 8<<20) != nil {
		return false
	}

	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}

	for _, entry := range archive.File {
		name := strings.ToLower(filepath.ToSlash(entry.Name))
		if !entry.FileInfo().IsDir() && (strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) {
			return true
		}
	}

	return false
}

func (cookbookManagerAdapter) Import(ctx context.Context, input Input, _ Options) (ImportBatch, error) {
	data, filename := input.Data, inputName(input)

	var documents []recipe.Document

	metadata := map[recipe.RecipeID]struct {
		favorite  bool
		cookCount int
	}{}

	switch strings.ToLower(filepath.Ext(filename)) {
	case ".yml", ".yaml":
		document, err := decodeCookbookManagerRecipe(data, filepath.Base(filename))
		if err != nil {
			return ImportBatch{}, err
		}

		documents = []recipe.Document{document}

		favorite, cookCount, err := cookbookManagerLibraryMetadata(data, filepath.Base(filename))
		if err != nil {
			return ImportBatch{}, err
		}

		metadata[document.ID] = struct {
			favorite  bool
			cookCount int
		}{favorite, cookCount}
	case ".zip":
		imports, err := decodeCookbookManagerArchive(ctx, data)
		if err != nil {
			return ImportBatch{}, err
		}

		for _, imported := range imports {
			documents = append(documents, imported.Document)
			metadata[imported.Document.ID] = struct {
				favorite  bool
				cookCount int
			}{imported.Favorite, imported.CookCount}
		}
	default:
		return ImportBatch{}, ErrUnsupportedFormat
	}

	decoded := ImportBatch{Recipes: make([]ImportedRecipe, 0, len(documents))}
	for _, document := range documents {
		decodedMetadata := metadata[document.ID]
		favorite, cookCount := decodedMetadata.favorite, decodedMetadata.cookCount
		remoteURLs := cookbookManagerImageURLs(document)
		importerMetadata := cookbookManagerMetadata(document)
		// CookbookManager's image addresses are useful to the import pipeline,
		// but they are not a portable SREF extension. Keep them beside the
		// candidate with the other importer-local facts, rather than persisting
		// a recipe extension that no independent SREF reader can accept.
		delete(document.Extensions, "x-cookbookmanager")

		if len(document.Extensions) == 0 {
			document.Extensions = nil
		}

		sourceKey := ""
		if document.Source != nil {
			sourceKey = document.Source.SourceID
		}

		item := ImportedRecipe{
			Document: document, SourceKey: sourceKey, ImporterMetadata: importerMetadata,
			LibraryMetadata: LibraryMetadata{Favorite: &favorite},
		}
		appendUnresolvedDiagnostic(&item)

		if cookCount > 0 {
			item.LibraryMetadata.ImportedCookCount = &ImportedCookCount{Count: uint64(cookCount), Source: "CookbookManager.com", SourceKey: sourceKey}
		}

		for _, remoteURL := range remoteURLs {
			item.Assets = append(item.Assets, RemoteAsset{URL: remoteURL, RecipeImage: true, Role: recipe.AssetRoleImage, Alt: document.Title})
			break // CookbookManager's first image is the recipe cover.
		}

		decoded.Recipes = append(decoded.Recipes, item)
	}

	return decoded, nil
}

func cookbookManagerMetadata(document recipe.Document) map[string]any {
	extension, ok := document.Extensions["x-cookbookmanager"].(map[string]any)
	if !ok {
		return nil
	}

	result := make(map[string]any, len(extension))
	maps.Copy(result, extension)

	return result
}

func cookbookManagerImageURLs(document recipe.Document) []string {
	extension, ok := document.Extensions["x-cookbookmanager"].(map[string]any)
	if !ok {
		return nil
	}

	seen := map[string]bool{}

	var result []string

	add := func(value string) {
		value = strings.TrimSpace(value)
		if (strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://")) && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	if value, ok := extension["image_url"].(string); ok {
		add(value)
	}

	if values, ok := extension["images"].([]string); ok {
		for _, value := range values {
			add(value)
		}
	}

	return result
}
