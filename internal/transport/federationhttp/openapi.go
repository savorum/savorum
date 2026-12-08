package federationhttp

import (
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
)

// route is one provider operation: the same entry serves and documents it.
type route struct {
	operation *huma.Operation
	serve     func(*Handler, http.ResponseWriter, *http.Request)
}

// RegisterOpenAPI documents the provider routes from the table that serves them.
func RegisterOpenAPI(api huma.API) {
	document := api.OpenAPI()
	_ = document.Components.Schemas.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")

	for _, route := range routes(document.Components.Schemas) {
		document.AddOperation(route.operation)
	}
}

func routes(registry huma.Registry) []route {
	str := &huma.Schema{Type: huma.TypeString}
	jsonBody := func(schema *huma.Schema) map[string]*huma.MediaType {
		return map[string]*huma.MediaType{"application/json": {Schema: schema}}
	}
	redirect := registry.Schema(reflect.TypeFor[authorizationResponse](), true, "")
	session := registry.Schema(reflect.TypeFor[providerSession](), true, "")
	problem := map[string]*huma.MediaType{"application/problem+json": {Schema: &huma.Schema{Ref: "#/components/schemas/ErrorModel"}}}
	signedIn := &huma.Response{Description: "Successful sign-in creates an ordinary secure session and opens account settings, or the library home for a managed provider. A sign-in or link started at the native entry instead redirects to its return target with `code` and `state`, or with `error` (`access_denied` or `authentication_failed`) and `state`, and sets no browser session. A link code changes nothing until `finish-native-provider-link` confirms it."}

	var routes []route

	for _, entry := range []struct {
		method, path, id, summary string
		serve                     func(*Handler, http.ResponseWriter, *http.Request)
		responses                 map[string]*huma.Response
	}{
		{http.MethodGet, "/api/v1/auth/providers", "list-authentication-providers", "List sign-in providers", (*Handler).list, map[string]*huma.Response{
			"200": {Description: "The configured providers, ordered by ID.", Content: jsonBody(registry.Schema(reflect.TypeFor[providersResponse](), true, ""))},
		}},
		{http.MethodPost, "/api/v1/auth/{provider}/login", "begin-provider-login", "Begin a provider sign-in", (*Handler).begin, map[string]*huma.Response{
			"200": {Description: "OIDC, SAML and managed providers return the authorization_url to navigate to. LDAP and trusted-proxy providers sign in directly and return the new session.", Content: jsonBody(&huma.Schema{OneOf: []*huma.Schema{redirect, session}})},
		}},
		{http.MethodGet, "/api/v1/auth/{provider}/start", "begin-managed-browser-login", "Open a managed library", (*Handler).managedStart, map[string]*huma.Response{"303": {Description: "Starts a browser-bound managed sign-in. The hosting service confirms its account before the instance replaces the browser session."}}},
		{http.MethodPost, "/api/v1/auth/{provider}/managed-sessions", "finish-managed-native-login", "Redeem a managed session grant", (*Handler).managedNativeSession, map[string]*huma.Response{"200": {Description: "An ordinary local session after one-use grant, PKCE and local membership checks.", Content: jsonBody(session)}}},
		{http.MethodGet, "/api/v1/auth/{provider}/native", "begin-native-provider-login", "Begin a native sign-in", (*Handler).nativeBegin, map[string]*huma.Response{
			"303": {Description: "Sets the browser-bound transaction cookie and redirects to the OIDC, SAML or managed provider. Open this URL in the app's authentication browser, not with a native HTTP client."},
		}},
		{http.MethodGet, "/api/v1/auth/native-browser", "begin-native-browser-login", "Open browser sign-in", (*Handler).nativeBrowserBegin, map[string]*huma.Response{"303": {Description: "Opens the sign-in page with a five-minute browser-bound transaction. Accepts the same redirect_uri, state, code_challenge, and S256 code_challenge_method as provider sign-in."}}},
		{http.MethodPost, "/api/v1/auth/native-browser/finish", "complete-native-browser-login", "Return sign-in to the app", (*Handler).nativeBrowserFinish, map[string]*huma.Response{"200": {Description: "Requires a browser session created after entry, Origin, CSRF, and the transaction cookie. Returns redirect_uri with the app state and a one-minute, one-use code bound to PKCE.", Content: jsonBody(registry.Schema(reflect.TypeFor[browserReturn](), true, ""))}}},
		{http.MethodPost, "/api/v1/auth/native-sessions", "finish-native-provider-login", "Finish a native sign-in", (*Handler).nativeRedeem, map[string]*huma.Response{
			"200": {Description: "The one-time code and its PKCE verifier are exchanged for an ordinary session, returned in the instance's session cookie. A presented earlier session is revoked.", Content: jsonBody(session)},
		}},
		{http.MethodPost, "/api/v1/auth/{provider}/native-link-tickets", "create-native-link-ticket", "Start a native link", (*Handler).nativeLinkTicket, map[string]*huma.Response{
			"200": {Description: "Requires authentication within the last five minutes. Returns a one-minute, single-use ticket bound to the current session and the PKCE challenge. Pass it as `link_ticket` to `begin-native-provider-login` with the same challenge.", Content: jsonBody(registry.Schema(reflect.TypeFor[linkTicketResponse](), true, ""))},
		}},
		{http.MethodPost, "/api/v1/auth/native-links", "finish-native-provider-link", "Finish a native link", (*Handler).nativeLinkFinish, map[string]*huma.Response{
			"200": {Description: "Requires authentication within the last five minutes. The provider identity is linked to the current account. Linking ends the account's sessions, so the current session is replaced by a new one, returned in the instance's session cookie.", Content: jsonBody(session)},
			"400": {Description: "`invalid_grant`: the code is unknown, expired, already used, issued to another session, or does not match the verifier. Nothing is linked and the current session remains.", Content: problem},
			"409": {Description: "`identity_conflict`: the provider identity belongs to another account. Nothing is linked and the current session remains.", Content: problem},
		}},
		{http.MethodGet, "/api/v1/auth/{provider}/callback", "complete-oidc-login", "Complete browser sign-in", (*Handler).callback, map[string]*huma.Response{"303": signedIn}},
		{http.MethodPost, "/api/v1/auth/{provider}/acs", "complete-saml-login", "Complete a SAML sign-in", (*Handler).samlCallback, map[string]*huma.Response{"303": signedIn}},
		{http.MethodGet, "/api/v1/auth/{provider}/metadata", "get-saml-metadata", "Get SAML metadata", (*Handler).samlMetadata, map[string]*huma.Response{
			"200": {Description: "SP metadata; entity ID and exact ACS URL.", Content: map[string]*huma.MediaType{"application/samlmetadata+xml": {Schema: str}}},
		}},
	} {
		op := &huma.Operation{Method: entry.method, Path: entry.path, OperationID: entry.id, Summary: entry.summary, Tags: []string{"Authentication"}, Description: "Available only when account authentication is enabled. Provider configuration is restart-bound. Local logout does not require an external provider. Responses must not be cached.", Responses: entry.responses}
		if entry.id != "list-authentication-providers" && entry.id != "finish-native-provider-login" && entry.id != "finish-native-provider-link" && entry.id != "begin-native-browser-login" && entry.id != "complete-native-browser-login" {
			op.Parameters = []*huma.Param{{Name: "provider", In: "path", Required: true, Schema: str}}
		}

		switch entry.id {
		case "finish-managed-native-login":
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonBody(registry.Schema(reflect.TypeFor[managedSessionRequest](), true, ""))}
		case "begin-provider-login":
			op.Parameters = append(op.Parameters, &huma.Param{Name: "Origin", In: "header", Required: true, Schema: str}, &huma.Param{Name: "X-CSRF-Token", In: "header", Description: "Required when explicitly linking to the current account.", Schema: str})
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonBody(registry.Schema(reflect.TypeFor[loginInput](), true, ""))}
		case "begin-native-browser-login", "begin-native-provider-login":
			op.Parameters = append(op.Parameters,
				&huma.Param{Name: "redirect_uri", In: "query", Required: true, Description: "An exactly permitted return target: `savorum://auth/callback`.", Schema: str},
				&huma.Param{Name: "state", In: "query", Required: true, Description: "16 to 256 unreserved characters, returned unchanged to the app.", Schema: str},
				&huma.Param{Name: "code_challenge", In: "query", Required: true, Description: "Base64url SHA-256 of the app's code verifier, without padding.", Schema: str},
				&huma.Param{Name: "code_challenge_method", In: "query", Required: true, Schema: &huma.Schema{Type: huma.TypeString, Enum: []any{"S256"}}})
			if entry.id == "begin-native-provider-login" {
				op.Parameters = append(op.Parameters, &huma.Param{Name: "link_ticket", In: "query", Description: "A ticket from `create-native-link-ticket`. The return then carries a link code for `finish-native-provider-link` instead of a sign-in code.", Schema: str})
			}
		case "create-native-link-ticket":
			op.Parameters = append(op.Parameters, &huma.Param{Name: "Origin", In: "header", Required: true, Schema: str}, &huma.Param{Name: "X-CSRF-Token", In: "header", Required: true, Schema: str})
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonBody(registry.Schema(reflect.TypeFor[linkTicketRequest](), true, ""))}
		case "finish-native-provider-link":
			op.Parameters = append(op.Parameters, &huma.Param{Name: "Origin", In: "header", Required: true, Schema: str}, &huma.Param{Name: "X-CSRF-Token", In: "header", Required: true, Schema: str})
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonBody(registry.Schema(reflect.TypeFor[nativeCodeRequest](), true, ""))}
		case "complete-native-browser-login":
			op.Parameters = append(op.Parameters, &huma.Param{Name: "Origin", In: "header", Required: true, Schema: str}, &huma.Param{Name: "X-CSRF-Token", In: "header", Required: true, Schema: str})
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonBody(registry.Schema(reflect.TypeFor[browserFinishRequest](), true, ""))}
		case "finish-native-provider-login":
			op.Parameters = append(op.Parameters, &huma.Param{Name: "Origin", In: "header", Required: true, Schema: str})
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonBody(registry.Schema(reflect.TypeFor[nativeCodeRequest](), true, ""))}
		case "complete-oidc-login":
			op.Parameters = append(op.Parameters, &huma.Param{Name: "state", In: "query", Required: true, Schema: str}, &huma.Param{Name: "code", In: "query", Required: true, Schema: str})
		case "complete-saml-login":
			op.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/x-www-form-urlencoded": {Schema: &huma.Schema{Type: huma.TypeObject, Required: []string{"RelayState", "SAMLResponse"}, Properties: map[string]*huma.Schema{"RelayState": str, "SAMLResponse": {Type: huma.TypeString, WriteOnly: true}}}}}}
		}

		for _, status := range []string{"400", "401", "403", "404", "429", "500"} {
			if op.Responses[status] != nil {
				continue
			}

			op.Responses[status] = &huma.Response{Description: "Structured authentication boundary failure", Content: problem}
		}

		routes = append(routes, route{operation: op, serve: entry.serve})
	}

	return routes
}
