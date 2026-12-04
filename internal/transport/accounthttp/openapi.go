package accounthttp

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

type tokenListResponse struct {
	Tokens []PersonalToken      `json:"tokens" nullable:"false"`
	Policy identity.TokenPolicy `json:"policy"`
}

type (
	assistantConnectionsResponse struct {
		Connections []connection `json:"connections" nullable:"false"`
	}
	assistantApprovalRequest struct {
		Code      string `json:"code"`
		LibraryID string `json:"library_id"`
		Access    string `json:"access" enum:"read,write"`
		Remember  bool   `json:"remember"`
		Deny      bool   `json:"deny"`
	}
)

type assistantApprovalDetails struct {
	ReauthRequired       bool   `json:"reauth_required"`
	ClientOrigin         string `json:"client_origin"`
	ClientName           string `json:"client_name"`
	Scope                string `json:"scope"`
	UserCode             string `json:"user_code"`
	RememberDays         int    `json:"remember_days"`
	VerificationRequired bool   `json:"verification_required"`
}
type assistantApprovalResponse struct {
	RedirectURI string `json:"redirect_uri"`
}

type auditResponse struct {
	Events []auditEvent `json:"events" nullable:"false"`
}

type accountUser struct {
	ID            string `json:"id"`
	DisplayName   string `json:"display_name"`
	InstanceAdmin bool   `json:"instance_admin"`
}
type accountState struct {
	PasskeysAvailable     bool             `json:"passkeys_available"`
	RecoveryAuthenticated bool             `json:"recovery_authenticated"`
	AuthEnabled           bool             `json:"auth_enabled"`
	User                  *accountUser     `json:"user"`
	CSRFToken             string           `json:"csrf_token"`
	Libraries             []access.Library `json:"libraries" nullable:"false"`
	ActiveLibraryID       string           `json:"active_library_id"`
}
type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password" writeOnly:"true"`
}
type loginResponse struct {
	User      accountUser `json:"user"`
	CSRFToken string      `json:"csrf_token"`
}
type (
	selectLibraryRequest struct {
		LibraryID string `json:"library_id"`
	}
	updateAccountRequest struct {
		DisplayName *string `json:"display_name,omitempty"`
	}
	passwordRequest struct {
		CurrentPassword string `json:"current_password" writeOnly:"true"`
		NewPassword     string `json:"new_password" writeOnly:"true"`
	}
)

type deleteAccountRequest struct {
	Password     string `json:"password,omitempty" writeOnly:"true"`
	Confirmation string `json:"confirmation" enum:"DELETE"`
}
type accountSession struct {
	BrowserHandoff bool      `json:"browser_handoff" doc:"True when a native app created the session by exchanging a browser sign-in."`
	ID             string    `json:"id"`
	CreatedAt      time.Time `json:"created_at"`
	LastSeenAt     time.Time `json:"last_seen_at"`
	AuthMethod     string    `json:"auth_method"`
	Current        bool      `json:"current"`
}
type (
	sessionsResponse struct {
		Sessions []accountSession `json:"sessions" nullable:"false"`
	}
	managedUser struct {
		ID            string `json:"id"`
		DisplayName   string `json:"display_name"`
		InstanceAdmin bool   `json:"instance_admin"`
		Disabled      bool   `json:"disabled"`
	}
)

type (
	usersResponse struct {
		Users []managedUser `json:"users" nullable:"false"`
	}
	createUserRequest struct {
		Login       string      `json:"login"`
		DisplayName string      `json:"display_name"`
		Password    string      `json:"password" writeOnly:"true"`
		LibraryID   string      `json:"library_id,omitempty"`
		Role        access.Role `json:"role,omitempty"`
	}
)

type updateUserRequest struct {
	Disabled *bool  `json:"disabled,omitempty"`
	Password string `json:"password,omitempty" writeOnly:"true"`
}
type (
	librariesResponse struct {
		Libraries []access.Library `json:"libraries" nullable:"false"`
	}
	createLibraryRequest struct {
		Name string `json:"name"`
	}
	deleteLibraryRequest struct {
		Confirmation string `json:"confirmation"`
	}
	membersResponse struct {
		Members []access.Member `json:"members" nullable:"false"`
	}
	setMemberRequest struct {
		Role access.Role `json:"role"`
	}
	recoverLibraryRequest struct {
		UserID string `json:"user_id"`
	}
)

