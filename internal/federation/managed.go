package federation

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/savorum/savorum/internal/identity"
)

// ManagedConfig trusts one hosting service to sign session grants for this
// instance. A grant names one account, is valid for minutes, is redeemed
// once, and is bound to this instance's audience and origin and to a PKCE
// challenge.
type ManagedConfig struct {
	Issuer       string `json:"issuer"`
	Audience     string `json:"audience"`
	TokenURL     string `json:"token_url"`
	AuthorizeURL string `json:"authorize_url"`
	KeysFile     string `json:"keys_file"`
}

// ManagedGrantType is the JOSE type header every session grant carries.
const ManagedGrantType = "savorum-session-grant+jwt"

// Session grant limits: the clock skew tolerated, the longest lifetime a
// grant may declare, and the largest encoded grant accepted.
const (
	ManagedLeeway      = 30 * time.Second
	managedMaxLifetime = 5 * time.Minute
	ManagedMaxGrant    = 8192
)

var managedAudience = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// ManagedGrant is the verified content of a session grant.
type ManagedGrant struct {
	jwt.Claims

	Origin               string `json:"origin"`
	CodeChallenge        string `json:"code_challenge"`
	LocalUserID          string `json:"local_user_id"`
	LibraryID            string `json:"library_id"`
	AllowLibraryFallback bool   `json:"allow_library_fallback,omitempty"`
}

func (p Provider) validateManaged() error {
	m := p.Managed
	if m == nil || !SecureURL(m.Issuer) || !SecureURL(m.AuthorizeURL) || !SecureURL(m.TokenURL) || !managedAudience.MatchString(m.Audience) || m.KeysFile == "" {
		return fmt.Errorf("provider %s requires HTTPS issuer, authorize and token URLs, an audience, and a keys file", p.ID)
	}

	issuer, _ := url.Parse(m.Issuer)
	authorize, _ := url.Parse(m.AuthorizeURL)
	token, _ := url.Parse(m.TokenURL)

	if issuer.Host != authorize.Host || issuer.Host != token.Host || token.RawQuery != "" || authorize.RawQuery != "" {
		return fmt.Errorf("provider %s authorize and token URLs must be on the issuer's host and carry no query", p.ID)
	}

	// Membership stays explicit: an account signs in only once bootstrap or a
	// library invitation has linked it.
	if p.AutoProvision || p.DefaultLibrary != "" || p.AllowLocalRecovery {
		return fmt.Errorf("provider %s cannot set auto_provision, default_library, or allow_local_recovery", p.ID)
	}

	return nil
}

// LoadManagedKeys reads a JSON Web Key Set of Ed25519 public keys, each with a
// unique key ID.
func LoadManagedKeys(path string) (map[string]ed25519.PublicKey, error) {
	//nolint:gosec // The keys file is owner-supplied deployment configuration.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read managed provider keys file")
	}

	if len(data) > 65536 {
		return nil, errors.New("managed provider keys file too large")
	}

	var set jose.JSONWebKeySet
	if err = json.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("decode managed provider keys: %w", err)
	}

	keys := map[string]ed25519.PublicKey{}

	for _, key := range set.Keys {
		public, ok := key.Key.(ed25519.PublicKey)
		if !ok || !key.IsPublic() || key.KeyID == "" || keys[key.KeyID] != nil ||
			(key.Algorithm != "" && key.Algorithm != string(jose.EdDSA)) || (key.Use != "" && key.Use != "sig") {
			return nil, errors.New("managed provider keys must be Ed25519 public signing keys with unique key IDs")
		}

		keys[key.KeyID] = public
	}

	if len(keys) == 0 {
		return nil, errors.New("managed provider keys file has no keys")
	}

	return keys, nil
}

// VerifyManagedGrant checks a grant's signature and claims for provider p at
// the instance's public origin. It does not record the grant as used.
func VerifyManagedGrant(raw string, p Provider, keys map[string]ed25519.PublicKey, origin string, now time.Time) (ManagedGrant, error) {
	var grant ManagedGrant

	if len(raw) > ManagedMaxGrant {
		return grant, identity.ErrCredentials
	}

	token, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(token.Headers) != 1 {
		return grant, identity.ErrCredentials
	}

	header := token.Headers[0]
	if kind, _ := header.ExtraHeaders[jose.HeaderType].(string); kind != ManagedGrantType {
		return grant, identity.ErrCredentials
	}

	key, ok := keys[header.KeyID]
	if !ok || token.Claims(key, &grant) != nil {
		return grant, identity.ErrCredentials
	}

	m := p.Managed
	if grant.ValidateWithLeeway(jwt.Expected{Issuer: m.Issuer, AnyAudience: jwt.Audience{m.Audience}, Time: now}, ManagedLeeway) != nil ||
		len(grant.Audience) != 1 || grant.ID == "" || len(grant.ID) > 256 || grant.Subject == "" || len(grant.Subject) > 256 ||
		grant.LocalUserID == "" || grant.LibraryID == "" || grant.IssuedAt == nil || grant.Expiry == nil || grant.Origin != origin || !NativeChallenge.MatchString(grant.CodeChallenge) {
		return grant, identity.ErrCredentials
	}

	if lifetime := grant.Expiry.Time().Sub(grant.IssuedAt.Time()); !now.Before(grant.Expiry.Time().Add(ManagedLeeway)) || grant.IssuedAt.Time().After(now.Add(ManagedLeeway)) || lifetime <= 0 || lifetime > managedMaxLifetime {
		return grant, identity.ErrCredentials
	}

	return grant, nil
}
