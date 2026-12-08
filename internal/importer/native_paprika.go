package importer

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
)

var paprikaNativeFields = nativeFieldSet(
	"uid", "name", "description", "notes", "source_url", "source", "servings",
	"prep_time", "cook_time", "total_time", "ingredients", "directions", "rating",
	"categories", "photos", "image_url", "nutritional_info", "export_version",
	"format_version", "schema_version", "version",
)

type paprikaAdapter struct{}

func (a paprikaAdapter) AvailableFormat() (Format, bool) { return a.Format(), true }

func (paprikaAdapter) Format() Format {
	return Format{InputKinds: []string{"file"}, MediaTypes: []string{"application/gzip", "application/zip"}, ID: "paprika", Name: "Paprika", Version: "native", Extensions: []string{".paprikarecipes", ".paprikarecipe"}, Capabilities: Capabilities{Collection: true, Images: true, SourceIdentity: true, Organization: true, Refresh: true}}
}

func (paprikaAdapter) Probe(ctx context.Context, in Input) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{}
	}

	if zipContainsPaprika(ctx, in.Data) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Paprika compressed recipe archive"}
	}

	if ctx.Err() != nil {
		return ProbeResult{}
	}

	if strings.HasSuffix(strings.ToLower(in.Name), ".paprikarecipes") || strings.HasSuffix(strings.ToLower(in.Name), ".paprikarecipe") {
		return ProbeResult{Confidence: ConfidenceExtension, Reason: "Paprika extension"}
	}

	return ProbeResult{}
}

func zipContainsPaprika(ctx context.Context, data []byte) bool {
	if len(data) > nativeMaxArchive || ctx.Err() != nil {
		return false
	}

	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("PK\x03\x04")) {
		return false
	}

	z, e := openNativeArchive(data, 1000)
	if e != nil {
		return false
	}

	// Probe has its own small aggregate budgets, including gzip headers read
	// from ZIP members. These allowances are shared across every member.
	outer, decoded := int64(4<<20), int64(1<<20)
	compressed, compressedReads := uint64(4<<20), int64(4<<20)
	// Bound reads at the compressed boundary as well as decoded output. The
	// per-attempt precharge includes errors and overlapping ZIP ranges.
	z.RegisterDecompressor(zip.Deflate, func(r io.Reader) io.ReadCloser {
		return flate.NewReader(&paprikaProbeReader{ctx: ctx, reader: r, remaining: &compressedReads})
	})
	z.RegisterDecompressor(zip.Store, func(r io.Reader) io.ReadCloser {
		return io.NopCloser(&paprikaProbeReader{ctx: ctx, reader: r, remaining: &compressedReads})
	})

	for _, f := range z.File {
		if ctx.Err() != nil || outer <= 0 || decoded <= 0 {
			return false
		}

		if f.CompressedSize64 > 1<<20 || f.CompressedSize64 > compressed {
			return false
		}

		compressed -= f.CompressedSize64

		r, e := f.Open()
		if e != nil {
			continue
		}

		g, e := gzip.NewReader(&paprikaProbeReader{ctx: ctx, reader: r, remaining: &outer})
		if e == nil {
			b, _ := io.ReadAll(io.LimitReader(&paprikaProbeReader{ctx: ctx, reader: g, remaining: &decoded}, 256<<10))
			_ = g.Close()
			_ = r.Close()

			if ctx.Err() == nil && bytes.Contains(b, []byte(`"uid"`)) {
				return true
			}
		} else {
			_ = r.Close()
		}
	}

	return false
}

// Reads check cancellation between bounded chunks and debit before reuse.
//
//nolint:containedctx // This synchronous reader exists only during a single probe.
type paprikaProbeReader struct {
	ctx       context.Context
	reader    io.Reader
	remaining *int64
}

func (r *paprikaProbeReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	if *r.remaining <= 0 {
		return 0, archivepolicy.ErrLimit
	}

	p = p[:min(int64(len(p)), *r.remaining, 32<<10)]
	n, err := r.reader.Read(p)

	*r.remaining -= int64(n)
	if cancel := r.ctx.Err(); cancel != nil {
		return n, cancel
	}
	//nolint:wrapcheck // Preserve Reader EOF and budget errors for gzip and io.ReadAll.
	return n, err
}

func (paprikaAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	var out ImportBatch

	budget := options.workBudget(nativeMaxArchive)
	appendRecipe := func(data []byte) error {
		item, err := parsePaprikaMember(data, budget)
		if err == nil {
			out.Recipes = append(out.Recipes, item)
		}

		return err
	}

	if strings.HasSuffix(strings.ToLower(in.Name), ".paprikarecipe") {
		if err := appendRecipe(in.Data); err != nil {
			return out, err
		}
	} else if err := readNativeZipBudget(in.Data, 1000, budget, func(_ string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		return appendRecipe(data)
	}); err != nil {
		return out, err
	}

	out.Source = ImportSource{Format: paprikaAdapter{}.Format()}

	return out, nil
}