// accountAuthorityNote is appended to every cookie/session route rather than
// repeated in each row, because it describes the same boundary for all of them.
const accountAuthorityNote = "Uses the persisted local-mode user when authentication is disabled. Otherwise an authenticated browser session is required, except for the current account and sign-in. Modifying authenticated requests require the current X-CSRF-Token. Credentials and responses must not be cached."

// accountRoutes are the session, token, user and library routes.
func accountRoutes() []route {
	var routes []route
	// The summary is a short sidebar title; detailed documentation belongs in
	// the route description.
	for _, entry := range []struct {
		method, path, id, tag, summary, detail string
		request, response                      reflect.Type
		serve                                  func(*Handler, http.ResponseWriter, *http.Request)
		public                                 bool
		scope                                  routecatalog.TokenScope
	}{
		{http.MethodGet, "/api/v1/account/connections", "list-assistant-connections", "Assistant connections", "List connected assistants", "Lists current grants without credentials. Refreshing access does not add another connection.", nil, reflect.TypeFor[assistantConnectionsResponse](), (*Handler).connectionList, false, ""},
		{http.MethodDelete, "/api/v1/account/connections/{id}", "revoke-assistant-connection", "Assistant connections", "Disconnect an assistant", "Revokes the connection's access and refresh credentials immediately.", nil, nil, (*Handler).tokenRevoke, false, ""},
		{http.MethodGet, "/api/v1/account/authorization", "get-assistant-authorization", "Assistant connections", "Read an approval request", "Requires the user_code returned by device authorization or the code in the browser approval URL. The code identifies a pending request, not an access credential.", nil, reflect.TypeFor[assistantApprovalDetails](), (*Handler).authorizationDetails, false, ""},
		{http.MethodPost, "/api/v1/account/authorization", "update-assistant-authorization", "Assistant connections", "Approve or deny a connection", "Requires browser sign-in within five minutes and CSRF. Access is limited to the selected library and read/write choice. Remember permits rotating refresh credentials until the instance policy's expiry. The browser never receives access or refresh tokens.", reflect.TypeFor[assistantApprovalRequest](), reflect.TypeFor[assistantApprovalResponse](), (*Handler).authorizationApprove, false, ""},
		{http.MethodGet, "/api/v1/account/tokens", "list-account-tokens", "API tokens", "List API tokens", "Returns safe metadata and the instance token policy, never a token secret.", nil, reflect.TypeFor[tokenListResponse](), (*Handler).tokenList, false, ""},
		{http.MethodPost, "/api/v1/account/tokens", "create-account-token", "API tokens", "Create an API token", "Requires authentication within the last five minutes. The secret appears once in this response and cannot be retrieved again.", reflect.TypeFor[identity.TokenRequest](), reflect.TypeFor[tokenGrant](), (*Handler).tokenCreate, false, ""},
		{http.MethodDelete, "/api/v1/account/tokens/{id}", "revoke-account-token", "API tokens", "Revoke an API token", "Takes effect immediately; the token is not reissued.", nil, nil, (*Handler).tokenRevoke, false, ""},
		{http.MethodGet, "/api/v1/account/audit", "list-audit-events", "Account", "List audit events", "Instance history for an administrator, or owned-library history for a library owner.", nil, reflect.TypeFor[auditResponse](), (*Handler).audit, false, ""},
		{http.MethodGet, "/api/v1/account", "get-current-account", "Account", "Get the current account", "Includes the libraries this account can reach.", nil, reflect.TypeFor[accountState](), (*Handler).current, true, ""},
		{http.MethodPost, "/api/v1/account/login", "login-account", "Sessions", "Sign in", "Authenticates a local account and rotates the browser session.", reflect.TypeFor[loginRequest](), reflect.TypeFor[loginResponse](), (*Handler).login, true, ""},
		{http.MethodPost, "/api/v1/account/logout", "logout-account", "Sessions", "Sign out", "Revokes the current browser session.", nil, nil, (*Handler).logout, false, ""},
		{http.MethodPost, "/api/v1/account/library", "select-current-library", "Account", "Select a library", "Chooses which accessible library this browser acts in.", reflect.TypeFor[selectLibraryRequest](), nil, (*Handler).selectLibrary, false, ""},
		{http.MethodPut, "/api/v1/account/password", "change-account-password", "Account", "Change the password", "Requires the current password. Revokes every session of the account, including the one that made the request, so the client signs in again.", reflect.TypeFor[passwordRequest](), nil, (*Handler).password, false, ""},
		{http.MethodPatch, "/api/v1/account", "update-current-account", "Account", "Update the current account", fmt.Sprintf("Changes only the fields sent. display_name is trimmed to 1 to %d Unicode characters.", identity.MaxDisplayNameLength), reflect.TypeFor[updateAccountRequest](), reflect.TypeFor[accountUser](), (*Handler).update, false, ""},
		{http.MethodDelete, "/api/v1/account", "delete-current-account", "Account", "Delete the current account", "Requires explicit confirmation. Shared libraries survive.", reflect.TypeFor[deleteAccountRequest](), nil, (*Handler).deleteAccount, false, ""},
		{http.MethodGet, "/api/v1/account/sessions", "list-account-sessions", "Sessions", "List sessions", "Active browser sessions owned by this account.", nil, reflect.TypeFor[sessionsResponse](), (*Handler).sessions, false, ""},
		{http.MethodDelete, "/api/v1/account/sessions", "revoke-other-account-sessions", "Sessions", "Revoke other sessions", "Keeps the session making the request.", nil, nil, (*Handler).revokeOthers, false, ""},
		{http.MethodDelete, "/api/v1/account/sessions/{id}", "revoke-account-session", "Sessions", "Revoke a session", "The session must belong to the current account.", nil, nil, (*Handler).revokeSession, false, ""},
		{http.MethodGet, "/api/v1/users", "list-users", "Users", "List users", "Instance administration.", nil, reflect.TypeFor[usersResponse](), (*Handler).users, false, ""},
		{http.MethodPost, "/api/v1/users", "create-user", "Users", "Create a user", "Creates an ordinary local account. Instance administration.", reflect.TypeFor[createUserRequest](), reflect.TypeFor[accountUser](), (*Handler).createUser, false, ""},
		{http.MethodPut, "/api/v1/users/{id}", "update-user", "Users", "Update a user", "Disables an account or resets its password. Instance administration.", reflect.TypeFor[updateUserRequest](), nil, (*Handler).updateUser, false, ""},
		{http.MethodGet, "/api/v1/libraries", "list-libraries", "Libraries", "List libraries", "Libraries reachable through membership.", nil, reflect.TypeFor[librariesResponse](), (*Handler).libraries, false, routecatalog.ScopeLibraryRead},
		{http.MethodPost, "/api/v1/libraries", "create-library", "Libraries", "Create a library", "The current account becomes its owner.", reflect.TypeFor[createLibraryRequest](), reflect.TypeFor[access.Library](), (*Handler).createLibrary, false, ""},
		{http.MethodDelete, "/api/v1/libraries/{id}", "delete-library", "Libraries", "Delete a library", "Requires explicit confirmation and library ownership.", reflect.TypeFor[deleteLibraryRequest](), nil, (*Handler).deleteLibrary, false, ""},
		{http.MethodGet, "/api/v1/libraries/{id}/members", "list-library-members", "Library members", "List library members", "Library ownership required.", nil, reflect.TypeFor[membersResponse](), (*Handler).members, false, ""},
		{http.MethodPut, "/api/v1/libraries/{id}/members/{user}", "set-library-member", "Library members", "Set a library member", "Assigns a manual membership role. Library ownership required.", reflect.TypeFor[setMemberRequest](), nil, (*Handler).setMember, false, ""},
		{http.MethodDelete, "/api/v1/libraries/{id}/members/{user}", "remove-library-member", "Library members", "Remove a library member", "Removes a manual membership. Library ownership required.", nil, nil, (*Handler).removeMember, false, ""},
		{http.MethodPost, "/api/v1/libraries/{id}/recover", "recover-library-owner", "Library members", "Recover library ownership", "Assigns an owner through audited administrator recovery.", reflect.TypeFor[recoverLibraryRequest](), nil, (*Handler).recoverLibrary, false, ""},
	} {
		routes = append(routes, route{
			Method: entry.method, Path: entry.path, Public: entry.public, Scope: entry.scope,
			serve: entry.serve,
			describe: func(document *huma.OpenAPI) *huma.Operation {
				operation := &huma.Operation{Method: entry.method, Path: entry.path, OperationID: entry.id, Summary: entry.summary, Tags: []string{entry.tag}, Description: entry.detail + " " + accountAuthorityNote}
				for segment := range strings.SplitSeq(entry.path, "/") {
					if strings.HasPrefix(segment, "{") {
						operation.Parameters = append(operation.Parameters, &huma.Param{Name: strings.Trim(segment, "{}"), In: "path", Required: true, Schema: &huma.Schema{Type: huma.TypeString}})
					}
				}

				if entry.method != http.MethodGet && !entry.public {
					operation.Parameters = append(operation.Parameters, &huma.Param{Name: "X-CSRF-Token", In: "header", Description: "Required with an authenticated browser session; read from current-account.", Schema: &huma.Schema{Type: huma.TypeString}})
				}

				if entry.id == "get-assistant-authorization" {
					operation.Parameters = append(operation.Parameters, &huma.Param{Name: "code", In: "query", Required: true, Schema: &huma.Schema{Type: huma.TypeString}})
				}

				if entry.id == "list-audit-events" {
					for _, name := range []string{"library", "actor", "category", "target"} {
						operation.Parameters = append(operation.Parameters, &huma.Param{Name: name, In: "query", Description: "Optional filter. Results contain at most 100 events, newest first.", Schema: &huma.Schema{Type: huma.TypeString}})
					}

					operation.Parameters = append(operation.Parameters,
						&huma.Param{Name: "since", In: "query", Description: "Optional inclusive lower bound on the event time.", Schema: &huma.Schema{Type: huma.TypeString, Format: "date-time"}},
						&huma.Param{Name: "until", In: "query", Description: "Optional inclusive upper bound on the event time.", Schema: &huma.Schema{Type: huma.TypeString, Format: "date-time"}},
						&huma.Param{Name: "before", In: "query", Description: "Optional exclusive event ID cursor for the next page.", Schema: &huma.Schema{Type: huma.TypeInteger, Format: "int64", Minimum: new(0.0)}},
					)
				}

				if entry.request != nil {
					operation.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: document.Components.Schemas.Schema(entry.request, true, entry.request.Name())}}}
				}

				response := &huma.Schema{Type: huma.TypeObject, Properties: map[string]*huma.Schema{}, AdditionalProperties: false}
				if entry.response != nil {
					response = document.Components.Schemas.Schema(entry.response, true, entry.response.Name())
				}

				operation.Responses = map[string]*huma.Response{"200": {Description: "Operation completed.", Content: map[string]*huma.MediaType{"application/json": {Schema: response}}}, "default": {Description: "Stable account problem code; authentication, authority, validation or lifecycle conflict.", Content: map[string]*huma.MediaType{"application/problem+json": {Schema: document.Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")}}}}

				return operation
			},
		})
	}

	return routes
}

// RegisterOpenAPI documents every account route from the table that serves it.
func RegisterOpenAPI(api huma.API) {
	document := api.OpenAPI()
	for _, route := range routes() {
		operation := route.describe(document)
		if route.Scope != "" {
			operation.Metadata = routecatalog.ScopeOperation(route.Scope)
		}

		document.AddOperation(operation)
	}

	// user is null without a session. Huma does not make a schema reference
	// nullable because generators handle anyOf with null poorly, so the
	// property inlines AccountUser with type [object, null]. Like other
	// response objects, it permits additive fields.
	schemas := api.OpenAPI().Components.Schemas.Map()
	user := *schemas["AccountUser"]
	user.Nullable = true
	user.AdditionalProperties = true
	schemas["AccountState"].Properties["user"] = &user
}
