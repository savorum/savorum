package sqlite

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/hosting"
	"github.com/savorum/savorum/internal/identity"
)

func openReleasedDatabase(t *testing.T) *Store {
	t.Helper()

	data, err := os.ReadFile("testdata/migrations/0.3.0.db")
	if err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = root.Close() })

	if err = root.WriteFile("released.db", data, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := OpenStores(access.SystemContext(t.Context()), filepath.Join(directory, "released.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	return s
}

func TestReleasedDatabaseUpgradeStaysSelfHosted(t *testing.T) {
	s := openReleasedDatabase(t)

	if _, err := s.HostingTenant(access.SystemContext(t.Context())); !errors.Is(err, hosting.ErrNotHosted) {
		t.Fatalf("upgrade enabled hosting: %v", err)
	}

	var mismatch *hosting.MismatchError
	if _, err := s.BootstrapHosting(access.SystemContext(t.Context()), testBootstrap()); !errors.As(err, &mismatch) {
		t.Fatalf("hosting bootstrap claimed an upgraded installation: %v", err)
	}
}

func TestReleasedDatabaseUpgradePreservesNativeSignIn(t *testing.T) {
	s := openReleasedDatabase(t)

	user, browser, err := s.ResolveSession(access.SystemContext(t.Context()), "fixture-browser-token")
	if err != nil || user.DisplayName != "Release fixture" || browser.ID != "fixture-browser" || browser.BrowserHandoff {
		t.Fatalf("browser session changed during upgrade: %+v %+v %v", user, browser, err)
	}

	payload, err := s.ConsumeFederationTransaction(access.SystemContext(t.Context()), "fixture-state", "fixture-oidc", "fixture-browser-binding")
	if err != nil || payload != `{"nonce":"fixture-nonce"}` {
		t.Fatalf("pending provider transaction changed during upgrade: %q %v", payload, err)
	}

	grant, principal, err := s.RedeemNativeGrant(access.SystemContext(t.Context()), "fixture-native-code")
	if err != nil || principal.UserID != user.UserID || grant.Provider != "fixture-oidc" || grant.IdentityID != "fixture-identity" || grant.SourceSessionID != "" || grant.Challenge != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || grant.RedirectURI != "savorum://auth/callback" {
		t.Fatalf("pending native grant changed during upgrade: %+v %+v %v", grant, principal, err)
	}

	if _, _, err = s.RedeemNativeGrant(access.SystemContext(t.Context()), "fixture-native-code"); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("native grant replay accepted: %v", err)
	}

	app, err := s.CreateSession(identity.WithBrowserSession(access.SystemContext(t.Context()), browser.ID), user.UserID, browser.Provider, 0, 0)
	if err != nil || !app.BrowserHandoff {
		t.Fatalf("browser session handoff failed after upgrade: %+v %v", app, err)
	}

	if _, _, err = s.ResolveSession(access.SystemContext(t.Context()), "fixture-browser-token"); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("browser session remains active after handoff: %v", err)
	}
}
