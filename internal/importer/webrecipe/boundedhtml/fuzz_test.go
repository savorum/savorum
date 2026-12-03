package boundedhtml

import (
	"context"
	"errors"
	"testing"
)

// FuzzParse checks that arbitrary markup either builds a tree inside the
// limits or stops with a budget error, and that a budget large enough for a
// tight parse is large enough for a generous one.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		`<!doctype html><title>Soup</title><p>Stir<script>var a = "</p>"</script>`,
		`<table><tr><td><table><tr><td>` + "\x00" + `</td></tr></table>`,
		`<svg><foreignObject><math><mi><p>x</svg>`,
		`<a b=1 b=2 c d='e'><template><template><select><option>`,
		`<textarea><plaintext></textarea></plaintext>`,
		`<b><i><u><s><b><i><u><s></b></i></u></s>`,
	} {
		f.Add([]byte(seed))
	}

	tight := Limits{Nodes: 64, Work: 1 << 14, TokenBytes: 1 << 10, AttributeBytes: 256}
	generous := Limits{Nodes: 1 << 16, Work: 1 << 24, TokenBytes: 1 << 18, AttributeBytes: 1 << 16}

	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 64<<10 {
			return
		}

		root, err := Parse(context.Background(), body, tight)
		if err != nil {
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("tight parse failed with a non-budget error: %v", err)
			}
		} else {
			nodes := 0
			for range root.Descendants() {
				nodes++
			}

			if nodes >= tight.Nodes {
				t.Fatalf("tree has %d nodes beneath its root, limit %d", nodes, tight.Nodes)
			}
		}

		if _, generousErr := Parse(context.Background(), body, generous); generousErr != nil && err == nil {
			t.Fatalf("a generous budget refused what a tight one accepted: %v", generousErr)
		}
	})
}
