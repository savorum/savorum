package importer

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
)

var cooklangSectionHeading = regexp.MustCompile(`^=+\s*(.*?)\s*=*$`)

type cookSection struct {
	title       string
	ingredients []recipe.Ingredient
	steps       []recipe.Step
}

// cooklangBody turns paragraphs into steps: a blank line ends a step, and
// consecutive "> " lines form one note.
type cooklangBody struct {
	item        *ImportedRecipe
	locale      string
	sections    []cookSection
	paragraph   []string
	note        []string
	ingredients int
	steps       int
	equipment   map[string]bool
	// defined maps an ingredient name to its latest occurrence for "&" references.
	defined map[string]string
}

func parseCooklangBody(item *ImportedRecipe, lines []string) {
	body := cooklangBody{
		item: item, locale: ReadingLocale(item.Document), sections: []cookSection{{}},
		equipment: map[string]bool{}, defined: map[string]string{},
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		switch {
		case trimmed == "":
			body.flushStep()
			body.flushNote()
		case strings.HasPrefix(trimmed, ">"):
			body.flushStep()

			if note := strings.TrimSpace(trimmed[1:]); note != "" {
				body.note = append(body.note, note)
			} else {
				body.flushNote()
			}
		case strings.HasPrefix(trimmed, "="):
			body.flushStep()
			body.flushNote()
			body.pushSection(cooklangSectionHeading.FindStringSubmatch(trimmed)[1])
		default:
			body.flushNote()
			body.paragraph = append(body.paragraph, trimmed)
		}
	}

	body.flushStep()
	body.flushNote()
	attachCooklangSections(&item.Document, body.sections)
}

func (b *cooklangBody) pushSection(title string) {
	last := &b.sections[len(b.sections)-1]
	if len(last.steps) == 0 && len(last.ingredients) == 0 {
		last.title = title
		return
	}

	b.sections = append(b.sections, cookSection{title: title})
}

func (b *cooklangBody) flushNote() {
	if len(b.note) > 0 {
		b.item.Document.Notes = append(b.item.Document.Notes, strings.Join(b.note, " "))
		b.note = nil
	}
}

