package library

// This file contains the source refresh model. Import history owns the base
// snapshot; recipe revisions remain ordinary user-visible revisions.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
)

// ErrNoSourceBaseline reports that an entry has no imported snapshot to compare against.
var ErrNoSourceBaseline = errors.New("recipe has no source-import baseline")

// RefreshConflict locates a value changed differently in the local and upstream recipes.
type RefreshConflict struct {
	Path   string `json:"path"`
	Area   string `json:"area"`
	Base   any    `json:"base,omitempty"`
	Local  any    `json:"local,omitempty"`
	Remote any    `json:"remote,omitempty"`
}

// SourceRefreshPreview holds a three-way comparison against the last imported snapshot.
type SourceRefreshPreview struct {
	ID               string            `json:"id"`
	EntryID          EntryID           `json:"entry_id"`
	ExpectedRevision uint64            `json:"expected_revision"`
	BaseRevision     uint64            `json:"base_revision"`
	Base             recipe.Document   `json:"base"`
	Local            recipe.Document   `json:"local"`
	Remote           recipe.Document   `json:"remote"`
	Merged           recipe.Document   `json:"merged"`
	Conflicts        []RefreshConflict `json:"conflicts"`
	Summary          []string          `json:"summary"`
}

// RefreshChoice selects which side of a source-refresh conflict to retain.
type RefreshChoice string

// Choices available when resolving an upstream-refresh conflict.
const (
	RefreshUseLocal  RefreshChoice = "local"
	RefreshUseRemote RefreshChoice = "remote"
)

// RefreshResolution selects the local or upstream value at one conflicting path.
type RefreshResolution struct {
	Path   string        `json:"path"`
	Choice RefreshChoice `json:"choice"`
}

// CheckSourceUpdates previews upstream changes against the expected local revision.
func (s *ReconciliationService) CheckSourceUpdates(ctx context.Context, id EntryID, remote recipe.Document, expectedRevision uint64) (SourceRefreshPreview, error) {
	entry, err := s.repository.Get(ctx, id, StateActive)
	if err != nil {
		return SourceRefreshPreview{}, err
	}

	if expectedRevision == 0 {
		expectedRevision = entry.Revision
	}

	if entry.Revision != expectedRevision {
		return SourceRefreshPreview{}, &PreconditionError{EntryID: id, Expected: expectedRevision, Current: entry.Revision}
	}

	if remote.ID != entry.Recipe.ID {
		return SourceRefreshPreview{}, ErrDocumentIdentityChange
	}

	var (
		baseline     *recipe.Document
		baseRevision uint64
	)

	stored, baselineErr := s.repository.GetSourceImportBaseline(ctx, id)
	if baselineErr == nil {
		document := stored.Document
		baseline = &document
		baseRevision = stored.Revision
	} else if !errors.Is(baselineErr, ErrNoSourceBaseline) {
		return SourceRefreshPreview{}, baselineErr
	}

	if baseline == nil {
		events, err := s.ListImportEvents(ctx, id, RevisionListOptions{Limit: 100})
		if err != nil {
			return SourceRefreshPreview{}, err
		}

		for _, event := range events {
			if event.SourceSnapshot != nil {
				snapshot := *event.SourceSnapshot
				baseline = &snapshot
				baseRevision = event.BaselineRevision

				break
			}
		}
	}

	if baseline == nil {
		return SourceRefreshPreview{}, ErrNoSourceBaseline
	}

	if err := validateDocumentEncoding(*baseline, entry.Recipe, remote); err != nil {
		return SourceRefreshPreview{}, err
	}

	merged, conflicts, summary := threeWayDocument(*baseline, entry.Recipe, remote)

	digest, err := json.Marshal(remote)
	if err != nil {
		return SourceRefreshPreview{}, fmt.Errorf("encode remote recipe for refresh identity: %w", err)
	}

	hash := sha256.Sum256(digest)

	return SourceRefreshPreview{ID: string(id) + ":" + fmt.Sprint(expectedRevision) + ":" + hex.EncodeToString(hash[:8]), EntryID: id, ExpectedRevision: expectedRevision, BaseRevision: baseRevision, Base: *baseline, Local: entry.Recipe, Remote: remote, Merged: merged, Conflicts: conflicts, Summary: summary}, nil
}

