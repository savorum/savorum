package webrecipe

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/jsonvalue"
)

func (d heuristicExtractor) semanticMetadata(warnings *[]Warning, title string) *Recipe {
	metadata := d.semanticArticle(title)
	metadata["name"] = jsonvalue.FromString(title)

	result := structuredExtractor(d).recipeMetadata(warnings, metadata)

	result.MetadataSource = "page"
	if len(metadata) > 1 {
		result.MetadataSource = "article-json-ld"
	}

	if result.Name == "" {
		result.Name = cmp.Or(collapseSpace(d.heading), "Untitled recipe")
	}

	if result.Description == "" {
		result.Description = d.semanticMetaValue("description", "og:description")
	}

	result.Published = semanticArticleDate(result.Published)
	result.Modified = semanticArticleDate(result.Modified)

	return result
}

func semanticArticleDate(stated string) string {
	if parsed, err := time.Parse("2006-01-02T15:04:05-0700", stated); err == nil {
		return parsed.Format(time.RFC3339Nano)
	}

	return stated
}

func (d heuristicExtractor) semanticArticle(title string) jsonvalue.Object {
	var found []jsonvalue.Object

	for _, block := range d.blocks {
		walkObjects(block.value, func(object jsonvalue.Object, _ string, _ []string) {
			if !hasType(object["@type"], "Article") && !hasType(object["@type"], "BlogPosting") && !hasType(object["@type"], "NewsArticle") {
				return
			}

			address := firstString(object["url"])
			if address == "" {
				address = firstString(object["@id"])
			}

			if address != "" && !d.semanticPageAddress(address) {
				return
			}

			headline := firstString(object["headline"])
			if headline == "" {
				headline = firstString(object["name"])
			}

			if title == "" || normalizeTitle(headline) != normalizeTitle(title) {
				return
			}

			found = append(found, object)
		})
	}

	metadata := jsonvalue.Object{}
	if len(found) != 1 {
		return metadata
	}

	for _, key := range []string{"url", "description", "inLanguage", "author", "datePublished", "dateModified", "image"} {
		if value, exists := found[0][key]; exists {
			metadata[key] = value
		}
	}

	return metadata
}

func (d heuristicExtractor) semanticPageAddress(address string) bool {
	address = normalizeURL(safeProvenanceURL(address, d.pageURL))
	if address == "" {
		return false
	}

	for _, pageAddress := range []string{d.pageURL, d.canonicalURL()} {
		if normalized := normalizeURL(safeProvenanceURL(pageAddress, d.pageURL)); normalized != "" && normalized == address {
			return true
		}
	}

	return d.pageURL == "" && d.canonicalURL() == ""
}

func (d heuristicExtractor) pageAuthors(title string) []Author {
	if authors := normalizeAuthors(d.DOMIndex, d.semanticArticle(title)["author"]); len(authors) > 0 {
		return authors
	}

	if authors := normalizeAuthors(d.DOMIndex, jsonvalue.FromString(d.semanticMetaValue("author"))); len(authors) > 0 {
		return authors
	}

	var names []string

	for _, link := range elementsByTag(d.root, "a") {
		if slices.Contains(strings.Fields(strings.ToLower(attribute(link, "rel"))), "author") && visibleWithin(link, d.root) {
			if name := textContent(link); name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	if len(names) == 1 {
		return normalizeAuthors(d.DOMIndex, jsonvalue.FromString(names[0]))
	}

	return nil
}

func (d *DOMIndex) semanticMetaValue(keys ...string) string {
	for _, key := range keys {
		for _, node := range elementsByTag(d.root, "meta") {
			if strings.EqualFold(attribute(node, "name"), key) || strings.EqualFold(attribute(node, "property"), key) {
				if value := collapseSpace(attribute(node, "content")); value != "" {
					return value
				}
			}
		}
	}

	return ""
}
