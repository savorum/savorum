package webrecipe

import (
	"cmp"
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/savorum/savorum/internal/jsonvalue"

	"github.com/savorum/savorum/internal/recipetext"
	"golang.org/x/net/html"
)

// Post contains only text and links a public social page actually publishes.
// It never represents inferred video contents or authenticated account data.
type Post struct {
	URL            string
	Feed           string
	Title          string
	Texts          []string
	Links          []string
	Images         []string
	Language       string
	SourceLocale   string
	LocaleEvidence string
	AuthoredText   string
	Comments       []string
	Discussion     string
	Subject        string
	Profile        string
}

type socialExtractor struct{ *DOMIndex }

// ExtractPostContext reads public captions with the same parser budgets as
// structured recipes. Links are returned as untrusted input for Fetch.
func ExtractPostContext(ctx context.Context, page *Page) (*Post, error) {
	select {
	case extractionSlots <- struct{}{}:
		defer func() { <-extractionSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if page.ContentType == "application/atom+xml" {
		return extractFeedPost(ctx, page)
	}

	parsed, err := parseDOM(ctx, page)
	if err != nil {
		return nil, err
	}

	return socialExtractor{parsed}.post()
}

func (d socialExtractor) post() (*Post, error) {
	post := &Post{Feed: d.alternateFeed()}

	var canonical, kind, description string

	for _, meta := range elementsByTag(d.root, "meta") {
		key := strings.ToLower(attribute(meta, "property"))
		if key == "" {
			key = strings.ToLower(attribute(meta, "name"))
		}

		value := strings.TrimSpace(attribute(meta, "content"))

		switch key {
		case "og:type":
			kind = value
		case "og:url":
			canonical = value
		case "og:title":
			post.Title = value
		case "og:description":
			description = value
			post.addText(value)
		case "twitter:description", "description":
			post.addText(value)
		case "og:see_also":
			post.addLink(value)
		}
	}

	post.addLink(scriptRedirect(d.root, d.pageURL))
	post.addLink(siblingArticleLink(d.pageURL))

	post.readSocialMetadata(d.pageURL, canonical, kind, description)

	authors := d.microdataAuthors()
	if len(authors) > 0 {
		post.Profile = resolvedLink(d.pageURL, authors[0])
	}

	for _, block := range d.blocks {
		walkObjects(block.value, func(object jsonvalue.Object, _ string, _ []string) { post.readObject(object, d.pageURL, authors) })
	}

	if err := d.readPageData(d.budget.ctx, post, canonical); err != nil {
		return nil, err
	}

	if len(post.Images) == 0 {
		post.Images = d.pageImages()
	}
	// Open Graph descriptions are often shortened. Prefer the complete
	// authored caption, including its links, when the page publishes it.
	slices.SortStableFunc(post.Texts, func(a, b string) int {
		if a == b {
			return 0
		}

		if a == post.AuthoredText {
			return -1
		}

		if b == post.AuthoredText {
			return 1
		}

		if paragraphs := strings.Count(b, "\n") - strings.Count(a, "\n"); paragraphs != 0 {
			return paragraphs
		}

		return len(b) - len(a)
	})

	post.prioritizeInstructionLinks()

	for _, text := range slices.Concat(post.Texts, post.Comments) {
		for _, link := range postLinks(text) {
			post.addLink(link)
		}
	}

	if err := d.check(); err != nil {
		return nil, err
	}

	if post.Profile == "" {
		post.Profile = accountPage(cmp.Or(post.URL, canonical, d.pageURL))
	}

	if len(post.Texts) == 0 && len(post.Links) == 0 && len(post.Comments) == 0 && post.Feed == "" {
		return nil, nil
	}

	return post, nil
}

func (p *Post) prioritizeInstructionLinks() {
	links := p.Links

	p.Links = nil
	for _, text := range p.Texts {
		for line := range strings.SplitSeq(text, "\n") {
			link := postLinkPattern.FindStringIndex(line)
			if link == nil {
				continue
			}

			label := line[:link[0]]
			for _, word := range instructionLinkLabels(label) {
				if section, _ := recipetext.Heading(word); section == "instructions" {
					p.addLink(cleanPostLink(line[link[0]:link[1]]))
					break
				}
			}
		}
	}

	for _, link := range links {
		p.addLink(link)
	}
}

func instructionLinkLabels(label string) []string {
	phrases := strings.FieldsFunc(label, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsSpace(r) })
	return append(phrases, strings.FieldsFunc(label, func(r rune) bool { return !unicode.IsLetter(r) })...)
}

func postObject(object jsonvalue.Object) bool {
	for _, kind := range typeNames(object["@type"]) {
		switch kind {
		case "VideoObject", "SocialMediaPosting", "DiscussionForumPosting":
			return true
		}
	}

	return false
}

func (p *Post) addText(value string) {
	if value == "" || len(value) > 256<<10 || len(p.Texts) >= 8 {
		return
	}

	if slices.Contains(p.Texts, value) {
		return
	}

	p.Texts = append(p.Texts, value)
}

func (p *Post) addLink(value string) {
	if len(p.Links) >= 3 {
		return
	}

	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return
	}

	if slices.Contains(p.Links, value) {
		return
	}

	p.Links = append(p.Links, value)
}

