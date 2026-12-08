package sqlite

import (
	"errors"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

func TestRecoveryLimiterSaturationLeavesOtherAuthenticationAvailable(t *testing.T) {
	ctx := access.SystemContext(t.Context())
	s := openStore(ctx, t)

	const recovery = "recovery-account"

	if err := s.CredentialRateLimit(ctx, recovery, "existing", 2); err != nil {
		t.Fatal(err)
	}

	if _, err := s.db.ExecContext(ctx, `
		WITH RECURSIVE slots(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM slots WHERE n<?)
		INSERT INTO credential_rate_limits(key_hash,attempts,expires_at,bucket)
		SELECT 'fixture-'||n,1,unixepoch()+900,? FROM slots`, credentialRateLimitBucketSize-1, recovery); err != nil {
		t.Fatal(err)
	}

	if err := s.CredentialRateLimit(ctx, recovery, "new", 2); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("full recovery limiter admitted a new key: %v", err)
	}

	if err := s.CredentialRateLimit(ctx, recovery, "existing", 2); err != nil {
		t.Fatalf("full recovery limiter blocked an existing key: %v", err)
	}

	if err := s.CredentialRateLimit(ctx, recovery, "existing", 2); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("full recovery limiter stopped counting attempts: %v", err)
	}

	if err := s.CredentialRateLimit(ctx, "passkey-client", "192.0.2.1", 60); err != nil {
		t.Fatalf("full recovery limiter blocked passkey authentication: %v", err)
	}
}
