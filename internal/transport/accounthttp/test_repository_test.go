package accounthttp

import (
	"context"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

const unexpectedRepositoryCall = "unexpected repository call"

type unexpectedRepository struct{}

func (unexpectedRepository) AuditEvents(context.Context, identity.AuditFilter) ([]identity.AuditEvent, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) LocalPrincipal(context.Context) (identity.Principal, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) User(context.Context, string) (identity.User, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) Users(context.Context) ([]identity.User, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) Authenticate(context.Context, string, string, string) (identity.Principal, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CreateLocalUser(context.Context, string, string, string, string) (identity.Principal, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ChangePassword(context.Context, string, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RenameUser(context.Context, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ResetPassword(context.Context, string, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) DisableUser(context.Context, string, string, bool) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) DeleteUser(context.Context, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) VerifyCurrentPassword(context.Context, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CreateSession(context.Context, string, string, time.Duration, time.Duration) (identity.SessionCredentials, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ResolveSession(context.Context, string) (identity.Principal, identity.Session, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CheckCSRF(context.Context, string, string) bool {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) Sessions(context.Context, string) ([]identity.Session, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RevokeSession(context.Context, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RevokeOtherSessions(context.Context, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) Libraries(context.Context) ([]access.Library, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) AuthorizeLibrary(context.Context, string, access.Role) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CreateLibrary(context.Context, string) (access.Library, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) LibraryMembers(context.Context, string) ([]access.Member, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) SetLibraryMember(context.Context, string, string, access.Role, bool) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) DeleteLibrary(context.Context, string, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RecordAuthenticationFailure(context.Context) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) Passkeys(context.Context, string) ([]identity.Passkey, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) StorePasskey(context.Context, string, string, string, webauthn.Credential) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) UpdatePasskeyCredential(context.Context, string, webauthn.Credential, webauthn.Credential) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ChangePasskey(context.Context, string, string, string, bool) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) SaveWebAuthnCeremony(context.Context, string, string, string, string, string, webauthn.SessionData) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) TakeWebAuthnCeremony(context.Context, string, string, string, string, string) (webauthn.SessionData, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CredentialRateLimit(context.Context, string, string, int) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CreateInvitation(context.Context, string, access.Role, string, int) (identity.Invitation, string, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) Invitations(context.Context, string) ([]identity.Invitation, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RevokeInvitation(context.Context, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) AcceptInvitation(context.Context, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RegisterInvitedLocalUser(context.Context, string, string, string, string) (identity.Principal, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) SignInMethods(context.Context, string) ([]identity.SignInMethod, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) UnlinkIdentity(context.Context, string, string, string, bool) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ProviderDependentUsers(context.Context, string) ([]identity.User, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) GroupMappings(context.Context) ([]identity.GroupMapping, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) SetGroupMapping(context.Context, identity.GroupMapping) (identity.GroupMapping, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) DeleteGroupMapping(context.Context, string) error {
	panic(unexpectedRepositoryCall)
}

var _ Repository = unexpectedRepository{}

func (unexpectedRepository) CreatePersonalToken(context.Context, identity.TokenRequest, identity.TokenPolicy) (identity.TokenGrant, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) PersonalTokens(context.Context) ([]identity.PersonalToken, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RevokePersonalToken(context.Context, string) error {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ResolvePersonalToken(context.Context, string) (identity.Principal, identity.PersonalToken, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RegisterAssistantClient(context.Context, identity.OAuthClient, string) (identity.OAuthClient, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) AssistantClient(context.Context, string) (identity.OAuthClient, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) CreateAssistantRequest(context.Context, identity.AuthorizationRequest) (identity.AuthorizationRequest, string, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) AssistantRequest(context.Context, string) (identity.AuthorizationRequest, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ApproveAssistantRequest(context.Context, string, string, bool, bool, bool, identity.TokenPolicy) (identity.AuthorizationRequest, string, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) ExchangeAssistantCredential(context.Context, string, string, string, string, string, string) (identity.ConnectionCredentials, string, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) AssistantConnections(context.Context) ([]identity.Connection, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) RecoveryStatus(context.Context, string) (int, bool, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) GenerateRecoveryCodes(context.Context, string) ([]string, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) AuthenticateRecovery(context.Context, string, string, string) (identity.Principal, error) {
	panic(unexpectedRepositoryCall)
}

func (unexpectedRepository) PreviewInvitation(context.Context, string) (identity.InvitationPreview, error) {
	panic(unexpectedRepositoryCall)
}
