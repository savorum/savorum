package library

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/units"
)

func cloneRefresh(t *testing.T, value recipe.Document) recipe.Document {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	var result recipe.Document

	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()

	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}

	return result
}

func refreshDocument() recipe.Document {
	return recipe.Document{SchemaVersion: recipe.CurrentDocumentSchemaVersion, ID: "soup", Title: "Soup", Description: "plain", IngredientSections: []recipe.IngredientSection{{ID: "main", Ingredients: []recipe.Ingredient{{ID: "salt", Name: "salt"}, {ID: "water", Name: "water"}}}}, InstructionSections: []recipe.InstructionSection{{ID: "method", Steps: []recipe.Step{{ID: "stir", Text: "Stir"}, {ID: "boil", Text: "Boil"}}}}}
}

type refreshBaselineRepository struct {
	*memoryRepository
	baseline recipe.Document
}

func (repository *refreshBaselineRepository) GetSourceImportBaseline(context.Context, EntryID) (SourceImportBaseline, error) {
	return SourceImportBaseline{Document: repository.baseline, Revision: 1}, nil
}

func TestCheckSourceUpdatesRejectsOpaqueJSONThatGenericDecodeCannotRepresent(t *testing.T) {
	local := refreshDocument()
	remote := cloneRefresh(t, local)
	remote.Extensions = map[string]any{"x-example.invalid": json.RawMessage(`1e1000`)}
	repository := &refreshBaselineRepository{memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: local, Revision: 2}}, baseline: local}

	service, err := NewServices(repository, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.Reconciliation.CheckSourceUpdates(context.Background(), "soup-entry", remote, 2); err == nil {
		t.Fatal("refresh comparison accepted JSON that cannot decode into generic fields")
	}

	if repository.importCalls != 0 {
		t.Fatalf("invalid refresh mutated repository %d time(s)", repository.importCalls)
	}
}

