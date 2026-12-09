package exchange

import (
	"context"
	"sync"

	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
)

// CandidateAnalyzer checks staged recipes for library matches.
type CandidateAnalyzer interface {
	PreflightImportIdentities(ctx context.Context, documents []recipe.Document, policy library.DuplicatePolicy) ([]bool, error)
	AnalyzeImportCandidates(context.Context, []recipe.Document) ([]library.ImportAnalysis, error)
}

// PreviewStore stages import candidates for review within their authorization scope.
type PreviewStore struct {
	Measurements *MeasurementResolver
	*previewSessions
	inputs *importInputs
}

// MeasurementResolver plans and applies measurement decisions against a staged revision.
type MeasurementResolver struct {
	*previewSessions
}

type previewSessions struct {
	analyzer            CandidateAnalyzer
	previewsMu          sync.Mutex
	previews            map[string]*previewSession
	previewLimits       PreviewLimits
	previewSlots        chan struct{}
	previewStats        PreviewStats
	pendingPreviewBytes int64
	previewScope        func(context.Context) string
}

// NewPreviewStore stages and reviews imports using the supplied candidate analyzer.
func NewPreviewStore(analyzer CandidateAnalyzer, options ...Option) *PreviewStore {
	return newPreviewStore(analyzer, configure(options))
}

func newPreviewStore(analyzer CandidateAnalyzer, cfg *settings) *PreviewStore {
	sessions := &previewSessions{
		analyzer:      analyzer,
		previews:      make(map[string]*previewSession),
		previewLimits: cfg.previewLimits,
		previewSlots:  make(chan struct{}, cfg.previewLimits.ConcurrentPreviews),
		previewScope:  cfg.previewScope,
	}

	return &PreviewStore{
		Measurements:    &MeasurementResolver{previewSessions: sessions},
		previewSessions: sessions,
		inputs:          &cfg.importInputs,
	}
}
