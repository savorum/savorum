package sref_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/savorum/savorum/internal/recipecodec"

	"github.com/savorum/savorum/internal/devtools/testfixture"

	"github.com/savorum/savorum/internal/devtools/srefcheckout"
	"github.com/savorum/savorum/internal/sref"
)

// TestScopedExtensionsSurviveAReadAndWriteCycle is the SREF round-trip
// capability: every unknown extension has to come back on the object it was
// found on, not merely somewhere in the document.
func TestScopedExtensionsSurviveAReadAndWriteCycle(t *testing.T) {
	t.Parallel()
	roundTripDirectory := srefcheckout.Path(t, "tests/roundtrip")

	entries, err := os.ReadDir(roundTripDirectory)
	if err != nil {
		t.Fatal(err)
	}

	extensionsFound := 0

	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		original, err := readSREFFixture(filepath.Join(roundTripDirectory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}

		document, err := sref.Decode(original)
		if err != nil {
			t.Errorf("%s: %v", entry.Name(), err)
			continue
		}

		written, err := sref.Encode(document)
		if err != nil {
			t.Errorf("%s: %v", entry.Name(), err)
			continue
		}

		before := extensionsByPath(t, original)
		extensionsFound += len(before)

		after := extensionsByPath(t, written)
		for path, value := range before {
			got, kept := after[path]
			if !kept {
				t.Errorf("%s: extension at %s was lost", entry.Name(), path)
				continue
			}

			if !reflect.DeepEqual(got, value) {
				t.Errorf("%s: extension at %s changed:\n have %v\n want %v", entry.Name(), path, got, value)
			}
		}
	}

	if extensionsFound == 0 {
		t.Error("the round-trip fixture family carries no extensions, so it proves nothing")
	}
}

// extensionsByPath finds every extension member in a document together with the
// structural path it sits at, which is what "at the same object scope" means.
func extensionsByPath(t *testing.T, data []byte) map[string]any {
	t.Helper()

	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}

	found := map[string]any{}

	var walk func(value any, path string)

	walk = func(value any, path string) {
		switch holder := value.(type) {
		case map[string]any:
			identity, _ := holder["id"].(string)

			here := path
			if identity != "" {
				here = path + "#" + identity
			}

			for name, child := range holder {
				if len(name) > 2 && name[0] == 'x' && name[1] == '-' {
					found[here+"/"+name] = child
					continue
				}

				walk(child, here+"/"+name)
			}
		case []any:
			for index, item := range holder {
				// Identified objects are compared by identity rather than by
				// position, because order is not what "same scope" means.
				if object, ok := item.(map[string]any); ok {
					if _, named := object["id"].(string); named {
						walk(item, path)
						continue
					}
				}

				walk(item, path+"/"+itoa(index))
			}
		}
	}
	walk(document, "")

	return found
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}

	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}

	return digits
}

func TestScopedExtensionCarrierRoundTrip(t *testing.T) {
	data, err := sref.Encode(testfixture.Document())
	if err != nil {
		t.Fatal(err)
	}

	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}

	wire[sref.ScopedExtensionsMember] = "publisher data"

	data, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}

	document, err := sref.Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	data, err = sref.Encode(document)
	if err != nil {
		t.Fatal(err)
	}

	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	if result[sref.ScopedExtensionsMember] != "publisher data" {
		t.Fatal("lost publisher extension")
	}

	document.Extensions[sref.ScopedExtensionsMember] = 42
	if _, err := sref.Encode(document); !errors.Is(err, sref.ErrInvalidDocument) {
		t.Fatalf("malformed scoped extension error = %v", err)
	}
}

func TestDeletedIngredientCannotAttachExtensionsToPublisherData(t *testing.T) {
	document := testfixture.Document()
	publisher := map[string]any{"ingredients": []any{map[string]any{"id": "deleted"}}}
	document.Extensions = map[string]any{"x-org.example.publisher": publisher, sref.ScopedExtensionsMember: map[string]any{"ingredient:deleted": map[string]any{"x-org.example.annotation": "ingredient only"}}}

	data, err := sref.Encode(document)
	if err != nil {
		t.Fatal(err)
	}

	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	if got := result["x-org.example.publisher"]; !reflect.DeepEqual(got, publisher) {
		t.Fatalf("publisher data = %#v", got)
	}
}

func TestNamedVariantScopesSurviveStorageAndReordering(t *testing.T) {
	const source = `{"sref":{"version":"0.7.0","unit_registry":"0.3.0"},"id":"soup","title":"Soup","instruction_sections":[{"id":"main","steps":[{"id":"stir","text":"Stir."}]}],"variants":[{"id":"spicy","text":"Add pepper.","future_note":"hot","x-org.example.note":"red"},{"id":"mild","text":"Omit pepper."}]}`
	for _, legacy := range []bool{false, true} {
		doc, err := sref.Decode([]byte(source))
		if err != nil {
			t.Fatal(err)
		}

		if legacy {
			doc.Extensions[sref.ScopedExtensionsMember] = map[string]any{"variants/0": map[string]any{"x-org.example.note": "red"}}
			delete(doc.SREFOpaque, "variant:spicy")
			doc.SREFOpaque["document/variants/0"] = map[string]any{"future_note": "hot"}
		}

		stored, version, err := recipecodec.Encode(doc)
		if err != nil {
			t.Fatal(err)
		}

		doc, err = recipecodec.Decode(stored, version)
		if err != nil {
			t.Fatal(err)
		}

		doc.Variants[0], doc.Variants[1] = doc.Variants[1], doc.Variants[0]

		wire, err := sref.Encode(doc)
		if err != nil {
			t.Fatal(err)
		}

		var output struct {
			Variants []map[string]any `json:"variants"`
		}
		if err := json.Unmarshal(wire, &output); err != nil {
			t.Fatal(err)
		}

		if output.Variants[1]["id"] != "spicy" || output.Variants[1]["future_note"] != "hot" || output.Variants[1]["x-org.example.note"] != "red" {
			t.Fatalf("legacy=%t variants=%+v", legacy, output.Variants)
		}
	}
}
