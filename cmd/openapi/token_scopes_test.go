package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// closedToTokens are the operations no personal API token may call.
var closedToTokens = map[string]bool{
	"accept-library-invitation":          true,
	"begin-managed-browser-login":        true,
	"begin-native-browser-login":         true,
	"begin-native-provider-login":        true,
	"begin-passkey-login":                true,
	"begin-passkey-registration":         true,
	"begin-provider-login":               true,
	"change-account-password":            true,
	"complete-native-browser-login":      true,
	"complete-oidc-login":                true,
	"complete-saml-login":                true,
	"create-account-token":               true,
	"create-calendar-feed":               true,
	"create-instance-webhook":            true,
	"create-instance-webhook-redelivery": true,
	"create-instance-webhook-test":       true,
	"create-library":                     true,
	"create-library-invitation":          true,
	"create-native-link-ticket":          true,
	"create-user":                        true,
	"create-webhook":                     true,
	"create-webhook-redelivery":          true,
	"create-webhook-test":                true,
	"delete-calendar-feed":               true,
	"delete-connect":                     true,
	"delete-current-account":             true,
	"delete-instance-webhook":            true,
	"delete-library":                     true,
	"delete-webhook":                     true,
	"empty-trash":                        true,
	"finish-managed-native-login":        true,
	"finish-native-provider-link":        true,
	"finish-native-provider-login":       true,
	"finish-passkey-login":               true,
	"finish-passkey-registration":        true,
	"force-unlink-sign-in-method":        true,
	"generate-recovery-codes":            true,
	"get-assistant-authorization":        true,
	"get-connect":                        true,
	"get-current-account":                true,
	"get-current-user-preferences":       true,
	"get-health":                         true,
	"get-instance-configuration":         true,
	"get-instance-webhook":               true,
	"get-instance-webhook-delivery":      true,
	"get-recovery-status":                true,
	"get-saml-metadata":                  true,
	"get-storage-status":                 true,
	"get-webhook":                        true,
	"get-webhook-delivery":               true,
	"list-account-sessions":              true,
	"list-account-tokens":                true,
	"list-assistant-connections":         true,
	"list-audit-events":                  true,
	"list-authentication-providers":      true,
	"list-calendar-feeds":                true,
	"list-instance-webhook-deliveries":   true,
	"list-instance-webhooks":             true,
	"list-library-invitations":           true,
	"list-library-members":               true,
	"list-managed-user-sign-in-methods":  true,
	"list-passkeys":                      true,
	"list-provider-dependent-users":      true,
	"list-provider-group-mappings":       true,
	"list-recipe-references":             true,
	"list-sign-in-methods":               true,
	"list-users":                         true,
	"list-webhook-deliveries":            true,
	"list-webhooks":                      true,
	"login-account":                      true,
	"login-recovery-code":                true,
	"logout-account":                     true,
	"preview-library-invitation":         true,
	"recover-library-owner":              true,
	"register-invited-local-account":     true,
	"remove-library-member":              true,
	"remove-provider-group-mapping":      true,
	"rename-passkey":                     true,
	"replace-connect":                    true,
	"replace-current-user-preferences":   true,
	"replace-instance-webhook-secret":    true,
	"replace-webhook-secret":             true,
	"revoke-account-session":             true,
	"revoke-account-token":               true,
	"revoke-assistant-connection":        true,
	"revoke-library-invitation":          true,
	"revoke-other-account-sessions":      true,
	"revoke-passkey":                     true,
	"rotate-calendar-feed":               true,
	"select-current-library":             true,
	"set-library-member":                 true,
	"set-provider-group-mapping":         true,
	"unlink-sign-in-method":              true,
	"update-assistant-authorization":     true,
	"update-current-account":             true,
	"update-instance-webhook":            true,
	"update-user":                        true,
	"update-webhook":                     true,
}

func TestEveryOperationDeclaresATokenScopeOrIsClosedToTokens(t *testing.T) {
	t.Parallel()

	routes, definition, err := schemaRoutes()
	if err != nil {
		t.Fatal(err)
	}

	document := definition.OpenAPI()
	seen := map[string]bool{}

	for _, path := range slices.Sorted(maps.Keys(document.Paths)) {
		item := document.Paths[path]
		for _, operation := range []*huma.Operation{item.Get, item.Head, item.Post, item.Put, item.Patch, item.Delete, item.Options} {
			if operation == nil {
				continue
			}

			seen[operation.OperationID] = true
			route, _ := routes.Lookup(operation.Method, operation.Path)

			switch {
			case route.Scope == "" && !closedToTokens[operation.OperationID]:
				t.Errorf("%s %s (%s) declares no token scope; declare one with routecatalog.ScopeOperation or list it in closedToTokens", operation.Method, path, operation.OperationID)
			case route.Scope != "" && closedToTokens[operation.OperationID]:
				t.Errorf("%s %s (%s) declares token scope %s and is listed in closedToTokens", operation.Method, path, operation.OperationID, route.Scope)
			}
		}
	}

	for id := range closedToTokens {
		if !seen[id] {
			t.Errorf("closedToTokens lists %s, which the API does not have", id)
		}
	}
}
