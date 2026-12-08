// Package exchange brings recipes into a library from SREF. It is the one
// place that needs both the library and the asset store, because a package
// carries photographs and the recipe that names them must not be stored
// before they are. Export is the other direction and lives in
// internal/export.
package exchange

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"iter"
	"sync"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/importer"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
	"github.com/savorum/savorum/internal/sref/bundle"
)

// Library is the part of the library service exchange needs.
type Library interface {
	ImportRecipesWithSources(context.Context, []recipe.Document, library.DuplicatePolicy, [][]library.SourceAttachment) ([]library.ImportResult, error)
	ReconcileImportRecipesWithSources(context.Context, []recipe.Document, []library.ImportResolution, [][]library.SourceAttachment) ([]library.ImportResult, error)
	ApplyImportedLibraryMetadata(context.Context, string, library.ImportedLibraryMetadata) error
	CheckSourceUpdates(context.Context, library.EntryID, recipe.Document, uint64) (library.SourceRefreshPreview, error)
	PendingPhotographs(ctx context.Context, after library.EntryID, limit int) ([]library.PendingPhotographs, error)
	CompletePendingPhotographs(ctx context.Context, id library.EntryID, expectedRevision uint64, document recipe.Document) (library.Entry, error)
	AnalyzeImportCandidates(context.Context, []recipe.Document) ([]library.ImportAnalysis, error)
	ReconcileImportRecipes(context.Context, []recipe.Document, []library.ImportResolution) ([]library.ImportResult, error)
	Get(ctx context.Context, id library.EntryID) (library.Entry, error)
	PreflightImportIdentities(ctx context.Context, documents []recipe.Document, policy library.DuplicatePolicy) ([]bool, error)
	ImportRecipes(ctx context.Context, documents []recipe.Document, policy library.DuplicatePolicy) ([]library.ImportResult, error)
}

// SourceAttachments is optional application-owned persistence for original
// import files. It is kept out of Library so source bytes never become recipe
// content or portable exchange data.
type SourceAttachments interface {
	AttachSource(context.Context, library.SourceAttachment) error
}

// Assets is the part of the asset service exchange needs. A package carries
// bytes, so importing one registers them before the recipe that names them.
type Assets interface {
	Ingest(ctx context.Context, source io.Reader, options assets.IngestOptions) (assets.Blob, error)
	Open(ctx context.Context, id assets.ID) (assets.Blob, io.ReadCloser, error)
}

// Service coordinates importer adapters, library mutations, and staged recipe assets.
type Service struct {
	library             Library
	assets              Assets
	sources             SourceAttachments
	registry            importer.Registry
	pageFetcher         importer.PageFetcher
	limits              sref.Limits
	bundleLimits        bundle.Limits
	fetcher             RemoteAssetFetcher
	previewsMu          sync.Mutex
	previews            map[string]*previewSession
	previewLimits       PreviewLimits
	previewSlots        chan struct{}
	archiveSlots        chan struct{}
	remoteSlots         chan struct{}
	remoteLimits        RemoteImportLimits
	previewStats        PreviewStats
	pendingPreviewBytes int64
	previewScope        func(context.Context) string
	ingestAttempts      int
	ingestRetryDelay    time.Duration
	pending             pendingPhotographs
}

// ImportItem is one bare recipe document or self-contained package in a batch.
type ImportItem struct {
	History                 library.ImportContext
	Data                    []byte
	Package                 bool
	Opened                  *sref.Package
	Document                *recipe.Document
	RemoteAssets            []importer.RemoteAsset
	EmbeddedAssets          []importer.EmbeddedAsset
	PortableAssetReferences bool
	stagedRemote            map[string]stagedRemoteAsset
	SourceBytes             []byte
	SourceFilename          string
	SourceMediaType         string
	RetainSource            bool
}

// WithRemoteImportLimits replaces the resource policy used for remote recipe and asset fetches.
func WithRemoteImportLimits(limits RemoteImportLimits) Option {
	return func(service *Service) { service.remoteLimits = limits }
}

