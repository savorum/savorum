package federationhttp

import "github.com/savorum/savorum/internal/identity"

type nativeCodeRequest struct {
	Code         string `json:"code" writeOnly:"true"`
	CodeVerifier string `json:"code_verifier" writeOnly:"true" doc:"The PKCE verifier: 43 to 128 unreserved characters."`
	RedirectURI  string `json:"redirect_uri" doc:"The return target used to begin the transaction."`
}
type linkTicketRequest struct {
	CodeChallenge       string `json:"code_challenge" doc:"Base64url SHA-256 of the app’s code verifier, without padding."`
	CodeChallengeMethod string `json:"code_challenge_method" enum:"S256"`
}
type browserFinishRequest struct {
	State string `json:"state"`
}
type managedSessionRequest struct {
	Grant    string `json:"grant" writeOnly:"true"`
	Verifier string `json:"code_verifier" writeOnly:"true"`
}
type providerSummary struct {
	ID            string `json:"id"`
	Kind          string `json:"kind" enum:"oidc,saml,ldap,proxy,managed"`
	DisplayName   string `json:"display_name"`
	AccountOrigin string `json:"account_origin,omitempty" format:"uri" doc:"Managed provider account origin from trusted deployment configuration."`
	TenantID      string `json:"tenant_id,omitempty"`
}

type (
	providersResponse struct {
		Providers []providerSummary `json:"providers" nullable:"false"`
	}
	providerSession struct {
		User               identity.AccountUser `json:"user"`
		CSRFToken          string               `json:"csrf_token"`
		InvitationAccepted bool                 `json:"invitation_accepted"`
	}
	authorizationResponse struct {
		AuthorizationURL string `json:"authorization_url" format:"uri" doc:"Where to send the browser to continue with an OIDC, SAML or managed provider."`
	}
	browserReturn struct {
		RedirectURI string `json:"redirect_uri"`
	}
	linkTicketResponse struct {
		LinkTicket string `json:"link_ticket"`
	}
)
