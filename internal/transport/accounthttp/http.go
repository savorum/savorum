package accounthttp

import (
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/identity"
)

// Handler serves account and membership routes behind the request gate.
type Handler struct {
	store      AccountStore
	admin      AdminUserStore
	membership LibraryMembershipStore
	options    Options
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) {
	b := getBrowser(r)

	var user *identity.AccountUser

	libs := []access.Library{}
	csrf := ""

	if b.principal.UserID != "" {
		current := b.principal.AccountUser()
		user = &current

		var err error

		libs, err = h.membership.Libraries(r.Context())
		if err != nil {
			problem(w, 500, problemLibrariesUnavailable)
			return
		}

		if b.token != "" {
			csrf = identity.CSRFToken(b.token)
		}
	}

	respond(w, accountState{RecoveryAuthenticated: b.session.Provider == "recovery", PasskeysAvailable: h.passkeyAvailable(r.Context()), AuthEnabled: h.options.Enabled, User: user, CSRFToken: csrf, Libraries: libs, ActiveLibraryID: selectedLibrary(h.options.Cookies, r, libs)})
}

func (h *Handler) cookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	secure := r.TLS != nil

	origin := h.options.ConnectOrigin
	if h.options.ResolveConnectOrigin != nil {
		origin = h.options.ResolveConnectOrigin()
	}

	if origin != "" && "https://"+r.Host == origin {
		secure = true
	}

	if h.options.PublicURL != nil {
		if u, e := h.options.PublicURL(r.Context()); e == nil {
			secure = secure || strings.HasPrefix(u, "https://")
		}
	}

	h.options.Cookies.Set(w, name, value, maxAge, secure)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if !h.options.Enabled {
		problem(w, 409, problemLocalModeEnabled)
		return
	}

	var in loginRequest
	if !decode(w, r, &in) {
		return
	}

	client, _, _ := net.SplitHostPort(r.RemoteAddr)

	p, err := h.store.Authenticate(r.Context(), in.Login, in.Password, client)
	if err != nil {
		if errors.Is(err, identity.ErrPasswordBusy) {
			operationError(w, err)
			return
		}

		problem(w, 401, problemInvalidCredentials)

		return
	}

	old := getBrowser(r)
	if old.session.ID != "" {
		if err = h.store.RevokeSession(r.Context(), old.principal.UserID, old.session.ID); err != nil {
			problem(w, 500, problemSessionUnavailable)
			return
		}
	}

	creds, err := h.store.CreateSession(r.Context(), p.UserID, "local", h.options.IdleLifetime, h.options.AbsoluteLifetime)
	if err != nil {
		problem(w, 500, problemSessionUnavailable)
		return
	}

	h.cookie(w, r, sessionCookie, creds.Token, int(time.Until(creds.AbsoluteExpires).Seconds()))
	h.cookie(w, r, libraryCookie, "", -1)
	respond(w, loginResponse{User: p.AccountUser(), CSRFToken: creds.CSRF})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	b := getBrowser(r)
	if b.session.ID != "" {
		if err := h.store.RevokeSession(r.Context(), b.principal.UserID, b.session.ID); err != nil {
			problem(w, 500, problemSessionUnavailable)
			return
		}
	}

	h.cookie(w, r, sessionCookie, "", -1)
	h.cookie(w, r, libraryCookie, "", -1)
	respond(w, struct{}{})
}

func (h *Handler) selectLibrary(w http.ResponseWriter, r *http.Request) {
	var in selectLibraryRequest
	if !decode(w, r, &in) {
		return
	}

	if err := h.membership.AuthorizeLibrary(r.Context(), in.LibraryID, access.Viewer); err != nil {
		problem(w, 403, problemAccessDenied)
		return
	}

	h.cookie(w, r, libraryCookie, in.LibraryID, 180*24*3600)
	respond(w, struct{}{})
}

