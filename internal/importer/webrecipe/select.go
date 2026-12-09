package webrecipe

import (
	"net/url"
	"sort"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"
)

type structuredExtractor struct{ *DOMIndex }

// Page-wide enrichment is ambiguous when the page describes multiple recipes.
func (d structuredExtractor) recipe(warnings *[]Warning) (result *Recipe, single bool, err error) {
	found := structuredCandidates(d.blocks)
	if err := d.check(); err != nil {
		return nil, false, err
	}

	var microdata bool
	if len(found) == 0 {
		found, microdata, err = d.markupRecipe()
		if err != nil {
			return nil, false, err
		}

		if len(found) == 0 {
			return nil, true, nil
		}
	}

	result, err = d.normalize(warnings, d.selectCandidate(warnings, found))
	if err != nil {
		return nil, false, err
	}

	if microdata {
		result.warn("microdata-fallback", "This page describes its recipe in an older way that carries less detail, so some of it may be missing.")
	}

	return result, len(found) == 1, nil
}

// candidate is one Recipe object found on a page, together with what is known
// about where it sat. Position is kept so that ties break deterministically in
// document order rather than by map iteration.
type candidate struct {
	node       jsonvalue.Object
	position   int
	mainEntity bool
	score      int
	reason     string
}

// structuredCandidates finds every Recipe object on the page by type alone; whether one
// is worth importing is judged after selection.
func structuredCandidates(blocks []block) []candidate {
	var found []candidate

	seen := map[string]int{}

	for _, item := range blocks {
		if item.broken {
			continue
		}

		walkObjects(item.value, func(object jsonvalue.Object, parentKey string, parentTypes []string) {
			if !hasType(object["@type"], "Recipe") {
				return
			}
			// Deduplicate references and rating stubs, keeping the record with the most content.
			mainEntity := isMainEntity(parentKey, parentTypes)

			key := identityKey(object)
			if index, known := seen[key]; key != "" && known {
				kept := &found[index]
				if recipeContent(object) > recipeContent(kept.node) {
					kept.node = object
				}

				kept.mainEntity = kept.mainEntity || mainEntity

				return
			}

			seen[key] = len(found)

			found = append(found, candidate{
				node:       object,
				position:   len(found),
				mainEntity: mainEntity,
			})
		})
	}

	return found
}

// isMainEntity reports the strongest statement a page can make about which
// recipe it is about: that the Recipe is the main entity of the page carrying
// it. A recommendation, a carousel item, or a related-recipe card never is.
func isMainEntity(parentKey string, parentTypes []string) bool {
	if !strings.EqualFold(parentKey, "mainEntity") && !strings.EqualFold(parentKey, "mainEntityOfPage") {
		return false
	}

	if len(parentTypes) == 0 {
		return true
	}

	for _, name := range parentTypes {
		switch strings.ToLower(name) {
		case "webpage", "itempage", "article", "website", "collectionpage":
			return true
		}
	}

	return false
}

func identityKey(object jsonvalue.Object) string {
	if id := firstString(object["@id"]); id != "" {
		return "id:" + id
	}

	if name := firstString(object["name"]); name != "" {
		return "name:" + strings.ToLower(name) + "|url:" + firstString(object["url"])
	}

	return ""
}

// selectCandidate chooses which Recipe on the page is the one that was asked
// for. It never merges two Recipe objects into one.
func (d structuredExtractor) selectCandidate(warnings *[]Warning, found []candidate) candidate {
	pageURL := normalizeURL(d.pageURL)
	canonical := normalizeURL(d.canonicalURL())
	heading := normalizeTitle(d.heading)

	for index := range found {
		scoreCandidate(&found[index], pageURL, canonical, heading)
	}

	ranked := make([]candidate, len(found))
	copy(ranked, found)
	sort.SliceStable(ranked, func(first, second int) bool {
		if ranked[first].score != ranked[second].score {
			return ranked[first].score > ranked[second].score
		}

		if firstUsable, secondUsable := usableNode(ranked[first].node), usableNode(ranked[second].node); firstUsable != secondUsable {
			return firstUsable
		}

		return ranked[first].position < ranked[second].position
	})

	winner := ranked[0]
	if len(ranked) > 1 {
		warnAboutRunnerUp(warnings, winner, ranked[1])
	}

	return winner
}

