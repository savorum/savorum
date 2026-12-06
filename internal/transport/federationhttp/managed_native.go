package federationhttp

import (
	"net/http"

	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/httpsecurity"
)

// managedNativeSession redeems a tenant-scoped grant through the ordinary session boundary.
func (h *Handler) managedNativeSession(w http.ResponseWriter, r *http.Request) {
	p, ok := h.providers[r.PathValue("provider")]
	if !ok || p.Kind != "managed" {
		httpsecurity.WriteProblem(w, http.StatusNotFound, "not_found", "not_found")
		return
	}

	if !h.allowClientRequest(w, r, "federation-managed-native") {
		return
	}

	var in struct {
		Grant    string `json:"grant"`
		Verifier string `json:"code_verifier"`
	}
	if !decodeStrict(w, r, federation.ManagedMaxGrant+1024, &in) {
		httpsecurity.WriteProblem(w, http.StatusBadRequest, "invalid_request", "invalid_request")
		return
	}

	grant, err := h.redeemManagedGrant(r.Context(), p, in.Grant, in.Verifier)
	if err != nil {
		h.fail(w, r)
		return
	}

	user, err := h.store.ResolveManagedIdentity(r.Context(), p.ID, grant.Subject, grant.LocalUserID, grant.LibraryID)
	if err != nil && grant.AllowLibraryFallback {
		user, err = h.store.ResolveManagedIdentity(r.Context(), p.ID, grant.Subject, grant.LocalUserID, "")
	}

	if err != nil {
		h.fail(w, r)
		return
	}

	if c, err := h.options.Cookies.Read(r, httpsecurity.SessionCookie); err == nil {
		old, session, err := h.store.ResolveSession(r.Context(), c.Value)
		if err == nil {
			if err := h.store.RevokeSession(r.Context(), old.UserID, session.ID); err != nil {
				h.fail(w, r)
				return
			}
		}
	}

	h.startSession(w, r, p.ID, user, false, false)
}
