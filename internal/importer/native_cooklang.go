package importer

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/savorum/savorum/internal/ingredientparser"
	"github.com/savorum/savorum/internal/recipe"
)

type cooklangAdapter struct{}

func (cooklangAdapter) Format() Format {
	return Format{
		InputKinds: []string{"file"},
		MediaTypes: []string{"text/plain", "application/zip"},
		ID:         "cooklang",
		Name:       "Cooklang",
		Version:    "1",
		Extensions: []string{".cook"},
		Capabilities: Capabilities{
			Collection: true, StructuredIngredients: true, StructuredInstructions: true, SourceIdentity: true, Organization: true,
		},
	}
}

var (
	cooklangTokenPattern   = regexp.MustCompile(`[@#~](?:[^{}\s@#~][^@#~{}\n]*?\{[^}\n]*\}|[\p{L}\p{N}_-]+)`)
	cooklangBlockCommentRe = regexp.MustCompile(`\[-[\s\S]*?-\]`)
	cooklangSectionHeading = regexp.MustCompile(`^={1,3}\s*(.+?)\s*=*$`)
)

func (cooklangAdapter) Probe(ctx context.Context, in Input) ProbeResult {
	if ctx.Err() != nil {
		return ProbeResult{}
	}

	lowerName := strings.ToLower(in.Name)
	trimmed := bytes.TrimSpace(in.Data)

	if bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) && zipContainsExtension(trimmed, ".cook") {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Cooklang archive"}
	}

	if strings.HasSuffix(lowerName, ".cook") {
		return ProbeResult{Confidence: ConfidenceExact, Reason: "Cooklang .cook file"}
	}

	if looksLikeCooklang(string(trimmed)) {
		return ProbeResult{Confidence: ConfidenceContent, Reason: "Cooklang markup syntax"}
	}

	return ProbeResult{}
}

func looksLikeCooklang(text string) bool {
	if len(text) == 0 || strings.HasPrefix(text, "{") || strings.HasPrefix(text, "<") {
		return false
	}

	hasMetadata := strings.Contains(text, "\n>>") || strings.HasPrefix(text, ">>")
	hasIngredientBraces := strings.Contains(text, "@") && strings.Contains(text, "{") && strings.Contains(text, "}")
	hasCookwareOrTimer := (strings.Contains(text, "#") || strings.Contains(text, "~")) && strings.Contains(text, "{")

	return (hasIngredientBraces && (hasMetadata || hasCookwareOrTimer || strings.Contains(text, "%")))
}

func (cooklangAdapter) Import(ctx context.Context, in Input, options Options) (ImportBatch, error) {
	var out ImportBatch

	budget := options.workBudget(nativeMaxArchive)
	trimmed := bytes.TrimSpace(in.Data)

	if bytes.HasPrefix(trimmed, []byte("PK\x03\x04")) {
		err := readNativeZipBudget(trimmed, 5000, budget, func(name string, data []byte) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			if !strings.HasSuffix(strings.ToLower(name), ".cook") {
				return nil
			}

			out.Recipes = append(out.Recipes, parseCooklangRecipe(string(data), name))

			return nil
		})
		if err != nil {
			return ImportBatch{}, err
		}

		if len(out.Recipes) == 0 {
			return ImportBatch{}, fmt.Errorf("archive contains no .cook files")
		}

		return out, nil
	}

	out.Recipes = append(out.Recipes, parseCooklangRecipe(string(in.Data), in.Name))

	return out, nil
}

type cookSection struct {
	title       string
	ingredients []recipe.Ingredient
	steps       []recipe.Step
}

func parseCooklangRecipe(raw, filename string) ImportedRecipe {
	cleaned := strings.ReplaceAll(raw, "\r\n", "\n")
	cleaned = cooklangBlockCommentRe.ReplaceAllString(cleaned, "")

	metadata, bodyLines := extractCooklangMetadata(cleaned)
	doc, sourceID := buildCooklangDocument(metadata, filename)
	parseCooklangBody(&doc, bodyLines)

	item := ImportedRecipe{
		Document:  doc,
		SourceKey: sourceID,
	}

	appendCooklangTags(&item, metadata["tags"])
	appendUnresolvedDiagnostic(&item)

	return item
}

