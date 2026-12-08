package accounthttp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

type provisioningRepository interface {
	CreateInvitation(context.Context, string, access.Role, string, int) (identity.Invitation, string, error)
	Invitations(context.Context, string) ([]identity.Invitation, error)
	RevokeInvitation(context.Context, string) error
	AcceptInvitation(context.Context, string) error
	RegisterInvitedLocalUser(context.Context, string, string, string, string) (identity.Principal, error)
	SignInMethods(context.Context, string) ([]identity.SignInMethod, error)
	UnlinkIdentity(context.Context, string, string, string, bool) error
	ProviderDependentUsers(context.Context, string) ([]identity.User, error)
	GroupMappings(context.Context) ([]identity.GroupMapping, error)
	SetGroupMapping(context.Context, identity.GroupMapping) (identity.GroupMapping, error)
	DeleteGroupMapping(context.Context, string) error
}

func provisioned(h *Handler) bool { return h.provisioner != nil }

func (h *Handler) listInvitations(w http.ResponseWriter, r *http.Request) {
	items, err := h.provisioner.Invitations(r.Context(), r.PathValue("id"))
	if err != nil {
		operationError(w, err)
		return
	}

	response := invitationListResponse{Invitations: make([]invitation, 0, len(items))}
	for _, item := range items {
		response.Invitations = append(response.Invitations, invitationResponse(item))
	}

	respond(w, response)
}

func (h *Handler) createInvitation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role access.Role `json:"role"`
		Hint string      `json:"hint"`
		Days int         `json:"days"`
	}
	if !decode(w, r, &body) {
		return
	}

	v, token, err := h.provisioner.CreateInvitation(r.Context(), r.PathValue("id"), body.Role, body.Hint, body.Days)
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, invitationCreateResponse{Invitation: invitationResponse(v), Token: token, URL: h.invitationURL(r.Context(), token)})
}

func (h *Handler) revokeInvitation(w http.ResponseWriter, r *http.Request) {
	if err := h.provisioner.RevokeInvitation(r.Context(), r.PathValue("id")); err != nil {
		operationError(w, err)
		return
	}

	respond(w, revokedResponse{Revoked: true})
}

func (h *Handler) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) {
		return
	}

	if err := h.provisioner.AcceptInvitation(r.Context(), body.Token); err != nil {
		invitationOperationError(w, err)
		return
	}

	respond(w, acceptedResponse{Accepted: true})
}

func (h *Handler) signInMethods(w http.ResponseWriter, r *http.Request) {
	p, _ := identity.FromContext(r.Context())

	items, err := h.provisioner.SignInMethods(r.Context(), p.UserID)
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, signInMethodsResponse{Methods: items})
}

func (h *Handler) unlinkSignInMethod(w http.ResponseWriter, r *http.Request) {
	p, _ := identity.FromContext(r.Context())
	if err := h.provisioner.UnlinkIdentity(r.Context(), p.UserID, p.UserID, r.PathValue("id"), false); err != nil {
		operationError(w, err)
		return
	}

	respond(w, removedResponse{Removed: true})
}

func (h *Handler) userSignInMethods(w http.ResponseWriter, r *http.Request) {
	p, ok := identity.FromContext(r.Context())
	if !ok {
		problem(w, 403, problemAccessDenied)
		return
	}

	u, err := h.store.User(r.Context(), p.UserID)
	if err != nil || u.Status != "active" || !u.InstanceAdmin {
		problem(w, 403, problemAccessDenied)
		return
	}

	items, err := h.provisioner.SignInMethods(r.Context(), r.PathValue("id"))
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, signInMethodsResponse{Methods: items})
}

func (h *Handler) forceUnlinkSignInMethod(w http.ResponseWriter, r *http.Request) {
	p, _ := identity.FromContext(r.Context())
	if err := h.provisioner.UnlinkIdentity(r.Context(), p.UserID, r.PathValue("id"), r.PathValue("method"), true); err != nil {
		operationError(w, err)
		return
	}

	respond(w, removedResponse{Removed: true})
}

func (h *Handler) providerDependencies(w http.ResponseWriter, r *http.Request) {
	items, err := h.provisioner.ProviderDependentUsers(r.Context(), r.PathValue("id"))
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, providerDependenciesResponse{Users: items})
}