func parsePaprikaMember(data []byte, budget *archivepolicy.Budget) (ImportedRecipe, error) {
	gzipReader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return ImportedRecipe{}, fmt.Errorf("open Paprika recipe member: %w", err)
	}

	raw, err := io.ReadAll(io.LimitReader(gzipReader, 8<<20+1))
	_ = gzipReader.Close()

	if err != nil {
		return ImportedRecipe{}, fmt.Errorf("read Paprika recipe member: %w", err)
	}

	if len(raw) > 8<<20 {
		return ImportedRecipe{}, errors.New("this Paprika export member is too large to read")
	}

	if err := budget.Spend(int64(len(raw))); err != nil {
		return ImportedRecipe{}, fmt.Errorf("reserve expanded Paprika recipe size: %w", err)
	}

	fields, err := decodeNativeFields(raw, jsonvalue.Float64Numbers)
	if err != nil {
		return ImportedRecipe{}, fmt.Errorf("decode Paprika recipe: %w", err)
	}

	return paprikaRecipe(fields), nil
}

func paprikaRecipe(fields jsonvalue.Object) ImportedRecipe {
	var item ImportedRecipe

	id := item.firstString(fields, "uid")
	title := item.firstString(fields, "name")
	doc := sourceDoc("Paprika", id, title)
	doc.Description, _ = nativeField(&item, fields, "description", (*jsonvalue.Value).AsString)
	doc.Notes = item.stringList("notes", fields["notes"])
	doc.Source.URL = item.firstString(fields, "source_url")
	doc.Source.Name = item.firstString(fields, "source")

	if yield := item.firstString(fields, "servings"); yield != "" {
		doc.Yields = []recipe.Yield{{Text: yield}}
	}

	setTimes(&doc, fields["prep_time"].Native(), fields["cook_time"].Native(), fields["total_time"].Native())
	addNativeLines(&doc, []nativeLineGroup{{lines: item.stringList("ingredients", fields["ingredients"])}}, "")
	addDirections(&doc, []nativeLineGroup{{lines: item.stringList("directions", fields["directions"])}})

	item.Document = doc
	item.SourceKey = id
	item.ImporterMetadata = map[string]any{"uid": id}
	addExportVersionMetadata(item.ImporterMetadata, fields)

	// The loss boundary runs last, and over what the mapping above did not
	// account for.
	handled := addPaprikaMetadata(&item, fields)
	addUnknownNativeFields(&item, fields, paprikaNativeFields, handled...)

	return item
}

// addPaprikaMetadata returns the source keys it accounted for, so the loss
// boundary reports the fields this adapter genuinely left behind rather than
// the ones it read under another name.
func addPaprikaMetadata(item *ImportedRecipe, fields jsonvalue.Object) []string {
	importedRating(item, fields, "rating")

	for _, category := range item.stringList("categories", fields["categories"]) {
		item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "category", Name: category, SourceKey: category})
	}

	handled := paprikaImages(item, fields)

	if imageURL := item.firstString(fields, "image_url"); imageURL != "" {
		item.Assets = []RemoteAsset{{URL: imageURL, RecipeImage: true, Role: recipe.AssetRoleImage, Alt: item.Document.Title}}
	}

	if nutrition, ok := fields["nutritional_info"]; ok && !absentNativeField(nutrition) {
		addUnsupported(item, "nutrition", fmt.Sprint(nutrition.Native()))
	}

	return handled
}

// paprikaImages reads a recipe's photograph from either shape Paprika exports:
// version 3's `photos` array, or version 1's `photo_data` beside the `photo`
// filename.
func paprikaImages(item *ImportedRecipe, fields jsonvalue.Object) []string {
	handled := []string{"hash", "photo_hash"}

	embedded := item.paprikaPhotos(fields["photos"])
	if len(embedded) > 0 {
		handled = append(handled, "photo", "photo_large", "photo_data")
	} else if single, ok := item.paprikaSinglePhoto(fields); ok {
		embedded = append(embedded, single)
		handled = append(handled, "photo", "photo_large", "photo_data")
	}

	item.EmbeddedAssets = append(item.EmbeddedAssets, embedded...)
	attachEmbedded(&item.Document, item.EmbeddedAssets)

	return handled
}

func (item *ImportedRecipe) paprikaSinglePhoto(fields jsonvalue.Object) (EmbeddedAsset, bool) {
	raw := item.firstString(fields, "photo_data")
	if raw == "" {
		return EmbeddedAsset{}, false
	}

	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(data) == 0 {
		return EmbeddedAsset{}, false
	}

	name := item.firstString(fields, "photo")
	if name == "" {
		name = item.firstString(fields, "photo_large")
	}

	return embeddedAsset(name, name, data), true
}

func (item *ImportedRecipe) paprikaPhotos(value *jsonvalue.Value) []EmbeddedAsset {
	var assets []EmbeddedAsset

	for _, photo := range item.objectList("photos", value, "") {
		raw := item.firstString(photo, "data")

		data, err := base64.StdEncoding.DecodeString(raw)
		if len(data) == 0 || err != nil {
			item.unreadable("photos", "missing or invalid photo data")
			continue
		}

		name := item.firstString(photo, "filename")
		assets = append(assets, embeddedAsset(name, name, data))
	}

	return assets
}
