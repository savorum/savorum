package importer

// Native application adapters. These deliberately retain source wording and
// use the ordinary ingredient parser; vendor IDs are provenance only.
import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/imaging"
	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const nativeMaxArchive = 64 << 20

type nativeLineGroup struct {
	title string
	lines []string
}

// nativeLineGroups collects lines under headings. A heading without lines is
// dropped.
type nativeLineGroups struct {
	groups  []nativeLineGroup
	current nativeLineGroup
}

func (g *nativeLineGroups) heading(title string) {
	g.flush()
	g.current.title = title
}

func (g *nativeLineGroups) line(text string) {
	g.current.lines = append(g.current.lines, text)
}

func (g *nativeLineGroups) done() []nativeLineGroup {
	g.flush()

	return g.groups
}

func (g *nativeLineGroups) flush() {
	if len(g.current.lines) > 0 {
		g.groups = append(g.groups, g.current)
	}

	g.current = nativeLineGroup{}
}

// importNativeRecipes parses each archive member named with suffix, or the
// input itself when it is not an archive.
func importNativeRecipes(ctx context.Context, in Input, options Options, suffix string, parse func([]byte, string) (ImportedRecipe, error)) (ImportBatch, error) {
	trimmed := bytes.TrimSpace(in.Data)
	if !bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) {
		item, err := parse(trimmed, in.Name)
		if err != nil {
			return ImportBatch{}, err
		}

		return ImportBatch{Recipes: []ImportedRecipe{item}}, nil
	}

	var out ImportBatch

	err := readNativeZipBudget(trimmed, 5000, options.workBudget(nativeMaxArchive), func(name string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !strings.HasSuffix(strings.ToLower(name), suffix) {
			return nil
		}

		item, err := parse(data, name)
		if err != nil {
			return err
		}

		out.Recipes = append(out.Recipes, item)

		return nil
	})
	if err != nil {
		return ImportBatch{}, err
	}

	if len(out.Recipes) == 0 {
		return ImportBatch{}, fmt.Errorf("archive contains no %s files", suffix)
	}

	return out, nil
}

func openNativeArchive(data []byte, entries int) (*zip.Reader, error) {
	if err := archivepolicy.Preflight(data, entries, 8<<20); err != nil {
		return nil, fmt.Errorf("archive directory exceeds policy or is invalid: %w", err)
	}

	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open archive: %w", err)
	}

	if len(z.File) > entries {
		return nil, fmt.Errorf("archive has too many members")
	}

	return z, nil
}

func readArchiveMember(f *zip.File, limit int64) ([]byte, error) {
	if limit < 0 || f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("member %q exceeds limit", f.Name)
	}

	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("open member %q: %w", f.Name, err)
	}

	body, readErr := io.ReadAll(io.LimitReader(r, limit+1))
	closeErr := r.Close()

	if int64(len(body)) > limit {
		return nil, fmt.Errorf("member %q expands beyond limit", f.Name)
	}

	if readErr != nil || closeErr != nil {
		return nil, fmt.Errorf("read member %q: %w", f.Name, errors.Join(readErr, closeErr))
	}

	return body, nil
}

var errProbeMatched = errors.New("archive member matched")

func zipContainsExtension(data []byte, ext string) bool {
	err := visitNativeMembers(data, 5000, archivepolicy.NewBudget(nativeMaxArchive), func(f *zip.File) error {
		if strings.HasSuffix(strings.ToLower(f.Name), ext) {
			return errProbeMatched
		}

		return nil
	})

	return errors.Is(err, errProbeMatched)
}

func readNativeZip(data []byte, maxEntries int, fn func(string, []byte) error) error {
	return readNativeZipBudget(data, maxEntries, archivepolicy.NewBudget(nativeMaxArchive), fn)
}

func readNativeZipBudget(data []byte, maxEntries int, budget *archivepolicy.Budget, fn func(string, []byte) error) error {
	return visitNativeMembers(data, maxEntries, budget, func(f *zip.File) error {
		body, err := readArchiveMember(f, 8<<20)
		if err != nil {
			return err
		}

		return fn(filepath.ToSlash(f.Name), body)
	})
}

