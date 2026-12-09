package accounthttp

import (
	"net/http"
	"net/url"
	"time"

	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/transport/discoveryhttp"
)

func (h *Handler) connectionList(w http.ResponseWriter, r *http.Request) {
	if !h.options.Enabled {
		problem(w, 409, problemTokensUnavailable)
		return
	}

	rows, err := h.store.AssistantConnections(r.Context())
	if err != nil {
		operationError(w, err)
		return
	}

	response := assistantConnectionsResponse{Connections: make([]connection, 0, len(rows))}
	for _, row := range rows {
		response.Connections = append(response.Connections, connection{PersonalToken: personalTokenResponse(row.PersonalToken), ClientID: row.ClientID})
	}

	respond(w, response)
}

func (h *Handler) authorizationDetails(w http.ResponseWriter, r *http.Request) {
	if !h.options.Enabled {
		problem(w, 409, problemTokensUnavailable)
		return
	}

	in, err := h.store.AssistantRequest(r.Context(), r.URL.Query().Get("code"))
	if err != nil || in.Status != "pending" {
		problem(w, 404, problemInvalidCredentials)
		return
	}

	days := h.options.TokenPolicy.ConnectionDays()

	clientOrigin := ""
	if u, err := url.Parse(in.RedirectURI); err == nil && u.Host != "" {
		clientOrigin = u.Scheme + "://" + u.Host
	}

	respond(w, assistantApprovalDetails{ReauthRequired: !identity.RecentlyAuthenticated(getBrowser(r).session, time.Now()), ClientOrigin: clientOrigin, ClientName: in.Name, Scope: in.Scope, UserCode: in.UserCode, RememberDays: days, VerificationRequired: in.Kind == "device"})
}

func (h *Handler) authorizationApprove(w http.ResponseWriter, r *http.Request) {
	if !h.options.Enabled {
		problem(w, 409, problemTokensUnavailable)
		return
	}

	if !recentAuthentication(w, r) {
		return
	}

	var in assistantApprovalRequest
	if !decode(w, r, &in) {
		return
	}

	if !in.Deny && in.Access != "read" && in.Access != "write" {
		problem(w, 400, problemInvalidRequest)
		return
	}

	approval, code, err := h.store.ApproveAssistantRequest(r.Context(), in.Code, in.LibraryID, in.Access == "write", in.Remember, in.Deny, h.options.TokenPolicy)
	if err != nil {
		operationError(w, err)
		return
	}

	redirect := ""

	if approval.Kind == "code" {
		u, err := url.Parse(approval.RedirectURI)
		if err != nil {
			problem(w, 500, problemAccountUnavailable)
			return
		}

		query := u.Query()
		query.Set("state", approval.State)
		query.Set("iss", discoveryhttp.Origin(r.Context()))

		if in.Deny {
			query.Set("error", "access_denied")
		} else {
			query.Set("code", code)
		}

		u.RawQuery = query.Encode()
		redirect = u.String()
	}

	respond(w, assistantApprovalResponse{RedirectURI: redirect})
}