// ApplySourceRefresh commits resolved upstream changes after checking the preview's revision.
func (s *ReconciliationService) ApplySourceRefresh(ctx context.Context, preview SourceRefreshPreview, resolutions []RefreshResolution) (Entry, error) {
	entry, err := s.repository.Get(ctx, preview.EntryID, StateActive)
	if err != nil {
		return Entry{}, err
	}

	if err := validateDocumentEncoding(entry.Recipe, preview.Local, preview.Remote, preview.Merged); err != nil {
		return Entry{}, err
	}

	if entry.Revision != preview.ExpectedRevision || !semanticEqual(entry.Recipe, preview.Local) {
		return Entry{}, fmt.Errorf("%w: refresh preview is stale", ErrImportTargetChanged)
	}

	choices := make(map[string]RefreshChoice, len(resolutions))
	for _, resolution := range resolutions {
		choices[resolution.Path] = resolution.Choice
	}

	document, err := preview.resolve(choices)
	if err != nil {
		return Entry{}, err
	}

	if err := s.recipes.validate(document, s.recipes.units); err != nil {
		return Entry{}, err
	}

	snapshot := preview.Remote
	expected := preview.Local
	mut := ImportMutation{ID: preview.EntryID, ExpectedRevision: preview.ExpectedRevision, ExpectedRecipe: &expected, Recipe: document, SourceSnapshot: &snapshot, Timestamp: s.recipes.now().UTC()}
	mut.History = ImportContext{InputKind: "source-refresh", DisplayName: string(preview.EntryID), Importer: "savorum-refresh", ImporterVersion: "1"}

	changed, err := s.repository.ImportMany(ctx, []ImportMutation{mut})
	if err != nil {
		return Entry{}, err
	}

	if len(changed) != 1 {
		return Entry{}, errors.New("refresh did not produce one revision")
	}

	return changed[0], nil
}

func (preview *SourceRefreshPreview) resolve(choices map[string]RefreshChoice) (recipe.Document, error) {
	document := preview.Merged
	if len(preview.Conflicts) == 0 {
		return document, nil
	}

	local, remote := rawDocumentFields(preview.Local), rawDocumentFields(preview.Remote)
	current := rawDocumentFields(document)
	changed := map[string]bool{}

	for _, conflict := range preview.Conflicts {
		path := conflict.Path

		var source jsonvalue.Object

		switch choices[path] {
		case RefreshUseLocal:
			source = local
		case RefreshUseRemote:
			source = remote
		default:
			if _, ok := choices[path]; !ok {
				return recipe.Document{}, fmt.Errorf("%w: conflict %s requires a choice", ErrConflict, path)
			}

			return recipe.Document{}, fmt.Errorf("%w: invalid refresh choice for %s", ErrInvalidOrganization, path)
		}

		segments, err := refreshPathSegments(path)
		if err != nil {
			return recipe.Document{}, err
		}

		key := segments[0].key

		value, ok := resolveDocumentPath(current[key], source[key], segments[1:])
		if !ok {
			return recipe.Document{}, fmt.Errorf("%w: refresh path %q is unavailable", ErrInvalidOrganization, path)
		}

		current[key], changed[key] = value, true
	}

	for key := range changed {
		if err := setDocumentFieldValue(&document, key, current[key]); err != nil {
			return recipe.Document{}, err
		}
	}

	return document, nil
}

// resolveDocumentPath walks the merged field and the chosen field together.
// A missing chosen leaf deletes the corresponding field or stable-ID member.
func resolveDocumentPath(current, chosen *jsonvalue.Value, path []refreshPathSegment) (*jsonvalue.Value, bool) {
	if len(path) == 0 {
		return chosen, true
	}

	step := path[0]
	if step.id {
		items, ok := current.AsArray()
		if !ok {
			return nil, false
		}

		matches := func(value *jsonvalue.Value) bool {
			item, ok := value.AsObject()
			return ok && item["id"].IsString(step.key)
		}

		source, valid := chosen.AsArray()
		if chosen != nil && !valid {
			return nil, false
		}

		var member *jsonvalue.Value
		if i := slices.IndexFunc(source, matches); i >= 0 {
			member = source[i]
		}

		items = slices.Clone(items)

		i := slices.IndexFunc(items, matches)
		if i < 0 {
			if len(path) == 1 && member != nil {
				return jsonvalue.FromArray(append(items, member)), true
			}

			return nil, false
		}

		if len(path) == 1 && member == nil {
			return jsonvalue.FromArray(slices.Delete(items, i, i+1)), true
		}

		items[i], ok = resolveDocumentPath(items[i], member, path[1:])

		return jsonvalue.FromArray(items), ok
	}

	fields, ok := current.AsObject()
	if !ok {
		return nil, false
	}

	fields = maps.Clone(fields)

	source, valid := chosen.AsObject()
	if chosen != nil && !valid {
		return nil, false
	}

	if _, present := source[step.key]; len(path) == 1 && !present {
		_, exists := fields[step.key]
		delete(fields, step.key)

		return jsonvalue.FromObject(fields), exists
	}

	fields[step.key], ok = resolveDocumentPath(fields[step.key], source[step.key], path[1:])

	return jsonvalue.FromObject(fields), ok
}

