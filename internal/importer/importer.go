// Package importer is the format-neutral boundary for bringing recipes from
// third-party applications into Savorum. Each source format is an adapter;
// validation, duplicate handling, persistence, and reporting remain shared.
package importer

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/sref/archivepolicy"
)

// ErrUnsupportedFormat reports that no registered adapter recognizes an input.
var ErrUnsupportedFormat = errors.New("unsupported recipe import format")

// Confidence is an adapter's evidence that it understands an input. Extension
// evidence is deliberately weaker than evidence from the bytes themselves.
type Confidence uint8

// Confidence levels rank extension evidence below recognized content signatures.
const (
	// ConfidenceNone means the adapter found no evidence that it owns the input.
	ConfidenceNone      Confidence = 0
	ConfidenceExtension Confidence = 20
	// ConfidenceHeadings ranks plain recipe headings below structured format signatures.
	ConfidenceHeadings Confidence = 60
	ConfidenceContent  Confidence = 80
	ConfidenceExact    Confidence = 100
)

// Capabilities describe useful source properties to orchestration and UI.
// They never license an adapter to discard a source concept silently.
type Capabilities struct {
	Collection             bool
	Images                 bool
	StructuredIngredients  bool
	StructuredInstructions bool
	SourceIdentity         bool
	Organization           bool
	Refresh                bool
}

// Format identifies an import format and the source concepts it can preserve.
type Format struct {
	InputKinds   []string
	MediaTypes   []string
	ID           string
	Name         string
	Version      string
	Extensions   []string
	Capabilities Capabilities
}

// Input is the transport-neutral source presented to an adapter. A source is
// either already-held bytes or a URL that the adapter knows how to fetch under
// its own bounded source policy. It contains no database or asset-store handle.
type Input struct {
	Name      string
	MediaType string
	URL       string
	Data      []byte
}

// ProbeResult explains an adapter's confidence that it recognizes an input.
type ProbeResult struct {
	// chargesInput is set when the archive reader charges the source bytes.
	chargesInput bool
	Confidence   Confidence
	Reason       string
}

// Options supplies resource controls shared by import adapters.
type Options struct {
	pageFetcher PageFetcher
	// WorkBudget is shared across all sources in one import operation.
	WorkBudget *archivepolicy.Budget
	// OCRLanguage is an optional BCP 47 tag or installed Tesseract language
	// code (such as "fr", "ja", or "fra+eng") for PDF and image extraction.
	OCRLanguage string
}

func (o Options) workBudget(maximum int64) *archivepolicy.Budget {
	if o.WorkBudget != nil {
		return archivepolicy.NewChildBudget(maximum, o.WorkBudget)
	}

	return archivepolicy.NewBudget(maximum)
}

// Adapter understands one source format and produces candidates only. It has
// no persistence capability: validation, duplicate analysis, preview, asset
// ingestion, revision creation, and commit belong to exchange.Service.
type Adapter interface {
	AvailableFormat() (Format, bool)
	Format() Format
	Probe(context.Context, Input) ProbeResult
	Import(context.Context, Input, Options) (ImportBatch, error)
}

// Registry selects among a fixed set of import adapters.
type Registry struct {
	pageFetcher PageFetcher
	adapters    []Adapter
}

// ImportBatch is the complete, format-neutral interpretation of one export.
// Documents are portable recipe facts; everything else gives the shared import
// service enough context to persist Savorum-local library facts deliberately.
type ImportBatch struct {
	Source        ImportSource
	Recipes       []ImportedRecipe
	Organizations []ImportedOrganization
	Diagnostics   []Diagnostic
}

// ImportSource records the selected adapter and the kind of supplied input.
type ImportSource struct {
	Format    Format
	InputName string
	InputKind string
}

// ReviewSource carries the original text and the post that supplied it.
type ReviewSource struct {
	Text       string
	SharedFrom string
}

// ImportedRecipe combines a portable document with source-local import facts.
type ImportedRecipe struct {
	Document                recipe.Document
	SourceKey               string
	Assets                  []RemoteAsset
	EmbeddedAssets          []EmbeddedAsset
	PortableAssetReferences bool
	ReviewSource            *ReviewSource
	// ImporterMetadata is source-local state needed for future re-import but
	// is not portable recipe content. Exchange retains it with the candidate;
	// import history owns its eventual storage policy.
	ImporterMetadata        map[string]any
	LibraryMetadata         LibraryMetadata
	OrganizationMemberships []OrganizationMembership
	Diagnostics             []Diagnostic
}