func (h *Handler) password(w http.ResponseWriter, r *http.Request) {
	var in passwordRequest
	if !decode(w, r, &in) {
		return
	}

	b := getBrowser(r)
	if err := h.store.ChangePassword(r.Context(), b.principal.UserID, in.CurrentPassword, in.NewPassword); err != nil {
		operationError(w, err)
		return
	}

	h.cookie(w, r, sessionCookie, "", -1)
	respond(w, struct{}{})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var in updateAccountRequest
	if !decode(w, r, &in) {
		return
	}

	b := getBrowser(r)

	if in.DisplayName.value != nil {
		name, err := identity.NormalizeDisplayName(*in.DisplayName.value)
		if err != nil {
			problem(w, 400, problemInvalidRequest)
			return
		}

		if err := h.store.RenameUser(r.Context(), b.principal.UserID, name); err != nil {
			operationError(w, err)
			return
		}

		b.principal.DisplayName = name
	}

	respond(w, b.principal.AccountUser())
}

func (h *Handler) deleteAccount(w http.ResponseWriter, r *http.Request) {
	var in deleteAccountRequest
	if !decode(w, r, &in) {
		return
	}

	b := getBrowser(r)

	if in.Confirmation != "DELETE" || !h.options.Enabled {
		problem(w, 400, problemDeletionConfirmationRequired)
		return
	}
	// Confirming the current password is fresh authentication for this action.
	if in.Password != "" {
		if err := h.store.VerifyCurrentPassword(r.Context(), b.principal.UserID, in.Password); err != nil {
			operationError(w, err)
			return
		}
	} else if !recentAuthentication(w, r) {
		return
	}

	if err := h.store.DeleteUser(r.Context(), b.principal.UserID, b.principal.UserID); err != nil {
		operationError(w, err)
		return
	}

	h.cookie(w, r, sessionCookie, "", -1)
	respond(w, struct{}{})
}

func (h *Handler) sessions(w http.ResponseWriter, r *http.Request) {
	b := getBrowser(r)

	ss, err := h.store.Sessions(r.Context(), b.principal.UserID)
	if err != nil {
		operationError(w, err)
		return
	}

	out := make([]accountSession, 0, len(ss))
	for _, s := range ss {
		out = append(out, accountSession{ID: s.ID, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeen, AuthMethod: s.Provider, BrowserHandoff: s.BrowserHandoff, Current: s.ID == b.session.ID})
	}

	respond(w, sessionsResponse{Sessions: out})
}

func (h *Handler) revokeOthers(w http.ResponseWriter, r *http.Request) {
	b := getBrowser(r)
	finish(w, h.store.RevokeOtherSessions(r.Context(), b.principal.UserID, b.session.ID))
}

func (h *Handler) revokeSession(w http.ResponseWriter, r *http.Request) {
	b := getBrowser(r)
	finish(w, h.store.RevokeSession(r.Context(), b.principal.UserID, r.PathValue("id")))
}

func admin(w http.ResponseWriter, r *http.Request) bool {
	if !getBrowser(r).principal.InstanceAdmin {
		problem(w, 403, problemAdministratorRequired)
		return false
	}

	return true
}

func (h *Handler) users(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}

	users, err := h.admin.Users(r.Context())
	if err != nil {
		operationError(w, err)
		return
	}

	response := usersResponse{Users: make([]managedUser, 0, len(users))}
	for _, u := range users {
		response.Users = append(response.Users, managedUser{
			ID: u.UserID, DisplayName: u.DisplayName,
			InstanceAdmin: u.InstanceAdmin, Disabled: u.Status != "active",
		})
	}

	respond(w, response)
}

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}

	var in createUserRequest
	if !decode(w, r, &in) {
		return
	}

	if in.LibraryID != "" {
		if !in.Role.Allows(access.Viewer) {
			problem(w, 400, problemInvalidRole)
			return
		}

		if err := h.membership.AuthorizeLibrary(r.Context(), in.LibraryID, access.Owner); err != nil {
			operationError(w, err)
			return
		}
	}

	p, err := h.admin.CreateLocalUser(r.Context(), getBrowser(r).principal.UserID, in.Login, in.DisplayName, in.Password)
	if err != nil {
		operationError(w, err)
		return
	}

	if in.LibraryID != "" {
		if err = h.membership.SetLibraryMember(r.Context(), in.LibraryID, p.UserID, in.Role, false); err != nil {
			operationError(w, err)
			return
		}
	}

	respond(w, p.AccountUser())
}

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}

	var in updateUserRequest
	if !decode(w, r, &in) {
		return
	}

	actor := getBrowser(r).principal.UserID

	id := r.PathValue("id")
	if in.Disabled != nil {
		if err := h.admin.DisableUser(r.Context(), actor, id, *in.Disabled); err != nil {
			operationError(w, err)
			return
		}
	}

	if in.Password != "" {
		if err := h.admin.ResetPassword(r.Context(), actor, id, in.Password); err != nil {
			operationError(w, err)
			return
		}
	}

	respond(w, struct{}{})
}

