// Package contracttest validates HTTP responses against the committed OpenAPI
// document, so tests fail when the server answers outside its published contract.
package contracttest

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
)

// Contract is the parsed OpenAPI document.
type Contract struct {
	paths      map[string]map[string]*OperationDetails
	components map[string]any
	resolved   map[string]*jsonschema.Resolved
	mu         sync.RWMutex
}

var (
	loaded   sync.Once
	contract *Contract
	loadErr  error
)

// OperationDetails holds the OpenAPI fields used by the request and response sweeps.
type OperationDetails struct {
	Parameters []struct {
		Name     string          `json:"name"`
		In       string          `json:"in"`
		Required bool            `json:"required"`
		Schema   json.RawMessage `json:"schema"`
	} `json:"parameters"`
	RequestBody *Payload            `json:"requestBody"` //nolint:tagliatelle // OpenAPI field name.
	Responses   map[string]*Payload `json:"responses"`
}

// Payload describes the media types declared for an OpenAPI request or response.
type Payload struct {
	Content mediaTypes `json:"content"`
}

type (
	mediaType struct {
		Schema json.RawMessage `json:"schema"`
	}
	mediaTypes map[string]*mediaType
)

func (m *mediaTypes) UnmarshalJSON(data []byte) error {
	var content map[string]*mediaType
	if err := json.Unmarshal(data, &content); err != nil {
		return fmt.Errorf("decode OpenAPI content: %w", err)
	}

	if content == nil {
		return errors.New("null OpenAPI content")
	}

	*m = content

	return nil
}

// Load reads api/openapi.json from the module root.
func Load() (*Contract, error) {
	loaded.Do(func() { contract, loadErr = read() })

	return contract, loadErr
}

func read() (*Contract, error) {
	directory, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("find working directory: %w", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			break
		}

		parent := filepath.Dir(directory)
		if parent == directory {
			return nil, errors.New("module root not found")
		}

		directory = parent
	}

	data, err := os.ReadFile(filepath.Join(directory, "api", "openapi.json")) //nolint:gosec // The path is the repository's own contract.
	if err != nil {
		return nil, fmt.Errorf("read contract: %w", err)
	}

	var document struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parse contract: %w", err)
	}

	paths := make(map[string]map[string]*OperationDetails, len(document.Paths))
	for path, item := range document.Paths {
		operations := map[string]*OperationDetails{}

		for _, method := range []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"} {
			if raw, ok := item[method]; ok {
				var op *OperationDetails
				if err := json.Unmarshal(raw, &op); err != nil {
					return nil, fmt.Errorf("operation %s %s: %w", method, path, err)
				}

				if op == nil || len(op.Responses) == 0 {
					return nil, fmt.Errorf("missing responses for %s %s", method, path)
				}

				operations[method] = op
			}
		}

		paths[path] = operations
	}

	return &Contract{paths: paths, components: document.Components.Schemas, resolved: make(map[string]*jsonschema.Resolved)}, nil
}

// Operation is one documented method and path template.
type Operation struct {
	Method string
	Path   string
}

// Operations lists every documented operation.
func (c *Contract) Operations() []Operation {
	var operations []Operation

	for path, methods := range c.paths {
		for method := range methods {
			operations = append(operations, Operation{Method: strings.ToUpper(method), Path: path})
		}
	}

	return operations
}

// Details returns the declaration for a documented operation.
func (c *Contract) Details(operation Operation) *OperationDetails {
	return c.paths[operation.Path][strings.ToLower(operation.Method)]
}

// Schema resolves a schema fragment of the document for generation or validation.
func (c *Contract) Schema(name string) any {
	return c.components[name]
}

// Validate checks a response's status and JSON body. A non-JSON media type
// is checked for status and declared media type only.
func (c *Contract) Validate(operation Operation, status int, contentType string, body []byte) error {
	err := c.validate(operation, status, contentType, body)
	if err == nil {
		record(operation, status)
	}

	return err
}