func buildCooklangDocument(metadata map[string]string, filename string) (recipe.Document, string) {
	title := strings.TrimSpace(metadata["title"])
	if title == "" {
		base := filepath.Base(filename)
		title = strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	}

	if title == "" {
		title = "Untitled recipe"
	}

	sourceID := title
	if filename != "" {
		sourceID = filepath.Base(filename)
	}

	doc := sourceDoc("Cooklang", sourceID, title)
	doc.Description = strings.TrimSpace(metadata["description"])

	if lang := firstMetadata(metadata, "locale", "language"); lang != "" {
		doc.Language = lang
	}

	if yieldText := firstMetadata(metadata, "servings", "yield", "serves"); yieldText != "" {
		doc.Yields = []recipe.Yield{{Text: yieldText}}
	}

	if author := strings.TrimSpace(metadata["author"]); author != "" {
		doc.Authors = []recipe.Author{{Name: author}}
	}

	if src := strings.TrimSpace(metadata["source"]); src != "" {
		if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
			doc.Source.URL = src
		} else {
			doc.Source.Attribution = src
		}
	}

	setTimes(&doc, firstMetadata(metadata, "prep time", "prep_time"), firstMetadata(metadata, "cook time", "cook_time"), firstMetadata(metadata, "total time", "total_time", "time required", "time"))

	if course := strings.TrimSpace(metadata["course"]); course != "" {
		doc.Courses = append(doc.Courses, course)
	}

	if cuisine := strings.TrimSpace(metadata["cuisine"]); cuisine != "" {
		doc.Cuisines = append(doc.Cuisines, cuisine)
	}

	return doc, sourceID
}

func parseCooklangBody(doc *recipe.Document, bodyLines []string) {
	sections := []cookSection{{}}
	ingSeq, stepSeq := 0, 0
	equipmentSeen := map[string]bool{}
	locale := ReadingLocale(*doc)

	for _, line := range bodyLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if note, ok := strings.CutPrefix(trimmed, ">"); ok {
			if note = strings.TrimSpace(note); note != "" {
				doc.Notes = append(doc.Notes, note)
			}

			continue
		}

		if heading := matchCooklangHeading(trimmed); heading != "" {
			sections = pushCooklangSection(sections, heading)
			continue
		}

		current := &sections[len(sections)-1]

		rendered, uses := renderCooklangStep(trimmed, doc, current, locale, &ingSeq, equipmentSeen)
		stepSeq++
		current.steps = append(current.steps, recipe.Step{
			ID:             fmt.Sprintf("p%d", stepSeq),
			Text:           strings.TrimSpace(rendered),
			IngredientUses: uses,
		})
	}

	attachCooklangSections(doc, sections)
}

func matchCooklangHeading(trimmed string) string {
	if m := cooklangSectionHeading.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}

	return ""
}

func pushCooklangSection(sections []cookSection, heading string) []cookSection {
	last := &sections[len(sections)-1]
	if len(last.steps) == 0 && len(last.ingredients) == 0 && last.title == "" {
		last.title = heading
		return sections
	}

	return append(sections, cookSection{title: heading})
}