// WithIngestRetry replaces how long an import waits when asset storage is momentarily busy.
func WithIngestRetry(attempts int, delay time.Duration) Option {
	return func(service *Service) {
		service.ingestAttempts, service.ingestRetryDelay = attempts, delay
	}
}

// defaultIngestAttempts and defaultIngestRetryDelay pace an import against the
// asset service's per-minute upload meter. The window is a minute, so the wait
// is sized to outlast one rather than to retry busily.
const (
	defaultIngestAttempts   = 4
	defaultIngestRetryDelay = 20 * time.Second
)

// Option configures an exchange Service before it begins serving requests.
type Option func(*Service)

// WithSourceAttachments enables explicit retention of uploaded originals.
// Without it imports continue to work and no source file is retained.
func WithSourceAttachments(store SourceAttachments) Option {
	return func(service *Service) { service.sources = store }
}

// WithPreviewScopeResolver binds staged previews to the current library and
// principal. The default is the single local scope; authenticated deployments
// can provide their stable authorization scope without changing preview data.
func WithPreviewScopeResolver(resolve func(context.Context) string) Option {
	return func(service *Service) { service.previewScope = resolve }
}

// WithRemoteAssetFetcher supplies the policy-enforcing fetcher used for referenced remote assets.
func WithRemoteAssetFetcher(fetcher RemoteAssetFetcher) Option {
	return func(service *Service) { service.fetcher = fetcher }
}

// WithPageFetcher replaces how recipe pages are retrieved by address.
func WithPageFetcher(fetch importer.PageFetcher) Option {
	return func(s *Service) { s.pageFetcher = fetch }
}

// WithImporterRegistry replaces the compiled adapter registry; adapters receive no persistence handles.
func WithImporterRegistry(registry importer.Registry) Option {
	return func(service *Service) { service.registry = registry }
}

// WithSREFPackageLimits replaces the default package reader resource policy.
func WithSREFPackageLimits(limits sref.Limits) Option {
	return func(service *Service) { service.limits = limits }
}

// WithSREFBundleLimits replaces the default bundle reader resource policy.
func WithSREFBundleLimits(limits bundle.Limits) Option {
	return func(service *Service) { service.bundleLimits = limits }
}

// WithPreviewLimits replaces the default import-preview resource policy.
func WithPreviewLimits(limits PreviewLimits) Option {
	return func(service *Service) { service.previewLimits = limits }
}

// WithConcurrentArchiveReaders bounds simultaneous package and bundle parsing (default 2).
func WithConcurrentArchiveReaders(readers int) Option {
	return func(service *Service) {
		if readers > 0 {
			service.archiveSlots = make(chan struct{}, readers)
		}
	}
}

// NewService creates an exchange coordinator backed by the provided library and asset stores.
func NewService(recipes Library, blobs Assets, options ...Option) *Service {
	service := &Service{
		library: recipes, assets: blobs, limits: sref.DefaultLimits(), bundleLimits: bundle.DefaultLimits(),
		fetcher: newHTTPRemoteAssetFetcher(), previews: map[string]*previewSession{}, previewLimits: DefaultPreviewLimits(),
		previewScope:   func(context.Context) string { return "local" },
		remoteLimits:   DefaultRemoteImportLimits(),
		ingestAttempts: defaultIngestAttempts, ingestRetryDelay: defaultIngestRetryDelay,
	}

	lifetime, stop := context.WithCancel(access.SystemContext(context.Background()))
	service.pending = pendingPhotographs{lifetime: lifetime, stop: stop, queued: map[library.PendingPhotographs]bool{}}

	service.archiveSlots = make(chan struct{}, 2)
	for _, option := range options {
		option(service)
	}

	if len(service.registry.Formats()) == 0 {
		service.registry = importer.DefaultRegistryWithSREFLimits(service.limits, service.bundleLimits)
	}

	if service.pageFetcher != nil {
		service.registry = service.registry.WithPageFetcher(service.pageFetcher)
	}

	if service.previewScope == nil {
		service.previewScope = func(context.Context) string { return "local" }
	}

	service.previewLimits = service.previewLimits.normalized()
	service.previewSlots = make(chan struct{}, service.previewLimits.ConcurrentPreviews)

	defaults := DefaultRemoteImportLimits()
	if service.remoteLimits.AssetsPerRecipe <= 0 {
		service.remoteLimits.AssetsPerRecipe = defaults.AssetsPerRecipe
	}

	if service.remoteLimits.Requests <= 0 {
		service.remoteLimits.Requests = defaults.Requests
	}

	if service.remoteLimits.Bytes <= 0 {
		service.remoteLimits.Bytes = defaults.Bytes
	}

	if service.remoteLimits.Concurrent <= 0 {
		service.remoteLimits.Concurrent = defaults.Concurrent
	}

	if service.remoteLimits.Duration <= 0 {
		service.remoteLimits.Duration = defaults.Duration
	}

	service.remoteSlots = make(chan struct{}, service.remoteLimits.Concurrent)

	return service
}