func visitNativeMembers(data []byte, maxEntries int, budget *archivepolicy.Budget, visit func(*zip.File) error) error {
	if len(data) == 0 || len(data) > nativeMaxArchive {
		return fmt.Errorf("native archive exceeds limit")
	}

	z, err := openNativeArchive(data, maxEntries)
	if err != nil {
		return err
	}

	seen := make(map[string]struct{}, len(z.File))
	for _, f := range z.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if f.FileInfo().IsDir() {
			// A directory entry is named with its trailing slash.
			name = strings.TrimSuffix(name, "/")
		}

		if err := checkArchiveName(name); err != nil {
			return err
		}

		if appleDouble(name) {
			continue
		}

		if err := recordArchiveName(seen, name); err != nil {
			return err
		}

		if f.FileInfo().IsDir() {
			continue
		}

		if f.UncompressedSize64 > 8<<20 {
			return fmt.Errorf("member %q exceeds limit", f.Name)
		}

		if err := budget.Spend(int64(f.UncompressedSize64)); err != nil {
			return fmt.Errorf("reserve expanded size for member %q: %w", f.Name, err)
		}

		if err := visit(f); err != nil {
			return err
		}
	}

	return nil
}

func checkArchiveName(name string) error {
	if path.Clean(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) || strings.ContainsRune(name, 0) || (len(name) >= 2 && name[1] == ':') {
		return fmt.Errorf("unsafe archive member path %q", name)
	}

	return nil
}

func recordArchiveName(seen map[string]struct{}, name string) error {
	key := norm.NFC.String(cases.Fold().String(norm.NFC.String(name)))
	if _, duplicate := seen[key]; duplicate {
		return fmt.Errorf("duplicate archive member %q", name)
	}

	seen[key] = struct{}{}

	return nil
}

// appleDouble reports macOS metadata stored beside each archived file.
func appleDouble(name string) bool {
	return name == "__MACOSX" || strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(filepath.Base(name), "._")
}

func zipContainsJSONKey(data []byte, key string) bool {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("PK\x03\x04")) {
		return false
	}

	remaining := int64(8 << 20)

	return probeArchiveContents(data, 1000, &remaining, func(body []byte) bool { return bytes.Contains(body, []byte(key)) })
}

func probeArchiveContents(data []byte, entries int, remaining *int64, match func([]byte) bool) bool {
	z, err := openNativeArchive(data, entries)
	if err != nil {
		return false
	}

	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}

		b, ok := readProbeMember(f, remaining)
		if !ok {
			return false
		}

		if match(b) {
			return true
		}
	}

	return false
}

// readProbeMember shares one decompression allowance across format detection.
func readProbeMember(file *zip.File, remaining *int64) ([]byte, bool) {
	if *remaining <= 0 {
		return nil, false
	}

	body, err := readArchiveMember(file, *remaining)
	if err != nil {
		return nil, false
	}

	*remaining -= int64(len(body))

	return body, true
}

func sourceDoc(app, id, title string) recipe.Document {
	h := sha256.Sum256([]byte(app + "\x00" + id))
	return recipe.Document{SchemaVersion: recipe.CurrentDocumentSchemaVersion, ID: recipe.RecipeID(strings.ToLower(strings.ReplaceAll(app, " ", "-")) + "." + fmt.Sprintf("%x", h[:8])), Title: title, Source: &recipe.Source{Application: app, SourceID: id}}
}

func addNativeLines(d *recipe.Document, groups []nativeLineGroup, locale string) {
	for gi, g := range groups {
		s := recipe.IngredientSection{ID: fmt.Sprintf("i%d", gi+1), Title: g.title}
		for j, line := range g.lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}

			s.Ingredients = append(s.Ingredients, ingredientparser.Parse(line, fmt.Sprintf("%s-%d", s.ID, j+1), locale))
		}

		if len(s.Ingredients) > 0 {
			d.IngredientSections = append(d.IngredientSections, s)
		}
	}
}