func renderCooklangStep(
	trimmed string,
	doc *recipe.Document,
	current *cookSection,
	locale string,
	ingSeq *int,
	equipmentSeen map[string]bool,
) (string, []recipe.IngredientUse) {
	var stepUses []recipe.IngredientUse

	rendered := cooklangTokenPattern.ReplaceAllStringFunc(trimmed, func(match string) string {
		sigil := match[0]
		name, qty, unit := parseCooklangToken(match[1:])

		switch sigil {
		case '@':
			*ingSeq++
			ingID := fmt.Sprintf("i%d", *ingSeq)
			parsed := ingredientparser.Parse(formatCooklangIngredientLine(name, qty, unit), ingID, locale)
			current.ingredients = append(current.ingredients, parsed)
			stepUses = append(stepUses, recipe.IngredientUse{IngredientRef: ingID})

			return name
		case '#':
			if name != "" && !equipmentSeen[strings.ToLower(name)] {
				equipmentSeen[strings.ToLower(name)] = true
				doc.Equipment = append(doc.Equipment, recipe.Equipment{Name: name})
			}

			return name
		case '~':
			return formatCooklangTimer(name, qty, unit)
		default:
			return match
		}
	})

	return rendered, stepUses
}

func formatCooklangTimer(name, qty, unit string) string {
	if qty != "" && unit != "" {
		return qty + " " + unit
	}

	if qty != "" {
		return qty
	}

	return name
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

func appendCooklangTags(item *ImportedRecipe, raw string) {
	tagRaw := strings.Trim(strings.TrimSpace(raw), "[]")
	if tagRaw == "" {
		return
	}

	for part := range strings.SplitSeq(tagRaw, ",") {
		tag := strings.Trim(strings.TrimSpace(part), `"'`)
		if tag != "" {
			item.OrganizationMemberships = append(item.OrganizationMemberships, OrganizationMembership{Kind: "tag", SourceKey: strings.ToLower(tag), Name: tag})
		}
	}
}

func appendUnresolvedDiagnostic(item *ImportedRecipe) {
	if targets := unresolvedIngredientTargets(item.Document); len(targets) > 0 {
		count := len(targets)
		item.Diagnostics = append(item.Diagnostics, Diagnostic{
			Code: "ingredient-review-required", Class: DiagnosticActionable,
			Severity: SeverityWarning, Area: "ingredients", Count: count, Targets: targets,
			Message: fmt.Sprintf("Review %d ambiguous ingredient %s.", count, plural(count, "amount", "amounts")),
		})
	}
}

func extractCooklangMetadata(text string) (map[string]string, []string) {
	metadata := map[string]string{}
	lines := strings.Split(text, "\n")
	start := parseCooklangFrontmatter(lines, metadata)

	body := make([]string, 0, len(lines)-start)
	for _, line := range lines[start:] {
		if idx := strings.Index(line, "--"); idx >= 0 {
			line = line[:idx]
		}

		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), ">>"); ok {
			recordCooklangMetaLine(rest, metadata)
			continue
		}

		body = append(body, line)
	}

	return metadata, body
}

func parseCooklangFrontmatter(lines []string, metadata map[string]string) int {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return 0
	}

	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "---" {
			continue
		}

		for _, fl := range lines[1:i] {
			recordCooklangMetaLine(fl, metadata)
		}

		return i + 1
	}

	return 0
}

func recordCooklangMetaLine(line string, metadata map[string]string) {
	k, v, ok := strings.Cut(line, ":")
	if !ok {
		return
	}

	key := strings.ToLower(strings.TrimSpace(k))

	val := strings.Trim(strings.TrimSpace(v), `"'`)
	if key != "" && val != "" {
		metadata[key] = val
	}
}

func parseCooklangToken(rest string) (name, qty, unit string) {
	open := strings.IndexByte(rest, '{')

	closeIdx := strings.LastIndexByte(rest, '}')
	if open < 0 || closeIdx <= open {
		return strings.TrimSpace(rest), "", ""
	}

	name = strings.TrimSpace(rest[:open])

	spec := strings.TrimSpace(rest[open+1 : closeIdx])
	if spec == "" {
		return name, "", ""
	}

	if q, u, hasPct := strings.Cut(spec, "%"); hasPct {
		return name, strings.TrimSpace(q), strings.TrimSpace(u)
	}

	return name, spec, ""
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

func firstMetadata(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}

	return ""
}
