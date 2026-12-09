package webrecipe

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"golang.org/x/net/html"
)

func (d *domBuilder) structuredHTML(body []byte) (bool, error) {
	tokens := html.NewTokenizer(bytes.NewReader(body))
	tokens.SetMaxBuf(maximumHTMLStartTagBytes)

	linkedData := false

	for {
		kind := tokens.Next()
		if len(tokens.Raw()) > maximumHTMLTokenBytes && kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			return false, errExtractionLimited
		}

		if err := d.budget.spend(1 + 2*len(tokens.Raw())); err != nil {
			return false, err
		}

		switch kind {
		case html.ErrorToken:
			if !errors.Is(tokens.Err(), io.EOF) {
				return false, fmt.Errorf("tokenize structured HTML: %w", tokens.Err())
			}

			d.index()

			if len(structuredCandidates(d.blocks)) == 0 {
				return false, nil
			}

			d.warn("structured-data-only", "This page's layout exceeds an import limit. Review the recipe read from its structured data before saving.")

			return true, nil
		case html.StartTagToken:
			linkedData = linkedDataTag(tokens)
		case html.TextToken:
			if !linkedData {
				continue
			}

			linkedData = false

			if err := d.readStructuredBlock(string(tokens.Text())); err != nil {
				return false, err
			}

		case html.EndTagToken, html.SelfClosingTagToken, html.CommentToken, html.DoctypeToken:
			linkedData = false
		}
	}
}

func linkedDataTag(tokens *html.Tokenizer) bool {
	name, more := tokens.TagName()
	if string(name) != "script" {
		return false
	}

	for more {
		key, value, next := tokens.TagAttr()
		if string(key) == "type" {
			return linkedDataType(string(value))
		}

		more = next
	}

	return false
}
