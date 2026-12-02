package sqlite

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

// publicStorage runs before a principal exists: sign-in and federation
// handshakes, credential resolution, assistant client registration, and
// public instance reads. Their arguments carry the credential.
var publicStorage = []string{
	"AccountStore.AssistantClient",
	"AccountStore.AssistantRequest",
	"AccountStore.Authenticate",
	"AccountStore.AuthenticateRecovery",
	"AccountStore.BindFederationIssuer",
	"AccountStore.CheckCSRF",
	"AccountStore.ClaimFederationAssertion",
	"AccountStore.ConsumeFederationTransaction",
	"AccountStore.ConsumeNativeLinkTicket",
	"AccountStore.CreateAssistantRequest",
	"AccountStore.CreateSession",
	"AccountStore.CredentialRateLimit",
	"AccountStore.ExchangeAssistantCredential",
	"AccountStore.FederationLinkSessionActive",
	"AccountStore.LocalPrincipal",
	"AccountStore.Passkeys",
	"AccountStore.PreviewInvitation",
	"AccountStore.ReconcileProviderGroups",
	"AccountStore.RecordAuthenticationFailure",
	"AccountStore.RedeemNativeGrant",
	"AccountStore.RedeemNativeLinkGrant",
	"AccountStore.RegisterAssistantClient",
	"AccountStore.RegisterInvitedLocalUser",
	"AccountStore.RegisterProviders",
	"AccountStore.ResolveExternalIdentity",
	"AccountStore.ResolveManagedIdentity",
	"AccountStore.ResolvePersonalToken",
	"AccountStore.ResolveSession",
	"AccountStore.RevokeSession",
	"AccountStore.SaveFederationTransaction",
	"AccountStore.SaveNativeGrant",
	"AccountStore.SaveNativeLinkGrant",
	"AccountStore.SaveNativeLinkTicket",
	"AccountStore.SaveWebAuthnCeremony",
	"AccountStore.TakeWebAuthnCeremony",
	"AccountStore.UpdatePasskeyCredential",
	"AccountStore.User",
	"InstanceStore.HostingTenant",
	"InstanceStore.InstanceID",
	"InstanceStore.LoadInstanceSettings",
	"IntegrationStore.LocalPrincipal",
	"PlanningStore.ResolveCalendarFeed",
}

// systemStorage serves workers, the operator socket and maintenance commands.
var systemStorage = []string{
	"AccountStore.BootstrapAdmin",
	"AccountStore.EstablishLocalPassword",
	"AccountStore.RecoverPassword",
	"AssetStore.DeleteOrphanedAsset",
	"AssetStore.ListOrphanedAssets",
	"AssetStore.ListStoredAssets",
	"AssetStore.StoredAssetExists",
	"InstanceStore.BootstrapHosting",
	"InstanceStore.BootstrapHostingMember",
	"InstanceStore.CheckHostedOwner",
	"InstanceStore.EraseHostedUser",
	"InstanceStore.ReleaseHosting",
	"InstanceStore.RevokeHostedMember",
	"IntegrationStore.DeliveryWebhook",
	"IntegrationStore.DueWebhookDeliveries",
	"IntegrationStore.EnqueueWebhookEvents",
	"IntegrationStore.ExpireAutomationJobs",
	"IntegrationStore.FailAutomationJob",
	"IntegrationStore.FinishWebhookAttempt",
	"IntegrationStore.InterruptImportJobs",
	"IntegrationStore.PendingAutomationJobs",
	"IntegrationStore.RecoverAutomationJobs",
}

func TestStorageRefusesAnonymousCallers(t *testing.T) {
	methods := storageMethods(OpenTestStore(access.SystemContext(t.Context()), t))
	anonymous := access.WithLibrary(t.Context(), "default")

	for _, name := range slices.Sorted(maps.Keys(methods)) {
		if slices.Contains(publicStorage, name) {
			continue
		}

		if err := methods[name](anonymous); !errors.Is(err, access.ErrForbidden) {
			t.Errorf("%s error = %v, want forbidden", name, err)
		}
	}

	for _, name := range publicStorage {
		if methods[name] == nil {
			t.Errorf("public method %s does not exist", name)
		}
	}
}

func TestSystemStorageRefusesPrincipals(t *testing.T) {
	system := access.SystemContext(t.Context())
	methods := storageMethods(OpenTestStore(system, t))
	administrator := identity.WithPrincipal(access.WithLibrary(system, "default"), identity.Principal{UserID: "administrator", InstanceAdmin: true})

	for _, name := range systemStorage {
		call := methods[name]
		if call == nil {
			t.Errorf("system method %s does not exist", name)
			continue
		}

		if err := call(administrator); !errors.Is(err, access.ErrForbidden) {
			t.Errorf("%s error = %v, want forbidden", name, err)
		}
	}
}

// storageMethods binds every exported method that takes a context first to
// zero values for its remaining arguments.
func storageMethods(store *Store) map[string]func(context.Context) error {
	contextType := reflect.TypeFor[context.Context]()
	methods := map[string]func(context.Context) error{}

	for _, domain := range []any{store.LibraryStore, store.AssetStore, store.AccountStore, store.InstanceStore, store.PlanningStore, store.IntegrationStore} {
		value := reflect.ValueOf(domain)
		for i := range value.NumMethod() {
			fn := value.Method(i)

			signature := fn.Type()
			if signature.NumIn() == 0 || signature.In(0) != contextType {
				continue
			}

			args := make([]reflect.Value, signature.NumIn())
			for j := 1; j < len(args); j++ {
				if in := signature.In(j); in.Kind() == reflect.Pointer {
					args[j] = reflect.New(in.Elem())
				} else {
					args[j] = reflect.Zero(in)
				}
			}

			if signature.IsVariadic() {
				args = args[:len(args)-1]
			}

			methods[value.Type().Elem().Name()+"."+value.Type().Method(i).Name] = func(ctx context.Context) error {
				args[0] = reflect.ValueOf(ctx)
				for _, out := range fn.Call(args) {
					if err, ok := reflect.TypeAssert[error](out); ok && err != nil {
						return err
					}
				}

				return nil
			}
		}
	}

	return methods
}
