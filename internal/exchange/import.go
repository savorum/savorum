package exchange

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/importer"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
)

// Import validates every input and duplicate decision before staging package
// assets, then commits all recipe creates and replacements atomically.
func (s *Service) Import(ctx context.Context, items []ImportItem, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	return s.importItems(ctx, ctx, items, policy, nil)
}

// importItems takes two contexts: ctx bounds the commit, and staging bounds
// only the outbound photograph fetches. Cancelling staging stops outbound work
// without tearing down a commit already writing; unfetched photographs keep
// their addresses as deferred. Callers with nothing to separate pass ctx twice.
func (s *Service) importItems(ctx, staging context.Context, items []ImportItem, policy library.DuplicatePolicy, resolutions []library.ImportResolution) ([]library.ImportResult, error) {
	if len(items) == 0 || len(items) > library.MaximumImportRecipes {
		return nil, fmt.Errorf("an import carries between 1 and %d recipes", library.MaximumImportRecipes)
	}

	recipes, packages, release, err := s.decodeImportItems(ctx, items)
	if err != nil {
		return nil, err
	}

	if release != nil {
		defer release()
	}

	decisions, err := s.importDecisions(ctx, recipes, policy, resolutions)
	if err != nil {
		return nil, err
	}

	stagingOutcomes := s.stageDirectRemoteAssets(staging, items, decisions)
	if err := s.ingestCarriedAssets(ctx, items, packages, decisions); err != nil {
		return nil, err
	}

	dropped, deferred, unresolved := s.materializeRemoteAssets(ctx, recipes, items, decisions, stagingOutcomes)
	for index := range recipes {
		retainRemoteReferences(&recipes[index], deferred[index], unresolved[index])
	}

	ctx = library.WithImportContexts(ctx, importHistory(items, dropped, deferred))

	results, err := s.commitImportedRecipes(ctx, recipes, items, decisions, policy, resolutions)
	if err != nil {
		return nil, err
	}

	if len(results) != len(dropped) {
		return nil, fmt.Errorf("library returned %d results for %d imported recipes", len(results), len(dropped))
	}

	decorateAssetResults(results, dropped, deferred)

	var pending []library.PendingPhotographs

	for index, photographs := range deferred {
		if len(photographs) > 0 {
			pending = append(pending, library.PendingPhotographs{LibraryID: access.LibraryID(ctx), EntryID: results[index].EntryID})
		}
	}

	s.queuePendingPhotographs(pending)

	return results, nil
}

type decodedPackageItem struct {
	index       int
	packageData sref.Package
}

func (s *Service) decodeImportItems(ctx context.Context, items []ImportItem) ([]recipe.Document, []decodedPackageItem, func(), error) {
	var (
		budget  *archivepolicy.Budget
		release func()
	)

	for _, item := range items {
		if item.Package && item.Opened == nil {
			budget = archivepolicy.NewBudget(s.limits.WorkBytes)

			var err error

			release, err = s.acquireArchiveReader(ctx)
			if err != nil {
				return nil, nil, nil, err
			}

			break
		}
	}

	recipes := make([]recipe.Document, 0, len(items))

	packages := make([]decodedPackageItem, 0, len(items))
	for index, item := range items {
		document, opened, err := s.decodeImportItem(item, budget)
		if err != nil {
			if release != nil {
				release()
			}

			return nil, nil, nil, err
		}

		recipes = append(recipes, document)
		if opened != nil {
			packages = append(packages, decodedPackageItem{index: index, packageData: *opened})
		}
	}

	return recipes, packages, release, nil
}

func (s *Service) decodeImportItem(item ImportItem, budget *archivepolicy.Budget) (recipe.Document, *sref.Package, error) {
	if item.Opened != nil {
		return item.Opened.Recipe, item.Opened, nil
	}

	if item.Document != nil {
		return *item.Document, nil, nil
	}

	if item.Package {
		opened, err := sref.ReadPackageWithBudget(item.Data, s.limits, budget)
		return opened.Recipe, &opened, err
	}

	document, err := sref.Decode(item.Data)

	return document, nil, err
}

