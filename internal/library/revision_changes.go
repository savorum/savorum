package library

import (
	"github.com/savorum/savorum/internal/jsonvalue"
	"github.com/savorum/savorum/internal/recipe"
)

// areaOrder lists recipe areas in reading order.
var areaOrder = []string{
	AreaTitle,
	AreaDescription,
	AreaYield,
	AreaNutrition,
	AreaClaims,
	AreaTimes,
	AreaIngredients,
	AreaInstructions,
	AreaNotes,
	AreaVariants,
	AreaEquipment,
	AreaPhotos,
	AreaSource,
	AreaLabels,
	AreaLanguage,
	AreaTranslations,
	AreaOther,
}

// ChangedAreas names the recipe areas that differ between two retained
// revisions. Comparison is semantic: a re-encoding that says the same thing is
// not a change, and neither is a reordering the canonical form resolves.
func ChangedAreas(previous, current recipe.Document) []string {
	return changedAreas(semanticFields(previous), semanticFields(current))
}

// changedAreas compares prepared semantic fields so a history page can prepare
// each document once.
func changedAreas(before, after jsonvalue.Object) []string {
	if before == nil || after == nil {
		return nil
	}

	seen := map[string]bool{}

	for key, value := range after {
		if key == "id" || key == "schema_version" {
			continue
		}

		if !semanticAnyEqual(before[key], value) {
			seen[DocumentArea(key)] = true
		}
	}

	for key, value := range before {
		if key == "id" || key == "schema_version" {
			continue
		}

		if _, present := after[key]; !present && !isEmptyValue(value) {
			seen[DocumentArea(key)] = true
		}
	}

	areas := make([]string, 0, len(seen))

	for _, area := range areaOrder {
		if seen[area] {
			areas = append(areas, area)
		}
	}

	return areas
}

// revisionSummaries derives a history page from one read of full revision rows.
// The rows are newest first and include one revision beyond the page as the
// predecessor of its oldest member. A revision with no predecessor is the first
// revision and keeps nil Changes. A revision whose document is unchanged keeps
// an empty change list.
func revisionSummaries(documents []Revision, limit int) []RevisionSummary {
	count := min(limit, len(documents))
	if count == 0 {
		return []RevisionSummary{}
	}

	fields := make([]jsonvalue.Object, len(documents))
	for index, document := range documents {
		fields[index] = semanticFields(document.Recipe)
	}

	summaries := make([]RevisionSummary, count)
	for index := range count {
		document := documents[index]
		summaries[index] = RevisionSummary{
			ActorID:        document.ActorID,
			ActorName:      document.ActorName,
			EntryID:        document.EntryID,
			Number:         document.Number,
			State:          document.State,
			Cause:          document.Cause,
			SourceRevision: document.SourceRevision,
			CreatedAt:      document.CreatedAt,
		}

		if index+1 < len(documents) {
			summaries[index].Changes = changedAreas(fields[index+1], fields[index])
		}
	}

	return summaries
}
