package accounthttp

import (
	"net/http"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

type invitationCreateRequest struct {
	Role access.Role `json:"role" enum:"viewer,editor"`
	Hint string      `json:"hint,omitempty"`
	Days int         `json:"days,omitempty" minimum:"1" maximum:"30"`
}
type invitationCreateResponse struct {
	Invitation invitation `json:"invitation"`
	Token      string     `json:"token"`
	URL        string     `json:"url,omitempty" doc:"Link to share, built from the configured public URL. Absent when none is configured."`
}
type invitationAcceptRequest struct {
	Token string `json:"token" writeOnly:"true"`
}
type invitationRegisterRequest struct {
	Token       string `json:"token" writeOnly:"true"`
	Login       string `json:"login"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password" writeOnly:"true"`
}
type invitationListResponse struct {
	Invitations []invitation `json:"invitations" nullable:"false"`
}
type signInMethodsResponse struct {
	Methods []identity.SignInMethod `json:"methods" nullable:"false"`
}
type groupMappingsResponse struct {
	Mappings []identity.GroupMapping `json:"mappings" nullable:"false"`
}
type providerDependenciesResponse struct {
	Users []identity.User `json:"users" nullable:"false"`
}
type revokedResponse struct {
	Revoked bool `json:"revoked"`
}
type acceptedResponse struct {
	Accepted bool `json:"accepted"`
}
type removedResponse struct {
	Removed bool `json:"removed"`
}

// provisioningRoutes are the invitation, sign-in method and group mapping
// routes. They exist only when the store supports provisioning.
func provisioningRoutes() []route {
	var routes []route

	// Summaries are short sidebar titles written out, not derived from IDs.
	for _, entry := range []struct {
		method, path, id, tag, summary, detail string
		request, response                      reflect.Type
		serve                                  func(*Handler, http.ResponseWriter, *http.Request)
		public                                 bool
	}{
		{"GET", "/api/v1/libraries/{id}/invitations", "list-library-invitations", "Invitations", "List invitations", "Metadata and accepted or revoked state, never the secret.", nil, reflect.TypeFor[invitationListResponse](), (*Handler).listInvitations, false},
		{"POST", "/api/v1/libraries/{id}/invitations", "create-library-invitation", "Invitations", "Create an invitation", "Returns the link secret once. Library ownership or instance administration required.", reflect.TypeFor[invitationCreateRequest](), reflect.TypeFor[invitationCreateResponse](), (*Handler).createInvitation, false},
		{"DELETE", "/api/v1/account/invitations/{id}", "revoke-library-invitation", "Invitations", "Revoke an invitation", "A revoked link cannot be reused.", nil, reflect.TypeFor[revokedResponse](), (*Handler).revokeInvitation, false},
		{"POST", "/api/v1/account/invitations/accept", "accept-library-invitation", "Invitations", "Accept an invitation", "Grants only the invited library role, never instance administration.", reflect.TypeFor[invitationAcceptRequest](), reflect.TypeFor[acceptedResponse](), (*Handler).acceptInvitation, false},
		{"POST", "/api/v1/account/invitations/preview", "preview-library-invitation", "Invitations", "Preview an invitation", "The bearer link exposes the library name and role. Accepted links require the accepting account and current library membership.", reflect.TypeFor[invitationAcceptRequest](), reflect.TypeFor[identity.InvitationPreview](), (*Handler).previewInvitation, true},
		{"POST", "/api/v1/account/invitations/register", "register-invited-local-account", "Invitations", "Register from an invitation", "Creates the account and consumes the invitation in one transaction.", reflect.TypeFor[invitationRegisterRequest](), reflect.TypeFor[loginResponse](), (*Handler).registerInvitedAccount, true},
		{"GET", "/api/v1/account/methods", "list-sign-in-methods", "Sign-in methods", "List sign-in methods", "The methods attached to the current account.", nil, reflect.TypeFor[signInMethodsResponse](), (*Handler).signInMethods, false},
		{"DELETE", "/api/v1/account/methods/{id}", "unlink-sign-in-method", "Sign-in methods", "Unlink a sign-in method", "Refused when it would leave no usable sign-in or recovery method.", nil, reflect.TypeFor[removedResponse](), (*Handler).unlinkSignInMethod, false},
		{"GET", "/api/v1/users/{id}/methods", "list-managed-user-sign-in-methods", "Sign-in methods", "List a user's sign-in methods", "Instance administration.", nil, reflect.TypeFor[signInMethodsResponse](), (*Handler).userSignInMethods, false},
		{"DELETE", "/api/v1/users/{id}/methods/{method}", "force-unlink-sign-in-method", "Sign-in methods", "Force-unlink a sign-in method", "Audited administrator action for a compromised identity.", nil, reflect.TypeFor[removedResponse](), (*Handler).forceUnlinkSignInMethod, false},
		{"GET", "/api/v1/account/providers/{id}/dependencies", "list-provider-dependent-users", "Sign-in methods", "List provider dependencies", "The users whose sign-in depends on a provider. Check before disabling one.", nil, reflect.TypeFor[providerDependenciesResponse](), (*Handler).providerDependencies, false},
		{"GET", "/api/v1/account/group-mappings", "list-provider-group-mappings", "Authentication", "List group mappings", "Instance administration.", nil, reflect.TypeFor[groupMappingsResponse](), (*Handler).groupMappings, false},
		{"POST", "/api/v1/account/group-mappings", "set-provider-group-mapping", "Authentication", "Set a group mapping", "Maps one provider group value to a library role. Instance administration.", reflect.TypeFor[identity.GroupMapping](), reflect.TypeFor[identity.GroupMapping](), (*Handler).setGroupMapping, false},
		{"DELETE", "/api/v1/account/group-mappings/{id}", "remove-provider-group-mapping", "Authentication", "Remove a group mapping", "Immediately removes the grants that rule produced.", nil, reflect.TypeFor[removedResponse](), (*Handler).removeGroupMapping, false},
	} {
		routes = append(routes, route{
			Method: entry.method, Path: entry.path, Public: entry.public,
			serve:     entry.serve,
			available: provisioned,
			describe: func(document *huma.OpenAPI) *huma.Operation {
				op := &huma.Operation{Method: entry.method, Path: entry.path, OperationID: entry.id, Tags: []string{entry.tag}, Summary: entry.summary, Description: entry.detail + " Browser session and CSRF protection are required for mutations, except invited local registration and bearer invitation previews. Invitation secrets are returned once and must never be logged."}
				for part := range strings.SplitSeq(entry.path, "/") {
					if strings.HasPrefix(part, "{") {
						op.Parameters = append(op.Parameters, &huma.Param{Name: strings.Trim(part, "{}"), In: "path", Required: true, Schema: &huma.Schema{Type: huma.TypeString}})
					}
				}

				if entry.id == "register-invited-local-account" {
					op.Parameters = append(op.Parameters, &huma.Param{Name: "Origin", In: "header", Required: true, Description: "Must be the configured public origin.", Schema: &huma.Schema{Type: huma.TypeString}})
				}

				if entry.request != nil {
					op.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: document.Components.Schemas.Schema(entry.request, true, entry.request.Name())}}}
				}

				schema := &huma.Schema{Type: huma.TypeObject}
				if entry.response != nil {
					schema = document.Components.Schemas.Schema(entry.response, true, entry.response.Name())
				}

				op.Responses = map[string]*huma.Response{
					"200":     {Description: "Completed", Content: map[string]*huma.MediaType{"application/json": {Schema: schema}}},
					"default": {Description: "Stable account problem code; authentication, authority, validation or lifecycle conflict.", Content: map[string]*huma.MediaType{"application/problem+json": {Schema: document.Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")}}},
				}

				return op
			},
		})
	}

	return routes
}
