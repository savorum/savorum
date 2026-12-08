package contracttest

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp/syntax"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Example builds a minimal request value for the contract sweep.
func (c *Contract) Example(schema any) (any, error) {
	return c.exampleFromJSON(schema, 0)
}

func (c *Contract) exampleFromJSON(value any, depth int) (any, error) {
	if value == nil {
		return nil, errors.New("missing request schema")
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode request schema: %w", err)
	}

	var node *jsonschema.Schema
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, fmt.Errorf("decode request schema: %w", err)
	}

	if node == nil {
		return nil, errors.New("missing request schema")
	}

	return c.example(node, depth)
}

func (c *Contract) example(node *jsonschema.Schema, depth int) (any, error) {
	if depth > 8 {
		return nil, errors.New("request example exceeds schema depth limit")
	}

	if node == nil {
		return nil, nil
	}

	if node.Ref != "" {
		return c.exampleFromJSON(c.Schema(strings.TrimPrefix(node.Ref, "#/components/schemas/")), depth+1)
	}

	if node.Const != nil {
		return *node.Const, nil
	}

	if len(node.Enum) > 0 {
		return node.Enum[0], nil
	}

	for _, alternatives := range [][]*jsonschema.Schema{node.AllOf, node.OneOf, node.AnyOf} {
		if len(alternatives) > 0 {
			return c.example(alternatives[0], depth+1)
		}
	}

	kind := node.Type
	for _, t := range node.Types {
		if t != "null" {
			kind = t
			break
		}
	}

	if kind == "" && node.Properties != nil {
		kind = "object"
	}

	switch kind {
	case "object":
		return c.objectExample(node, depth)
	case "array":
		items := []any{}

		if node.MinItems != nil {
			for range *node.MinItems {
				value, err := c.example(node.Items, depth+1)
				if err != nil {
					return nil, err
				}

				items = append(items, value)
			}
		}

		return items, nil
	case "string":
		return stringExample(node), nil
	case "integer", "number":
		minimum := 1.0
		if node.Minimum != nil {
			minimum = max(minimum, *node.Minimum)
		}

		if kind == "integer" {
			return int(minimum), nil
		}

		return minimum, nil
	case "boolean":
		return false, nil
	}

	if node.Not != nil {
		return nil, errors.New("cannot generate request example for negated schema")
	}

	return nil, nil
}

func (c *Contract) objectExample(node *jsonschema.Schema, depth int) (any, error) {
	result := map[string]any{}

	for _, key := range node.Required {
		child, ok := node.Properties[key]
		if !ok {
			child = node.AdditionalProperties
		}

		value, err := c.example(child, depth+1)
		if err != nil {
			return nil, fmt.Errorf("property %s: %w", key, err)
		}

		result[key] = value
	}

	return result, nil
}

func stringExample(node *jsonschema.Schema) string {
	if node.Pattern != "" {
		if text, ok := fromPattern(node.Pattern); ok {
			return text
		}
	}

	switch node.Format {
	case "date":
		return "2026-01-02"
	case "date-time":
		return "2026-01-02T03:04:05Z"
	case "uri", "url":
		return "https://example.com/"
	case "email":
		return "user@example.com"
	case "uuid":
		return "00000000-0000-4000-8000-000000000000"
	}

	length := 1
	if node.MinLength != nil {
		length = max(length, *node.MinLength)
	}

	return strings.Repeat("a", length)
}

// fromPattern builds a string that matches a simple regular expression.
func fromPattern(pattern string) (string, bool) {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", false
	}

	var builder strings.Builder

	if !expand(parsed.Simplify(), &builder) {
		return "", false
	}

	return builder.String(), true
}

func expand(node *syntax.Regexp, out *strings.Builder) bool {
	switch node.Op {
	case syntax.OpLiteral:
		out.WriteString(string(node.Rune))
	case syntax.OpCharClass:
		if len(node.Rune) == 0 {
			return false
		}

		out.WriteRune(node.Rune[0])
	case syntax.OpConcat:
		for _, child := range node.Sub {
			if !expand(child, out) {
				return false
			}
		}
	case syntax.OpCapture:
		return expand(node.Sub[0], out)
	case syntax.OpAlternate:
		return expand(node.Sub[0], out)
	case syntax.OpRepeat:
		for range max(node.Min, 0) {
			if !expand(node.Sub[0], out) {
				return false
			}
		}
	case syntax.OpPlus:
		return expand(node.Sub[0], out)
	case syntax.OpStar, syntax.OpQuest, syntax.OpBeginText, syntax.OpEndText, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpEmptyMatch:
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		out.WriteString("a")
	case syntax.OpNoMatch, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return false
	default:
		return false
	}

	return true
}