// refreshPathSegment is one step of a conflict path: a field name, or the
// stable ID of an array member. Unlike a field name, an ID may contain dots.
type refreshPathSegment struct {
	key string
	id  bool
}

// refreshPathSegments parses the paths mergeStableJSON writes: fields separated
// by dots, with each array member addressed by its stable ID in brackets.
func refreshPathSegments(path string) ([]refreshPathSegment, error) {
	invalid := func() error {
		return fmt.Errorf("%w: refresh path %q is invalid", ErrInvalidOrganization, path)
	}

	if path == "" {
		return nil, invalid()
	}

	segments := make([]refreshPathSegment, 0, strings.Count(path, "[")*2+1)

	for index := 0; index < len(path); {
		start := index
		for index < len(path) && path[index] != '.' && path[index] != '[' && path[index] != ']' {
			index++
		}

		if index == start {
			return nil, invalid()
		}

		segments = append(segments, refreshPathSegment{key: path[start:index]})
		if index == len(path) {
			break
		}

		if path[index] == '[' {
			end := strings.IndexByte(path[index+1:], ']')
			if end < 0 {
				return nil, invalid()
			}

			id := path[index+1 : index+1+end]
			if id == "" {
				return nil, invalid()
			}

			segments = append(segments, refreshPathSegment{key: id, id: true})
			index += end + 2

			if index == len(path) {
				break
			}
		}

		if path[index] != '.' {
			return nil, invalid()
		}

		index++

		if index == len(path) {
			return nil, invalid()
		}
	}

	return segments, nil
}

func threeWayDocument(base, local, remote recipe.Document) (recipe.Document, []RefreshConflict, []string) {
	merged := local
	baseFields, localFields, remoteFields := semanticFields(base), semanticFields(local), semanticFields(remote)
	rawBase, rawLocal, rawRemote := rawDocumentFields(base), rawDocumentFields(local), rawDocumentFields(remote)
	keys := sortedFieldNames(baseFields, localFields, remoteFields)

	var (
		conflicts []RefreshConflict
		summary   []string
	)

	for _, key := range keys {
		if key == "id" || key == "schema_version" {
			continue
		}

		b, l, r := baseFields[key], localFields[key], remoteFields[key]
		if key == "ingredient_sections" || key == "instruction_sections" || key == "assets" {
			value, nested := mergeStableJSON(rawBase[key], rawLocal[key], rawRemote[key], key)
			// Every value here was decomposed from a recipe.Document and is
			// written back to the same member of one, so it cannot fail to fit.
			_ = setDocumentFieldValue(&merged, key, value)

			conflicts = append(conflicts, nested...)
			if !semanticAnyEqual(l, r) {
				summary = append(summary, "reconciled "+key)
			}

			continue
		}

		lc, rc := !semanticAnyEqual(l, b), !semanticAnyEqual(r, b)
		switch {
		case !lc && rc:
			_ = setDocumentFieldValue(&merged, key, r)

			summary = append(summary, "source changed "+key)
		case lc && !rc:
			summary = append(summary, "kept local "+key)
		case lc && rc && !semanticAnyEqual(l, r):
			conflicts = append(conflicts, RefreshConflict{Path: key, Area: DocumentArea(key), Base: b.Native(), Local: l.Native(), Remote: r.Native()})
		case lc && rc:
			_ = setDocumentFieldValue(&merged, key, r)
		}
	}

	return merged, conflicts, summary
}

func sortedFieldNames(objects ...jsonvalue.Object) []string {
	keys := map[string]struct{}{}

	for _, object := range objects {
		for key := range object {
			keys[key] = struct{}{}
		}
	}

	return slices.Sorted(maps.Keys(keys))
}

func rawDocumentFields(document recipe.Document) jsonvalue.Object {
	// Public merge and refresh boundaries validate that every document has a
	// generic JSON representation before calling helpers that compare or copy
	// these fields.
	encoded, err := json.Marshal(document)
	if err != nil {
		return nil
	}

	result, err := jsonvalue.Decode(bytes.NewReader(encoded), jsonvalue.ExactNumbers)
	if err != nil {
		return nil
	}

	return result.Members
}