var (
	postLinkPattern   = regexp.MustCompile(`https?://[^\s<>"']+`)
	scriptRedirection = regexp.MustCompile(`location(?:\.href)?\s*=[^=]|location\.(?:replace|assign)\(`)
	scriptAddress     = regexp.MustCompile(`["'](https?://[^"'\s]+)["']`)
)

// scriptRedirect returns the one off-site address that a page's scripts
// navigate to, so a client-side redirect can be followed like a link.
func scriptRedirect(root *html.Node, address string) string {
	var target string

	for _, script := range elementsByTag(root, "script") {
		text := scriptData(script)
		if !scriptRedirection.MatchString(text) {
			continue
		}

		for _, match := range scriptAddress.FindAllStringSubmatch(text, -1) {
			if sameHost(match[1], address) || match[1] == target {
				continue
			}

			if target != "" {
				return ""
			}

			target = match[1]
		}
	}

	return target
}

func postLinks(text string) []string {
	links := postLinkPattern.FindAllString(text, -1)
	for i, link := range links {
		links[i] = cleanPostLink(link)
	}

	return links
}

func cleanPostLink(link string) string {
	link, _, _ = strings.Cut(link, "](")
	return strings.TrimRight(link, ").,;!?]")
}

func (p *Post) readObject(object jsonvalue.Object, address string, pageAuthors []string) {
	if !postObject(object) {
		return
	}
	// A graph can also describe a recommended video. A stated URL must
	// identify the requested post before its caption is considered.
	if stated, present := object["url"]; present && (stated.Kind() != '"' || stated.Text != "") && !slices.Contains(structuredURLs(stated), address) {
		return
	}

	p.readSharedContent(object["sharedContent"])

	authors := append(authorURLs(object["author"], object["creator"]), pageAuthors...)
	if p.Profile == "" && len(authors) > 0 {
		p.Profile = resolvedLink(address, authors[0])
	}

	p.readAuthorComments(object["comment"], authors)

	if p.Title == "" {
		p.Title = postText(object["name"])
	}

	if language := postText(object["inLanguage"]); language != "" {
		p.readLocale(language, "")
	}

	for _, key := range []string{"image", "thumbnailUrl"} {
		for _, image := range normalizeImages(object[key], address) {
			p.addImage(image)
		}
	}

	for _, key := range []string{"articleBody", "text", "description"} {
		if value := postText(object[key]); value != "" {
			p.addText(value)

			if p.AuthoredText == "" && len(value) <= 256<<10 {
				p.AuthoredText = value
			}
		}
	}
}

func (p *Post) addImage(value string) {
	if len(p.Images) >= 3 || slices.Contains(p.Images, value) {
		return
	}

	if validPostImage(value) {
		p.Images = append(p.Images, value)
	}
}

func validPostImage(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.User == nil && parsed.Hostname() != "" && (parsed.Scheme == "https" || parsed.Scheme == "http")
}

func postFromHTML(ctx context.Context, page *Page) (*Post, error) {
	d, err := parseDOM(ctx, page)
	if err != nil {
		return nil, err
	}

	return socialExtractor{d}.fragment()
}