func addDirections(d *recipe.Document, groups []nativeLineGroup) {
	n := 0

	for gi, g := range groups {
		is := recipe.InstructionSection{ID: fmt.Sprintf("m%d", gi+1), Title: g.title}
		for _, line := range g.lines {
			if strings.TrimSpace(line) == "" {
				continue
			}

			n++
			is.Steps = append(is.Steps, recipe.Step{ID: fmt.Sprintf("p%d", n), Text: strings.TrimSpace(line)})
		}

		if len(is.Steps) > 0 {
			d.InstructionSections = append(d.InstructionSections, is)
		}
	}
}

func duration(v any) *recipe.DurationExpression {
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "" || s == "<nil>" || s == "0" || s == "0 minutes" {
		return nil
	}

	parts := strings.Fields(strings.ToLower(s))
	unit := "M"

	if len(parts) == 2 {
		switch parts[1] {
		case "hour", "hours", "hr", "hrs":
			unit = "H"
		case "minute", "minutes", "min", "mins":
		default:
			return &recipe.DurationExpression{Text: s}
		}
	} else if len(parts) != 1 {
		return &recipe.DurationExpression{Text: s}
	}

	if n, err := strconv.Atoi(parts[0]); err == nil {
		return &recipe.DurationExpression{Value: "PT" + strconv.Itoa(n) + unit, SourceText: s}
	}

	return &recipe.DurationExpression{Text: s}
}

func setTimes(d *recipe.Document, prep, cook, total any) {
	t := &recipe.Times{Prep: duration(prep), Cook: duration(cook), Total: duration(total)}
	if t.Prep != nil || t.Cook != nil || t.Total != nil {
		d.Times = t
	}
}

func addUnsupported(item *ImportedRecipe, field, evidence string) {
	item.Diagnostics = append(item.Diagnostics, Diagnostic{Code: "unsupported_field", Class: DiagnosticInformational, Severity: SeverityInfo, Area: field, Message: "Source field is not represented by Savorum yet; preserved in fidelity diagnostics.", Targets: []DiagnosticTarget{{Field: field, Evidence: fieldEvidence(evidence)}}})
}

// maximumFieldEvidence bounds what a diagnostic quotes back, since a source
// field can hold an embedded image.
const maximumFieldEvidence = 200

func fieldEvidence(value string) string {
	value = strings.TrimSpace(value)
	if runes := []rune(value); len(runes) > maximumFieldEvidence {
		return strings.TrimSpace(string(runes[:maximumFieldEvidence])) + "\u2026"
	}

	return value
}

// absentNativeField reports whether a decoded native field carries nothing,
// including JSON null, which fmt would render as "<nil>".
func absentNativeField(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return strings.TrimSpace(fmt.Sprint(value)) == ""
	}
}

// importedRating keeps a source rating inside the one-to-five range the
// library accepts; Paprika, Mealie and Tandoor spell "not rated" as zero.
func importedRating(item *ImportedRecipe, fields map[string]any, field string) {
	raw, ok := fields[field].(float64)
	if !ok || raw == 0 {
		return
	}

	if raw < 1 || raw > 5 || raw != math.Trunc(raw) {
		addUnsupported(item, field, strconv.FormatFloat(raw, 'f', -1, 64))

		return
	}

	value := uint8(raw)
	item.LibraryMetadata.Rating = &value
}

// addUnknownNativeFields makes the loss boundary of a native adapter visible.
// Native exports are intentionally decoded into maps so fields introduced by
// a newer exporter do not disappear without an import diagnostic. Empty
// optional fields are ignored, and each adapter supplies the fields it maps or
// intentionally handles elsewhere.
func addUnknownNativeFields(item *ImportedRecipe, fields map[string]any, known map[string]struct{}, handled ...string) {
	accounted := make(map[string]struct{}, len(handled))
	for _, key := range handled {
		accounted[key] = struct{}{}
	}

	keys := make([]string, 0, len(fields))

	for key, value := range fields {
		if _, ok := known[key]; ok || absentNativeField(value) {
			continue
		}

		if _, ok := accounted[key]; ok {
			continue
		}

		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		addUnsupported(item, "source."+key, fmt.Sprint(fields[key]))
	}
}

// addExportVersionMetadata keeps source format/version markers available to a
// future refresh without treating them as recipe content.
func addExportVersionMetadata(metadata map[string]any, fields map[string]any) {
	for _, key := range []string{"export_version", "format_version", "schema_version", "version"} {
		if value, ok := fields[key]; ok && strings.TrimSpace(fmt.Sprint(value)) != "" {
			metadata[key] = value
		}
	}
}

