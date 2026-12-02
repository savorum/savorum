package sqlite

import (
	"errors"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/identity"
)

func TestUnlinkingAnIdentityRevokesWhatItsProviderGranted(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "self-service", true: "force"}[force], func(t *testing.T) {
			ctx := access.SystemContext(t.Context())
			s := openStore(ctx, t)

			admin, err := s.BootstrapAdmin(ctx, "admin", "Admin", "long administrator password")
			if err != nil {
				t.Fatal(err)
			}

			ctx = identity.WithPrincipal(ctx, admin)
			if _, err = s.db.ExecContext(ctx, `INSERT INTO auth_providers(id,kind,display_name,enabled) VALUES('company','oidc','company',1)`); err != nil {
				t.Fatal(err)
			}

			user, err := s.ResolveExternalIdentity(ctx, "company", "subject-one", "One", "", true, "default", access.Editor, "", "")
			if err != nil {
				t.Fatal(err)
			}

			if _, err = s.SetGroupMapping(ctx, identity.GroupMapping{ProviderID: "company", Group: "owners", LibraryID: "default", Role: access.Owner}); err != nil {
				t.Fatal(err)
			}

			if err = s.ReconcileProviderGroups(ctx, user.UserID, "company", []string{"owners"}); err != nil {
				t.Fatal(err)
			}

			// A second sign-in method keeps the account reachable after the unlink.
			if _, err = s.db.ExecContext(ctx, `INSERT INTO auth_providers(id,kind,display_name,enabled) VALUES('other','oidc','other',1)`); err != nil {
				t.Fatal(err)
			}

			if _, err = s.ResolveExternalIdentity(freshLinkContext(ctx, t, s, user.UserID), "other", "subject-two", "One", "", false, "", access.Viewer, "", user.UserID); err != nil {
				t.Fatal(err)
			}

			if _, err = s.db.ExecContext(ctx, `INSERT INTO personal_tokens(id,user_id,token_hash,name,created_at,expires_at,scopes,libraries,source_provider) VALUES('tok-company',?,'hash-company','company',unixepoch(),0,'[]','[]','company'),('tok-local',?,'hash-local','local',unixepoch(),0,'[]','[]','')`, user.UserID, user.UserID); err != nil {
				t.Fatal(err)
			}

			var identityID string
			if err = s.db.QueryRowContext(ctx, `SELECT id FROM identities WHERE user_id=? AND provider='company'`, user.UserID).Scan(&identityID); err != nil {
				t.Fatal(err)
			}

			actor := user
			if force {
				actor = admin
			}

			if err = s.UnlinkIdentity(identity.WithPrincipal(ctx, actor), actor.UserID, user.UserID, identityID, force); err != nil {
				t.Fatal(err)
			}

			userCtx := identity.WithPrincipal(ctx, user)
			if err = s.AuthorizeLibrary(userCtx, "default", access.Viewer); err == nil {
				t.Fatal("provider-derived membership survived unlink")
			}

			var revoked int
			if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM personal_tokens WHERE user_id=? AND revoked_at<>0`, user.UserID).Scan(&revoked); err != nil {
				t.Fatal(err)
			}

			if revoked != 1 {
				t.Fatalf("revoked tokens = %d, want only the provider's", revoked)
			}

			if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM personal_tokens WHERE id='tok-local' AND revoked_at=0`).Scan(&revoked); err != nil || revoked != 1 {
				t.Fatalf("unrelated token revoked: %d %v", revoked, err)
			}
		})
	}
}

