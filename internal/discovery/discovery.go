// Package discovery holds the guide this build ships with and the paths where
// an instance publishes it and its API description.
package discovery

import (
	"context"
	_ "embed"
	"strings"

	"github.com/savorum/savorum/internal/buildinfo"
	"github.com/savorum/savorum/internal/contextkey"
)

var originKey contextkey.Key[string]

// Origin returns the public origin the discovery handler resolved for this request.
func Origin(ctx context.Context) string {
	origin, _ := originKey.Get(ctx)
	return origin
}

// WithOrigin records the public origin resolved for this request.
func WithOrigin(ctx context.Context, origin string) context.Context {
	return originKey.With(ctx, origin)
}

// Paths of the discovery documents.
const (
	GuidePath         = "/llms.txt"
	AgentsPath        = "/AGENTS.md"
	SpecPath          = "/openapi.json"
	CatalogPath       = "/.well-known/api-catalog"
	MCPServerCardPath = "/.well-known/mcp/server-card.json"
	TokensPath        = "/account/tokens"
)

//go:embed guide.md
var guide string

// Links is the Link header value that points at the API description, the
// guide, and the API catalog.
func Links(origin string) string {
	return strings.Join([]string{
		"<" + origin + SpecPath + `>; rel="service-desc"; type="application/openapi+json"`,
		"<" + origin + GuidePath + `>; rel="service-doc"; type="text/markdown"`,
		"<" + origin + CatalogPath + `>; rel="api-catalog"`,
	}, ", ")
}

// Guide returns the guide written for one origin.
func Guide(origin string) string {
	return strings.NewReplacer("{{origin}}", origin, "{{version}}", buildinfo.CurrentVersion()).Replace(guide)
}

// AssistantGuide returns the guide for a connected MCP client, without the
// connection setup that ConnectionGuide returns.
func AssistantGuide(origin string) string {
	text := Guide(origin)
	start, end := connectionSection(text)

	return text[:start] + text[end:]
}

// ConnectionGuide returns the guide's connection setup for one origin.
func ConnectionGuide(origin string) string {
	text := Guide(origin)
	start, end := connectionSection(text)

	return text[start:end]
}

// connectionSection spans the connection setup heading up to the next heading.
func connectionSection(text string) (int, int) {
	start := strings.Index(text, "\n## Connecting without a key\n") + 1

	return start, start + 2 + strings.Index(text[start+1:], "\n## ")
}
