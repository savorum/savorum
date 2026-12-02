package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/hosting"
	"github.com/savorum/savorum/internal/identity"
)

func hostedMember(t *testing.T) (*Store, context.Context, hosting.Result, hosting.MemberAuthority) {
	t.Helper()
	s := openStore(access.SystemContext(t.Context()), t)

	owner, err := s.BootstrapHosting(access.SystemContext(t.Context()), testBootstrap())
	if err != nil {
		t.Fatal(err)
	}

	ownerCtx := identity.WithPrincipal(access.SystemContext(t.Context()), identity.Principal{UserID: owner.OwnerUserID, InstanceAdmin: true})

	_, token, err := s.CreateInvitation(ownerCtx, owner.LibraryID, access.Viewer, "", 1)
	if err != nil {
		t.Fatal(err)
	}

	member, err := s.BootstrapHostingMember(access.SystemContext(t.Context()), hosting.MemberRequest{OperationID: "member", TenantID: owner.TenantID, Subject: "acct_member", DisplayName: "Member", InvitationToken: token})
	if err != nil {
		t.Fatal(err)
	}

	return s, ownerCtx, owner, hosting.MemberAuthority{OperationID: "revoke_1", TenantID: owner.TenantID, BootstrapID: "boot_1", Subject: "acct_member", UserID: member.UserID, LibraryID: member.LibraryID}
}

func TestDisabledProviderTokensRemainRevokedAfterReenabling(t *testing.T) {
	s := openStore(access.SystemContext(t.Context()), t)

	owner, err := s.BootstrapHosting(access.SystemContext(t.Context()), testBootstrap())
	if err != nil {
		t.Fatal(err)
	}

	ctx := identity.WithPrincipal(access.SystemContext(t.Context()), identity.Principal{UserID: owner.OwnerUserID, Method: "cloud"})

	grant, err := s.CreatePersonalToken(ctx, identity.TokenRequest{Name: "integration", Scopes: []string{"recipes:read"}}, identity.TokenPolicy{})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.RegisterProviders(access.SystemContext(t.Context()), nil); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.ResolvePersonalToken(access.SystemContext(t.Context()), grant.Secret); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("disabled provider token survived: %v", err)
	}

	if err := s.RegisterProviders(access.SystemContext(t.Context()), []federation.Provider{{ID: "cloud", Kind: "managed", DisplayName: "Hosting", Managed: &federation.ManagedConfig{Issuer: testBootstrap().Issuer}}}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.ResolvePersonalToken(access.SystemContext(t.Context()), grant.Secret); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("reenabling resurrected token: %v", err)
	}
}

func TestHostedMemberRevocationIsExactIdempotentAndRemovesAllLibraryAccess(t *testing.T) {
	s, ownerCtx, _, m := hostedMember(t)

	session, err := s.CreateSession(access.SystemContext(t.Context()), m.UserID, "cloud", 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	p, _, err := s.ResolveSession(access.SystemContext(t.Context()), session.Token)
	if err != nil {
		t.Fatal(err)
	}

	memberCtx := identity.WithPrincipal(access.SystemContext(t.Context()), p)

	grant, err := s.CreatePersonalToken(memberCtx, identity.TokenRequest{Name: "integration", Scopes: []string{"recipes:read"}}, identity.TokenPolicy{})
	if err != nil {
		t.Fatal(err)
	}

	other, err := s.CreateLibrary(ownerCtx, "Other")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetLibraryMember(ownerCtx, other.ID, m.UserID, access.Viewer, false); err != nil {
		t.Fatal(err)
	}

	bad := m

	bad.Subject = "another-account"
	if !errors.Is(s.RevokeHostedMember(access.SystemContext(t.Context()), bad), identity.ErrConflict) {
		t.Fatal("wrong identity revoked")
	}

	if err := s.RevokeHostedMember(access.SystemContext(t.Context()), m); err != nil {
		t.Fatal(err)
	}

	if err := s.RevokeHostedMember(access.SystemContext(t.Context()), m); err != nil {
		t.Fatalf("retry: %v", err)
	}

	bad = m
	bad.OperationID = m.OperationID

	bad.BootstrapID = "other"
	if !errors.Is(s.RevokeHostedMember(access.SystemContext(t.Context()), bad), identity.ErrConflict) {
		t.Fatal("mismatched retry accepted")
	}

	if _, _, err := s.ResolveSession(access.SystemContext(t.Context()), session.Token); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("session survived: %v", err)
	}

	if _, _, err := s.ResolvePersonalToken(access.SystemContext(t.Context()), grant.Secret); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("token survived: %v", err)
	}

	if _, err := s.CreateSession(access.SystemContext(t.Context()), m.UserID, "cloud", 0, 0); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("managed sign-in survived: %v", err)
	}

	if err := s.AuthorizeLibrary(memberCtx, m.LibraryID, access.Viewer); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("membership survived: %v", err)
	}

	if err := s.AuthorizeLibrary(memberCtx, other.ID, access.Viewer); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("additional library access survived: %v", err)
	}

	user, err := s.User(access.SystemContext(t.Context()), m.UserID)
	if err != nil || user.Status != "disabled" {
		t.Fatal("revoked user can authenticate with other credentials", err)
	}

	if _, err := s.CreatePersonalToken(memberCtx, identity.TokenRequest{Name: "stale request", Scopes: []string{"recipes:read"}, Libraries: []string{other.ID}}, identity.TokenPolicy{}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("revoked identity minted token: %v", err)
	}
}

