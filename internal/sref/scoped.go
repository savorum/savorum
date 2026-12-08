package sref

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipe"
)

// ScopedExtensionsMember is where Savorum stores extension members it found on
// objects inside a recipe. SREF requires preserving unknown extensions at the
// scope they were found; rather than a bag on every scope, they are held
// together and re-attached by address on the way out, so this container is
// never written to SREF. It is still a conforming extension name under
// Savorum's domain, `savorum.app`.
const ScopedExtensionsMember = recipe.ScopedExtensionsMember

// Addresses name an object inside a recipe. An object carrying a recipe-local
// identifier is addressed by it, so the address survives reordering and simply
// stops resolving when the object is deleted. Everything else is addressed
// relative to its nearest identified ancestor:
//
//	ingredient:flour
//	ingredient:flour/quantity/terms/0
//	step:knead
//	yield
//
// identifiedCollections maps a member holding such objects to the prefix its
// elements are addressed by.
var identifiedCollections = map[string]string{
	"ingredient_sections":  "section",
	"instruction_sections": "instructions",
	"ingredients":          "ingredient",
	"alternatives":         "ingredient",
	"steps":                "step",
	"assets":               "asset",
	"variants":             "variant",
	// Timing assertions carry stable IDs, so an extension on one survives
	// reordering.
	"assertions": "timing",
}

// liftScopedExtensions strips extension members from every object inside the
// recipe and returns them keyed by address, leaving a document that decodes
// strictly against the standard members.
func liftScopedExtensions(members map[string]json.RawMessage) (map[string]any, error) {
	body, err := json.Marshal(members)
	if err != nil {
		return nil, fmt.Errorf("encode standard members for extension lifting: %w", err)
	}

	root, err := jsonvalue.Decode(bytes.NewReader(body), jsonvalue.ExactNumbers)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}

	document := root.Members

	lifted := map[string]any{}
	if value, exists := document[ScopedExtensionsMember]; exists {
		lifted["document"] = map[string]any{ScopedExtensionsMember: value.Native()}
		delete(document, ScopedExtensionsMember)
	}

	for name, value := range document {
		// Top-level extensions are handled by the caller, which has to tell
		// them apart from the standard `extensions` member.
		if isExtensionName(name) || name == StandardExtensionsMember {
			continue
		}

		strip(value, "", name, lifted)
	}

	if len(lifted) == 0 {
		return nil, nil
	}

	rebuilt, err := json.Marshal(root.Native())
	if err != nil {
		return nil, fmt.Errorf("encode document after extension lifting: %w", err)
	}

	var rewritten map[string]json.RawMessage
	if err := json.Unmarshal(rebuilt, &rewritten); err != nil {
		return nil, fmt.Errorf("decode document after extension lifting: %w", err)
	}

	for name := range members {
		delete(members, name)
	}

	maps.Copy(members, rewritten)

	return lifted, nil
}

// strip walks one value, recording and removing every extension member it
// finds. base is the address of the nearest identified ancestor and member is
// the path from it.
func strip(value *jsonvalue.Value, base, member string, lifted map[string]any) {
	switch {
	case value.IsObject():
		holder := value.Members
		stripMap(holder, base, member, lifted)
	case value.IsArray():
		holder := value.Elements
		stripSlice(holder, base, member, lifted)
	}
}

func stripMap(holder jsonvalue.Object, base, member string, lifted map[string]any) {
	address := join(base, member)
	found := map[string]any{}

	for name, child := range holder {
		if isExtensionName(name) {
			found[name] = child.Native()
			delete(holder, name)

			continue
		}

		strip(child, base, join(member, name), lifted)
	}

	if len(found) > 0 && address != "" {
		lifted[address] = found
	}
}

func stripSlice(holder []*jsonvalue.Value, base, member string, lifted map[string]any) {
	collection := lastSegment(member)

	prefix, identified := identifiedCollections[collection]
	for index := range holder {
		if collection == "ingredient_uses" {
			if object, ok := holder[index].AsObject(); ok {
				if reference, named := object["ingredient_ref"].AsString(); named {
					strip(holder[index], base, join(member, "ingredient:"+reference), lifted)
					continue
				}
			}
		}

		if identified {
			if object, ok := holder[index].AsObject(); ok {
				if id, named := object["id"].AsString(); named && id != "" {
					strip(holder[index], prefix+":"+id, "", lifted)
					continue
				}
			}
		}

		strip(holder[index], base, join(member, fmt.Sprint(index)), lifted)
	}
}

// restoreScopedExtensions puts the lifted members back on the objects they came
// from. An address that no longer resolves is dropped rather than attached to
// something else, which is what an edit between reading and writing can cause.
func restoreScopedExtensions(members map[string]json.RawMessage, lifted map[string]any) error {
	scopes, err := checkedScopes(lifted)
	if err != nil {
		return err
	}

	return restoreScopedMembers(members, scopes, false)
}