// RetainedMetadata combines typed review data with adapter-specific metadata for storage.
func (item *ImportedRecipe) RetainedMetadata() map[string]any {
	if item.ReviewSource == nil {
		return item.ImporterMetadata
	}

	fields := maps.Clone(item.ImporterMetadata)
	if fields == nil {
		fields = make(map[string]any)
	}

	fields["source_text"] = item.ReviewSource.Text
	if item.ReviewSource.SharedFrom != "" {
		fields["shared_from"] = item.ReviewSource.SharedFrom
	}

	return fields
}

// LibraryMetadata contains facts Savorum understands, but which are not part
// of a portable recipe document. Pointers distinguish an exported false/zero
// from a field the source did not provide.
type LibraryMetadata struct {
	Favorite          *bool              `json:"favorite,omitempty"`
	Rating            *uint8             `json:"rating,omitempty"`
	PersonalNote      *string            `json:"personal_note,omitempty"`
	ImportedCookCount *ImportedCookCount `json:"imported_cook_count,omitempty"`
}

// ImportedCookCount is an aggregate asserted by the source, not fabricated
// history. Source and SourceKey make its provenance visible and auditable.
type ImportedCookCount struct {
	Count     uint64 `json:"count"`
	Source    string `json:"source"`
	SourceKey string `json:"source_key"`
}

// OrganizationMembership assigns an imported recipe to a source organization.
type OrganizationMembership struct {
	Kind      string
	SourceKey string
	Name      string
}

// ImportedOrganization names an organization declared by the source export.
type ImportedOrganization struct{ SourceKey, Name string }

// Severity is the legacy display severity of an import diagnostic.
type Severity string