func (h *Handler) groupMappings(w http.ResponseWriter, r *http.Request) {
	items, err := h.provisioner.GroupMappings(r.Context())
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, groupMappingsResponse{Mappings: items})
}

func (h *Handler) setGroupMapping(w http.ResponseWriter, r *http.Request) {
	var body identity.GroupMapping
	if !decode(w, r, &body) {
		return
	}

	v, err := h.provisioner.SetGroupMapping(r.Context(), body)
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, v)
}

func (h *Handler) removeGroupMapping(w http.ResponseWriter, r *http.Request) {
	if err := h.provisioner.DeleteGroupMapping(r.Context(), r.PathValue("id")); err != nil {
		operationError(w, err)
		return
	}

	respond(w, removedResponse{Removed: true})
}

func (h *Handler) registerInvitedAccount(w http.ResponseWriter, r *http.Request) {
	expected := "http://" + r.Host
	if r.TLS != nil {
		expected = "https://" + r.Host
	}

	if h.options.PublicURL != nil {
		value, err := h.authenticationOrigin(r.Context())
		if err != nil {
			problem(w, 503, problemPublicURLUnavailable)
			return
		}

		u, err := url.Parse(value)
		if err != nil || u.Host == "" {
			problem(w, 503, problemPublicURLUnavailable)
			return
		}

		expected = u.Scheme + "://" + u.Host
	}

	if r.Header.Get("Origin") != expected {
		problem(w, 403, problemInvalidOrigin)
		return
	}

	if !h.options.Enabled {
		problem(w, 409, problemLocalModeEnabled)
		return
	}

	repo, ok := h.store.(provisioningRepository)
	if !ok {
		problem(w, 404, problemNotFound)
		return
	}

	var body struct {
		Token    string `json:"token"`
		Login    string `json:"login"`
		Display  string `json:"display_name"`
		Password string `json:"password"`
	}
	if !decode(w, r, &body) {
		return
	}

	body.Login = strings.TrimSpace(body.Login)
	if body.Display == "" {
		body.Display = body.Login
	}

	_, displayError := identity.NormalizeDisplayName(body.Display)
	if len(body.Password) < 12 || len(body.Password) > 1024 || len(body.Login) == 0 || len(body.Login) > 128 || strings.ContainsAny(body.Login, " \t\r\n") || displayError != nil {
		problem(w, 400, problemInvitedAccountInvalid)
		return
	}

	p, err := repo.RegisterInvitedLocalUser(r.Context(), body.Token, body.Login, body.Display, body.Password)
	if err != nil {
		if errors.Is(err, identity.ErrConflict) {
			problem(w, 409, problemInvitedAccountNameTaken)
		} else {
			invitationOperationError(w, err)
		}

		return
	}

	creds, err := h.store.CreateSession(r.Context(), p.UserID, "local", h.options.IdleLifetime, h.options.AbsoluteLifetime)
	if err != nil {
		problem(w, 500, problemSessionUnavailable)
		return
	}

	h.cookie(w, r, sessionCookie, creds.Token, int(time.Until(creds.AbsoluteExpires).Seconds()))
	respond(w, loginResponse{User: p.AccountUser(), CSRFToken: creds.CSRF})
}

func (h *Handler) previewInvitation(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.store.(interface {
		PreviewInvitation(context.Context, string) (identity.InvitationPreview, error)
	})
	if !ok {
		problem(w, 404, problemNotFound)
		return
	}

	var body invitationAcceptRequest
	if !decode(w, r, &body) {
		return
	}

	if len(body.Token) < 16 || len(body.Token) > 256 {
		problem(w, 404, problemInvitationUnavailable)
		return
	}

	preview, err := repo.PreviewInvitation(r.Context(), body.Token)
	if err != nil {
		invitationOperationError(w, err)
		return
	}

	respond(w, preview)
}

func invitationOperationError(w http.ResponseWriter, err error) {
	if errors.Is(err, identity.ErrCredentials) {
		problem(w, 404, problemInvitationUnavailable)
		return
	}

	operationError(w, err)
}

// invitationURL is the link to share, built from the public URL when one is configured.
func (h *Handler) invitationURL(ctx context.Context, token string) string {
	origin, err := h.authenticationOrigin(ctx)
	if err != nil || origin == "" {
		return ""
	}

	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}

	return u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path, "/") + "/join#" + url.PathEscape(token)
}
