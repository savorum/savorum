package accounthttp

import (
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

// PersonalToken is the public credential metadata.
type PersonalToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at" doc:"Null for a token without an expiry"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	Scopes     []string   `json:"scopes" nullable:"false"`
	Libraries  []string   `json:"libraries" nullable:"false"`
}

type tokenGrant struct {
	PersonalToken
	Secret string `json:"secret"`
}

type connection struct {
	PersonalToken
	ClientID string `json:"client_id"`
}

func personalTokenResponse(token identity.PersonalToken) PersonalToken {
	return PersonalToken{
		ID: token.ID, Name: token.Name, CreatedAt: identity.Time(token.CreatedAt),
		ExpiresAt: identity.OptionalTime(token.ExpiresAt), LastUsedAt: identity.OptionalTime(token.LastUsedAt), RevokedAt: identity.OptionalTime(token.RevokedAt),
		Scopes: append([]string{}, token.Scopes...), Libraries: append([]string{}, token.Libraries...),
	}
}

type invitation struct {
	ID         string      `json:"id"`
	LibraryID  string      `json:"library_id"`
	Role       access.Role `json:"role"`
	Hint       string      `json:"hint"`
	Creator    string      `json:"creator"`
	CreatedAt  time.Time   `json:"created_at"`
	ExpiresAt  time.Time   `json:"expires_at"`
	AcceptedAt *time.Time  `json:"accepted_at"`
	RevokedAt  *time.Time  `json:"revoked_at"`
}

func invitationResponse(value identity.Invitation) invitation {
	return invitation{
		ID: value.ID, LibraryID: value.LibraryID, Role: value.Role, Hint: value.Hint, Creator: value.Creator,
		CreatedAt: identity.Time(value.CreatedAt), ExpiresAt: identity.Time(value.ExpiresAt),
		AcceptedAt: nullableTimestamp(value.AcceptedAt), RevokedAt: nullableTimestamp(value.RevokedAt),
	}
}

type auditEvent struct {
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	ActorID       string    `json:"actor_id"`
	CredentialID  string    `json:"credential_id"`
	Action        string    `json:"action"`
	TargetType    string    `json:"target_type"`
	TargetID      string    `json:"target_id"`
	LibraryID     string    `json:"library_id"`
	CorrelationID string    `json:"correlation_id"`
	Outcome       string    `json:"outcome"`
}

func auditEventResponse(event identity.AuditEvent) auditEvent {
	return auditEvent{
		ID: event.ID, CreatedAt: identity.Time(event.CreatedAt), ActorID: event.ActorID,
		CredentialID: event.CredentialID, Action: event.Action, TargetType: event.TargetType,
		TargetID: event.TargetID, LibraryID: event.LibraryID, CorrelationID: event.CorrelationID, Outcome: event.Outcome,
	}
}

func nullableTimestamp(seconds *int64) *time.Time {
	if seconds == nil {
		return nil
	}

	return new(identity.Time(*seconds))
}