func scoreCandidate(item *candidate, pageURL, canonical, heading string) {
	var reasons []string

	if item.mainEntity {
		item.score += 100

		reasons = append(reasons, "the page names it as its main entity")
	}

	if candidateURLMatches(item.node["url"], pageURL, canonical) {
		item.score += 60

		reasons = append(reasons, "its address is this page")
	}

	if candidateURLMatches(item.node["@id"], pageURL, canonical) {
		item.score += 40

		reasons = append(reasons, "its identifier is this page")
	}

	if candidateTitleMatches(item.node["name"], heading) {
		item.score += 30

		reasons = append(reasons, "its name is the page heading")
	}

	// Content is worth less than provenance. A complete related recipe is
	// still the wrong recipe when the page says which one it is about.
	if countMembers(recipeIngredients(item.node)) > 0 {
		item.score += 20
	}

	if countMembers(item.node["recipeInstructions"]) > 0 {
		item.score += 20
	}

	item.reason = strings.Join(reasons, ", ")
}

func candidateURLMatches(value *jsonvalue.Value, pageURL, canonical string) bool {
	address := normalizeURL(firstString(value))

	return address != "" && (address == pageURL || canonical != "" && address == canonical)
}

func candidateTitleMatches(value *jsonvalue.Value, heading string) bool {
	name := normalizeTitle(firstString(value))

	return heading != "" && name != "" && (name == heading || strings.Contains(heading, name))
}

func warnAboutRunnerUp(warnings *[]Warning, winner, runnerUp candidate) {
	if !usableNode(runnerUp.node) {
		return
	}

	name := firstString(winner.node["name"])
	// An indistinguishable tie is chosen and reported, not chosen silently.
	if runnerUp.score >= winner.score && usableNode(winner.node) {
		*warnings = append(*warnings, Warning{Code: "multiple-recipes", Message: "This page carries more than one recipe and does not say which it is about. Savorum imported “" + name + "”."})

		return
	}

	*warnings = append(*warnings, Warning{Code: "multiple-recipes", Message: "This page carries more than one recipe. Savorum imported “" + name + "” because " + winner.reason + "."})
}

func recipeIngredients(node jsonvalue.Object) *jsonvalue.Value {
	if value := node["recipeIngredient"]; countMembers(value) > 0 {
		return value
	}

	return node["ingredients"]
}

func recipeContent(node jsonvalue.Object) int {
	return countMembers(recipeIngredients(node)) + countMembers(node["recipeInstructions"])
}

func usableNode(node jsonvalue.Object) bool {
	return firstString(node["name"]) != "" &&
		(countMembers(recipeIngredients(node)) > 0 || countMembers(node["recipeInstructions"]) > 0)
}

func countMembers(value *jsonvalue.Value) int {
	switch {
	case value.IsNull():
		return 0
	case value.IsText():
		typed := value.Text
		if strings.TrimSpace(typed) == "" {
			return 0
		}

		return 1
	case value.IsArray():
		typed := value.Elements

		total := 0
		for _, item := range typed {
			total += countMembers(item)
		}

		return total
	case value.IsNumber() || value.IsObject():
		return 1
	}

	return 0
}

// canonicalURL reads <link rel="canonical">, which is how a page states its own
// address when the address that was requested is not it.
func (d *DOMIndex) canonicalURL() string {
	for _, node := range elementsByTag(d.root, "link") {
		if strings.EqualFold(strings.TrimSpace(attribute(node, "rel")), "canonical") {
			return attribute(node, "href")
		}
	}

	return ""
}

// pageLanguage reads the language the document itself declares, for a recipe
// node that omits inLanguage.
func (d *DOMIndex) readPageLanguage() string {
	for _, node := range d.tags(d.root, "html") {
		if value := strings.TrimSpace(attribute(node, "lang")); value != "" {
			return value
		}
	}

	for _, node := range d.tags(d.root, "meta") {
		name := strings.TrimSpace(attribute(node, "http-equiv"))
		if strings.EqualFold(name, "content-language") {
			if value := strings.TrimSpace(attribute(node, "content")); value != "" {
				return value
			}
		}
	}

	return ""
}

func (d *DOMIndex) readPageHeading() string {
	if headings := d.tags(d.root, "h1"); len(headings) > 0 {
		if value := d.text(headings[0]); value != "" {
			return value
		}
	}

	if titles := d.tags(d.root, "title"); len(titles) > 0 {
		return d.text(titles[0])
	}

	return ""
}

// normalizeURL reduces an address to what makes two of them the same page:
// scheme and a trailing slash are not differences a reader would recognize.
func normalizeURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	parsed, err := url.Parse(value)
	if err != nil {
		return strings.ToLower(value)
	}

	host := strings.ToLower(strings.TrimPrefix(parsed.Host, "www."))

	path := strings.TrimSuffix(parsed.Path, "/")
	if host == "" {
		return strings.ToLower(path)
	}

	return host + strings.ToLower(path)
}

func normalizeTitle(value string) string {
	return strings.ToLower(collapseSpace(value))
}