func (b *cooklangBody) flushStep() {
	if len(b.paragraph) == 0 {
		return
	}

	// A line ending in a backslash keeps its line break within the step.
	var text strings.Builder

	for index, line := range b.paragraph {
		broken := strings.HasSuffix(line, `\`)
		text.WriteString(strings.TrimSpace(strings.TrimSuffix(line, `\`)))

		if index < len(b.paragraph)-1 {
			if broken {
				text.WriteByte('\n')
			} else {
				text.WriteByte(' ')
			}
		}
	}

	b.paragraph = nil
	section := &b.sections[len(b.sections)-1]

	rendered, uses := b.render(text.String(), section)
	if rendered = strings.TrimSpace(rendered); rendered == "" {
		return
	}

	b.steps++
	section.steps = append(section.steps, recipe.Step{ID: fmt.Sprintf("p%d", b.steps), Text: rendered, IngredientUses: uses})
}

func (b *cooklangBody) render(text string, section *cookSection) (string, []recipe.IngredientUse) {
	var (
		out  strings.Builder
		uses []recipe.IngredientUse
	)

	for index := 0; index < len(text); {
		if strings.IndexByte("@#~", text[index]) >= 0 {
			if component, ok := scanCooklangComponent(text[index:]); ok {
				out.WriteString(b.apply(component, section, &uses))
				index += component.length

				continue
			}
		}

		out.WriteByte(text[index])
		index++
	}

	return out.String(), uses
}

// apply records a component and returns the text that replaces it in the step.
func (b *cooklangBody) apply(component cooklangComponent, section *cookSection, uses *[]recipe.IngredientUse) string {
	name, shown, _ := strings.Cut(component.name, "|")
	name = strings.TrimSpace(name)

	reference := strings.Contains(component.modifiers, "@") || strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../")
	if reference {
		name = strings.TrimSuffix(path.Base(name), ".cook")
	}

	if shown = strings.TrimSpace(shown); shown == "" {
		shown = name
	}

	switch component.sigil {
	case '~':
		amount, unit, _ := strings.Cut(component.quantity, "%")
		if amount = strings.TrimSpace(amount); amount == "" {
			return name
		}

		return strings.TrimSpace(amount + " " + strings.TrimSpace(unit))
	case '#':
		if key := strings.ToLower(name); !b.equipment[key] {
			b.equipment[key] = true
			b.item.Document.Equipment = append(b.item.Document.Equipment, recipe.Equipment{Name: name, Note: component.note})
		}

		return shown
	}

	// Hidden ingredients and references to an earlier step's result are
	// part of the text only.
	if component.intermediate || strings.Contains(component.modifiers, "-") {
		return shown
	}

	key := strings.ToLower(name)
	quantity := strings.TrimSpace(component.quantity)

	if strings.Contains(component.modifiers, "&") && quantity == "" {
		if id, ok := b.defined[key]; ok {
			*uses = append(*uses, recipe.IngredientUse{IngredientRef: id})

			if component.note != "" {
				return shown + " (" + component.note + ")"
			}

			return shown
		}
	}

	if fixed, ok := strings.CutPrefix(quantity, "="); ok {
		addUnsupported(b.item, "fixed_quantity", component.text)

		quantity = strings.TrimSpace(fixed)
	}

	amount, unit, _ := strings.Cut(quantity, "%")

	b.ingredients++
	id := fmt.Sprintf("i%d", b.ingredients)

	ingredient := ingredientparser.Parse(formatCooklangIngredientLine(name, strings.TrimSpace(amount), strings.TrimSpace(unit)), id, b.locale)
	ingredient.Optional = strings.Contains(component.modifiers, "?")

	if component.note != "" {
		ingredient.Note = strings.TrimPrefix(ingredient.Note+"; "+component.note, "; ")
	}

	if reference {
		ingredient.Recipe = &recipe.RecipeReference{Title: name}
	}

	section.ingredients = append(section.ingredients, ingredient)
	b.defined[key] = id
	*uses = append(*uses, recipe.IngredientUse{IngredientRef: id})

	return shown
}

// cooklangComponent is one ingredient (@), cookware (#), or timer (~).
type cooklangComponent struct {
	sigil        byte
	modifiers    string
	intermediate bool
	name         string
	quantity     string
	note         string
	text         string
	length       int
}

func scanCooklangComponent(text string) (cooklangComponent, bool) {
	component := cooklangComponent{sigil: text[0]}
	rest := text[1:]

	for component.sigil != '~' && rest != "" && strings.IndexByte("@&?-+", rest[0]) >= 0 {
		component.modifiers += rest[:1]

		// "&(~1)name" and "&(=2)name" refer to an earlier step or section.
		if rest[0] == '&' && strings.HasPrefix(rest[1:], "(") {
			end := strings.IndexAny(rest, ")\n")
			if end < 0 || rest[end] != ')' {
				return component, false
			}

			component.intermediate = true
			rest = rest[end+1:]

			continue
		}

		rest = rest[1:]
	}

	if open, closing, ok := cooklangBraces(rest, component.sigil); ok {
		component.name = strings.TrimSpace(rest[:open])
		component.quantity = rest[open+1 : closing]
		rest = rest[closing+1:]
	} else {
		if component.sigil == '~' {
			return component, false
		}

		length := cooklangWordLength(rest)
		if length == 0 {
			return component, false
		}

		component.name = rest[:length]
		rest = rest[length:]
	}

	if component.sigil != '~' && strings.HasPrefix(rest, "(") {
		if end := strings.IndexAny(rest, ")\n"); end > 0 && rest[end] == ')' {
			component.note = strings.TrimSpace(rest[1:end])
			rest = rest[end+1:]
		}
	}

	component.length = len(text) - len(rest)
	component.text = text[:component.length]

	return component, true
}

// cooklangBraces finds the braces that end a multi-word name on one line.
// Only a timer may leave its name out.
func cooklangBraces(rest string, sigil byte) (int, int, bool) {
	open := strings.IndexAny(rest, "{}@#~\n")
	if open < 0 || rest[open] != '{' || open == 0 && sigil != '~' {
		return 0, 0, false
	}

	if first, _ := utf8.DecodeRuneInString(rest); open > 0 && unicode.IsSpace(first) {
		return 0, 0, false
	}

	closing := strings.IndexAny(rest[open+1:], "{}\n")
	if closing < 0 || rest[open+1+closing] != '}' {
		return 0, 0, false
	}

	return open, open + 1 + closing, true
}

func cooklangWordLength(text string) int {
	length := 0

	for length < len(text) {
		r, size := utf8.DecodeRuneInString(text[length:])
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && r != '_' && r != '-' {
			break
		}

		length += size
	}

	return length
}

func attachCooklangSections(doc *recipe.Document, sections []cookSection) {
	for i, sec := range sections {
		if len(sec.ingredients) > 0 {
			doc.IngredientSections = append(doc.IngredientSections, recipe.IngredientSection{
				ID:          fmt.Sprintf("is%d", i+1),
				Title:       sec.title,
				Ingredients: sec.ingredients,
			})
		}

		if len(sec.steps) > 0 {
			doc.InstructionSections = append(doc.InstructionSections, recipe.InstructionSection{
				ID:    fmt.Sprintf("ms%d", i+1),
				Title: sec.title,
				Steps: sec.steps,
			})
		}
	}
}

func formatCooklangIngredientLine(name, qty, unit string) string {
	parts := make([]string, 0, 3)
	if qty != "" {
		parts = append(parts, qty)
	}

	if unit != "" {
		parts = append(parts, unit)
	}

	if name != "" {
		parts = append(parts, name)
	}

	return strings.Join(parts, " ")
}