// ImportExternal brings decoded third-party exports through the same
// validation, duplicate, asset, and persistence boundary as SREF packages.
func (s *Service) ImportExternal(ctx context.Context, decoded []importer.ImportBatch, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	var items []ImportItem

	metadata := map[recipe.RecipeID]library.ImportedLibraryMetadata{}
	diagnostics := map[recipe.RecipeID][]string{}

	for _, batch := range decoded {
		for _, imported := range batch.Recipes {
			document := imported.Document
			item := ImportItem{
				Document: &document, RemoteAssets: imported.Assets,
				History:        historyForImport(batch, imported),
				EmbeddedAssets: imported.EmbeddedAssets, PortableAssetReferences: imported.PortableAssetReferences,
			}

			metadata[document.ID] = toLibraryMetadata(imported.LibraryMetadata)
			for _, diagnostic := range append(append([]importer.Diagnostic(nil), batch.Diagnostics...), imported.Diagnostics...) {
				diagnostics[document.ID] = append(diagnostics[document.ID], diagnostic.Message)
			}

			items = append(items, item)
		}
	}

	results, err := s.Import(ctx, items, policy)
	if err != nil {
		return nil, err
	}

	return s.finishExternalImport(ctx, results, metadata, diagnostics)
}

// ImportSources is the common orchestration entry point. Every transport hands
// source inputs to the same registry and every resulting candidate then passes
// through the same validation, duplicate, asset, metadata, and atomic commit
// policy.
func (s *Service) ImportSources(ctx context.Context, inputs []importer.Input, options importer.Options, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	if len(inputs) == 0 || len(inputs) > library.MaximumImportRecipes {
		return nil, fmt.Errorf("an import carries between 1 and %d sources", library.MaximumImportRecipes)
	}

	return s.ImportSourceSequence(ctx, func(yield func(importer.Input, error) bool) {
		for _, input := range inputs {
			if !yield(input, nil) {
				return
			}
		}
	}, options, policy)
}

// ImportSourceSequence decodes sources as they arrive and commits their recipes
// atomically after the sequence succeeds. It uses the same archive admission and
// validation as ImportSources, without retaining each source's original bytes.
func (s *Service) ImportSourceSequence(ctx context.Context, inputs iter.Seq2[importer.Input, error], options importer.Options, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	options.WorkBudget = archivepolicy.NewChildBudget(sref.DefaultLimits().WorkBytes, options.WorkBudget)

	var batches []importer.ImportBatch

	for input, err := range inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if err != nil {
			return nil, err
		}

		if len(batches) >= library.MaximumImportRecipes {
			return nil, fmt.Errorf("an import carries between 1 and %d sources", library.MaximumImportRecipes)
		}

		batch, err := s.decodeSource(ctx, input, options)
		if err != nil {
			return nil, err
		}

		batches = append(batches, batch)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if len(batches) == 0 {
		return nil, fmt.Errorf("an import carries between 1 and %d sources", library.MaximumImportRecipes)
	}

	return s.ImportExternal(ctx, batches, policy)
}

