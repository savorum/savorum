// Package jsonvalue preserves the shape and number literals of structured recipe data.
package jsonvalue

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// Object stores JSON members by their exact names.
type Object map[string]*Value

// Value is a decoded JSON value. A nil pointer represents JSON null.
type Value struct {
	numbers  NumberMode
	tag      jsontext.Kind
	Members  Object
	Elements []*Value
	Text     string
	Float64  float64
}

// FromObject wraps an object without copying its members.
func FromObject(obj Object) *Value { return &Value{tag: '{', Members: obj} }

// FromArray wraps an ordered sequence without copying its values.
func FromArray(items []*Value) *Value { return &Value{tag: '[', Elements: items} }

// FromString creates a JSON string.
func FromString(s string) *Value { return &Value{tag: '"', Text: s} }

// Kind returns the JSON token kind, including null for an absent pointer.
func (v *Value) Kind() jsontext.Kind {
	if v == nil {
		return 'n'
	}

	return v.tag
}

// AsObject returns the members of an object.
func (v *Value) AsObject() (Object, bool) {
	if v.Kind() != '{' {
		return nil, false
	}

	return v.Members, true
}

// AsArray returns the elements of an array.
func (v *Value) AsArray() ([]*Value, bool) {
	if v.Kind() != '[' {
		return nil, false
	}

	return v.Elements, true
}

// AsString reads a JSON string.
func (v *Value) AsString() (string, bool) {
	if v.Kind() != '"' {
		return "", false
	}

	return v.Text, true
}

// AsBool reads a JSON boolean.
func (v *Value) AsBool() (bool, bool) { return v.Kind() == 't', v.Kind() == 't' || v.Kind() == 'f' }

// AsFloat64 reads a representable JSON number.
func (v *Value) AsFloat64() (float64, bool) {
	if v.Kind() != '0' {
		return 0, false
	}

	if v.numbers == ExactNumbers {
		n, err := strconv.ParseFloat(v.Text, 64)
		return n, err == nil
	}

	return v.Float64, true
}

func readJSONValue(d *jsontext.Decoder, numbers NumberMode) (*Value, error) {
	token, err := d.ReadToken()
	if err != nil {
		return nil, fmt.Errorf("read structured value: %w", err)
	}

	switch token.Kind() {
	case 'n':
		return nil, nil
	case '"':
		return FromString(token.String()), nil
	case '0':
		literal := token.String()

		value := &Value{tag: '0', Text: literal, numbers: numbers}
		if numbers == Float64Numbers {
			value.Float64, err = strconv.ParseFloat(literal, 64)
			if err != nil {
				return nil, fmt.Errorf("read structured number: %w", err)
			}
		}

		return value, nil
	case '{':
		object := make(Object)

		for d.PeekKind() != '}' {
			key, err := d.ReadToken()
			if err != nil {
				return nil, fmt.Errorf("read property: %w", err)
			}

			name := key.String()

			child, err := readJSONValue(d, numbers)
			if err != nil {
				return nil, err
			}

			object[name] = child
		}

		if _, err := d.ReadToken(); err != nil {
			return nil, fmt.Errorf("finish object: %w", err)
		}

		return FromObject(object), nil
	case '[':
		items := make([]*Value, 0)

		for d.PeekKind() != ']' {
			child, err := readJSONValue(d, numbers)
			if err != nil {
				return nil, err
			}

			items = append(items, child)
		}

		if _, err := d.ReadToken(); err != nil {
			return nil, fmt.Errorf("finish array: %w", err)
		}

		return FromArray(items), nil
	case 't', 'f':
		return &Value{tag: token.Kind()}, nil
	case jsontext.KindInvalid, jsontext.KindEndObject, jsontext.KindEndArray:
		return nil, fmt.Errorf("unexpected JSON token %s", token.Kind())
	}

	return nil, fmt.Errorf("unknown JSON token %s", token.Kind())
}

// NumberMode selects the representation required by the consuming format.
type NumberMode bool

// ExactNumbers retains source literals. Float64Numbers enforces the native importer range.
const (
	ExactNumbers   NumberMode = false
	Float64Numbers NumberMode = true
)

// Decode reads exactly one JSON value. Duplicate members take their last value.
func Decode(r io.Reader, numbers NumberMode) (*Value, error) {
	d := jsontext.NewDecoder(r, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

	value, err := readJSONValue(d, numbers)
	if err != nil {
		return nil, err
	}

	if _, err := d.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing JSON value")
	}

	return value, nil
}

// Native returns the Go JSON representation selected at decode time.
func (v *Value) Native() any {
	switch {
	case v.IsObject():
		fields := make(map[string]any, len(v.Members))
		for k, m := range v.Members {
			fields[k] = m.Native()
		}

		return fields
	case v.IsArray():
		items := make([]any, len(v.Elements))
		for i, m := range v.Elements {
			items[i] = m.Native()
		}

		return items
	case v.IsText():
		return v.Text
	case v.IsNumber():
		if v.numbers == Float64Numbers {
			return v.Float64
		}

		return json.Number(v.Text)
	case v.IsTrue():
		return true
	case v.IsFalse():
		return false
	default:
		return nil
	}
}

// IsString reports whether the value is the specified JSON string.
func (v *Value) IsString(s string) bool { return v.Kind() == '"' && v.Text == s }

// IsObject reports whether the value is an object.
func (v *Value) IsObject() bool { return v.Kind() == '{' }

// IsArray reports whether the value is an array.
func (v *Value) IsArray() bool { return v.Kind() == '[' }

// IsText reports whether the value is a string.
func (v *Value) IsText() bool { return v.Kind() == '"' }

// IsNumber reports whether the value is a number.
func (v *Value) IsNumber() bool { return v.Kind() == '0' }

// IsNull reports whether the value is null.
func (v *Value) IsNull() bool { return v.Kind() == 'n' }

// IsTrue reports whether the value is true.
func (v *Value) IsTrue() bool { return v.Kind() == 't' }

// IsFalse reports whether the value is false.
func (v *Value) IsFalse() bool { return v.Kind() == 'f' }
