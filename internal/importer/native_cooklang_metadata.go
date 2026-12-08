package importer

import (
	"cmp"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/language"
	"gopkg.in/yaml.v3"

	"github.com/savorum/savorum/internal/recipe"
)

// cooklangMetadataKeys are the metadata keys the importer reads.
var cooklangMetadataKeys = nativeFieldSet(
	"title", "description", "introduction", "locale", "language",
	"servings", "serves", "yield", "author", "source", "source.name", "source.url", "source.author",
	"prep time", "prep_time", "time.prep", "cook time", "cook_time", "time.cook",
	"time required", "time", "duration", "total time", "total_time",
	"course", "category", "cuisine", "tags",
)

type cooklangMetadataValue struct {
	text  string
	split bool
}

type cooklangMetadata map[string][]cooklangMetadataValue

func (m cooklangMetadata) first(keys ...string) string {
	for _, key := range keys {
		for _, value := range m[key] {
			if value.text != "" {
				return value.text
			}
		}
	}

	return ""
}

func (m cooklangMetadata) values(keys ...string) []string {
	var result []string

	for _, key := range keys {
		for _, value := range m[key] {
			if !value.split {
				if value.text != "" {
					result = append(result, value.text)
				}

				continue
			}

			for part := range strings.SplitSeq(strings.Trim(value.text, "[]"), ",") {
				if part = strings.Trim(strings.TrimSpace(part), `"'`); part != "" {
					result = append(result, part)
				}
			}
		}
	}

	return result
}

// buildCooklangDocument identifies an archive recipe by its path, since
// recipe folders often reuse file names.
func buildCooklangDocument(item *ImportedRecipe, metadata cooklangMetadata, filePath string) {
	title := metadata.first("title")
	if title == "" {
		base := path.Base(filePath)
		title = strings.TrimSpace(strings.TrimSuffix(base, path.Ext(base)))
	}

	if title == "" {
		title = "Untitled recipe"
	}

	sourceID := title
	if filePath != "" {
		sourceID = filePath
	}

	doc := sourceDoc("Cooklang", sourceID, title)
	doc.Description = metadata.first("description", "introduction")

	if locale := metadata.first("locale", "language"); locale != "" {
		if tag, ok := cooklangLanguage(locale); ok {
			doc.Language, doc.SourceLocale = tag, tag
		} else {
			addUnsupported(item, "locale", locale)
		}
	}

	if servings := metadata.first("servings", "serves"); servings != "" {
		doc.Yields = append(doc.Yields, recipe.Yield{Text: servings})
	}

	for _, value := range metadata.values("yield") {
		doc.Yields = append(doc.Yields, recipe.Yield{Text: strings.Join(strings.Fields(strings.ReplaceAll(value, "%", " ")), " ")})
	}

	authors := metadata["author"]
	if len(authors) == 0 {
		authors = metadata["source.author"]
	}

	for _, author := range authors {
		doc.Authors = append(doc.Authors, recipe.Author{Name: author.text})
	}

	source := metadata.first("source", "source.name")

	name, address := cooklangNameAndURL(source)
	if stated := metadata.first("source.url"); stated != "" {
		address = stated
	}

	if strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://") {
		doc.Source.URL, doc.Source.Attribution = address, name
	} else {
		doc.Source.Attribution = cmp.Or(source, address)
	}

	times := &recipe.Times{
		Prep:  cooklangDuration(metadata.first("prep time", "time.prep", "prep_time")),
		Cook:  cooklangDuration(metadata.first("cook time", "time.cook", "cook_time")),
		Total: cooklangDuration(metadata.first("time required", "time", "duration", "total time", "total_time")),
	}
	if times.Prep != nil || times.Cook != nil || times.Total != nil {
		doc.Times = times
	}

	doc.Courses = metadata.values("course", "category")
	doc.Cuisines = metadata.values("cuisine")

	item.Document = doc
	item.SourceKey = sourceID
}

// cooklangLanguage reads a locale such as "es_VE" as a BCP 47 tag.
func cooklangLanguage(value string) (string, bool) {
	tag, err := language.Parse(strings.ReplaceAll(strings.TrimSpace(value), "_", "-"))
	if err != nil || tag.IsRoot() {
		return "", false
	}

	return tag.String(), true
}