func (d socialExtractor) fragment() (*Post, error) {
	if d.root == nil {
		return nil, failuref(NoRecipeStructuredData, nil, "the post body could not be read")
	}

	root := fragmentRoot(d.root)

	text, err := d.semanticText(root, false)
	if err != nil {
		return nil, controlledExtractionError(err)
	}

	post := &Post{AuthoredText: text}
	post.addText(text)

	base, err := url.Parse(d.pageURL)
	if err != nil {
		return nil, failuref(FetchRejected, nil, "that does not look like a web address")
	}

	for _, anchor := range elementsByTag(root, "a") {
		post.addLink(resolvedLink(d.pageURL, attribute(anchor, "href")))
	}

	for _, anchor := range elementsByTag(d.root, "a") {
		target, err := url.Parse(attribute(anchor, "href"))
		if err == nil && base.ResolveReference(target).Hostname() != base.Hostname() {
			post.addLink(base.ResolveReference(target).String())
		}
	}

	return post, nil
}

func (p *Post) readSharedContent(value *jsonvalue.Value) {
	values := oneOrMany(value)

	for _, value := range values[:min(64, len(values))] {
		switch {
		case value.IsText():
			content := value.Text
			p.addLink(content)
		case value.IsObject():
			content := value.Members
			for _, url := range structuredURLs(content["url"]) {
				p.addLink(url)
			}
		}
	}
}

func fragmentRoot(root *html.Node) *html.Node {
	for _, body := range elementsByTag(root, "body") {
		var container *html.Node

		for child := body.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode || semanticExcluded(child) {
				continue
			}

			switch child.Data {
			case "div", "article", "main", "section":
				if container != nil {
					return root
				}

				container = child
			case "p", "ul", "ol", "table", "h1", "h2", "h3":
				return root
			}
		}

		if container != nil {
			return container
		}
	}

	return root
}

func (p *Post) readAuthorComments(value *jsonvalue.Value, authors []string) {
	comments := oneOrMany(value)

	if len(authors) == 0 {
		return
	}

	for _, value := range comments[:min(64, len(comments))] {
		comment, ok := value.AsObject()
		if !ok {
			continue
		}

		text := strings.TrimSpace(postText(comment["text"]))
		if text == "" || len(text) > 256<<10 || len(p.Comments) >= 8 || slices.Contains(p.Comments, text) {
			continue
		}

		if slices.ContainsFunc(authorURLs(comment["author"]), func(author string) bool {
			return slices.ContainsFunc(authors, func(known string) bool { return profileKey(known) == profileKey(author) })
		}) {
			p.Comments = append(p.Comments, text)
		}
	}
}

// A JSON-LD text literal can carry its language alongside its value.
func postText(value *jsonvalue.Value) string {
	for _, entry := range oneOrMany(value) {
		if literal, ok := entry.AsObject(); ok {
			entry = literal["@value"]
		}

		if text, ok := entry.AsString(); ok && text != "" {
			return text
		}
	}

	return ""
}

func authorURLs(values ...*jsonvalue.Value) []string {
	var urls []string

	for _, value := range values {
		items := oneOrMany(value)

		for _, item := range items[:min(16, len(items))] {
			var addresses []string
			if author, ok := item.AsObject(); ok {
				addresses = structuredURLs(author["url"])
				if len(addresses) == 0 {
					addresses = structuredURLs(author["@id"])
				}
			} else {
				addresses = structuredURLs(item)
			}

			for _, address := range addresses {
				if profileKey(address) != "" {
					urls = append(urls, address)
				}
			}
		}
	}

	return urls
}

func (d socialExtractor) microdataAuthors() []string {
	if d.root == nil {
		return nil
	}

	var urls []string

	for _, node := range slices.Concat(elementsByTag(d.root, "span"), elementsByTag(d.root, "div")) {
		if !strings.EqualFold(attribute(node, "itemprop"), "author") || len(urls) >= 4 {
			continue
		}

		for _, link := range elementsByTag(node, "link") {
			if strings.EqualFold(attribute(link, "itemprop"), "url") {
				if address := attribute(link, "href"); profileKey(address) != "" {
					urls = append(urls, address)
				}
			}
		}
	}

	return urls
}

func profileKey(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed.Hostname() == "" {
		return ""
	}

	return strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.") + strings.ToLower(strings.TrimRight(parsed.Path, "/"))
}

// Some share links name their article as a sibling path.
func siblingArticleLink(pageURL string) string {
	address, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}

	articleID := address.Query().Get("article_id")
	if articleID == "" || strings.Contains(articleID, "/") || articleID == "." || articleID == ".." {
		return ""
	}

	return address.ResolveReference(&url.URL{Path: articleID}).String()
}
