package accounthttp

import (
	"encoding/json"
	"fmt"
	"time"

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

type accountState struct {
	PasskeysAvailable     bool                  `json:"passkeys_available"`
	RecoveryAuthenticated bool                  `json:"recovery_authenticated"`
	AuthEnabled           bool                  `json:"auth_enabled"`
	User                  *identity.AccountUser `json:"user"`
	CSRFToken             string                `json:"csrf_token"`
	Libraries             []access.Library      `json:"libraries" nullable:"false"`
	ActiveLibraryID       string                `json:"active_library_id"`
}

// A PATCH distinguishes an omitted name from an explicit null.
type optionalDisplayName struct{ value *string }

func (name *optionalDisplayName) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("decode display name: %w", err)
	}

	name.value = &value

	return nil
}

func (optionalDisplayName) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString}
}

type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password" writeOnly:"true"`
}
type loginResponse struct {
	User      identity.AccountUser `json:"user"`
	CSRFToken string               `json:"csrf_token"`
}
type (
	selectLibraryRequest struct {
		LibraryID string `json:"library_id"`
	}
	updateAccountRequest struct {
		DisplayName optionalDisplayName `json:"display_name,omitzero"`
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

type renamePasskeyRequest struct {
	Name string `json:"name"`
}
type recoveryLoginRequest struct {
	Login string `json:"login"`
	Code  string `json:"code" writeOnly:"true"`
}
type passkeyListResponse struct {
	Passkeys  []identity.Passkey `json:"passkeys" nullable:"false"`
	Available bool               `json:"available" doc:"Whether the current origin can register or use a passkey"`
}
type credentialLoginResponse struct {
	User                  identity.AccountUser `json:"user"`
	CSRFToken             string               `json:"csrf_token"`
	RecoveryAuthenticated bool                 `json:"recovery_authenticated"`
}
type recoveryStatusResponse struct {
	Remaining int  `json:"remaining" minimum:"0"`
	Allowed   bool `json:"allowed" doc:"Whether provider policy allows recovery codes for this account"`
}
type recoveryCodesResponse struct {
	Codes []string `json:"codes" nullable:"false" doc:"Shown once; only their hashes are stored"`
}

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