func checkedScopes(values map[string]any) (memberScopes, error) {
	scopes := make(memberScopes, len(values))
	for address, value := range values {
		scope, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: invalid scope at %s", ErrInvalidDocument, address)
		}

		scopes[address] = scope
	}

	return scopes, nil
}

func restoreScopedMembers(members map[string]json.RawMessage, lifted memberScopes, requireEveryAddress bool) error {
	if len(lifted) == 0 {
		return nil
	}

	body, err := json.Marshal(members)
	if err != nil {
		return fmt.Errorf("encode standard members for extension restore: %w", err)
	}

	document, err := jsonvalue.Decode(bytes.NewReader(body), jsonvalue.ExactNumbers)
	if err != nil {
		return fmt.Errorf("decode standard members for extension restore: %w", err)
	}

	for address, carried := range lifted {
		target := resolve(document.Members, address)
		if target == nil {
			if requireEveryAddress {
				return fmt.Errorf("%w: %s no longer resolves", ErrOpaqueDataDetached, address)
			}

			continue
		}

		for name, value := range carried {
			if !requireEveryAddress && !isExtensionName(name) {
				return fmt.Errorf("%w: invalid scoped extension %q at %s", ErrInvalidDocument, name, address)
			}

			versionHeader := address == "document/sref" && (name == "version" || name == "unit_registry")
			if _, collision := target[name]; collision && requireEveryAddress && !versionHeader {
				return fmt.Errorf("%w: %s member %s is now understood", ErrOpaqueDataDetached, address, name)
			}

			encoded, err := json.Marshal(value)
			if err != nil {
				return fmt.Errorf("encode scoped member %q: %w", name, err)
			}

			target[name], err = jsonvalue.Decode(bytes.NewReader(encoded), jsonvalue.ExactNumbers)
			if err != nil {
				return fmt.Errorf("decode scoped member %q: %w", name, err)
			}
		}
	}

	rebuilt, err := json.Marshal(document.Native())
	if err != nil {
		return fmt.Errorf("encode document after extension restore: %w", err)
	}

	var rewritten map[string]json.RawMessage
	if err := json.Unmarshal(rebuilt, &rewritten); err != nil {
		return fmt.Errorf("decode document after extension restore: %w", err)
	}

	maps.Copy(members, rewritten)

	return nil
}

// resolve finds the object an address names, or nil when the recipe no longer
// contains it.
func resolve(document jsonvalue.Object, address string) jsonvalue.Object {
	parts := strings.Split(address, "/")

	current := anchor(document, parts[0])
	for _, part := range parts[1:] {
		if part == "" {
			continue
		}

		switch {
		case current.IsObject():
			holder := current.Members
			current = holder[part]
		case current.IsArray():
			holder := current.Elements
			if reference, ingredientUse := strings.CutPrefix(part, "ingredient:"); ingredientUse {
				current = nil

				for _, item := range holder {
					if object, ok := item.AsObject(); ok && object["ingredient_ref"].IsString(reference) {
						current = item
						break
					}
				}

				if current == nil {
					return nil
				}

				continue
			}

			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(holder) {
				return nil
			}

			current = holder[index]
		default:
			return nil
		}
	}

	object, ok := current.AsObject()
	if !ok {
		return nil
	}

	return object
}

// anchor finds the object an address's first segment names, which is either an
// identified object anywhere in the recipe or a top-level member.
func anchor(document jsonvalue.Object, head string) *jsonvalue.Value {
	if head == "document" {
		return jsonvalue.FromObject(document)
	}

	prefix, id, identified := strings.Cut(head, ":")
	if !identified {
		return document[head]
	}

	var found *jsonvalue.Value

	walk(document, "document", func(object jsonvalue.Object, member string) {
		if found != nil {
			return
		}

		if identifiedCollections[member] == prefix && object["id"].IsString(id) {
			found = jsonvalue.FromObject(object)
		}
	})

	return found
}

// walk visits every object in the recipe together with the member name of the
// collection it came from.
func walk(holder jsonvalue.Object, context string, visit func(jsonvalue.Object, string)) {
	for name, child := range holder {
		if !knownObjectMembers[context][name] || name == StandardExtensionsMember {
			continue
		}

		switch {
		case child.IsObject():
			walk(child.Members, childContext(context, name), visit)
		case child.IsArray():
			for _, entry := range child.Elements {
				if object, ok := entry.AsObject(); ok {
					visit(object, name)
					walk(object, collectionContext(name), visit)
				}
			}
		}
	}
}

func join(base, member string) string {
	switch {
	case member == "":
		return base
	case base == "":
		return member
	default:
		return base + "/" + member
	}
}

func lastSegment(member string) string {
	if _, after, ok := strings.CutLast(member, "/"); ok {
		return after
	}

	return member
}
