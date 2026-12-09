package webrecipe

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"iter"
	"unicode/utf8"

	"github.com/savorum/savorum/internal/contextio"

	"github.com/savorum/savorum/internal/importer/webrecipe/boundedhtml"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	maximumHTMLTokenBytes    = 256 << 10
	maximumHTMLStartTagBytes = 512 << 10
)

func htmlBody(ctx context.Context, page *Page) ([]byte, error) {
	if len(page.Body) > maximumStructuredBytes {
		return nil, errExtractionLimited
	}

	contentType := page.declaredContentType
	if contentType == "" {
		contentType = page.ContentType
	}

	_, name, certain := charset.DetermineEncoding(page.Body, contentType)
	// UTF-8 text can follow an ASCII-only encoding-sniffing window.
	if name == "utf-8" || !certain && name == "windows-1252" && utf8.Valid(page.Body) {
		return page.Body, nil
	}

	reader, err := charset.NewReader(bytes.NewReader(page.Body), contentType)
	if err != nil {
		return nil, fmt.Errorf("read HTML character encoding: %w", err)
	}

	body, err := io.ReadAll(io.LimitReader(contextio.Reader(ctx, reader), maximumStructuredBytes+1))
	if err != nil {
		return nil, fmt.Errorf("decode HTML characters: %w", err)
	}

	if len(body) > maximumStructuredBytes {
		return nil, errExtractionLimited
	}

	return body, nil
}

func parseHTML(ctx context.Context, body []byte, options ...boundedhtml.ParseOption) (*html.Node, error) {
	if len(body) > maximumStructuredBytes {
		return nil, errExtractionLimited
	}

	return boundedhtml.Parse(ctx, body, boundedhtml.Limits{Nodes: maximumDOMNodes, Work: maximumExtractionWork, TokenBytes: maximumHTMLTokenBytes, AttributeBytes: 64 << 10}, options...)
}

type subtreeSize struct {
	nodes, text int
	excluded    bool
}

// Record subtree costs once so repeated field scans charge before reading or allocating.
func (d *domBuilder) indexDOM(node *html.Node, depth int) error {
	if d.subtrees == nil {
		d.subtrees = make(map[*html.Node]subtreeSize)
	}

	if depth > maximumDOMNesting || len(d.subtrees)+depth > maximumDOMNodes {
		return errExtractionLimited
	}

	if err := d.budget.spend(1); err != nil {
		return err
	}

	size := subtreeSize{nodes: 1, excluded: semanticExcluded(node) || hasClass(node, "hide")}
	if node.Type == html.TextNode {
		size.text = len(node.Data)
	}

	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := d.indexDOM(child, depth+1); err != nil {
			return err
		}

		childSize := d.subtrees[child]
		size.nodes += childSize.nodes
		size.text += childSize.text
	}

	d.subtrees[node] = size

	return nil
}

func (d *DOMIndex) canRead(root *html.Node) bool {
	size := d.subtrees[root]
	return d.budget.spend(size.nodes+size.text) == nil
}

func (d *DOMIndex) text(root *html.Node) string {
	if !d.canRead(root) {
		return ""
	}

	return textContent(root)
}

func (d *DOMIndex) descendants(root *html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		for n := range root.Descendants() {
			if d.budget.spend(1) != nil || !yield(n) {
				return
			}
		}
	}
}

func (d *DOMIndex) tags(root *html.Node, tag string) []*html.Node {
	if d.budget.spend(d.subtrees[root].nodes) != nil {
		return nil
	}

	return elementsByTag(root, tag)
}

func (d *DOMIndex) classes(root *html.Node, class string) []*html.Node {
	if class == "" || d.budget.spend(d.subtrees[root].nodes) != nil {
		return nil
	}

	return elementsWithClass(root, class)
}
