package webrecipe

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"golang.org/x/text/language"
)

// Pages often publish their full caption in JSON used to render the page,
// while metadata contains only a shortened teaser. Read literal data only;
// scripts are never executed and media URLs are never requested.
func (p *Post) readPageData(ctx context.Context, document *document, canonical string) error {
	identifiers := postIdentifiers(document.page.URL)

	story := newStoryReader(document.page.URL, canonical)
	if story != nil {
		for _, id := range story.identifiers {
			if !slices.Contains(identifiers, id) {
				identifiers = append(identifiers, id)
			}
		}
	}

	if len(identifiers) == 0 {
		return nil
	}

	if err := scanPageData(ctx, document, identifiers, func(object jsonvalue.Object) {
		p.readIdentifiedCaption(object, identifiers)

		if story != nil {
			story.read(object)
		}
	}); err != nil {
		return err
	}

	if story == nil || story.text == "" {
		return nil
	}

	if err := scanPageData(ctx, document, []string{storyCommentType}, story.readComment); err != nil {
		return err
	}

	story.apply(p, document.page.URL, canonical)

	return nil
}

func scanPageData(ctx context.Context, document *document, identifiers []string, visit func(jsonvalue.Object)) error {
	for _, script := range elementsByTag(document.root, "script") {
		body := strings.TrimSpace(scriptData(script))
		if raw := document.scripts[script]; raw != nil {
			body = strings.TrimSpace(string(raw))
		}

		kind := strings.ToLower(strings.TrimSpace(strings.Split(attribute(script, "type"), ";")[0]))
		if kind != "application/json" {
			// Accept a literal assigned to a variable, not expressions, calls,
			// script-generated strings, or arbitrary JavaScript source.
			prefix := assignedJSONPattern.FindStringIndex(body)
			if prefix == nil {
				continue
			}

			body = body[prefix[1]-1:]
		}

		if err := visitIdentifiedJSONObjects(ctx, document.budget, body, identifiers, visit); err != nil {
			return controlledExtractionError(err)
		}
	}

	return nil
}

// Only bounded objects containing a requested identifier are decoded. Large
// surrounding application state is scanned without building its object tree.
func visitIdentifiedJSONObjects(ctx context.Context, budget *workBudget, text string, identifiers []string, visit func(jsonvalue.Object)) error {
	return scanJSONSpans(ctx, budget, text, func(literal string) bool { return identifierLiteral(literal, identifiers) }, func(span string) error {
		return visitJSONObject(ctx, budget, span, visit)
	})
}

// A nil identifier predicate selects complete top-level spans. Otherwise, only
// bounded objects containing a matching string literal are visited.
func scanJSONSpans(ctx context.Context, budget *workBudget, text string, identify func(string) bool, visit func(string) error) error {
	var stack []jsonFrame

	candidates := 0

	for i := 0; i < len(text); i++ {
		if err := budget.spend(1); err != nil {
			return err
		}

		if err := checkJSONScanContext(ctx, i); err != nil {
			return err
		}

		c := text[i]

		switch c {
		case '"':
			if identify == nil && len(stack) == 0 {
				continue
			}

			end, err := jsonStringEnd(budget, text, i+1)
			if err != nil {
				return err
			}

			if identify != nil && len(stack) > 0 && text[stack[len(stack)-1].start] == '{' && identify(text[i:end]) {
				stack[len(stack)-1].identified = true
			}

			i = end - 1
		case '{', '[':
			if len(stack) == maximumJSONNesting {
				return errExtractionLimited
			}

			stack = append(stack, jsonFrame{start: i})
		case '}', ']':
			var start int

			stack, start = closeJSONFrame(text, stack, i, identify != nil)
			if start < 0 {
				continue
			}

			candidates++
			if candidates > maximumJSONSpans {
				return errExtractionLimited
			}

			if err := visit(text[start : i+1]); err != nil {
				return err
			}
		}
	}

	return budget.spend(0)
}

type jsonFrame struct {
	start      int
	identified bool
}

func closeJSONFrame(text string, stack []jsonFrame, end int, identifiedOnly bool) ([]jsonFrame, int) {
	if len(stack) == 0 {
		return stack, -1
	}

	f := stack[len(stack)-1]

	stack = stack[:len(stack)-1]
	if (text[f.start] == '{') != (text[end] == '}') {
		return stack[:0], -1
	}

	if identifiedOnly {
		if !boundedIdentifiedObject(f.identified, end+1-f.start) {
			return stack, -1
		}
	} else if len(stack) > 0 {
		return stack, -1
	}

	return stack, f.start
}

func boundedIdentifiedObject(identified bool, size int) bool {
	return identified && size <= maximumHTMLTokenBytes
}

