package federation_test

import (
	"crypto/mldsa"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/savorum/savorum/internal/federation"
)

// Cloud signs a session grant valid for one minute from its own clock, and
// Core checks it against Core's clock, which may differ by up to the leeway.
func TestSessionGrantsFromASkewedCloudClock(t *testing.T) {
	const origin = "https://household.example"

	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}

	public := private.PublicKey()

	provider := federation.Provider{ID: "cloud", Managed: &federation.ManagedConfig{Issuer: "https://cloud.example", Audience: "hh_skew"}}
	keys := map[string]*mldsa.PublicKey{"cloud-1": public}
	core := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)

	grant := func(t *testing.T, signed time.Time) string {
		t.Helper()

		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.MLDSA65, Key: private}, (&jose.SignerOptions{}).WithType(federation.ManagedGrantType).WithHeader("kid", "cloud-1"))
		if err != nil {
			t.Fatal(err)
		}

		raw, err := jwt.Signed(signer).Claims(federation.ManagedGrant{
			Issuer: "https://cloud.example", Subject: "acct_skew", Audience: jwt.Audience{"hh_skew"}, ID: rand.Text(),
			IssuedAt: jwt.NewNumericDate(signed), NotBefore: jwt.NewNumericDate(signed), Expiry: jwt.NewNumericDate(signed.Add(time.Minute)),
			Origin: origin, CodeChallenge: strings.Repeat("A", 43), LocalUserID: "user_skew", LibraryID: "library_skew",
		}).Serialize()
		if err != nil {
			t.Fatal(err)
		}

		return raw
	}

	for name, test := range map[string]struct {
		cloudAhead time.Duration
		accepted   bool
	}{
		"ahead within the leeway":           {federation.ManagedLeeway - time.Second, true},
		"ahead beyond the leeway":           {federation.ManagedLeeway + time.Second, false},
		"behind, expired within the leeway": {-(time.Minute + federation.ManagedLeeway - time.Second), true},
		"behind, expired beyond the leeway": {-(time.Minute + federation.ManagedLeeway + time.Second), false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := federation.VerifyManagedGrant(grant(t, core.Add(test.cloudAhead)), provider, keys, origin, core)
			if (err == nil) != test.accepted {
				t.Fatalf("a grant from a Cloud clock %v ahead: %v", test.cloudAhead, err)
			}
		})
	}
}
