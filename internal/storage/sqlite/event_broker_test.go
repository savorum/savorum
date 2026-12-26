package sqlite

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/event"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/meal"
	"github.com/savorum/savorum/internal/pantry"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/shopping"
	"github.com/savorum/savorum/internal/webhook"
)

func TestEventBrokerWakeupsRollbackIsolationAndLibraryScoping(t *testing.T) {
	s, ctx, recipes := integrationFixture(t)

	otherLib, err := s.CreateLibrary(ctx, "Second Library")
	if err != nil {
		t.Fatal(err)
	}

	otherCtx := access.WithLibrary(ctx, otherLib.ID)

	defaultSub, err := s.SubscribeEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer defaultSub.Close()

	otherSub, err := s.SubscribeEvents(otherCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer otherSub.Close()

	defaultPage, err := defaultSub.ReadEvents(ctx, "", 100)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := otherSub.ReadEvents(otherCtx, "", 100); err != nil {
		t.Fatal(err)
	}

	// Rolled-back domain event must never wake subscribers.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := appendDomainEvent(ctx, tx, "recipe.updated", "default", "recipe", "rolled-back", event.Payload{Revision: 1}); err != nil {
		t.Fatal(err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 120*time.Millisecond)
	err = defaultSub.Wait(waitCtx)

	cancel()

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("rolled-back event woke subscriber: %v", err)
	}

	// Committed event on "default" wakes defaultSub in <50ms and does not wake otherSub.
	defaultWoke := make(chan time.Duration, 1)

	go func() {
		start := time.Now()

		waitCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		if err := defaultSub.Wait(waitCtx); err == nil {
			defaultWoke <- time.Since(start)
		} else {
			defaultWoke <- -1
		}
	}()

	time.Sleep(15 * time.Millisecond)

	commitStart := time.Now()

	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := appendDomainEvent(ctx, tx, "recipe.updated", "default", "recipe", "committed-1", event.Payload{Revision: 2}); err != nil {
		t.Fatal(err)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	select {
	case waited := <-defaultWoke:
		if waited < 0 {
			t.Fatal("default subscriber did not wake on committed event")
		}

		delivery := time.Since(commitStart)
		if delivery >= 50*time.Millisecond {
			t.Fatalf("commit-to-wakeup latency = %v, want < 50ms", delivery)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for default subscriber wake-up")
	}

	nextPage, err := defaultSub.ReadEvents(ctx, defaultPage.Cursor, 100)
	if err != nil || len(nextPage.Events) != 1 || nextPage.Events[0].Resource.ID != "committed-1" {
		t.Fatalf("unexpected page after wake-up: %+v %v", nextPage, err)
	}

	// Unrelated library subscriber must remain asleep.
	otherWaitCtx, otherCancel := context.WithTimeout(otherCtx, 100*time.Millisecond)
	err = otherSub.Wait(otherWaitCtx)

	otherCancel()

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unrelated library subscriber woke unexpectedly: %v", err)
	}

	// Verify domain writes across recipe, pantry, meal, shopping, and webhook test wake defaultSub.
	verifyWake := func(name string, write func() error) {
		t.Helper()

		page, err := defaultSub.ReadEvents(ctx, nextPage.Cursor, 100)
		if err != nil {
			t.Fatalf("%s pre-read: %v", name, err)
		}

		nextPage = page

		woke := make(chan error, 1)

		go func() {
			wCtx, wCancel := context.WithTimeout(ctx, time.Second)
			defer wCancel()

			woke <- defaultSub.Wait(wCtx)
		}()

		time.Sleep(10 * time.Millisecond)

		if err := write(); err != nil {
			t.Fatalf("%s write: %v", name, err)
		}

		select {
		case err := <-woke:
			if err != nil {
				t.Fatalf("%s did not wake subscriber: %v", name, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s timed out waiting for wake-up", name)
		}

		nextPage, err = defaultSub.ReadEvents(ctx, nextPage.Cursor, 100)
		if err != nil || len(nextPage.Events) == 0 {
			t.Fatalf("%s produced no readable event: %+v %v", name, nextPage, err)
		}
	}

	verifyWake("recipe.created", func() error {
		doc := testfixture.Document()
		doc.ID = recipe.RecipeID("broker-test-recipe")
		_, err := recipes.Create(ctx, doc)

		return err
	})

	verifyWake("pantry.entry.updated", func() error {
		_, err := s.SavePantryEntry(ctx, pantry.Entry{ID: "pepper", Name: "Pepper", Amount: "plenty"}, 0)
		return err
	})

	verifyWake("meal_plan.entry.created", func() error {
		date := library.Date("2026-12-26")

		return s.CreateMeal(ctx, "default", meal.Meal{
			ID:        "meal-broker-1",
			Date:      &date,
			Revision:  1,
			CreatedAt: time.Now().UTC(),
			UpdatedAt: time.Now().UTC(),
		})
	})

	verifyWake("shopping.list.updated", func() error {
		shopSvc := shopping.NewService(s)
		name := "Flour"
		_, err := shopSvc.Change(ctx, shopping.ShoppingChange{ID: "broker-op-1", Kind: "add", ItemID: "item-1", Name: &name})

		return err
	})

	verifyWake("webhook.test", func() error {
		sub, err := s.SaveWebhook(ctx, "default", webhook.Subscription{
			ID:         "wh_broker_1",
			Name:       "Broker hook",
			URL:        "https://example.invalid/hook",
			EventTypes: []string{"recipe.created"},
			Enabled:    true,
			SecretRef:  "ref-1",
		}, 0, "created")
		if err != nil {
			return err
		}

		_, err = s.CreateWebhookTest(ctx, "default", sub.ID, event.Envelope{
			ID:         "evt_webhook_test_broker",
			Type:       "webhook.test",
			Version:    1,
			OccurredAt: time.Now().UTC(),
			LibraryID:  "default",
			Resource:   event.Resource{Type: "webhook", ID: sub.ID},
			Payload:    event.Payload{Test: true},
		})

		return err
	})
}

func TestEventBrokerEnqueueWebhookPruningWakeup(t *testing.T) {
	s, ctx, _ := integrationFixture(t)
	sysCtx := access.SystemContext(t.Context())

	sub, err := s.SubscribeEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	// Insert an old (>7 days) domain event and advance webhook consumer past it.
	oldTime := time.Now().Add(-8 * 24 * time.Hour).Unix()
	if _, err := s.db.ExecContext(sysCtx, `INSERT INTO domain_events(id,event_type,library_id,occurred_at,envelope_json) VALUES('evt_old_prune','recipe.updated','default',?,'{"id":"evt_old_prune","type":"recipe.updated","version":1}')`, oldTime); err != nil {
		t.Fatal(err)
	}

	if _, err := sub.ReadEvents(ctx, "", 100); err != nil {
		t.Fatal(err)
	}

	// Reset webhookPruned so EnqueueWebhookEvents executes pruning immediately.
	s.webhookPruned.Store(0)

	woke := make(chan error, 1)

	go func() {
		wCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		woke <- sub.Wait(wCtx)
	}()

	time.Sleep(15 * time.Millisecond)

	if err := s.EnqueueWebhookEvents(sysCtx); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-woke:
		if err != nil {
			t.Fatalf("pruning did not wake subscriber: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for prune wake-up")
	}

	// Re-read to advance snapshot, then run EnqueueWebhookEvents again with nothing to prune:
	// subscriber must NOT wake up.
	if _, err := sub.ReadEvents(ctx, "", 100); err != nil {
		t.Fatal(err)
	}

	s.webhookPruned.Store(0)

	if err := s.EnqueueWebhookEvents(sysCtx); err != nil {
		t.Fatal(err)
	}

	noOpCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	err = sub.Wait(noOpCtx)

	cancel()

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("no-op EnqueueWebhookEvents woke subscriber: %v", err)
	}
}

func TestEventSubscriptionFullPageDoesNotStall(t *testing.T) {
	s, ctx, _ := integrationFixture(t)

	sub, err := s.SubscribeEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	startPage, err := sub.ReadEvents(ctx, "", 100)
	if err != nil {
		t.Fatal(err)
	}

	// Commit 105 events in one transaction (more than the 100-event page limit).
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	for i := range 105 {
		if err := appendDomainEvent(ctx, tx, "pantry.entry.updated", "default", "pantry_entry", fmt.Sprintf("item-%d", i), event.Payload{Revision: uint64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	page1, err := sub.ReadEvents(ctx, startPage.Cursor, 100)
	if err != nil || len(page1.Events) != 100 {
		t.Fatalf("page1: len=%d err=%v", len(page1.Events), err)
	}

	// Wait must return immediately because page1 was full (more events remain).
	waitCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	err = sub.Wait(waitCtx)

	cancel()

	if err != nil {
		t.Fatalf("full page stalled in Wait: %v", err)
	}

	page2, err := sub.ReadEvents(ctx, page1.Cursor, 100)
	if err != nil || len(page2.Events) != 5 {
		t.Fatalf("page2: len=%d err=%v", len(page2.Events), err)
	}
}

func TestEventBrokerCredentialExpiry(t *testing.T) {
	s, ctx, _ := integrationFixture(t)
	sysCtx := access.SystemContext(t.Context())
	owner, _ := identity.FromContext(ctx)

	sess, err := s.CreateSession(sysCtx, owner.UserID, "local", time.Hour, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// Set session to expire in 2 seconds.
	exp := time.Now().Unix() + 2
	if _, err := s.db.ExecContext(sysCtx, `UPDATE browser_sessions SET idle_expires=?, absolute_expires=? WHERE id=?`, exp, exp, sess.ID); err != nil {
		t.Fatal(err)
	}

	sessPrincipal := owner
	sessPrincipal.CredentialID = sess.ID
	sessPrincipal.Method = "local"
	sessCtx := access.WithLibrary(identity.WithPrincipal(sysCtx, sessPrincipal), "default")

	sub, err := s.SubscribeEvents(sessCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	page, err := sub.ReadEvents(sessCtx, "", 100)
	if err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(sessCtx, 3*time.Second)
	err = sub.Wait(waitCtx)

	cancel()

	if err != nil {
		t.Fatalf("subscription did not wake on session expiry: %v", err)
	}

	if _, err := sub.ReadEvents(sessCtx, page.Cursor, 100); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("expired session ReadEvents = %v, want forbidden", err)
	}
}