func TestUnlinkingOneOfTwoIdentitiesAtAProviderKeepsItsGrants(t *testing.T) {
	ctx := access.SystemContext(t.Context())
	s := openStore(ctx, t)

	admin, err := s.BootstrapAdmin(ctx, "admin", "Admin", "long administrator password")
	if err != nil {
		t.Fatal(err)
	}

	ctx = identity.WithPrincipal(ctx, admin)
	if _, err = s.db.ExecContext(ctx, `INSERT INTO auth_providers(id,kind,display_name,enabled) VALUES('company','oidc','company',1)`); err != nil {
		t.Fatal(err)
	}

	user, err := s.ResolveExternalIdentity(ctx, "company", "subject-one", "One", "", true, "default", access.Editor, "", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = s.ResolveExternalIdentity(freshLinkContext(ctx, t, s, user.UserID), "company", "subject-two", "One", "", false, "", access.Viewer, "", user.UserID); err != nil {
		t.Fatal(err)
	}

	var identityID string
	if err = s.db.QueryRowContext(ctx, `SELECT id FROM identities WHERE user_id=? AND provider_subject='subject-one'`, user.UserID).Scan(&identityID); err != nil {
		t.Fatal(err)
	}

	if err = s.UnlinkIdentity(identity.WithPrincipal(ctx, user), user.UserID, user.UserID, identityID, false); err != nil {
		t.Fatal(err)
	}

	if err = s.AuthorizeLibrary(identity.WithPrincipal(ctx, user), "default", access.Editor); err != nil {
		t.Fatalf("grant removed while another identity at the provider remains: %v", err)
	}

	if err = s.UnlinkIdentity(identity.WithPrincipal(ctx, user), user.UserID, user.UserID, "999999", false); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("unknown identity: %v", err)
	}
}

func TestUnlinkingAnIdentityInvalidatesItsNativeGrants(t *testing.T) {
	ctx := access.SystemContext(t.Context())
	s := openStore(ctx, t)

	user, err := s.LocalPrincipal(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if err = s.RegisterProviders(ctx, []federation.Provider{{ID: "sso", Kind: "saml", DisplayName: "SSO"}}); err != nil {
		t.Fatal(err)
	}

	if _, err = s.db.ExecContext(ctx, `INSERT INTO identities(user_id,provider,provider_subject) VALUES(?,'sso','subject')`, user.UserID); err != nil {
		t.Fatal(err)
	}

	grant := federation.NativeGrant{UserID: user.UserID, Provider: "sso", Subject: "subject", Challenge: "challenge", RedirectURI: "savorum://auth/callback"}
	save := func(code string) {
		t.Helper()

		if e := s.SaveNativeGrant(ctx, code, grant, time.Now().Add(time.Minute)); e != nil {
			t.Fatal(e)
		}
	}
	save("before-unlink")

	var id string
	if err = s.db.QueryRowContext(ctx, `SELECT id FROM identities WHERE provider='sso'`).Scan(&id); err != nil {
		t.Fatal(err)
	}

	if err = s.UnlinkIdentity(ctx, user.UserID, user.UserID, id, true); err != nil {
		t.Fatal(err)
	}

	if _, _, err = s.RedeemNativeGrant(ctx, "before-unlink"); !errors.Is(err, identity.ErrCredentials) {
		t.Fatal("unlinked grant redeemed", err)
	}

	if _, err = s.db.ExecContext(ctx, `INSERT INTO identities(user_id,provider,provider_subject) VALUES(?,'sso','subject')`, user.UserID); err != nil {
		t.Fatal(err)
	}

	save("valid")

	got, _, err := s.RedeemNativeGrant(ctx, "valid")
	if err != nil || got.IdentityID == "" {
		t.Fatal(got, err)
	}

	if _, _, err = s.RedeemNativeGrant(ctx, "valid"); !errors.Is(err, identity.ErrCredentials) {
		t.Fatal("replay", err)
	}

	bound := identity.WithSessionIdentity(ctx, got.IdentityID)
	if _, err = s.CreateSession(bound, user.UserID, "sso", 0, 0); err != nil {
		t.Fatal("valid identity session", err)
	}

	if err = s.UnlinkIdentity(ctx, user.UserID, user.UserID, got.IdentityID, true); err != nil {
		t.Fatal(err)
	}

	if _, err = s.db.ExecContext(ctx, `INSERT INTO identities(user_id,provider,provider_subject) VALUES(?,'sso','subject')`, user.UserID); err != nil {
		t.Fatal(err)
	}

	if _, err = s.CreateSession(bound, user.UserID, "sso", 0, 0); !errors.Is(err, identity.ErrCredentials) {
		t.Fatal("unlink/relink revived redeemed authority", err)
	}

	grant.Subject = "missing"
	if err = s.SaveNativeGrant(ctx, "missing", grant, time.Now().Add(time.Minute)); !errors.Is(err, identity.ErrCredentials) {
		t.Fatal("missing identity issued grant", err)
	}
}