// decodeDocumentJSON reads generic recipe JSON while keeping numbers as their
// source literals. Preserved values may carry integers beyond float64
// precision, which a plain decode would round together and hide a change.
func decodeDocumentJSON(data []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("decode recipe JSON: %w", err)
	}

	return nil
}

// mergeStableJSON recursively applies three-way rules to maps and arrays whose
// members carry stable IDs. It keeps the chosen side's order, while matching
// content by identity so reordering does not turn unrelated edits into a
// conflict.
func mergeStableJSON(base, local, remote *jsonvalue.Value, path string) (*jsonvalue.Value, []RefreshConflict) {
	if semanticAnyEqual(local, base) {
		return remote, nil
	}

	if semanticAnyEqual(remote, base) || semanticAnyEqual(local, remote) {
		return local, nil
	}

	if bm, ok := base.AsObject(); ok {
		lm, lok := local.AsObject()

		rm, rok := remote.AsObject()
		if !lok || !rok {
			return local, []RefreshConflict{{Path: path, Area: DocumentArea(path), Base: base.Native(), Local: local.Native(), Remote: remote.Native()}}
		}

		result := jsonvalue.Object{}
		maps.Copy(result, lm)

		var conflicts []RefreshConflict

		for _, k := range sortedFieldNames(bm, lm, rm) {
			value, c := mergeStableJSON(bm[k], lm[k], rm[k], path+"."+k)
			result[k] = value

			conflicts = append(conflicts, c...)
		}

		return jsonvalue.FromObject(result), conflicts
	}

	if ba, ok := base.AsArray(); ok {
		la, lok := local.AsArray()

		ra, rok := remote.AsArray()
		if !lok || !rok {
			return local, []RefreshConflict{{Path: path, Area: DocumentArea(path), Base: base.Native(), Local: local.Native(), Remote: remote.Native()}}
		}

		items, conflicts := mergeStableArray(ba, la, ra, path)

		return jsonvalue.FromArray(items), conflicts
	}

	return local, []RefreshConflict{{Path: path, Area: DocumentArea(path), Base: base.Native(), Local: local.Native(), Remote: remote.Native()}}
}

type orderedMembers struct {
	order []string
	byID  jsonvalue.Object
}

func indexStableArray(values []*jsonvalue.Value) (orderedMembers, bool) {
	index := orderedMembers{order: make([]string, 0, len(values)), byID: make(jsonvalue.Object, len(values))}
	for _, value := range values {
		member, ok := value.AsObject()
		if !ok {
			return orderedMembers{}, false
		}

		id, ok := member["id"].AsString()
		if !ok || id == "" || index.byID[id] != nil {
			return orderedMembers{}, false
		}

		index.order = append(index.order, id)
		index.byID[id] = value
	}

	return index, true
}

func mergeStableArray(base, local, remote []*jsonvalue.Value, path string) ([]*jsonvalue.Value, []RefreshConflict) {
	bm, bok := indexStableArray(base)
	lm, lok := indexStableArray(local)

	rm, rok := indexStableArray(remote)
	if !bok || !lok || !rok {
		return local, []RefreshConflict{{Path: path, Area: DocumentArea(path), Base: jsonvalue.FromArray(base).Native(), Local: jsonvalue.FromArray(local).Native(), Remote: jsonvalue.FromArray(remote).Native()}}
	}

	localChanged, remoteChanged := !sharedStableOrderEqual(lm, bm), !sharedStableOrderEqual(rm, bm)

	chosenOrder, otherOrder := lm.order, rm.order
	if !localChanged && remoteChanged {
		chosenOrder, otherOrder = rm.order, lm.order
	}

	result := make([]*jsonvalue.Value, 0, len(lm.order))

	var conflicts []RefreshConflict
	if localChanged && remoteChanged && !sharedStableOrderEqual(lm, rm) {
		conflicts = append(conflicts, RefreshConflict{Path: path, Area: DocumentArea(path), Base: jsonvalue.FromArray(base).Native(), Local: jsonvalue.FromArray(local).Native(), Remote: jsonvalue.FromArray(remote).Native()})
	}

	for _, id := range combinedStableOrder(chosenOrder, otherOrder) {
		merged, itemConflicts := mergeStableArrayItem(id, path, bm.byID, lm.byID, rm.byID)
		if merged != nil {
			result = append(result, merged)
		}

		conflicts = append(conflicts, itemConflicts...)
	}

	return result, conflicts
}