func (c *Contract) validate(operation Operation, status int, contentType string, body []byte) error {
	details := c.Details(operation)

	if details == nil {
		return fmt.Errorf("unknown operation %s %s", operation.Method, operation.Path)
	}

	response, found := details.Responses[fmt.Sprint(status)]
	if !found {
		response, found = details.Responses["default"]
	}

	if !found {
		return fmt.Errorf("status %d is not documented", status)
	}

	if response == nil {
		return fmt.Errorf("invalid response declaration for %d", status)
	}

	content := response.Content
	if len(content) == 0 {
		if len(body) > 0 && status != 204 && status/100 != 3 {
			return fmt.Errorf("status %d documents no body, got %d bytes", status, len(body))
		}

		return nil
	}

	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return fmt.Errorf("invalid response media type: %w", err)
	}

	family, _, _ := strings.Cut(media, "/")

	declared, found := content[media]
	if !found {
		declared, found = content[family+"/*"]
	}

	if !found {
		declared, found = content["*/*"]
	}

	if !found || declared == nil {
		return fmt.Errorf("missing declaration for media type %q and status %d", media, status)
	}

	if operation.Method == http.MethodHead && len(body) == 0 {
		return nil
	}

	if !strings.HasSuffix(media, "json") {
		return nil
	}

	var instance any
	if err := json.Unmarshal(body, &instance); err != nil {
		return fmt.Errorf("body is not JSON: %w", err)
	}

	if len(declared.Schema) == 0 {
		return nil
	}

	resolved, err := c.resolve(fmt.Sprintf("%s %s %d %s", operation.Method, operation.Path, status, media), declared.Schema)
	if err != nil {
		return err
	}

	if err := resolved.Validate(instance); err != nil {
		return fmt.Errorf("body does not match the contract: %w", err)
	}

	return nil
}

func (c *Contract) resolve(key string, schema json.RawMessage) (*jsonschema.Resolved, error) {
	c.mu.RLock()
	cached := c.resolved[key]
	c.mu.RUnlock()

	if cached != nil {
		return cached, nil
	}

	encoded := schema
	if string(schema) != "true" && string(schema) != "false" {
		var root map[string]json.RawMessage
		if err := json.Unmarshal(schema, &root); err != nil || root == nil {
			return nil, errors.New("invalid response schema")
		}

		definitions := map[string]any{}
		if raw, ok := root["$defs"]; ok {
			if err := json.Unmarshal(raw, &definitions); err != nil || definitions == nil {
				return nil, errors.New("invalid schema definitions")
			}
		}

		for name, component := range c.components {
			definitions["components:"+name] = component
		}

		defs, err := json.Marshal(definitions)
		if err != nil {
			return nil, fmt.Errorf("encode schema definitions: %w", err)
		}

		root["$defs"] = defs

		encoded, err = json.Marshal(root)
		if err != nil {
			return nil, fmt.Errorf("encode response schema: %w", err)
		}
	}

	var parsed jsonschema.Schema
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(encoded), `"$ref":"#/components/schemas/`, `"$ref":"#/$defs/components:`)), &parsed); err != nil {
		return nil, fmt.Errorf("parse contract schema: %w", err)
	}

	resolved, err := parsed.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("resolve contract schema: %w", err)
	}

	c.mu.Lock()
	c.resolved[key] = resolved
	c.mu.Unlock()

	return resolved, nil
}

// Match finds the operation whose path template fits a concrete request path,
// preferring the template with the most literal segments.
func (c *Contract) Match(method, path string) (Operation, bool) {
	segments := strings.Split(path, "/")

	var (
		best  Operation
		score = -1
	)

	for _, operation := range c.Operations() {
		template := strings.Split(operation.Path, "/")
		if operation.Method != method || len(template) != len(segments) {
			continue
		}

		literals, fits := 0, true

		for index, segment := range template {
			switch {
			case strings.HasPrefix(segment, "{"):
			case segment == segments[index]:
				literals++
			default:
				fits = false
			}
		}

		if fits && literals > score {
			best, score = operation, literals
		}
	}

	return best, score >= 0
}