func TestHostingOwnershipRequiresAdminAndInitialLibraryOwner(t *testing.T) {
	s, ownerCtx, owner, m := hostedMember(t)
	if !errors.Is(s.CheckHostedOwner(access.SystemContext(t.Context()), m), identity.ErrConflict) {
		t.Fatal("viewer eligible")
	}

	if err := s.SetLibraryMember(ownerCtx, m.LibraryID, m.UserID, access.Owner, false); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(s.CheckHostedOwner(access.SystemContext(t.Context()), m), identity.ErrConflict) {
		t.Fatal("non-administrator eligible")
	}

	if _, err := s.db.ExecContext(access.SystemContext(t.Context()), `UPDATE users SET instance_admin=1 WHERE id=?`, m.UserID); err != nil {
		t.Fatal(err)
	}

	if err := s.CheckHostedOwner(access.SystemContext(t.Context()), m); err != nil {
		t.Fatal(err)
	}

	if err := s.SetLibraryMember(ownerCtx, m.LibraryID, m.UserID, access.Viewer, false); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(s.CheckHostedOwner(access.SystemContext(t.Context()), m), identity.ErrConflict) {
		t.Fatal("downgraded owner eligible")
	}

	original := m
	original.UserID = owner.OwnerUserID

	original.Subject = "acct_owner"
	if err := s.RevokeHostedMember(access.SystemContext(t.Context()), original); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("last owner removed: %v", err)
	}
}

func TestHostingReleaseRevokesManagedTokensAndPreservesLocalTokens(t *testing.T) {
	s := openStore(access.SystemContext(t.Context()), t)

	owner, err := s.BootstrapHosting(access.SystemContext(t.Context()), testBootstrap())
	if err != nil {
		t.Fatal(err)
	}

	managedCtx := identity.WithPrincipal(access.SystemContext(t.Context()), identity.Principal{UserID: owner.OwnerUserID, Method: "cloud"})
	request := identity.TokenRequest{Name: "managed", Scopes: []string{"recipes:read"}}

	managed, err := s.CreatePersonalToken(managedCtx, request, identity.TokenPolicy{})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.EstablishLocalPassword(access.SystemContext(t.Context()), owner.OwnerUserID, "owner", "long passphrase for owner"); err != nil {
		t.Fatal(err)
	}

	localCtx := identity.WithPrincipal(access.SystemContext(t.Context()), identity.Principal{UserID: owner.OwnerUserID, Method: "local"})

	local, err := s.CreatePersonalToken(localCtx, request, identity.TokenPolicy{})
	if err != nil {
		t.Fatal(err)
	}

	principal, _, err := s.ResolvePersonalToken(access.SystemContext(t.Context()), managed.Secret)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ReleaseHosting(access.SystemContext(t.Context())); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.ResolvePersonalToken(access.SystemContext(t.Context()), managed.Secret); !errors.Is(err, identity.ErrCredentials) {
		t.Fatalf("managed token survived: %v", err)
	}

	if err := s.AuthorizeLibrary(identity.WithPrincipal(access.SystemContext(t.Context()), principal), owner.LibraryID, access.Viewer); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("cached token survived: %v", err)
	}

	if _, _, err := s.ResolvePersonalToken(access.SystemContext(t.Context()), local.Secret); err != nil {
		t.Fatalf("local token revoked: %v", err)
	}
}

func TestHostedRemovalPreservesSoleOwnerOfAdditionalLibrary(t *testing.T) {
	s, ownerCtx, _, member := hostedMember(t)

	other, err := s.CreateLibrary(ownerCtx, "Member library")
	if err != nil {
		t.Fatal(err)
	}

	if err = s.SetLibraryMember(ownerCtx, other.ID, member.UserID, access.Owner, false); err != nil {
		t.Fatal(err)
	}

	if _, err = s.db.ExecContext(access.SystemContext(t.Context()), `DELETE FROM library_memberships WHERE library_id=? AND user_id<>?`, other.ID, member.UserID); err != nil {
		t.Fatal(err)
	}

	if err = s.RevokeHostedMember(access.SystemContext(t.Context()), member); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("sole owner removed", err)
	}

	user, err := s.User(access.SystemContext(t.Context()), member.UserID)
	if err != nil || user.Status != "active" {
		t.Fatal("failed removal disabled account", err)
	}
}

func TestHostedScopedGrantUsesExistingIdentityAndAllowsSignInFallback(t *testing.T) {
	s, ownerCtx, owner, member := hostedMember(t)

	other, err := s.CreateLibrary(ownerCtx, "Additional")
	if err != nil {
		t.Fatal(err)
	}

	request := hosting.MemberRequest{OperationID: "scoped_member", TenantID: owner.TenantID, Subject: member.Subject, DisplayName: "Member", Issuer: testBootstrap().Issuer, BootstrapID: "boot_1", OwnerSubject: testBootstrap().Owner.Subject, OwnerUserID: owner.OwnerUserID, LibraryID: other.ID, Role: "editor"}

	result, err := s.BootstrapHostingMember(access.SystemContext(t.Context()), request)
	if err != nil || result.UserID != member.UserID || result.LibraryID != other.ID {
		t.Fatal("scoped admission failed", err)
	}

	if _, err = s.db.ExecContext(access.SystemContext(t.Context()), `DELETE FROM library_memberships WHERE user_id=? AND library_id=?`, member.UserID, member.LibraryID); err != nil {
		t.Fatal(err)
	}

	if _, err = s.ResolveManagedIdentity(access.SystemContext(t.Context()), "cloud", member.Subject, member.UserID, member.LibraryID); !errors.Is(err, identity.ErrCredentials) {
		t.Fatal("missing library accepted", err)
	}

	if _, err = s.ResolveManagedIdentity(access.SystemContext(t.Context()), "cloud", member.Subject, member.UserID, ""); err != nil {
		t.Fatal("remaining membership rejected", err)
	}
}