// Severity values control the legacy display emphasis of a diagnostic.
const (
	// SeverityInfo marks diagnostic information that did not prevent import.
	SeverityInfo    Severity = "info"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// DiagnosticClass describes the consequence for the person importing rather
// than an implementation log level. These three answers stay stable across
// adapters: the work stopped, there is a useful action to take, or authored
// content was safely preserved and needs no immediate action.
type DiagnosticClass string

// Diagnostic classes describe whether import stopped or needs follow-up.
const (
	// DiagnosticBlocking means the affected recipe cannot be imported.
	DiagnosticBlocking      DiagnosticClass = "blocking"
	DiagnosticActionable    DiagnosticClass = "actionable"
	DiagnosticInformational DiagnosticClass = "informational"
)

// DiagnosticTarget identifies one affected part of a recipe. ObjectID is a
// portable recipe member identity, so reordering ingredients cannot move a
// diagnostic to a different line.
type DiagnosticTarget struct {
	ObjectID   string                `json:"object_id,omitempty"`
	Field      string                `json:"field,omitempty"`
	Evidence   string                `json:"evidence,omitempty"`
	Preserved  string                `json:"preserved,omitempty"`
	Action     string                `json:"action,omitempty"`
	Resolution *ResolutionDescriptor `json:"resolution,omitempty"`
}

// ResolutionDescriptor marks a diagnostic occurrence as safely bulk
// resolvable. Diagnostics without one remain individual review work.
type ResolutionDescriptor = ingredientparser.Ambiguity

// Diagnostic is the fidelity-report model shared by every adapter and import
// preview. It records normalization, unsupported content, and actual errors
// without collapsing them into an unstructured log string.
//
// Its receivers are deliberately mixed: UnmarshalJSON has to take a pointer to
// fill the value it decodes into, while the accessors stay on the value so a
// Diagnostic read out of a slice or a map needs no address.
type Diagnostic struct {
	Code     string             `json:"code"`
	Class    DiagnosticClass    `json:"class,omitempty"`
	Message  string             `json:"message"`
	Severity Severity           `json:"severity,omitempty"`
	Area     string             `json:"area,omitempty"`
	Count    int                `json:"count,omitempty"`
	Targets  []DiagnosticTarget `json:"targets,omitempty"`
}

// RemoteAsset describes media an export references but does not carry. The
// shared exchange service fetches and stores it; adapters only identify it.
type RemoteAsset struct {
	URL string `json:"url"`
	// LogicalID is the identifier the stored asset will take, for an adapter
	// whose document already refers to the image from a step. Leave it empty
	// and the exchange names the asset itself.
	LogicalID string `json:"logical_id,omitempty"`
	// RecipeImage says the successfully fetched image belongs in the recipe's
	// ordered image collection. The exchange service appends these references
	// in source order and selects the first successfully fetched one as primary.
	RecipeImage bool                 `json:"recipe_image,omitempty"`
	Role        recipe.AssetRole     `json:"role,omitempty"`
	Alt         string               `json:"alt,omitempty"`
	Caption     string               `json:"caption,omitempty"`
	Creator     string               `json:"creator,omitempty"`
	Credit      string               `json:"credit,omitempty"`
	Rights      string               `json:"rights,omitempty"`
	License     *recipe.AssetLicense `json:"license,omitempty"`
}

// EmbeddedAsset is media carried by an input package. It is verified by the
// source adapter before being returned and is still only a candidate: the
// shared orchestrator decides whether and when to ingest it.
type EmbeddedAsset struct {
	ID        string
	Path      string
	MediaType string
	SHA256    string
	Bytes     []byte
}

// NewRegistry creates a registry that probes adapters in declaration order.
func NewRegistry(adapters ...Adapter) Registry {
	return Registry{adapters: append([]Adapter(nil), adapters...)}
}

// DefaultRegistry is the composition point for source-specific adapters.
// Adding another importer does not change HTTP, CLI, or library services.
func DefaultRegistry() Registry {
	return defaultRegistry(newSREFAdapter())
}

func defaultRegistry(sref srefAdapter) Registry {
	return NewRegistry(
		sref, plainTextAdapter{}, webRecipeAdapter{}, cookbookManagerAdapter{}, paprikaAdapter{},
		mealieAdapter{}, tandoorAdapter{}, melaAdapter{}, cooklangAdapter{}, croutonAdapter{},
		recipeKeeperAdapter{}, documentAdapter{},
	)
}

// WithPageFetcher returns a registry whose web page adapter retrieves pages
// with fetch.
func (r Registry) WithPageFetcher(fetch PageFetcher) Registry {
	r.pageFetcher = fetch
	return r
}

// Formats returns immutable adapter declarations for API and UI discovery.
func (r Registry) Formats() []Format {
	formats := make([]Format, len(r.adapters))
	for index, adapter := range r.adapters {
		formats[index] = discoveryFormat(adapter.Format())
	}

	return formats
}

func discoveryFormat(format Format) Format {
	format.Extensions = slices.Clone(format.Extensions)
	format.InputKinds = slices.Clone(format.InputKinds)

	format.MediaTypes = slices.Clone(format.MediaTypes)
	if len(format.InputKinds) == 0 {
		format.InputKinds = []string{"file"}
	}

	return format
}

// Probe reports the best source match without interpreting it.
func (r Registry) Probe(ctx context.Context, input Input) (Format, ProbeResult, error) {
	candidates := r.candidates(ctx, input)
	if len(candidates) == 0 {
		return Format{}, ProbeResult{}, unsupported(input)
	}

	return candidates[0].adapter.Format(), candidates[0].probe, nil
}

// Import selects adapters by content evidence, then asks them to interpret the
// source in descending confidence order. A misleading extension can never
// outrank a signature or root discriminator in the content.
func (r Registry) Import(ctx context.Context, input Input, options Options) (ImportBatch, error) {
	candidates := r.candidates(ctx, input)
	if len(candidates) == 0 {
		return ImportBatch{}, unsupported(input)
	}

	options.pageFetcher = r.pageFetcher

	var failures []error

	charged := false
	for _, candidate := range candidates {
		if !candidate.probe.chargesInput && !charged {
			if err := options.WorkBudget.Spend(int64(len(input.Data))); err != nil {
				return ImportBatch{}, err
			}

			charged = true
		}

		decoded, err := candidate.adapter.Import(ctx, input, options)
		if err == nil {
			if decoded.Source.Format.ID == "" {
				decoded.Source.Format = candidate.adapter.Format()
			}

			decoded.Source.InputName = input.Name

			decoded.Source.InputKind = "file"
			if input.URL != "" {
				decoded.Source.InputKind = "url"
			}

			return decoded, nil
		}

		failures = append(failures, fmt.Errorf("%s: %w", candidate.adapter.Format().Name, err))
		if candidate.probe.Confidence == ConfidenceExact {
			break
		}
	}

	return ImportBatch{}, fmt.Errorf("import %q: %w", inputName(input), errors.Join(failures...))
}

// Decode imports held bytes using a background context.
func (r Registry) Decode(data []byte, filename string) (ImportBatch, error) {
	return r.DecodeContext(context.Background(), data, filename)
}

// DecodeContext lets adapters that perform bounded parser work observe request
// cancellation while preserving the ordinary decoder contract for simpler
// formats.
func (r Registry) DecodeContext(ctx context.Context, data []byte, filename string) (ImportBatch, error) {
	return r.Import(ctx, Input{Name: filename, Data: data}, Options{})
}

// Supports reports whether any adapter declares the filename's extension.
func (r Registry) Supports(filename string) bool {
	extension := strings.ToLower(filepath.Ext(filename))
	for _, adapter := range r.adapters {
		if slices.Contains(adapter.Format().Extensions, extension) {
			return true
		}
	}

	return false
}

type adapterCandidate struct {
	adapter Adapter
	probe   ProbeResult
	order   int
}

func (r Registry) candidates(ctx context.Context, input Input) []adapterCandidate {
	result := make([]adapterCandidate, 0, len(r.adapters))
	for index, adapter := range r.adapters {
		probe := adapter.Probe(ctx, input)
		if probe.Confidence > ConfidenceNone {
			result = append(result, adapterCandidate{adapter: adapter, probe: probe, order: index})
		}
	}

	sort.SliceStable(result, func(i, j int) bool {
		if result[i].probe.Confidence == result[j].probe.Confidence {
			return result[i].order < result[j].order
		}

		return result[i].probe.Confidence > result[j].probe.Confidence
	})

	return result
}

func unsupported(input Input) error {
	extension := strings.ToLower(filepath.Ext(input.Name))
	if extension == "" {
		extension = input.MediaType
	}

	return fmt.Errorf("%w: %s", ErrUnsupportedFormat, extension)
}

func inputName(input Input) string {
	if strings.TrimSpace(input.Name) != "" {
		return filepath.Base(input.Name)
	}

	if strings.TrimSpace(input.URL) != "" {
		return input.URL
	}

	return "input"
}

func extensionConfidence(format Format, name string) Confidence {
	extension := strings.ToLower(filepath.Ext(name))
	if slices.Contains(format.Extensions, extension) {
		return ConfidenceExtension
	}

	return ConfidenceNone
}

// ReadingLocale is the locale one document's ingredient lines are read under:
// the stated locale, or else the alias vocabulary's language. Every stage of
// an import must use it, so an answer is applied under the reading that found
// the ambiguity.
func ReadingLocale(document recipe.Document) string {
	if locale := strings.TrimSpace(document.SourceLocale); locale != "" {
		return locale
	}

	return ingredientparser.AliasLanguage
}

func appendUnresolvedDiagnostic(item *ImportedRecipe) {
	if targets := unresolvedIngredientTargets(item.Document); len(targets) > 0 {
		count := len(targets)
		item.Diagnostics = append(item.Diagnostics, Diagnostic{
			Code: "ingredient-review-required", Class: DiagnosticActionable,
			Severity: SeverityWarning, Area: "ingredients", Count: count, Targets: targets,
			Message: fmt.Sprintf("Review %d ambiguous ingredient %s.", count, plural(count, "amount", "amounts")),
		})
	}
}

func unresolvedIngredientTargets(document recipe.Document) []DiagnosticTarget {
	var targets []DiagnosticTarget

	for _, section := range document.IngredientSections {
		for _, ingredient := range section.Ingredients {
			if ingredient.Normalization != nil && ingredient.Normalization.Method == recipe.NormalizationUnresolved {
				target := DiagnosticTarget{
					ObjectID: ingredient.ID, Field: "quantity", Evidence: ingredient.SourceText,
					Preserved: "The ingredient line was kept as written.",
					Action:    "Correct the amount or keep the authored wording.",
				}

				parsed := ingredientparser.ParseDetailed(ingredient.SourceText, ingredient.ID, ReadingLocale(document))
				if len(parsed.Ambiguities) == 0 {
					targets = append(targets, target)
					continue
				}

				for _, ambiguity := range parsed.Ambiguities {
					resolved := target
					resolved.Resolution = &ambiguity
					targets = append(targets, resolved)
				}
			}
		}
	}

	return targets
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}

	return many
}
