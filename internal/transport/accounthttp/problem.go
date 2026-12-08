package accounthttp

type problemKind string

// These constants identify public HTTP problems.
//
//nolint:gosec // G101 mistakes credential-related problem codes for secrets.
const (
	problemUnknown                              problemKind = "internal-error"
	problemAccountUnavailable                   problemKind = "account-unavailable"
	problemAccessDenied                         problemKind = "access-denied"
	problemAccountConflict                      problemKind = "account-conflict"
	problemAdministratorRequired                problemKind = "administrator-required"
	problemAuthenticationRateLimited            problemKind = "authentication-rate-limited"
	problemAuthenticationRequired               problemKind = "authentication-required"
	problemCSRFRequired                         problemKind = "csrf-required"
	problemDeletionConfirmationRequired         problemKind = "deletion-confirmation-required"
	problemInvitationUnavailable                problemKind = "invitation-unavailable"
	problemInvitedAccountInvalid                problemKind = "invited-account-invalid"
	problemInvitedAccountNameTaken              problemKind = "invited-account-name-taken"
	problemInvalidAuditFilter                   problemKind = "invalid-audit-filter"
	problemInvalidCredentials                   problemKind = "invalid-credentials"
	problemInvalidOrigin                        problemKind = "invalid-origin"
	problemInvalidPasskeyResponse               problemKind = "invalid-passkey-response"
	problemInvalidRequest                       problemKind = "invalid-request"
	problemInvalidRole                          problemKind = "invalid-role"
	problemJSONRequired                         problemKind = "json-required"
	problemLibrariesUnavailable                 problemKind = "libraries-unavailable"
	problemLibraryMembershipRequired            problemKind = "library-membership-required"
	problemLocalModeEnabled                     problemKind = "local-mode-enabled"
	problemNotFound                             problemKind = "not-found"
	problemPasskeysRequireStableSecurePublicURL problemKind = "passkeys-require-stable-secure-public-url"
	problemPasskeysUnavailable                  problemKind = "passkeys-unavailable"
	problemPublicURLUnavailable                 problemKind = "public-url-unavailable"
	problemRecentAuthenticationRequired         problemKind = "recent-authentication-required"
	problemRecoveryUnavailable                  problemKind = "recovery-unavailable"
	problemSessionUnavailable                   problemKind = "session-unavailable"
	problemTokenScopeRequired                   problemKind = "token-scope-required"
	problemTokensUnavailable                    problemKind = "tokens-unavailable"
)

func (kind problemKind) String() string {
	if kind == "" {
		return string(problemUnknown)
	}

	return string(kind)
}
