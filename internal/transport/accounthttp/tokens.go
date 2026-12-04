package accounthttp

import (
	"context"
	"net/http"

	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/routecatalog"
)

type tokenRepository interface {
	CreatePersonalToken(context.Context, identity.TokenRequest, identity.TokenPolicy) (identity.TokenGrant, error)
	PersonalTokens(context.Context) ([]identity.PersonalToken, error)
	RevokePersonalToken(context.Context, string) error
	ResolvePersonalToken(context.Context, string) (identity.Principal, identity.PersonalToken, error)
}

func (h *Handler) tokenList(w http.ResponseWriter, r *http.Request) {
	store, ok := h.store.(tokenRepository)
	if !ok || !h.options.Enabled {
		problem(w, 409, problemTokensUnavailable)
		return
	}

	tokens, err := store.PersonalTokens(r.Context())
	if err != nil {
		operationError(w, err)
		return
	}

	policy := h.options.TokenPolicy
	if policy.DefaultDays == 0 {
		policy.DefaultDays = 90
	}

	if policy.MaximumDays == 0 {
		policy.MaximumDays = 365
	}

	response := tokenListResponse{Tokens: make([]PersonalToken, 0, len(tokens)), Policy: policy}
	for _, token := range tokens {
		response.Tokens = append(response.Tokens, personalTokenResponse(token))
	}

	respond(w, response)
}

func (h *Handler) tokenCreate(w http.ResponseWriter, r *http.Request) {
	store, ok := h.store.(tokenRepository)
	if !ok || !h.options.Enabled {
		problem(w, 409, problemTokensUnavailable)
		return
	}

	if !recentAuthentication(w, r) {
		return
	}

	var in identity.TokenRequest
	if !decode(w, r, &in) {
		return
	}

	grant, err := store.CreatePersonalToken(r.Context(), in, h.options.TokenPolicy)
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, tokenGrant{PersonalToken: personalTokenResponse(grant.PersonalToken), Secret: grant.Secret})
}

func (h *Handler) tokenRevoke(w http.ResponseWriter, r *http.Request) {
	store, ok := h.store.(tokenRepository)
	if !ok || !h.options.Enabled {
		problem(w, 409, problemTokensUnavailable)
		return
	}

	finish(w, store.RevokePersonalToken(r.Context(), r.PathValue("id")))
}

// tokenScope is the scope a personal API token needs for r. Account and
// administration routes declare none, so an administrator's token gains no
// account or administration authority.
func (h *Handler) tokenScope(r *http.Request) routecatalog.TokenScope {
	route, found := h.matchRoute(r)
	if !found {
		return ""
	}

	return route.Scope
}

func (h *Handler) tokenAllows(r *http.Request, t identity.PersonalToken) bool {
	return h.tokenScope(r).Admits(t.Scopes)
}
