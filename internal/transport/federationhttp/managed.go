package federationhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/identity"
)

// redeemManagedGrant verifies a grant, records its one use, then checks the
// verifier. A wrong verifier still uses the grant.
func (h *Handler) redeemManagedGrant(ctx context.Context, p federation.Provider, raw, verifier string) (federation.ManagedGrant, error) {
	grant, err := federation.VerifyManagedGrant(raw, p, h.managedKeys[p.ID], h.publicOrigin(ctx), time.Now())
	if err != nil {
		return grant, err
	}

	if err = h.store.ClaimFederationAssertion(ctx, p.ID, grant.ID, grant.Expiry.Time().Add(federation.ManagedLeeway)); err != nil {
		return grant, identity.ErrCredentials
	}

	if !verifierMatches(verifier, grant.CodeChallenge) {
		return grant, identity.ErrCredentials
	}

	return grant, nil
}

func (h *Handler) publicOrigin(ctx context.Context) string {
	u, err := url.Parse(h.authenticationOrigin(ctx))
	if err != nil {
		return ""
	}

	return u.Scheme + "://" + u.Host
}

// managedAuthorization stores a transaction holding the PKCE verifier and
// returns the hosting service's authorize URL for this instance.
func (h *Handler) managedAuthorization(w http.ResponseWriter, r *http.Request, p federation.Provider, t transaction) (string, error) {
	t.Verifier = oauth2.GenerateVerifier()

	state, err := h.saveTransaction(w, r, p, t)
	if err != nil {
		return "", err
	}

	location, err := url.Parse(p.Managed.AuthorizeURL)
	if err != nil {
		return "", fmt.Errorf("parse authorize URL: %w", err)
	}

	location.RawQuery = url.Values{
		"audience": {p.Managed.Audience}, "redirect_uri": {h.endpoint(r.Context(), p, "callback")}, "state": {state},
		"code_challenge": {oauth2.S256ChallengeFromVerifier(t.Verifier)}, "code_challenge_method": {"S256"},
	}.Encode()

	return location.String(), nil
}

func (h *Handler) managedBegin(w http.ResponseWriter, r *http.Request, p federation.Provider, t transaction) {
	location, err := h.managedAuthorization(w, r, p, t)
	if err != nil {
		h.fail(w, r)
		return
	}

	writeJSON(w, authorizationResponse{AuthorizationURL: location})
}

// managedStart is the address a hosting service's management page opens. A
// browser confirms the Cloud account before replacing its tenant session.
func (h *Handler) managedStart(w http.ResponseWriter, r *http.Request) {
	p, ok := h.providers[r.PathValue("provider")]
	if !ok || p.Kind != "managed" {
		httpsecurity.WriteProblem(w, http.StatusNotFound, "not-found", "not-found")
		return
	}

	if err := h.store.CredentialRateLimit(r.Context(), "federation-client:"+p.ID, httpsecurity.CredentialClientKey(r), 30); err != nil {
		httpsecurity.WriteProblem(w, http.StatusTooManyRequests, "rate-limited", "rate-limited")
		return
	}

	location, err := h.managedAuthorization(w, r, p, transaction{})
	if err != nil {
		h.fail(w, r)
		return
	}

	//nolint:gosec // The location is the configured hosting service's authorize URL.
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.providers[r.PathValue("provider")]; ok && p.Kind == "managed" {
		h.managedCallback(w, r, p)
		return
	}

	h.oidcCallback(w, r)
}

func (h *Handler) managedCallback(w http.ResponseWriter, r *http.Request, p federation.Provider) {
	q := r.URL.Query()

	t, err := h.consume(w, r, p, singleQuery(q, "state"))
	if err != nil {
		h.fail(w, r)
		return
	}

	code := singleQuery(q, "code")
	if code == "" {
		reason := "authentication_failed"
		if q.Get("error") == "access_denied" {
			reason = "access_denied"
		}

		h.failAfter(w, r, t, reason)

		return
	}

	raw, err := h.exchangeManagedCode(r.Context(), p, code, t.Verifier)
	if err != nil {
		h.failAfter(w, r, t, "authentication_failed")
		return
	}

	grant, err := h.redeemManagedGrant(r.Context(), p, raw, t.Verifier)
	if err != nil {
		h.failAfter(w, r, t, "authentication_failed")
		return
	}

	user, err := h.store.ResolveManagedIdentity(r.Context(), p.ID, grant.Subject, grant.LocalUserID, grant.LibraryID)
	if err != nil && grant.AllowLibraryFallback {
		user, err = h.store.ResolveManagedIdentity(r.Context(), p.ID, grant.Subject, grant.LocalUserID, "")
	}

	if err != nil {
		h.failAfter(w, r, t, "authentication_failed")
		return
	}

	if t.NativeRedirect != "" {
		h.issueNativeCode(w, r, p, t, user.UserID, grant.Subject)
		return
	}

	if c, e := h.options.Cookies.Read(r, httpsecurity.SessionCookie); e == nil {
		old, session, e := h.store.ResolveSession(r.Context(), c.Value)
		if e == nil {
			if e = h.store.RevokeSession(r.Context(), old.UserID, session.ID); e != nil {
				h.fail(w, r)
				return
			}
		}
	}

	h.startSession(w, r, p.ID, user, false, true)
}

func (h *Handler) exchangeManagedCode(ctx context.Context, p federation.Provider, code, verifier string) (string, error) {
	payload, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "audience": p.Managed.Audience, "redirect_uri": h.endpoint(ctx, p, "callback")})
	if err != nil {
		return "", fmt.Errorf("encode managed exchange: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Managed.TokenURL, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("managed exchange request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	response, err := client.Do(req)
	if err != nil {
		return "", identity.ErrCredentials
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", identity.ErrCredentials
	}

	var result struct {
		Grant string `json:"grant"`
	}

	decoder := json.NewDecoder(io.LimitReader(response.Body, federation.ManagedMaxGrant+1024))
	if decoder.Decode(&result) != nil || result.Grant == "" {
		return "", identity.ErrCredentials
	}

	return result.Grant, nil
}