func nativeFieldSet(fields ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		set[field] = struct{}{}
	}

	return set
}

func embeddedFromValue(v any) []EmbeddedAsset {
	var out []EmbeddedAsset

	for _, m := range arrayMaps(v) {
		raw := firstString(m, "data", "base64")
		if raw == "" {
			continue
		}

		b, e := base64.StdEncoding.DecodeString(raw)
		if e != nil {
			continue
		}

		name := firstString(m, "filename", "path", "name")

		asset := embeddedAsset(name, name, b)
		if media := firstString(m, "media_type", "content_type"); media != "" {
			asset.MediaType = media
		}

		out = append(out, asset)
	}

	return out
}

func embeddedAsset(id, path string, data []byte) EmbeddedAsset {
	sum := sha256.Sum256(data)

	return EmbeddedAsset{ID: id, Path: path, MediaType: sniffImageMedia(data), SHA256: hex.EncodeToString(sum[:]), Bytes: data}
}

func attachImages(item *ImportedRecipe, assets []EmbeddedAsset) {
	if len(assets) == 0 {
		return
	}

	attachEmbedded(&item.Document, assets)
	item.EmbeddedAssets = assets
	item.PortableAssetReferences = true
}

func sniffImageMedia(b []byte) string {
	if media := imaging.Detect(b); imaging.Decodable(media) {
		return media
	}

	return "application/octet-stream"
}

// EmbeddedAssetID is the identifier an embedded asset takes once it is part of
// a recipe document. Import review uses it to stand in unattached assets under
// the same name.
func EmbeddedAssetID(asset EmbeddedAsset) string {
	id := strings.ToLower(strings.ReplaceAll(asset.ID, " ", "-"))
	if id == "" && len(asset.SHA256) >= 12 {
		id = asset.SHA256[:12]
	}

	return id
}

func attachEmbedded(d *recipe.Document, assets []EmbeddedAsset) {
	// Two photographs exported under one filename are one asset, since asset
	// identifiers and paths are unique.
	attached := make(map[string]struct{}, len(d.Assets))
	for _, existing := range d.Assets {
		attached[existing.ID] = struct{}{}
		attached[strings.ToLower(existing.Path)] = struct{}{}
	}

	for _, a := range assets {
		id := EmbeddedAssetID(a)
		if id == "" {
			continue
		}

		path := a.Path
		if !strings.HasPrefix(path, "assets/") {
			path = "assets/" + id
		}

		if _, already := attached[id]; already {
			continue
		}

		if _, already := attached[strings.ToLower(path)]; already {
			continue
		}

		attached[id] = struct{}{}
		attached[strings.ToLower(path)] = struct{}{}

		d.Assets = append(d.Assets, recipe.Asset{ID: id, Path: path, MediaType: a.MediaType, SHA256: a.SHA256, Size: int64(len(a.Bytes)), Role: recipe.AssetRoleImage})
		d.ImageRefs = append(d.ImageRefs, id)
	}

	if len(d.ImageRefs) > 0 {
		d.PrimaryImage = d.ImageRefs[0]
	}
}

func stringSlice(v any) []string {
	var r []string

	switch x := v.(type) {
	case []any:
		for _, a := range x {
			if s, ok := a.(string); ok {
				r = append(r, s)
			} else if m, ok := a.(map[string]any); ok {
				if s := firstString(m, "name", "text", "note", "title"); s != "" {
					r = append(r, s)
				}
			}
		}
	case string:
		for line := range strings.SplitSeq(strings.ReplaceAll(x, "\r\n", "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				r = append(r, strings.TrimSpace(line))
			}
		}
	}

	return r
}

func firstString(v map[string]any, ks ...string) string {
	for _, k := range ks {
		if s, ok := v[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}

	return ""
}

func arrayMaps(v any) []map[string]any {
	var r []map[string]any

	for _, x := range stringSlice(v) {
		_ = x
	}

	if a, ok := v.([]any); ok {
		for _, x := range a {
			if m, ok := x.(map[string]any); ok {
				r = append(r, m)
			}
		}
	}

	return r
}