// Missing members retain their position relative to the next surviving neighbor.
func combinedStableOrder(chosen, additions []string) []string {
	order := slices.Clone(chosen)
	for index, id := range additions {
		if slices.Contains(order, id) {
			continue
		}

		position := len(order)
		for _, next := range additions[index+1:] {
			if found := slices.Index(order, next); found >= 0 {
				position = found
				break
			}
		}

		order = slices.Insert(order, position, id)
	}

	return order
}

func mergeStableArrayItem(id, path string, base, local, remote jsonvalue.Object) (*jsonvalue.Value, []RefreshConflict) {
	merged, conflicts := mergeStableJSON(base[id], local[id], remote[id], path+"["+id+"]")
	// Without a conflict, nil means the member was deleted.
	if merged != nil || len(conflicts) == 0 {
		return merged, conflicts
	}

	if local[id] != nil {
		return local[id], conflicts
	}

	if remote[id] != nil {
		return remote[id], conflicts
	}

	return base[id], conflicts
}

// Membership changes do not reorder the members shared by both arrays.
func sharedStableOrderEqual(left, right orderedMembers) bool {
	shared := func(a, b orderedMembers) []string {
		var ids []string

		for _, id := range a.order {
			if b.byID[id] != nil {
				ids = append(ids, id)
			}
		}

		return ids
	}

	return slices.Equal(shared(left, right), shared(right, left))
}

func semanticFields(document recipe.Document) jsonvalue.Object {
	return rawDocumentFields(canonicalDocument(document))
}

// semanticAnyEqual compares generic JSON values. Numbers are equal when they
// denote the same value, however each side spells it.
func semanticAnyEqual(a, b *jsonvalue.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}

	switch {
	case a.IsObject():
		return maps.EqualFunc(a.Members, b.Members, semanticAnyEqual)
	case a.IsArray():
		return slices.EqualFunc(a.Elements, b.Elements, semanticAnyEqual)
	case a.IsNumber():
		return a.Text == b.Text || canonicalNumber(json.Number(a.Text)) == canonicalNumber(json.Number(b.Text))
	case a.IsText():
		return a.Text == b.Text
	default:
		return true
	}
}

// canonicalNumber spells a JSON number so that two literals match exactly when
// they denote the same value: 2, 2.0, and 20e-1 all become 2e0. The exponent is
// arbitrary precision, so no literal is rounded or expanded.
func canonicalNumber(number json.Number) string {
	mantissa, exponentText, hasExponent := strings.Cut(strings.ToLower(number.String()), "e")

	sign := ""
	if unsigned, negative := strings.CutPrefix(mantissa, "-"); negative {
		sign, mantissa = "-", unsigned
	}

	whole, fraction, _ := strings.Cut(mantissa, ".")

	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0"
	}

	significant := strings.TrimRight(digits, "0")

	exponent := new(big.Int)
	if hasExponent {
		if _, ok := exponent.SetString(exponentText, 10); !ok {
			return number.String()
		}
	}

	exponent.Add(exponent, big.NewInt(int64(len(digits)-len(significant)-len(fraction))))

	return sign + significant + "e" + exponent.String()
}

func semanticEqual(a, b recipe.Document) bool {
	aFields, bFields := semanticFields(a), semanticFields(b)
	if aFields == nil || bFields == nil {
		return false
	}

	return maps.EqualFunc(aFields, bFields, semanticAnyEqual)
}

func validateDocumentEncoding(documents ...recipe.Document) error {
	for index, document := range documents {
		encoded, err := json.Marshal(document)
		if err != nil {
			return fmt.Errorf("encode recipe %d for field comparison: %w", index+1, err)
		}

		// This plain decode is the public representability check: numbers
		// outside the float64 range are rejected. Comparison and copying decode
		// with source literals instead so preserved integers stay exact.
		var fields map[string]any
		if err := json.Unmarshal(encoded, &fields); err != nil {
			return fmt.Errorf("decode recipe %d for field comparison: %w", index+1, err)
		}
	}

	return nil
}