func (s *Service) importDecisions(ctx context.Context, recipes []recipe.Document, policy library.DuplicatePolicy, resolutions []library.ImportResolution) ([]bool, error) {
	if resolutions == nil {
		return s.library.PreflightImportIdentities(ctx, recipes, policy)
	}

	if len(resolutions) != len(recipes) {
		return nil, fmt.Errorf("reconciled import needs one decision per recipe")
	}

	decisions := make([]bool, len(recipes))
	for index, resolution := range resolutions {
		decisions[index] = resolution.Action != library.ImportKeep
	}

	return decisions, nil
}

func (s *Service) ingestCarriedAssets(ctx context.Context, items []ImportItem, packages []decodedPackageItem, decisions []bool) error {
	for _, opened := range packages {
		if decisions[opened.index] {
			if err := s.ingestPackageAssets(ctx, opened.packageData.Assets); err != nil {
				return err
			}
		}
	}

	for index := range items {
		if decisions[index] {
			if err := s.ingestAdapterAssets(ctx, items[index].EmbeddedAssets); err != nil {
				return err
			}
		}
	}

	return nil
}

type packageAsset struct {
	ID        string
	Bytes     []byte
	SHA256    string
	MediaType string
}

func (s *Service) ingestPackageAssets(ctx context.Context, assets []sref.PackageAsset) error {
	values := make([]packageAsset, 0, len(assets))
	for _, asset := range assets {
		values = append(values, packageAsset{ID: asset.ID, Bytes: asset.Bytes, SHA256: asset.SHA256, MediaType: asset.MediaType})
	}

	return s.ingestCarriedAssetValues(ctx, values)
}

func (s *Service) ingestAdapterAssets(ctx context.Context, assets []importer.EmbeddedAsset) error {
	values := make([]packageAsset, 0, len(assets))
	for _, asset := range assets {
		values = append(values, packageAsset{ID: asset.ID, Bytes: asset.Bytes, SHA256: asset.SHA256, MediaType: asset.MediaType})
	}

	return s.ingestCarriedAssetValues(ctx, values)
}

func (s *Service) ingestCarriedAssetValues(ctx context.Context, values []packageAsset) error {
	for _, asset := range values {
		size := int64(len(asset.Bytes))
		if _, err := s.assets.Ingest(ctx, bytes.NewReader(asset.Bytes), assets.IngestOptions{SHA256: asset.SHA256, Size: &size, MediaType: asset.MediaType}); err != nil {
			return fmt.Errorf("store the photographs %q carries: %w", asset.ID, err)
		}
	}

	return nil
}

func importHistory(items []ImportItem, dropped []int, deferred [][]importer.RemoteAsset) []library.ImportContext {
	history := make([]library.ImportContext, len(items))
	for index := range items {
		history[index] = items[index].History

		history[index].Diagnostics = append([]library.ImportDiagnostic{}, history[index].Diagnostics...)
		if dropped[index] > 0 {
			history[index].Diagnostics = append(history[index].Diagnostics, library.ImportDiagnostic{Code: "image-download-failed", Class: "actionable", Area: "images", Count: dropped[index], Message: "Photographs could not be downloaded."})
		}

		if len(deferred[index]) > 0 {
			history[index].Diagnostics = append(history[index].Diagnostics, library.ImportDiagnostic{Code: "image-download-deferred", Class: "informational", Area: "images", Count: len(deferred[index]), Message: "Photographs have not been downloaded yet."})
		}
	}

	return history
}

