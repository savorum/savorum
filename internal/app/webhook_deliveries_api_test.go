package app_test

import (
	"net/http"
	"net/netip"
	"testing"

	"github.com/savorum/savorum/internal/app"
	"github.com/savorum/savorum/internal/webhook"
)

func TestFinishedWebhookDeliveriesAreRetried(t *testing.T) {
	t.Parallel()

	var keyDir string

	h := newHarnessWith(t, func(options *app.Options) {
		keyDir = options.WebhookDirectory
		options.WebhookPolicy.TrustedNetworks = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	})

	for _, scope := range []struct{ path, event string }{{"/api/v1/webhooks", "recipe.created"}, {"/api/v1/instance-webhooks", "user.disabled"}} {
		created := h.send(http.MethodPost, scope.path, map[string]any{"name": "Hook", "url": "https://127.0.0.1/hook", "event_types": []string{scope.event}, "enabled": true}, http.StatusCreated)
		id := decode[struct {
			Subscription struct {
				ID string `json:"id"`
			} `json:"subscription"`
		}](t, created).Subscription.ID
		path := scope.path + "/" + id
		removeWebhookSigningKey(t, h, keyDir, id)

		h.send(http.MethodPost, path+"/test", nil, http.StatusAccepted)

		delivery := decode[[]webhook.Delivery](t, h.send(http.MethodGet, path+"/deliveries", nil, http.StatusOK))[0]

		deliveryPath := path + "/deliveries/" + delivery.ID
		waitForFailedWebhookDelivery(t, h, deliveryPath, 1)
		h.send(http.MethodPost, deliveryPath+"/redeliver", nil, http.StatusAccepted)
		waitForFailedWebhookDelivery(t, h, deliveryPath, 2)
	}
}
