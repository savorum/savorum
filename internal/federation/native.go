package federation

import (
	"regexp"
)

// NativeRedirectURIs are the exact return targets a native sign-in may use.
var NativeRedirectURIs = []string{"savorum://auth/callback"}

// NativeGrant is a completed sign-in waiting for the app's PKCE verifier.
type NativeGrant struct {
	SourceSessionID                          string
	UserID, Provider, Challenge, RedirectURI string
	Subject, IdentityID                      string
}

// Native sign-in patterns: the app's state, its PKCE challenge, and its PKCE
// verifier.
var (
	NativeState     = regexp.MustCompile(`^[A-Za-z0-9._~-]{16,256}$`)
	NativeChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	NativeVerifier  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)
