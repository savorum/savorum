package architecture_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	bookv1 "github.com/savorum/savorum/internal/bookcodec/v1"
	recipev1 "github.com/savorum/savorum/internal/recipecodec/v1"
)

func TestV1StorageSchema(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name     string
		document reflect.Type
	}{
		{"bookcodec", reflect.TypeFor[bookv1.Document]()},
		{"recipecodec", reflect.TypeFor[recipev1.Document]()},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkStorageSchema(t, test.document, "../../"+test.name+"/v1/testdata/schema.json")
		})
	}
}

func checkStorageSchema(t *testing.T, document reflect.Type, path string) {
	t.Helper()

	registry := huma.NewMapRegistry("#/$defs/", huma.DefaultSchemaNamer)
	root := registry.Schema(document, true, "")

	// The storage codec reads json tags. HTTP validation tags belong to OpenAPI.
	definitions := make(map[string]*huma.Schema)

	for name := range registry.Map() {
		typ := registry.TypeFromRef("#/$defs/" + name)

		fields := make([]reflect.StructField, typ.NumField())
		for i := range fields {
			field := typ.Field(i)
			field.Tag = reflect.StructTag("json:" + strconv.Quote(field.Tag.Get("json")))
			fields[i] = field
		}

		definitions[name] = huma.SchemaFromType(registry, reflect.StructOf(fields))
	}

	schema, err := json.Marshal(map[string]any{"$ref": root.Ref, "$defs": definitions})
	if err != nil {
		t.Fatal(err)
	}

	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var expected bytes.Buffer
	if err := json.Compact(&expected, golden); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(schema, expected.Bytes()) {
		t.Fatalf("stored v1 schema changed:\n%s", schema)
	}
}
