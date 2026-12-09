package library

import (
	"context"
	"fmt"

	"github.com/savorum/savorum/internal/recipe"
)

// PendingPhotographs names a recipe whose import deferred photographs.
type PendingPhotographs struct {
	LibraryID string
	EntryID   EntryID
}

// PendingPhotographs lists up to limit recipes with deferred photographs after
// the given entry ID.
func (s *ReconciliationService) PendingPhotographs(ctx context.Context, after EntryID, limit int) ([]PendingPhotographs, error) {
	if limit <= 0 {
		return nil, nil
	}

	pending, err := s.repository.ListPendingPhotographs(ctx, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list recipes with pending photographs: %w", err)
	}

	return pending, nil
}

// CompletePendingPhotographs stores photographs an import deferred, recorded as
// part of the import. Unlike Update, it writes extensions as given.
func (s *ReconciliationService) CompletePendingPhotographs(ctx context.Context, id EntryID, expectedRevision uint64, document recipe.Document) (Entry, error) {
	entry, err := s.recipes.getForTransition(ctx, id, StateActive, expectedRevision)
	if err != nil {
		return Entry{}, err
	}

	if document.ID != entry.Recipe.ID {
		return Entry{}, ErrDocumentIdentityChange
	}

	if err := s.recipes.validate(document, s.recipes.units); err != nil {
		return Entry{}, err
	}

	return s.recipes.revise(ctx, RevisionCommand{
		ID:               id,
		ExpectedRevision: expectedRevision,
		Recipe:           document,
		CurrentState:     StateActive,
		TargetState:      StateActive,
		Metadata:         RevisionMetadata{Cause: RevisionCauseImport},
	})
}