func TestSourceRefreshPreservesExactExtensionIntegers(t *testing.T) {
	t.Parallel()

	const (
		previous = "9007199254740992"
		updated  = "9007199254740993"
	)

	base := refreshDocument()
	base.Extensions = map[string]any{"x-example": map[string]any{"sequence": json.Number(previous)}}

	local := cloneRefresh(t, base)
	remote := cloneRefresh(t, base)
	remote.Extensions = map[string]any{"x-example": map[string]any{"sequence": json.Number(updated)}}

	repository := &refreshBaselineRepository{memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: local, Revision: 2}}, baseline: base}

	service, err := NewServices(repository, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	preview, err := service.Reconciliation.CheckSourceUpdates(context.Background(), "soup-entry", remote, 2)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(preview.Summary, []string{"source changed extensions_raw"}) || len(preview.Conflicts) != 0 {
		t.Fatalf("preview summary=%v conflicts=%#v", preview.Summary, preview.Conflicts)
	}

	if got := extensionSequence(t, preview.Local); got != previous {
		t.Fatalf("preview local sequence = %s, want %s", got, previous)
	}

	if got := extensionSequence(t, preview.Merged); got != updated {
		t.Fatalf("preview merged sequence = %s, want %s", got, updated)
	}

	entry, err := service.Reconciliation.ApplySourceRefresh(context.Background(), preview, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := extensionSequence(t, entry.Recipe); got != updated {
		t.Fatalf("committed sequence = %s, want %s", got, updated)
	}

	if got := extensionSequence(t, repository.created.Recipe); got != updated {
		t.Fatalf("stored sequence = %s, want %s", got, updated)
	}
}

func TestCanonicalNumberMatchesLiteralsByValue(t *testing.T) {
	t.Parallel()

	for _, equal := range [][]string{
		{"2", "2.0", "20e-1", "0.2E1", "2.000e+0"},
		{"0", "-0", "0.0", "0e99", "-0.000e-5"},
		{"100", "1e2", "1E+2", "10.0e1"},
		{"0.05", "5e-2", "50E-3"},
		{"-1.5", "-15e-1"},
		{"9007199254740993", "9.007199254740993e15"},
		{"1e-99999999999999999999", "10e-100000000000000000000"},
	} {
		for _, literal := range equal[1:] {
			if got, want := canonicalNumber(json.Number(literal)), canonicalNumber(json.Number(equal[0])); got != want {
				t.Errorf("%s spells %s, want %s like %s", literal, got, want, equal[0])
			}
		}
	}

	for _, distinct := range [][2]string{
		{"9007199254740992", "9007199254740993"},
		{"1.5", "-1.5"},
		{"1e2", "1e-2"},
		{"0.1", "0.01"},
	} {
		if canonicalNumber(json.Number(distinct[0])) == canonicalNumber(json.Number(distinct[1])) {
			t.Errorf("%s and %s spell the same value", distinct[0], distinct[1])
		}
	}
}

func extensionSequence(t *testing.T, document recipe.Document) string {
	t.Helper()

	extension, ok := document.Extensions["x-example"].(map[string]any)
	if !ok {
		t.Fatalf("extension is %T: %#v", document.Extensions["x-example"], document.Extensions)
	}

	sequence, ok := extension["sequence"].(json.Number)
	if !ok {
		t.Fatalf("extension sequence is %T, want json.Number", extension["sequence"])
	}

	return sequence.String()
}

func TestApplySourceRefreshValidatesEveryComparedPreviewDocument(t *testing.T) {
	for _, field := range []string{"local", "remote", "merged"} {
		t.Run(field, func(t *testing.T) {
			local := refreshDocument()
			repository := &memoryRepository{created: Entry{ID: "soup-entry", Recipe: local, Revision: 2}}

			service, err := NewServices(repository, units.DefaultCatalog())
			if err != nil {
				t.Fatal(err)
			}

			preview := SourceRefreshPreview{EntryID: "soup-entry", ExpectedRevision: 2, Local: cloneRefresh(t, local), Remote: cloneRefresh(t, local), Merged: cloneRefresh(t, local)}

			invalid := map[string]any{"x-example.invalid": json.RawMessage(`1e1000`)}

			switch field {
			case "local":
				preview.Local.Extensions = invalid
			case "remote":
				preview.Remote.Extensions = invalid
			case "merged":
				preview.Merged.Extensions = invalid
			}

			if _, err := service.Reconciliation.ApplySourceRefresh(context.Background(), preview, nil); err == nil {
				t.Fatalf("refresh apply accepted invalid %s recipe", field)
			}

			if repository.importCalls != 0 {
				t.Fatalf("invalid refresh mutated repository %d time(s)", repository.importCalls)
			}
		})
	}
}

func TestThreeWayRefreshKeepsLocalAndAcceptsIndependentSourceEdit(t *testing.T) {
	base := refreshDocument()
	local := cloneRefresh(t, base)
	local.Description = "my note"
	remote := cloneRefresh(t, base)
	remote.Title = "New soup"

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 0 || merged.Title != "New soup" || merged.Description != "my note" {
		t.Fatalf("merged=%#v conflicts=%#v", merged, conflicts)
	}
}

func TestThreeWayRefreshUsesStableIDsForReorderedSectionsAndSteps(t *testing.T) {
	base := refreshDocument()
	remote := cloneRefresh(t, base)
	remote.IngredientSections[0].Ingredients[0], remote.IngredientSections[0].Ingredients[1] = remote.IngredientSections[0].Ingredients[1], remote.IngredientSections[0].Ingredients[0]
	remote.InstructionSections[0].Steps[0], remote.InstructionSections[0].Steps[1] = remote.InstructionSections[0].Steps[1], remote.InstructionSections[0].Steps[0]

	_, conflicts, _ := threeWayDocument(base, base, remote)
	if len(conflicts) != 0 {
		t.Fatalf("reordering generated conflicts: %#v", conflicts)
	}
}

func TestThreeWayRefreshReportsConflictingStableReorders(t *testing.T) {
	base := refreshDocument()
	base.IngredientSections[0].Ingredients = append(base.IngredientSections[0].Ingredients, recipe.Ingredient{ID: "onion", Name: "onion"})
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients = []recipe.Ingredient{local.IngredientSections[0].Ingredients[1], local.IngredientSections[0].Ingredients[2], local.IngredientSections[0].Ingredients[0]}
	remote.IngredientSections[0].Ingredients = []recipe.Ingredient{remote.IngredientSections[0].Ingredients[1], remote.IngredientSections[0].Ingredients[2], remote.IngredientSections[0].Ingredients[0]}
	// Same reorder on both sides is not a conflict.
	_, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 0 {
		t.Fatalf("same reorder generated conflicts: %#v", conflicts)
	}

	remote.IngredientSections[0].Ingredients = []recipe.Ingredient{remote.IngredientSections[0].Ingredients[1], remote.IngredientSections[0].Ingredients[2], remote.IngredientSections[0].Ingredients[0]}

	_, conflicts, _ = threeWayDocument(base, local, remote)
	if len(conflicts) != 1 || conflicts[0].Path != "ingredient_sections[main].ingredients" {
		t.Fatalf("conflicting reorder=%#v", conflicts)
	}

	local.IngredientSections[0].Ingredients[2].Name = "local salt"
	remote.IngredientSections[0].Ingredients[1].Name = "source salt"
	repository := &refreshBaselineRepository{memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: local, Revision: 2}}, baseline: base}

	service, err := NewServices(repository, units.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}

	preview, err := service.Reconciliation.CheckSourceUpdates(t.Context(), "soup-entry", remote, 2)
	if err != nil {
		t.Fatal(err)
	}

	entry, err := service.Reconciliation.ApplySourceRefresh(t.Context(), preview, []RefreshResolution{
		{Path: "ingredient_sections[main].ingredients", Choice: RefreshUseRemote},
		{Path: "ingredient_sections[main].ingredients[salt].name", Choice: RefreshUseLocal},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := slices.Clone(remote.IngredientSections[0].Ingredients)

	want[1].Name = "local salt"
	if got := entry.Recipe.IngredientSections[0].Ingredients; !reflect.DeepEqual(got, want) {
		t.Fatalf("committed ingredients = %#v, want %#v", got, want)
	}
}

func TestThreeWayRefreshReportsConcurrentConflict(t *testing.T) {
	base := refreshDocument()
	local := cloneRefresh(t, base)
	remote := cloneRefresh(t, base)
	local.Title, remote.Title = "My soup", "Source soup"

	_, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 1 || conflicts[0].Path != "title" {
		t.Fatalf("conflicts=%#v", conflicts)
	}
}

func TestThreeWayRefreshMergesIndependentStableIngredientEdits(t *testing.T) {
	base := refreshDocument()
	local := cloneRefresh(t, base)
	remote := cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients[0].Name = "sea salt"
	remote.IngredientSections[0].Ingredients[1].Name = "hot water"

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 0 || merged.IngredientSections[0].Ingredients[0].Name != "sea salt" || merged.IngredientSections[0].Ingredients[1].Name != "hot water" {
		t.Fatalf("merged=%#v conflicts=%#v", merged, conflicts)
	}
}

func TestThreeWayRefreshMergesIndependentStableAssetEdits(t *testing.T) {
	base := refreshDocument()
	base.Assets = []recipe.Asset{{ID: "hero", Path: "hero.jpg", MediaType: "image/jpeg", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Size: 1}, {ID: "step", Path: "step.jpg", MediaType: "image/jpeg", SHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Size: 1}}
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.Assets[0].Caption = "my caption"
	remote.Assets[1].Alt = "source alt"

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 0 || merged.Assets[0].Caption != "my caption" || merged.Assets[1].Alt != "source alt" {
		t.Fatalf("merged=%#v conflicts=%#v", merged, conflicts)
	}
}

func TestRefreshChoiceCanResolveNestedStableObject(t *testing.T) {
	base := refreshDocument()
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients[0].Name = "sea salt"
	remote.IngredientSections[0].Ingredients[0].Name = "kosher salt"

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 1 {
		t.Fatalf("conflicts=%#v", conflicts)
	}

	preview := SourceRefreshPreview{Merged: merged, Local: local, Remote: remote, Conflicts: conflicts}

	merged, err := preview.resolve(map[string]RefreshChoice{conflicts[0].Path: RefreshUseRemote})
	if err != nil {
		t.Fatal(err)
	}

	if merged.IngredientSections[0].Ingredients[0].Name != "kosher salt" {
		t.Fatalf("choice not applied: %#v", merged)
	}
}

func TestRefreshRemoteDeletionRemovesOnlyNestedStableObject(t *testing.T) {
	base := refreshDocument()
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients[0].Name = "sea salt"
	remote.IngredientSections[0].Ingredients = remote.IngredientSections[0].Ingredients[1:]

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 1 || conflicts[0].Path != "ingredient_sections[main].ingredients[salt]" {
		t.Fatalf("conflicts=%#v", conflicts)
	}

	preview := SourceRefreshPreview{Merged: merged, Local: local, Remote: remote, Conflicts: conflicts}

	merged, err := preview.resolve(map[string]RefreshChoice{conflicts[0].Path: RefreshUseRemote})
	if err != nil {
		t.Fatal(err)
	}

	if len(merged.IngredientSections) != 1 || len(merged.IngredientSections[0].Ingredients) != 1 || merged.IngredientSections[0].Ingredients[0].ID != "water" {
		t.Fatalf("remote deletion changed wrong object: %#v", merged.IngredientSections)
	}
}

func TestRefreshLocalChoiceKeepsAWholeStableObjectTheSourceDeleted(t *testing.T) {
	base := refreshDocument()
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients[0].Name = "sea salt"
	remote.IngredientSections[0].Ingredients = remote.IngredientSections[0].Ingredients[1:]

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 1 {
		t.Fatalf("conflicts=%#v", conflicts)
	}

	preview := SourceRefreshPreview{Merged: merged, Local: local, Remote: remote, Conflicts: conflicts}

	merged, err := preview.resolve(map[string]RefreshChoice{conflicts[0].Path: RefreshUseLocal})
	if err != nil {
		t.Fatal(err)
	}

	ingredients := merged.IngredientSections[0].Ingredients
	if len(ingredients) != 2 || ingredients[0].Name != "sea salt" || ingredients[1].ID != "water" {
		t.Fatalf("local choice not applied: %#v", ingredients)
	}
}

func TestThreeWayRefreshLeavesAStableObjectBothSidesDeleted(t *testing.T) {
	base := refreshDocument()
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients = []recipe.Ingredient{{ID: "water", Name: "cold water"}}
	remote.IngredientSections[0].Ingredients = []recipe.Ingredient{{ID: "water", Name: "hot water"}}

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if ingredients := merged.IngredientSections[0].Ingredients; len(ingredients) != 1 || ingredients[0].ID != "water" {
		t.Fatalf("deleted ingredient returned: %#v", ingredients)
	}

	if len(conflicts) != 1 || conflicts[0].Path != "ingredient_sections[main].ingredients[water].name" {
		t.Fatalf("conflicts=%#v", conflicts)
	}
}

func TestRefreshRemoteDeletionRemovesNestedField(t *testing.T) {
	base := refreshDocument()
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients[0].Name = "sea salt"
	remote.IngredientSections[0].Ingredients[0].Name = ""

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 1 || conflicts[0].Path != "ingredient_sections[main].ingredients[salt].name" {
		t.Fatalf("conflicts=%#v", conflicts)
	}

	preview := SourceRefreshPreview{Merged: merged, Local: local, Remote: remote, Conflicts: conflicts}

	merged, err := preview.resolve(map[string]RefreshChoice{conflicts[0].Path: RefreshUseRemote})
	if err != nil {
		t.Fatal(err)
	}

	if merged.IngredientSections[0].Ingredients[0].Name != "" || merged.IngredientSections[0].Ingredients[1].Name != "water" {
		t.Fatalf("remote field deletion changed wrong object: %#v", merged.IngredientSections[0].Ingredients)
	}
}

func TestSourceRefreshResolvesIngredientIDContainingDot(t *testing.T) {
	const path = "ingredient_sections[main].ingredients[salt.fine].note"

	for _, tc := range []struct {
		name   string
		choice RefreshChoice
		want   string
	}{
		{"local", RefreshUseLocal, "my salt"},
		{"remote", RefreshUseRemote, "source salt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := refreshDocument()
			base.IngredientSections[0].Ingredients = []recipe.Ingredient{{ID: "salt.fine", Name: "salt", Note: "base salt"}, {ID: "water", Name: "water"}}

			local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
			local.IngredientSections[0].Ingredients[0].Note = "my salt"
			remote.IngredientSections[0].Ingredients[0].Note = "source salt"

			repository := &refreshBaselineRepository{memoryRepository: &memoryRepository{created: Entry{ID: "soup-entry", Recipe: local, Revision: 2}}, baseline: base}

			service, err := NewServices(repository, units.DefaultCatalog())
			if err != nil {
				t.Fatal(err)
			}

			preview, err := service.Reconciliation.CheckSourceUpdates(context.Background(), "soup-entry", remote, 2)
			if err != nil {
				t.Fatal(err)
			}

			if len(preview.Conflicts) != 1 || preview.Conflicts[0].Path != path {
				t.Fatalf("conflicts=%#v", preview.Conflicts)
			}

			entry, err := service.Reconciliation.ApplySourceRefresh(context.Background(), preview, []RefreshResolution{{Path: path, Choice: tc.choice}})
			if err != nil {
				t.Fatal(err)
			}

			if got := entry.Recipe.IngredientSections[0].Ingredients[0].Note; got != tc.want {
				t.Fatalf("committed note = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRefreshPathSegmentsRejectsMalformedPaths(t *testing.T) {
	t.Parallel()

	want := []refreshPathSegment{
		{key: "ingredient_sections"},
		{key: "main.1", id: true},
		{key: "ingredients"},
		{key: "salt.fine", id: true},
		{key: "note"},
	}

	got, err := refreshPathSegments("ingredient_sections[main.1].ingredients[salt.fine].note")
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("valid path = %#v, %v; want %#v", got, err, want)
	}

	for _, malformed := range []string{"", ".a", "a.", "a..b", "a[]", "a[b", "a[b]c", "a]b.c", "[id].note"} {
		if segments, err := refreshPathSegments(malformed); err == nil {
			t.Errorf("refreshPathSegments(%q) = %#v, want error", malformed, segments)
		}
	}
}

func TestTwoWayMergeDefaultsEmptyFieldAndRequiresMaterialChoice(t *testing.T) {
	left := refreshDocument()
	right := cloneRefresh(t, left)
	left.Description = ""
	right.Description = "source description"
	right.Title = "Other title"

	suggested, conflicts := twoWayMerge(left, right)
	if suggested.Description != right.Description {
		t.Fatalf("empty field was not filled: %#v", suggested)
	}

	if len(conflicts) != 1 || conflicts[0].Path != "title" {
		t.Fatalf("conflicts=%#v", conflicts)
	}
}

func testRefreshStep(id, text string) *jsonvalue.Value {
	return jsonvalue.FromObject(jsonvalue.Object{"id": jsonvalue.FromString(id), "text": jsonvalue.FromString(text)})
}

func TestRefreshStepOrderIgnoresTextOnlyEdits(t *testing.T) {
	base := []*jsonvalue.Value{testRefreshStep("a", "Mix"), testRefreshStep("b", "Bake")}

	local := []*jsonvalue.Value{testRefreshStep("a", "Mix gently"), base[1]}
	for _, remote := range [][]*jsonvalue.Value{
		{testRefreshStep("preheat", "Preheat"), base[0], base[1]},
		{base[1], base[0]},
	} {
		merged, conflicts := mergeStableArray(base, local, remote, "instruction_sections[method].steps")
		if len(conflicts) > 0 {
			t.Fatalf("text edit conflicts with source order: %#v", conflicts)
		}

		got, valid := indexStableArray(merged)

		want, _ := indexStableArray(remote)
		if !valid || !slices.Equal(got.order, want.order) {
			t.Fatalf("source order lost: %#v", merged)
		}

		step, ok := got.byID["a"].AsObject()
		if !ok || !step["text"].IsString("Mix gently") {
			t.Fatal("local text lost")
		}
	}
}

func TestRefreshMergesIndependentStepMembershipChanges(t *testing.T) {
	a := testRefreshStep("a", "Mix")
	b := testRefreshStep("b", "Bake")
	c := testRefreshStep("c", "Serve")
	x := testRefreshStep("x", "Preheat")

	y := testRefreshStep("y", "Cool")
	for _, tc := range []struct {
		name                string
		local, remote, want []*jsonvalue.Value
	}{
		{"insertions", []*jsonvalue.Value{x, a, b, c}, []*jsonvalue.Value{a, b, y, c}, []*jsonvalue.Value{x, a, b, y, c}},
		{"deletions", []*jsonvalue.Value{a, c}, []*jsonvalue.Value{a, b}, []*jsonvalue.Value{a}},
		{"insertion and reorder", []*jsonvalue.Value{x, a, b, c}, []*jsonvalue.Value{b, a, c}, []*jsonvalue.Value{b, x, a, c}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			merged, conflicts := mergeStableArray([]*jsonvalue.Value{a, b, c}, tc.local, tc.remote, "instruction_sections[method].steps")
			if len(conflicts) != 0 || !slices.EqualFunc(merged, tc.want, semanticAnyEqual) {
				t.Fatalf("merged=%#v conflicts=%#v", merged, conflicts)
			}
		})
	}
}

func TestRefreshDuplicateIngredientIDsPreserveLocalListForReview(t *testing.T) {
	base := refreshDocument()
	local, remote := cloneRefresh(t, base), cloneRefresh(t, base)
	local.IngredientSections[0].Ingredients[0].Name = "sea salt"
	ingredients := remote.IngredientSections[0].Ingredients
	ingredients[1].ID = ingredients[0].ID

	merged, conflicts, _ := threeWayDocument(base, local, remote)
	if len(conflicts) != 1 || !reflect.DeepEqual(merged.IngredientSections, local.IngredientSections) || conflicts[0].Path != "ingredient_sections[main].ingredients" {
		t.Fatalf("merged=%+v conflicts=%+v", merged.IngredientSections, conflicts)
	}
}
