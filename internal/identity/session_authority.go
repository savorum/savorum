package identity

import (
	"context"

	"github.com/savorum/savorum/internal/contextkey"
)

var browserSessionKey contextkey.Key[string]

// WithBrowserSession binds native session creation to its browser authentication.
func WithBrowserSession(ctx context.Context, id string) context.Context {
	return browserSessionKey.With(ctx, id)
}

// BrowserSession reports a browser session that must still authorize the exchange.
func BrowserSession(ctx context.Context) (string, bool) {
	return browserSessionKey.Get(ctx)
}

var sessionIdentityKey contextkey.Key[string]

// WithSessionIdentity binds native session creation to the redeemed identity.
func WithSessionIdentity(ctx context.Context, id string) context.Context {
	return sessionIdentityKey.With(ctx, id)
}

// SessionIdentity reports an identity that must still authorize session creation.
func SessionIdentity(ctx context.Context) (string, bool) {
	return sessionIdentityKey.Get(ctx)
}
