// Package access defines the library scope carried by requests and deferred work.
// Authentication identity and content membership are independent.
package access

import (
	"context"
	"errors"

	"github.com/savorum/savorum/internal/contextkey"
)

// ErrForbidden means the principal does not have the required authority.
var ErrForbidden = errors.New("access denied")

// Role is an effective library membership role.
type Role string

const (
	// Viewer can read content and manage their own personal state.
	Viewer Role = "viewer"
	// Editor can author and organize shared content.
	Editor Role = "editor"
	// Owner can manage membership and retire the library.
	Owner Role = "owner"
)

// Allows compares the granted role with the required authority.
func (r Role) Allows(required Role) bool {
	rank := map[Role]int{Viewer: 1, Editor: 2, Owner: 3}
	return rank[required] > 0 && rank[r] >= rank[required]
}

var scopeKey contextkey.Key[string]

// WithLibrary binds an explicitly selected library to request or worker context.
func WithLibrary(ctx context.Context, id string) context.Context {
	return scopeKey.With(ctx, id)
}

// LibraryID returns the selected library, or empty when no scope was selected.
func LibraryID(ctx context.Context) string { id, _ := scopeKey.Get(ctx); return id }

type systemKey struct{}

// SystemContext grants in-process maintenance and background work library
// authority without a principal. Storage refuses scoped work that carries
// neither a principal nor this grant. Never derive it from request data.
func SystemContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, systemKey{}, true)
}

// IsSystem reports whether ctx carries the SystemContext grant.
func IsSystem(ctx context.Context) bool { return ctx.Value(systemKey{}) == true }

// Library is one content and authorization boundary.
type Library struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role Role   `json:"role"`
}

// Member describes one user and their effective library authority.
type Member struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Role        Role   `json:"role"`
}
