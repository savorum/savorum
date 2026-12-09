package accounthttp

import (
	"context"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

// SessionAuthenticator resolves request credentials and authorizes library access.
type SessionAuthenticator interface {
	LocalPrincipal(context.Context) (identity.Principal, error)
	ResolveSession(context.Context, string) (identity.Principal, identity.Session, error)
	CheckCSRF(context.Context, string, string) bool
	Libraries(context.Context) ([]access.Library, error)
	AuthorizeLibrary(context.Context, string, access.Role) error
	ResolvePersonalToken(context.Context, string) (identity.Principal, identity.PersonalToken, error)
}

// AccountStore manages credentials and sessions for account self-service.
type AccountStore interface {
	UnlinkIdentity(context.Context, string, string, string, bool) error
	SignInMethods(context.Context, string) ([]identity.SignInMethod, error)
	passkeyRepository
	tokenRepository
	User(context.Context, string) (identity.User, error)
	Authenticate(context.Context, string, string, string) (identity.Principal, error)
	ChangePassword(context.Context, string, string, string) error
	RenameUser(context.Context, string, string) error
	DeleteUser(context.Context, string, string) error
	VerifyCurrentPassword(context.Context, string, string) error
	CreateSession(context.Context, string, string, time.Duration, time.Duration) (identity.SessionCredentials, error)
	Sessions(context.Context, string) ([]identity.Session, error)
	RevokeSession(context.Context, string, string) error
	RevokeOtherSessions(context.Context, string, string) error
	AssistantRequest(context.Context, string) (identity.AuthorizationRequest, error)
	ApproveAssistantRequest(context.Context, string, string, bool, bool, bool, identity.TokenPolicy) (identity.AuthorizationRequest, string, error)
	AssistantConnections(context.Context) ([]identity.Connection, error)
}

// AdminUserStore manages instance users and reads their audit events.
type AdminUserStore interface {
	DeleteGroupMapping(context.Context, string) error
	SetGroupMapping(context.Context, identity.GroupMapping) (identity.GroupMapping, error)
	GroupMappings(context.Context) ([]identity.GroupMapping, error)
	ProviderDependentUsers(context.Context, string) ([]identity.User, error)
	AuditEvents(context.Context, identity.AuditFilter) ([]identity.AuditEvent, error)
	Users(context.Context) ([]identity.User, error)
	CreateLocalUser(context.Context, string, string, string, string) (identity.Principal, error)
	ResetPassword(context.Context, string, string, string) error
	DisableUser(context.Context, string, string, bool) error
}

// LibraryMembershipStore manages libraries, invitations, membership, and recovery.
type LibraryMembershipStore interface {
	recoveryRepository
	provisioningRepository
	Libraries(context.Context) ([]access.Library, error)
	AuthorizeLibrary(context.Context, string, access.Role) error
	CreateLibrary(context.Context, string) (access.Library, error)
	LibraryMembers(context.Context, string) ([]access.Member, error)
	SetLibraryMember(context.Context, string, string, access.Role, bool) error
	DeleteLibrary(context.Context, string, string) error
}