func (h *Handler) libraries(w http.ResponseWriter, r *http.Request) {
	libs, err := h.membership.Libraries(r.Context())
	if err != nil {
		operationError(w, err)
		return
	}

	if token := getBrowser(r).personalToken; token != nil && len(token.Libraries) > 0 {
		libs = slices.DeleteFunc(libs, func(l access.Library) bool { return !slices.Contains(token.Libraries, l.ID) })
	}

	respond(w, librariesResponse{Libraries: libs})
}

func (h *Handler) createLibrary(w http.ResponseWriter, r *http.Request) {
	var in createLibraryRequest
	if !decode(w, r, &in) {
		return
	}

	l, err := h.membership.CreateLibrary(r.Context(), in.Name)
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, l)
}

func (h *Handler) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	var in deleteLibraryRequest
	if !decode(w, r, &in) {
		return
	}

	finish(w, h.membership.DeleteLibrary(r.Context(), r.PathValue("id"), in.Confirmation))
}

func (h *Handler) members(w http.ResponseWriter, r *http.Request) {
	m, err := h.membership.LibraryMembers(r.Context(), r.PathValue("id"))
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, membersResponse{Members: m})
}

func (h *Handler) setMember(w http.ResponseWriter, r *http.Request) {
	var in setMemberRequest
	if !decode(w, r, &in) {
		return
	}

	finish(w, h.membership.SetLibraryMember(r.Context(), r.PathValue("id"), r.PathValue("user"), in.Role, false))
}

func (h *Handler) removeMember(w http.ResponseWriter, r *http.Request) {
	finish(w, h.membership.SetLibraryMember(r.Context(), r.PathValue("id"), r.PathValue("user"), "", false))
}

func (h *Handler) recoverLibrary(w http.ResponseWriter, r *http.Request) {
	var in recoverLibraryRequest
	if !decode(w, r, &in) {
		return
	}

	finish(w, h.membership.SetLibraryMember(r.Context(), r.PathValue("id"), in.UserID, access.Owner, true))
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		problem(w, 415, problemJSONRequired)
		return false
	}

	if !httpsecurity.DecodeJSON(w, r, 64*1024, out) {
		problem(w, 400, problemInvalidRequest)
		return false
	}

	return true
}

func respond(w http.ResponseWriter, v any) {
	_ = httpsecurity.WriteJSON(w, http.StatusOK, v)
}

func problem(w http.ResponseWriter, status int, kind problemKind) {
	code := kind.String()

	httpsecurity.WriteProblem(w, status, code, code)
}

func challenge(w http.ResponseWriter, kind problemKind, detail string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="Savorum"`)
	httpsecurity.WriteProblem(w, http.StatusUnauthorized, kind.String(), detail)
}

func operationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrPasswordBusy):
		w.Header().Set("Retry-After", "1")
		problem(w, http.StatusServiceUnavailable, problemAuthenticationRateLimited)
	case errors.Is(err, access.ErrForbidden):
		problem(w, 403, problemAccessDenied)
	case errors.Is(err, identity.ErrCredentials):
		problem(w, 401, problemInvalidCredentials)
	default:
		problem(w, 409, problemAccountConflict)
	}
}

func finish(w http.ResponseWriter, err error) {
	if err != nil {
		operationError(w, err)
		return
	}

	respond(w, struct{}{})
}
