package contracttest

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func TestValidateResponseSchema(t *testing.T) {
	t.Setenv(CoverageEnvironment, "")

	for _, tc := range []struct {
		name   string
		schema any
		valid  bool
	}{
		{"unconstrained", true, true},
		{"unsatisfiable", false, false},
		{"malformed", "object", false},
		{"null", nil, false},
		{"component", map[string]any{"$ref": "#/components/schemas/Message"}, true},
		{"wrong instance type", map[string]any{"type": "object"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, err := json.Marshal(tc.schema)
			if err != nil {
				t.Fatal(err)
			}

			details := OperationDetails{Responses: map[string]*Payload{"200": {Content: mediaTypes{"application/json": {Schema: schema}}}}}

			contract := Contract{
				paths:      map[string]map[string]*OperationDetails{"/test": {"get": &details}},
				components: map[string]any{"Message": map[string]any{"type": "string"}},
				resolved:   map[string]*jsonschema.Resolved{},
			}

			err = contract.Validate(Operation{Method: http.MethodGet, Path: "/test"}, http.StatusOK, "application/json", []byte(`"hello"`))
			if (err == nil) != tc.valid {
				t.Fatalf("validation error = %v", err)
			}

			if tc.valid {
				details.Responses["200"].Content["application/json"].Schema = nil

				if err := contract.Validate(Operation{Method: http.MethodGet, Path: "/test"}, http.StatusOK, "application/json", []byte("not JSON")); err == nil {
					t.Fatal("invalid JSON accepted without a schema")
				}
			}
		})
	}
}

func TestRequestExampleReportsUnreadableRequiredSchema(t *testing.T) {
	contract := Contract{}
	for _, schema := range []any{
		map[string]any{"type": "object", "required": []any{1}},
		map[string]any{"type": "array", "minItems": 1, "items": false},
		map[string]any{"type": "object", "required": []string{"name"}, "properties": map[string]any{"name": map[string]any{"$ref": "#/components/schemas/Missing"}}},
	} {
		if value, err := contract.Example(schema); err == nil {
			t.Fatalf("schema %#v produced %#v", schema, value)
		}
	}
}