func (s *Service) commitImportedRecipes(ctx context.Context, recipes []recipe.Document, items []ImportItem, decisions []bool, policy library.DuplicatePolicy, resolutions []library.ImportResolution) ([]library.ImportResult, error) {
	atomic, hasAtomicSources := s.library.(atomicSourceLibrary)
	for index, item := range items {
		if decisions[index] && item.RetainSource && !hasAtomicSources {
			return nil, fmt.Errorf("retain import source: library does not support atomic source attachments")
		}
	}

	var attachments [][]library.SourceAttachment

	if hasAtomicSources {
		var err error

		attachments, err = s.ingestSelectedSources(ctx, items, decisions)
		if err != nil {
			return nil, err
		}
	}

	if resolutions == nil {
		if hasAtomicSources && hasSourceAttachments(attachments) {
			return atomic.ImportRecipesWithSources(ctx, recipes, policy, attachments)
		}

		return s.library.ImportRecipes(ctx, recipes, policy)
	}

	reconciler, ok := s.library.(interface {
		ReconcileImportRecipes(context.Context, []recipe.Document, []library.ImportResolution) ([]library.ImportResult, error)
	})
	if !ok {
		return nil, fmt.Errorf("library does not support import reconciliation")
	}

	if hasAtomicSources && hasSourceAttachments(attachments) {
		return atomic.ReconcileImportRecipesWithSources(ctx, recipes, resolutions, attachments)
	}

	return reconciler.ReconcileImportRecipes(ctx, recipes, resolutions)
}

func decorateAssetResults(results []library.ImportResult, dropped []int, deferred [][]importer.RemoteAsset) {
	for index := range results {
		if count := dropped[index]; count > 0 {
			results[index].DroppedAssets += count
			results[index].Warnings = append(results[index].Warnings, plural(count, "One photograph this recipe names could not be downloaded and was left out.", fmt.Sprintf("%d photographs this recipe names could not be downloaded and were left out.", count)))
		}

		if count := len(deferred[index]); count > 0 {
			results[index].DeferredAssets += count
			results[index].Warnings = append(results[index].Warnings, plural(count, "One photograph has not been downloaded yet. The recipe keeps its address so it can be fetched later.", fmt.Sprintf("%d photographs have not been downloaded yet. The recipe keeps their addresses so they can be fetched later.", count)))
		}
	}
}

func hasSourceAttachments(values [][]library.SourceAttachment) bool {
	for _, value := range values {
		if len(value) > 0 {
			return true
		}
	}

	return false
}

func (s *Service) ingestSelectedSources(ctx context.Context, items []ImportItem, decisions []bool) ([][]library.SourceAttachment, error) {
	attachments := make([][]library.SourceAttachment, len(items))
	for index, item := range items {
		if !decisions[index] || !item.RetainSource {
			continue
		}

		if s.sources == nil {
			return nil, fmt.Errorf("retain import source: source attachment storage is unavailable")
		}

		if len(item.SourceBytes) == 0 || item.SourceFilename == "" {
			return nil, fmt.Errorf("retain import source %q: no uploaded source bytes", item.SourceFilename)
		}

		size := int64(len(item.SourceBytes))

		blob, err := s.assets.Ingest(ctx, bytes.NewReader(item.SourceBytes), assets.IngestOptions{Size: &size, MediaType: item.SourceMediaType})
		if err != nil {
			return nil, fmt.Errorf("retain import source %q: ingest source: %w", item.SourceFilename, err)
		}

		filename := filepath.Base(strings.ReplaceAll(item.SourceFilename, `\`, "/"))
		if filename == "." || filename == "/" || filename == "" {
			filename = "imported-source"
		}

		attachments[index] = []library.SourceAttachment{{AssetID: string(blob.ID), Filename: filename, MediaType: blob.MediaType, Size: blob.Size}}
	}

	return attachments, nil
}

// ImportResolved commits items with explicit duplicate resolutions as one import operation.
func (s *Service) ImportResolved(ctx context.Context, items []ImportItem, resolutions []library.ImportResolution) ([]library.ImportResult, error) {
	return s.importItems(ctx, ctx, items, library.DuplicateSkip, resolutions)
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}

	return many
}
