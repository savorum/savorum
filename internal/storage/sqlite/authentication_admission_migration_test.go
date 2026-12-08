package sqlite

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

func TestAuthenticationAdmissionUpgradePreservesApprovedClientsAndActiveThrottles(t *testing.T) {
	ctx := access.SystemContext(t.Context())
	path := filepath.Join(t.TempDir(), "previous.db")

	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = legacy.Close() })

	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}

	partial := Stores(&DB{&core{db: &writerDB{raw: legacy}, dsn: path, path: path}})

	for _, step := range migrations {
		if step.version > 26 {
			break
		}

		if err := partial.applyMigration(ctx, step, step.version == 1); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := legacy.ExecContext(ctx, `
		INSERT INTO users(id,display_name,created_at,updated_at) VALUES ('owner','Owner',unixepoch(),unixepoch());
		INSERT INTO personal_tokens(id,user_id,token_hash,name,created_at,expires_at,scopes,libraries)
		VALUES ('grant','owner','fixture-hash','Assistant',unixepoch(),unixepoch()+300,'[]','[]');
		INSERT INTO assistant_clients(id,metadata,created_at) VALUES
			('approved','{"client_id":"approved","redirect_uris":["https://client.example/callback"]}',unixepoch()-172800),
			('abandoned','{"client_id":"abandoned"}',unixepoch()-172800);
		INSERT INTO assistant_connections(token_id,client_id,resource,expires_at,renewable)
		VALUES ('grant','approved','https://recipes.example/mcp',unixepoch()+300,1);
		INSERT INTO credential_rate_limits(key_hash,attempts,expires_at) VALUES (?,5,unixepoch()+900)`,
		tokenHash("recovery-account:owner")); err != nil {
		t.Fatal(err)
	}

	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	current, err := OpenStores(ctx, path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = current.Close() })

	approved, err := current.AssistantClient(ctx, "approved")
	if err != nil || len(approved.RedirectURIs) != 1 || approved.RedirectURIs[0] != "https://client.example/callback" {
		t.Fatalf("older authorized client could not reconnect after upgrade: %+v, %v", approved, err)
	}

	if _, err := current.AssistantClient(ctx, "abandoned"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("older abandoned client could still authorize: %v", err)
	}

	if err := current.CredentialRateLimit(ctx, "recovery-account", "owner", 5); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("already throttled credentials bypassed the limiter after upgrade: %v", err)
	}
}
