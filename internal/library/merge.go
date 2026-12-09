package library

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
)

// MergeConflict locates different values in the two recipes being compared.
type MergeConflict struct {
	Path  string `json:"path"`
	Left  any    `json:"left,omitempty"`
	Right any    `json:"right,omitempty"`
}

// RecipeMergePreview pairs the compared entries with a suggested document and unresolved differences.
type RecipeMergePreview struct {
	Left      Entry           `json:"left"`
	Right     Entry           `json:"right"`
	Suggested recipe.Document `json:"suggested"`
	Conflicts []MergeConflict `json:"conflicts"`
}

// RecipeMergeRequest identifies the survivor, duplicate, reviewed revisions, and merged document.
type RecipeMergeRequest struct {
	Survivor                  EntryID         `json:"survivor"`
	Duplicate                 EntryID         `json:"duplicate"`
	ExpectedSurvivorRevision  uint64          `json:"expected_survivor_revision"`
	ExpectedDuplicateRevision uint64          `json:"expected_duplicate_revision"`
	Recipe                    recipe.Document `json:"recipe"`
}

// MergeMutation carries the validated changes for an atomic duplicate merge.
type MergeMutation struct {
	Recipe                    recipe.Document
	Survivor                  EntryID
	Duplicate                 EntryID
	ExpectedSurvivorRevision  uint64
	ExpectedDuplicateRevision uint64
	Timestamp                 time.Time
}

// CompareRecipes proposes a merged document and identifies conflicting values without writing.
func (s *ReconciliationService) CompareRecipes(ctx context.Context, leftID, rightID EntryID) (RecipeMergePreview, error) {
	if leftID == rightID {
		return RecipeMergePreview{}, fmt.Errorf("%w: two distinct recipes are required", ErrInvalidOrganization)
	}

	left, err := s.repository.Get(ctx, leftID, StateActive)
	if err != nil {
		return RecipeMergePreview{}, err
	}

	right, err := s.repository.Get(ctx, rightID, StateActive)
	if err != nil {
		return RecipeMergePreview{}, err
	}

	if err := validateDocumentEncoding(left.Recipe, right.Recipe); err != nil {
		return RecipeMergePreview{}, err
	}

	suggested, conflicts := twoWayMerge(left.Recipe, right.Recipe)

	return RecipeMergePreview{Left: left, Right: right, Suggested: suggested, Conflicts: conflicts}, nil
}

// MergeRecipes validates a reviewed merge and commits it to the surviving entry.
func (s *ReconciliationService) MergeRecipes(ctx context.Context, request RecipeMergeRequest) (Entry, error) {
	if request.Survivor == "" || request.Duplicate == "" || request.Survivor == request.Duplicate {
		return Entry{}, fmt.Errorf("%w: two distinct recipes are required", ErrInvalidOrganization)
	}

	left, err := s.repository.Get(ctx, request.Survivor, StateActive)
	if err != nil {
		return Entry{}, err
	}

	right, err := s.repository.Get(ctx, request.Duplicate, StateActive)
	if err != nil {
		return Entry{}, err
	}

	if err := validateDocumentEncoding(left.Recipe, right.Recipe, request.Recipe); err != nil {
		return Entry{}, err
	}

	if request.ExpectedSurvivorRevision == 0 {
		request.ExpectedSurvivorRevision = left.Revision
	}

	if request.ExpectedDuplicateRevision == 0 {
		request.ExpectedDuplicateRevision = right.Revision
	}

	if left.Revision != request.ExpectedSurvivorRevision || right.Revision != request.ExpectedDuplicateRevision {
		if left.Revision != request.ExpectedSurvivorRevision {
			return Entry{}, &PreconditionError{EntryID: left.ID, Expected: request.ExpectedSurvivorRevision, Current: left.Revision}
		}

		return Entry{}, &PreconditionError{EntryID: right.ID, Expected: request.ExpectedDuplicateRevision, Current: right.Revision}
	}

	if request.Recipe.ID != left.Recipe.ID {
		return Entry{}, ErrDocumentIdentityChange
	}

	lf, rf := semanticFields(left.Recipe), semanticFields(right.Recipe)
	_, conflicts := mergeComparedFields(left.Recipe, right.Recipe, lf, rf)

	fields := semanticFields(request.Recipe)
	for _, conflict := range conflicts {
		value := fields[conflict.Path]
		if semanticAnyEqual(value, lf[conflict.Path]) || semanticAnyEqual(value, rf[conflict.Path]) {
			continue
		}

		return Entry{}, fmt.Errorf("%w: merge conflict %s requires an explicit left or right choice", ErrConflict, conflict.Path)
	}

	if err := s.recipes.validate(request.Recipe, s.recipes.units); err != nil {
		return Entry{}, err
	}

	return s.repository.MergeEntries(ctx, MergeMutation{Recipe: request.Recipe, Survivor: request.Survivor, Duplicate: request.Duplicate, ExpectedSurvivorRevision: request.ExpectedSurvivorRevision, ExpectedDuplicateRevision: request.ExpectedDuplicateRevision, Timestamp: s.recipes.now().UTC()})
}

func twoWayMerge(left, right recipe.Document) (recipe.Document, []MergeConflict) {
	return mergeComparedFields(left, right, semanticFields(left), semanticFields(right))
}

func mergeComparedFields(left, right recipe.Document, lf, rf jsonvalue.Object) (recipe.Document, []MergeConflict) {
	merged := left

	var (
		conflicts []MergeConflict
		rawRight  jsonvalue.Object
	)

	for _, k := range sortedFieldNames(lf, rf) {
		if k == "id" || k == "schema_version" {
			continue
		}

		l, r := lf[k], rf[k]
		if semanticAnyEqual(l, r) {
			continue
		}

		if isEmptyValue(l) && !isEmptyValue(r) {
			// Preserve the source side's original order; canonicalization is
			// only for comparison.
			if rawRight == nil {
				rawRight = rawDocumentFields(right)
			}

			_ = setDocumentFieldValue(&merged, k, rawRight[k])

			continue
		}

		if !isEmptyValue(l) && isEmptyValue(r) {
			continue
		}

		conflicts = append(conflicts, MergeConflict{Path: k, Left: l.Native(), Right: r.Native()})
	}

	return merged, conflicts
}

func isEmptyValue(value *jsonvalue.Value) bool {
	switch {
	case value.IsNull():
		return true
	case value.IsText():
		return strings.TrimSpace(value.Text) == ""
	case value.IsArray():
		return len(value.Elements) == 0
	case value.IsObject():
		return len(value.Members) == 0
	default:
		return false
	}
}