// cooklangNameAndURL splits "Name <https://url>", a bare URL, or a bare name.
func cooklangNameAndURL(value string) (string, string) {
	if strings.HasSuffix(value, ">") {
		if open := strings.LastIndexByte(value, '<'); open >= 0 {
			return strings.TrimSpace(value[:open]), strings.TrimSpace(value[open+1 : len(value)-1])
		}
	}

	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return "", value
	}

	return value, ""
}

// cooklangDuration reads "1h30m", "45 minutes", or a number of minutes. A
// zero time is no time, and other wording stays text.
func cooklangDuration(value string) *recipe.DurationExpression {
	value = strings.TrimSpace(value)

	parsed, err := time.ParseDuration(strings.ToLower(strings.ReplaceAll(value, " ", "")))
	if minutes, minutesErr := strconv.ParseUint(value, 10, 16); minutesErr == nil {
		parsed, err = time.Duration(minutes)*time.Minute, nil
	} else if words := wordDuration(value, value); words != nil {
		return words
	}

	switch {
	case value == "" || err == nil && parsed == 0:
		return nil
	case err != nil || parsed < 0 || parsed%time.Second != 0:
		return &recipe.DurationExpression{Text: value}
	default:
		return &recipe.DurationExpression{Value: recipe.FormatDuration(parsed), SourceText: value}
	}
}

func extractCooklangMetadata(text string) (cooklangMetadata, []string) {
	metadata := cooklangMetadata{}
	lines := strings.Split(text, "\n")
	start := parseCooklangFrontMatter(lines, metadata)

	body := make([]string, 0, len(lines)-start)
	for _, line := range lines[start:] {
		if before, _, comment := strings.Cut(line, "--"); comment {
			// A line holding only a comment does not end a step.
			if strings.TrimSpace(before) == "" {
				continue
			}

			line = before
		}

		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), ">>"); ok {
			recordCooklangMetaLine(rest, metadata)
			continue
		}

		body = append(body, line)
	}

	return metadata, body
}

func parseCooklangFrontMatter(lines []string, metadata cooklangMetadata) int {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return 0
	}

	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t\r") != "---" {
			continue
		}

		var (
			fields map[string]any
			header yaml.Node
		)

		err := yaml.Unmarshal([]byte(strings.Join(lines[1:i], "\n")), &header)
		if err == nil {
			keepCooklangTimestamps(&header)
			err = header.Decode(&fields)
		}

		if err == nil {
			flattenCooklangMetadata("", fields, metadata, true)
		} else {
			for _, line := range lines[1:i] {
				recordCooklangMetaLine(line, metadata)
			}
		}

		return i + 1
	}

	return 0
}

// Metadata timestamps retain the precision and offset written in the source.
func keepCooklangTimestamps(node *yaml.Node) {
	if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!timestamp" {
		node.Tag = "!!str"
	}

	for _, child := range node.Content {
		keepCooklangTimestamps(child)
	}
}

// flattenCooklangMetadata names nested keys with dots, as Cooklang's
// "source.url" and "time.prep" do.
func flattenCooklangMetadata(key string, value any, metadata cooklangMetadata, split bool) {
	switch typed := value.(type) {
	case map[string]any:
		for name, nested := range typed {
			flattenCooklangMetadata(cooklangMetadataKey(key, name), nested, metadata, split)
		}
	case map[any]any:
		for name, nested := range typed {
			flattenCooklangMetadata(cooklangMetadataKey(key, fmt.Sprint(name)), nested, metadata, split)
		}
	case []any:
		for _, element := range typed {
			flattenCooklangMetadata(key, element, metadata, false)
		}
	case nil:
	default:
		if text := strings.TrimSpace(fmt.Sprint(typed)); text != "" && key != "" {
			metadata[key] = append(metadata[key], cooklangMetadataValue{text: text, split: split})
		}
	}
}

func cooklangMetadataKey(parent, name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if parent == "" {
		return name
	}

	return parent + "." + name
}

func recordCooklangMetaLine(line string, metadata cooklangMetadata) {
	k, v, ok := strings.Cut(line, ":")
	if !ok {
		return
	}

	key := strings.ToLower(strings.TrimSpace(k))

	val := strings.Trim(strings.TrimSpace(v), `"'`)
	if key != "" && val != "" {
		metadata[key] = append(metadata[key], cooklangMetadataValue{text: val, split: true})
	}
}
