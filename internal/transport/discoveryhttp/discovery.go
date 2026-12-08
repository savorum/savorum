// Package discoveryhttp serves the guide, the API catalog and the
// request-specific OpenAPI document, so a client that knows only an instance
// URL can find them.
package discoveryhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/buildinfo"
	"github.com/savorum/savorum/internal/contextkey"
	"github.com/savorum/savorum/internal/discovery"
	"github.com/savorum/savorum/internal/httpsecurity"
)

// specPlaceholder stands in for the request origin in the cached spec.
const specPlaceholder = "https://origin.savorum.invalid"

var originKey contextkey.Key[string]

// Origin returns the public origin the discovery handler resolved for this request.
func Origin(ctx context.Context) string {
	origin, _ := originKey.Get(ctx)
	return origin
}

// Options configures the discovery handler.
type Options struct {
	// PublicURL returns the configured public URL, or an empty string.
	PublicURL func(context.Context) string
	// Spec returns the finished OpenAPI document. It is read on first use.
	Spec func() *huma.OpenAPI
}

// Handler serves the guide, the API catalog, and the request-specific OpenAPI
// document, and adds discovery links to every response from next.
func Handler(next http.Handler, options Options) http.Handler {
	spec := sync.OnceValue(func() []byte {
		if options.Spec == nil {
			return nil
		}

		document := *options.Spec()
		document.Servers = []*huma.Server{{URL: specPlaceholder, Description: "This instance."}}
		document.ExternalDocs = &huma.ExternalDocs{Description: "Guide for agents and integrations", URL: specPlaceholder + discovery.GuidePath}

		encoded, err := json.Marshal(&document)
		if err != nil {
			return nil
		}

		return encoded
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		configured := ""
		if options.PublicURL != nil {
			configured = options.PublicURL(r.Context())
		}

		origin := httpsecurity.PublicOrigin(r, configured)
		r = r.WithContext(originKey.With(r.Context(), origin))
		w.Header().Set("Link", discovery.Links(origin))

		read := r.Method == http.MethodGet || r.Method == http.MethodHead

		switch {
		case read && (r.URL.Path == discovery.GuidePath || r.URL.Path == discovery.AgentsPath):
			serveGuide(w, r, origin)
		case read && r.URL.Path == discovery.CatalogPath:
			serveCatalog(w, r, origin)
		case read && r.URL.Path == discovery.MCPServerCardPath:
			serveMCPServerCard(w, r, origin)
		case read && r.URL.Path == discovery.SpecPath && spec() != nil:
			w.Header().Set("Content-Type", "application/openapi+json")
			w.Header().Set("Cache-Control", "no-cache")

			if r.Method == http.MethodGet {
				_, _ = w.Write(bytes.ReplaceAll(spec(), []byte(specPlaceholder), jsonString(origin))) //nolint:gosec // JSON with a JSON-escaped origin, not HTML
			}
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func serveGuide(w http.ResponseWriter, r *http.Request, origin string) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")

	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(discovery.Guide(origin))) //nolint:gosec // text/markdown with nosniff, not HTML
	}
}

type catalogLink struct {
	Href string `json:"href"`
	Type string `json:"type,omitempty"`
}

//nolint:tagliatelle // RFC 9727 link relation names
type catalogEntry struct {
	Anchor      string        `json:"anchor"`
	ServiceDesc []catalogLink `json:"service-desc"`
	ServiceDoc  []catalogLink `json:"service-doc"`
	ServiceMeta []catalogLink `json:"service-meta"`
	Status      []catalogLink `json:"status"`
}

// serveCatalog writes an RFC 9727 API catalog.
func serveCatalog(w http.ResponseWriter, r *http.Request, origin string) {
	catalog := struct {
		Linkset []catalogEntry `json:"linkset"`
	}{[]catalogEntry{{
		Anchor:      origin + "/api/v1",
		ServiceDesc: []catalogLink{{Href: origin + discovery.SpecPath, Type: "application/openapi+json"}},
		ServiceDoc:  []catalogLink{{Href: origin + discovery.GuidePath, Type: "text/markdown"}},
		ServiceMeta: []catalogLink{{Href: origin + "/api/v1/capabilities", Type: "application/json"}},
		Status:      []catalogLink{{Href: origin + "/api/v1/health", Type: "application/json"}},
	}}}

	w.Header().Set("Content-Type", `application/linkset+json; profile="https://www.rfc-editor.org/info/rfc9727"`)
	w.Header().Set("Cache-Control", "no-cache")

	if r.Method == http.MethodGet {
		if err := json.NewEncoder(w).Encode(catalog); err != nil {
			return
		}
	}
}

type mcpServerCard struct {
	Schema      string `json:"$schema"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Version     string `json:"version"`
	WebsiteURL  string `json:"websiteUrl"` //nolint:tagliatelle // MCP server.json camelCase schema field
	Description string `json:"description"`
	Remotes     []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"remotes"`
	Documentation string `json:"documentation"`
	OpenAPI       string `json:"openapi"`
	OAuthResource string `json:"oauth_protected_resource"`
}

func serveMCPServerCard(w http.ResponseWriter, r *http.Request, origin string) {
	card := mcpServerCard{
		Schema:      "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
		Name:        "io.github.savorum/savorum",
		Title:       "Savorum",
		Description: "Recipe library with structured ingredients, meal planning, shopping lists, and SREF exchange.",
		Version:     buildinfo.CurrentVersion(),
		WebsiteURL:  "https://savorum.app",
		Remotes: []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		}{{Type: "streamable-http", URL: origin + "/mcp"}},
		Documentation: origin + discovery.GuidePath,
		OpenAPI:       origin + discovery.SpecPath,
		OAuthResource: origin + "/.well-known/oauth-protected-resource/mcp",
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")

	if r.Method == http.MethodGet {
		if err := json.NewEncoder(w).Encode(card); err != nil {
			return
		}
	}
}

// jsonString is value encoded as the inside of a JSON string.
func jsonString(value string) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}

	return encoded[1 : len(encoded)-1]
}