// ProbeSources reports the adapters orchestration would select without
// interpreting or committing the sources. Transports can present format and
// capability information without owning detection rules.
func (s *Service) ProbeSources(ctx context.Context, inputs []importer.Input) ([]importer.Format, error) {
	formats := make([]importer.Format, 0, len(inputs))
	for _, input := range inputs {
		format, _, err := s.registry.Probe(ctx, input)
		if err != nil {
			return nil, err
		}

		formats = append(formats, format)
	}

	return formats, nil
}

func (s *Service) decodeSource(ctx context.Context, input importer.Input, options importer.Options) (importer.ImportBatch, error) {
	archive := len(input.Data) >= 4 && bytes.Equal(input.Data[:4], []byte("PK\x03\x04"))
	if !archive {
		return s.registry.Import(ctx, input, options)
	}

	release, err := s.acquireArchiveReader(ctx)
	if err != nil {
		return importer.ImportBatch{}, err
	}
	defer release()

	return s.registry.Import(ctx, input, options)
}

func (s *Service) finishExternalImport(
	ctx context.Context,
	results []library.ImportResult,
	metadata map[recipe.RecipeID]library.ImportedLibraryMetadata,
	warnings map[recipe.RecipeID][]string,
) ([]library.ImportResult, error) {
	for index := range results {
		results[index].Warnings = append(results[index].Warnings, warnings[results[index].RecipeID]...)
	}

	for index, result := range results {
		if result.Outcome == library.ImportSkipped {
			continue
		}

		importedMetadata, ok := metadata[result.RecipeID]
		if !ok {
			continue
		}

		// The recipe is already stored, so metadata this library will not hold
		// becomes a diagnostic on that recipe rather than failing the batch.
		if err := s.library.ApplyImportedLibraryMetadata(ctx, string(result.EntryID), importedMetadata); err != nil {
			results[index].Warnings = append(results[index].Warnings,
				"This recipe was imported, but the library details the source carried with it were not: "+err.Error()+".")
		}
	}

	return results, nil
}

// ImportURL fetches and imports a recipe web page through the importer registry, preserving classified fetch and extraction errors.
func (s *Service) ImportURL(ctx context.Context, rawURL string, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	return s.ImportSources(ctx, []importer.Input{{URL: rawURL}}, importer.Options{}, policy)
}

func toLibraryMetadata(value importer.LibraryMetadata) library.ImportedLibraryMetadata {
	result := library.ImportedLibraryMetadata{Favorite: value.Favorite, Rating: value.Rating, PersonalNote: value.PersonalNote}
	if value.ImportedCookCount != nil {
		result.CookCount = &library.ImportedCookCountBaseline{Count: value.ImportedCookCount.Count, Source: value.ImportedCookCount.Source, SourceKey: value.ImportedCookCount.SourceKey}
	}

	return result
}

// ImportDocuments brings bare SREF recipe documents in.
func (s *Service) ImportDocuments(ctx context.Context, documents [][]byte, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	inputs := make([]importer.Input, len(documents))
	for index, data := range documents {
		inputs[index] = importer.Input{Name: "recipe.json", MediaType: "application/json", Data: data}
	}

	return s.ImportSources(ctx, inputs, importer.Options{}, policy)
}

func (s *Service) acquireArchiveReader(ctx context.Context) (func(), error) {
	select {
	case s.archiveSlots <- struct{}{}:
		return func() { <-s.archiveSlots }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for archive reader capacity: %w", ctx.Err())
	}
}

// ImportPackage brings a `.sref` package in. The package is fully verified
// before anything is stored, then its photographs are registered so the recipe
// that names them is not left pointing at nothing.
func (s *Service) ImportPackage(ctx context.Context, data []byte, policy library.DuplicatePolicy) ([]library.ImportResult, error) {
	return s.ImportSources(ctx, []importer.Input{{Name: "recipe.sref", MediaType: "application/zip", Data: data}}, importer.Options{}, policy)
}

// Formats returns the same registered adapters used by preview and commit.
func (s *Service) Formats() []importer.Format { return s.registry.Formats() }
