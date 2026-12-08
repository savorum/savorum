package app_test

import (
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/app"
	"github.com/savorum/savorum/internal/webhook"
)

func TestWebhookSubscriptionsAreManagedAndTested(t *testing.T) {
	t.Parallel()

	for _, scope := range []struct{ path, event string }{{"/api/v1/webhooks", "recipe.created"}, {"/api/v1/instance-webhooks", "user.disabled"}} {
		t.Run(scope.path, func(t *testing.T) {
			t.Parallel()

			var keyDir string

			h := newHarnessWith(t, func(options *app.Options) {
				keyDir = options.WebhookDirectory
				options.WebhookPolicy.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
			})

			subscription := map[string]any{"name": "Hook", "url": "https://127.0.0.1/hook", "event_types": []string{scope.event}, "enabled": true}
			created := h.send(http.MethodPost, scope.path, subscription, http.StatusCreated)
			id := decode[struct {
				Subscription struct {
					ID string `json:"id"`
				} `json:"subscription"`
			}](t, created).Subscription.ID
			path := scope.path + "/" + id

			h.send(http.MethodGet, scope.path, nil, http.StatusOK)
			h.send(http.MethodGet, path, nil, http.StatusOK)

			subscription["name"] = "Renamed hook"
			updated := h.send(http.MethodPut, path, subscription, http.StatusOK, "If-Match", created.Header().Get("ETag"))
			h.send(http.MethodPost, path+"/rotate-secret", nil, http.StatusOK, "If-Match", updated.Header().Get("ETag"))

			beforeDelivery := h.send(http.MethodGet, path, nil, http.StatusOK)
			removeWebhookSigningKey(t, h, keyDir, id)

			h.send(http.MethodPost, path+"/test", nil, http.StatusAccepted)

			deliveries := h.send(http.MethodGet, path+"/deliveries", nil, http.StatusOK)
			delivery := decode[[]struct {
				ID string `json:"id"`
			}](t, deliveries)[0].ID

			deliveryPath := path + "/deliveries/" + delivery
			waitForFailedWebhookDelivery(t, h, deliveryPath, 1)

			h.send(http.MethodDelete, path, nil, http.StatusPreconditionFailed, "If-Match", beforeDelivery.Header().Get("ETag"))

			current := h.send(http.MethodGet, path, nil, http.StatusOK)
			h.send(http.MethodDelete, path, nil, http.StatusNoContent, "If-Match", current.Header().Get("ETag"))
		})
	}
}

func removeWebhookSigningKey(t *testing.T, h *harness, keyDir, id string) {
	t.Helper()
	// A missing signing key makes the worker record a terminal failure before sending.
	stored, err := h.store.DeliveryWebhook(access.SystemContext(t.Context()), id)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(keyDir, stored.SecretRef)); err != nil {
		t.Fatal(err)
	}
}

func waitForFailedWebhookDelivery(t *testing.T, h *harness, path string, attempts int) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)

	for {
		detail := decode[webhook.Detail](t, h.send(http.MethodGet, path, nil, http.StatusOK))
		if detail.Delivery.State == "failed" && detail.Delivery.Attempts == attempts {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("%s: state %q, attempts %d, want %d", path, detail.Delivery.State, detail.Delivery.Attempts, attempts)
		}

		time.Sleep(25 * time.Millisecond)
	}
}