func identifierLiteral(literal string, identifiers []string) bool {
	for _, id := range identifiers {
		if literal == `"`+id+`"` {
			return true
		}

		if len(literal) <= 6*len(id)+2 && strings.Contains(literal, `\`) {
			var value string
			if json.Unmarshal([]byte(literal), &value) == nil && value == id {
				return true
			}
		}
	}

	return false
}

var assignedJSONPattern = regexp.MustCompile(`^(?:var|let|const)\s+[A-Za-z_$][A-Za-z0-9_$]*\s*=\s*[\[{]`)

func postIdentifiers(address string) []string {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil
	}

	identifiers := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for _, values := range parsed.Query() {
		identifiers = append(identifiers, values...)
	}

	return slices.DeleteFunc(identifiers, func(value string) bool { return len(value) < 6 })
}

func (p *Post) readIdentifiedCaption(object jsonvalue.Object, identifiers []string) {
	matched := false

	for _, key := range []string{"id", "videoId", "identifier"} {
		if value, ok := object[key].AsString(); ok && slices.Contains(identifiers, value) {
			matched = true
		}
	}
	// Hydration data also contains recommendations, comments, and ads. Only
	// an object identifying the requested post may contribute caption text.
	if !matched {
		return
	}

	authored := p.readParagraphs(object["contents"])
	p.readPostImages(object)

	captionLanguage, _ := object["textLanguage"].AsString()
	country, _ := object["locationCreated"].AsString()
	p.readLocale(captionLanguage, country)

	for _, key := range []string{"shortDescription", "description", "desc", "articleBody"} {
		if value, ok := object[key].AsString(); ok {
			p.addText(value)

			if !authored && value != "" && len(value) <= 256<<10 {
				p.AuthoredText = value
				authored = true
			}
		}
	}

	if title, ok := object["title"].AsString(); ok && p.Title == "" {
		p.Title = title
	}
}

// Only metadata on the identified post supplies locale evidence. The site's
// UI language, visitor country, and video availability regions do not.
func (p *Post) readLocale(captionLanguage, country string) {
	if captionLanguage == "" {
		return
	}

	tag, err := language.Parse(captionLanguage)
	if err != nil || tag == language.Und {
		return
	}

	p.Language = tag.String()
	p.SourceLocale = tag.String()
	p.LocaleEvidence = "The post declares its language as " + tag.String() + "."

	_, _, statedRegion := tag.Raw()
	if statedRegion.String() != "ZZ" || len(country) != 2 {
		return
	}

	region, err := language.ParseRegion(country)
	if err != nil || !region.IsCountry() {
		return
	}

	localized, err := language.Compose(tag, region)
	if err != nil {
		return
	}

	p.SourceLocale = localized.String()
	p.LocaleEvidence = "The post declares caption language " + tag.String() + " and creation country " + region.String() + "."
}

func (p *Post) readParagraphs(value *jsonvalue.Value) bool {
	contents := oneOrMany(value)
	if len(contents) == 0 || len(contents) > 4096 {
		return false
	}

	paragraphs := make([]string, 0, len(contents))
	size := 0
	complete := true

	for _, content := range contents {
		if paragraph, ok := content.AsObject(); ok {
			content = paragraph["desc"]
		}

		text, ok := content.AsString()
		if !ok {
			complete = false
			continue
		}

		size += len(text) + 1
		if size > 256<<10 {
			return false
		}

		paragraphs = append(paragraphs, text)
	}

	if len(paragraphs) == 0 {
		return false
	}

	p.AuthoredText = strings.Join(paragraphs, "\n")
	p.addText(p.AuthoredText)

	if p.Title == "" {
		title := []rune(strings.TrimSpace(paragraphs[0]))
		p.Title = string(title[:min(200, len(title))])
	}

	return complete
}

// Only still thumbnails on the identified post are considered; playback and
// animated-cover addresses are not recipe images.
func (p *Post) readPostImages(object jsonvalue.Object) {
	for _, key := range []string{"originCover", "cover"} {
		if value, ok := object[key].AsString(); ok {
			before := len(p.Images)
			p.addImage(value)

			if len(p.Images) > before {
				break
			}
		}
	}

	if thumbnail, ok := object["thumbnail"].AsObject(); ok {
		if variants, ok := thumbnail["thumbnails"].AsArray(); ok && len(variants) <= 64 {
			var (
				best string
				area float64
			)

			for _, variant := range variants {
				image, ok := variant.AsObject()
				if !ok {
					continue
				}

				address, _ := image["url"].AsString()
				width, _ := image["width"].AsFloat64()

				height, _ := image["height"].AsFloat64()
				if validPostImage(address) && (best == "" || width*height > area) {
					best = address
					area = width * height
				}
			}

			p.addImage(best)
		}
	}
}

func jsonStringEnd(budget *workBudget, text string, start int) (int, error) {
	escaped := false

	for i := start; i < len(text); i++ {
		if err := budget.spend(1); err != nil {
			return 0, err
		}

		switch {
		case escaped:
			escaped = false
		case text[i] == '\\':
			escaped = true
		case text[i] == '"':
			return i + 1, nil
		}
	}

	return len(text), nil
}

func visitJSONObject(ctx context.Context, budget *workBudget, text string, visit func(jsonvalue.Object)) error {
	if err := budget.spend(len(text)); err != nil {
		return err
	}

	if value, err := decodeStructuredValue(ctx, text); err == nil && value.Kind() == '{' {
		object := value.Members
		visit(object)
	}

	return nil
}