func canonicalDocument(out recipe.Document) recipe.Document {
	out.IngredientSections = slices.Clone(out.IngredientSections)
	out.InstructionSections = slices.Clone(out.InstructionSections)
	out.Assets = slices.Clone(out.Assets)
	sort.SliceStable(out.IngredientSections, func(i, j int) bool { return out.IngredientSections[i].ID < out.IngredientSections[j].ID })

	for i := range out.IngredientSections {
		out.IngredientSections[i].Ingredients = slices.Clone(out.IngredientSections[i].Ingredients)
		sort.SliceStable(out.IngredientSections[i].Ingredients, func(a, b int) bool {
			return out.IngredientSections[i].Ingredients[a].ID < out.IngredientSections[i].Ingredients[b].ID
		})
	}

	sort.SliceStable(out.InstructionSections, func(i, j int) bool { return out.InstructionSections[i].ID < out.InstructionSections[j].ID })

	for i := range out.InstructionSections {
		out.InstructionSections[i].Steps = slices.Clone(out.InstructionSections[i].Steps)
		sort.SliceStable(out.InstructionSections[i].Steps, func(a, b int) bool {
			return out.InstructionSections[i].Steps[a].ID < out.InstructionSections[i].Steps[b].ID
		})
	}

	sort.SliceStable(out.Assets, func(i, j int) bool { return out.Assets[i].ID < out.Assets[j].ID })

	for _, values := range []*[]string{&out.Categories, &out.Courses, &out.Keywords, &out.Cuisines, &out.CookingMethods} {
		*values = slices.Clone(*values)
		sort.Strings(*values)
	}

	return out
}

// documentAreas names the part of a recipe each portable document field
// belongs to, in a stable vocabulary clients label for readers.
var documentAreas = map[string]string{
	"assets":                AreaPhotos,
	"authors":               AreaSource,
	"categories":            AreaLabels,
	"cooking_methods":       AreaLabels,
	"courses":               AreaLabels,
	"cuisines":              AreaLabels,
	"description":           AreaDescription,
	"equipment":             AreaEquipment,
	"image_refs":            AreaPhotos,
	"ingredient_sections":   AreaIngredients,
	"instruction_sections":  AreaInstructions,
	"keywords":              AreaLabels,
	"language":              AreaLanguage,
	"modified":              AreaSource,
	"notes":                 AreaNotes,
	"primary_image":         AreaPhotos,
	"published":             AreaSource,
	"source":                AreaSource,
	"source_locale":         AreaLanguage,
	"times":                 AreaTimes,
	"title":                 AreaTitle,
	"translations":          AreaTranslations,
	"variants":              AreaVariants,
	"yields":                AreaYield,
	"nutrition":             AreaNutrition,
	"dietary_claims":        AreaClaims,
	"allergen_declarations": AreaClaims,
}

// The recipe areas a conflict or a change can belong to.
const (
	AreaTitle        = "title"
	AreaDescription  = "description"
	AreaYield        = "yield"
	AreaNutrition    = "nutrition"
	AreaClaims       = "claims"
	AreaTimes        = "times"
	AreaIngredients  = "ingredients"
	AreaInstructions = "instructions"
	AreaNotes        = "notes"
	AreaVariants     = "variants"
	AreaEquipment    = "equipment"
	AreaPhotos       = "photos"
	AreaSource       = "source"
	AreaLabels       = "labels"
	AreaLanguage     = "language"
	AreaTranslations = "translations"
	AreaOther        = "other"
)

// DocumentArea names the recipe area a document field path belongs to. Nested
// paths are named by the field they descend from, so an ingredient's note is
// still an ingredients change.
func DocumentArea(path string) string {
	root := path
	if index := strings.IndexAny(root, ".["); index >= 0 {
		root = root[:index]
	}

	if area, ok := documentAreas[root]; ok {
		return area
	}

	return AreaOther
}

var documentFieldIndexes = func() map[string]int {
	fields := map[string]int{}

	typ := reflect.TypeFor[recipe.Document]()
	for i := range typ.NumField() {
		tag, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		fields[tag] = i
	}

	return fields
}()

func setDocumentFieldValue(document *recipe.Document, path string, value *jsonvalue.Value) error {
	encoded, err := json.Marshal(value.Native())
	if err != nil {
		return fmt.Errorf("encode refreshed field %q: %w", path, err)
	}

	index, ok := documentFieldIndexes[path]
	if !ok {
		return fmt.Errorf("%w: refresh field %q is unsupported", ErrInvalidOrganization, path)
	}

	target := reflect.ValueOf(document).Elem().Field(index)

	replacement := reflect.New(target.Type())
	if err := decodeDocumentJSON(encoded, replacement.Interface()); err != nil {
		return fmt.Errorf("decode refreshed field %q: %w", path, err)
	}

	target.Set(replacement.Elem())

	return nil
}
