package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/event"
	"github.com/savorum/savorum/internal/identity"
)

func appendDomainEvent(ctx context.Context, tx *sql.Tx, kind, libraryID, resourceType, resourceID string, payload event.Payload) error {
	if !event.ValidType(kind) {
		return fmt.Errorf("unregistered domain event: %s", kind)
	}

	value := event.Envelope{ID: "evt_" + rand.Text(), Type: kind, Version: 1, OccurredAt: time.Now().UTC(), ActorID: attributionActor(ctx), LibraryID: libraryID, Resource: event.Resource{Type: resourceType, ID: resourceID}, CorrelationID: identity.Correlation(ctx), Payload: payload}

	data, err := json.Marshal(value)
	if err != nil {
		return operationError("appendDomainEvent", err)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO domain_events(id,event_type,library_id,occurred_at,envelope_json) VALUES(?,?,?,?,?)`, value.ID, kind, libraryID, value.OccurredAt.Unix(), string(data))

	return operationError("appendDomainEvent", err)
}

// ReadEvents filters before returning bytes and rechecks membership and token
// grants. A missing cursor is an explicit resync, never silent replay loss.
func (s *IntegrationStore) ReadEvents(ctx context.Context, after string, limit int) (event.Page, error) {
	page, _, _, err := s.readEvents(ctx, after, limit)
	return page, err
}

// SubscribeEvents returns a push-based subscription backed by the store's
// in-process event broker.
func (s *IntegrationStore) SubscribeEvents(ctx context.Context) (event.Subscription, error) {
	if _, ok := identity.FromContext(ctx); !ok {
		return nil, operationError("SubscribeEvents", access.ErrForbidden)
	}

	return &eventSubscription{
		store:     s,
		libraryID: scopeID(ctx),
	}, nil
}

type eventSubscription struct {
	store     *IntegrationStore
	libraryID string
	state     brokerSnapshot
	expiresAt time.Time
	hasMore   bool
}

func (sub *eventSubscription) ReadEvents(ctx context.Context, after string, limit int) (event.Page, error) {
	sub.state = sub.store.events.snapshot(sub.libraryID)

	page, expiresAt, hasMore, err := sub.store.readEvents(ctx, after, limit)
	if err != nil {
		return page, err
	}

	sub.expiresAt = expiresAt
	sub.hasMore = hasMore

	return page, nil
}

func (sub *eventSubscription) Wait(ctx context.Context) error {
	if sub.hasMore {
		if err := ctx.Err(); err != nil {
			return err
		}

		return nil
	}

	var expiryCh <-chan time.Time

	if !sub.expiresAt.IsZero() {
		// Wait slightly past the integer second boundary so SQLite's unixepoch()
		// observes the expired timestamp on the immediate authority recheck.
		delay := time.Until(sub.expiresAt.Add(25 * time.Millisecond))
		if delay <= 0 {
			if err := ctx.Err(); err != nil {
				return err
			}

			return nil
		}

		timer := time.NewTimer(delay)
		defer timer.Stop()

		expiryCh = timer.C
	}

	return sub.store.events.wait(ctx, sub.libraryID, sub.state, expiryCh)
}

func (*eventSubscription) Close() {}

type eventAuth struct {
	administrator bool
	owner         bool
	scopes        []string
	expiresAt     time.Time
}

func (s *IntegrationStore) readEvents(ctx context.Context, after string, limit int) (event.Page, time.Time, bool, error) {
	result := event.Page{Events: []event.Envelope{}}

	auth, err := s.readEventAuthority(ctx)
	if err != nil {
		return result, time.Time{}, false, operationError("ReadEvents", err)
	}

	if limit < 1 || limit > 100 {
		limit = 100
	}

	result, cursor, err := s.eventCursor(ctx, after)
	if err != nil || result.Resync {
		return result, auth.expiresAt, false, err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT envelope_json FROM domain_events WHERE library_id=? AND sequence>? AND occurred_at>unixepoch()-604800 ORDER BY sequence LIMIT ?`, scopeID(ctx), cursor, limit)
	if err != nil {
		return result, time.Time{}, false, operationError("ReadEvents", err)
	}
	defer rows.Close()

	result.Cursor = after
	scanned := 0

	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return result, time.Time{}, false, operationError("ReadEvents", err)
		}

		var value event.Envelope
		if err := json.Unmarshal([]byte(data), &value); err != nil {
			return result, time.Time{}, false, operationError("ReadEvents", err)
		}

		if eventVisible(event.ReadCapability(value.Type), auth.scopes, auth.administrator, auth.owner) {
			result.Events = append(result.Events, value)
		}

		result.Cursor = value.ID
		scanned++
	}

	return result, auth.expiresAt, scanned == limit, operationError("ReadEvents", rows.Err())
}

// readEventAuthority checks active user status, instance_admin, library role,
// and credential liveness in at most two queries (one when no credential ID is set).
func (s *core) readEventAuthority(ctx context.Context) (eventAuth, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return eventAuth{}, access.ErrForbidden
	}

	libID := access.LibraryID(ctx)

	var (
		auth eventAuth
		rank int
	)

	err := s.db.QueryRowContext(ctx, `SELECT u.instance_admin, COALESCE(MAX(CASE m.role WHEN 'owner' THEN 3 WHEN 'editor' THEN 2 ELSE 1 END), 0)
 FROM users u JOIN library_memberships m ON m.user_id=u.id JOIN libraries l ON l.id=m.library_id
 WHERE u.id=? AND u.status='active' AND m.library_id=? AND l.deleted_at IS NULL
 GROUP BY u.id`, p.UserID, libID).Scan(&auth.administrator, &rank)
	if errors.Is(err, sql.ErrNoRows) {
		return eventAuth{}, access.ErrForbidden
	}

	if err != nil {
		return eventAuth{}, operationError("ReadEvents", err)
	}

	if rank < 1 {
		return eventAuth{}, access.ErrForbidden
	}

	auth.owner = rank >= 3

	if strings.HasPrefix(p.CredentialID, "pat:") {
		var (
			scopes, libraries string
			expiresAt         int64
		)

		err := s.db.QueryRowContext(ctx, `SELECT t.scopes,t.libraries,t.expires_at FROM personal_tokens t WHERE t.id=? AND t.user_id=? AND `+livePersonalToken, p.CredentialID, p.UserID).Scan(&scopes, &libraries, &expiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return eventAuth{}, access.ErrForbidden
		}

		if err != nil {
			return eventAuth{}, operationError("ReadEvents", err)
		}

		var t identity.PersonalToken
		if err := decodeTokenRestrictions(&t, scopes, libraries); err != nil {
			return eventAuth{}, operationError("ReadEvents", err)
		}

		if len(t.Libraries) > 0 && !slices.Contains(t.Libraries, libID) {
			return eventAuth{}, access.ErrForbidden
		}

		auth.scopes = t.Scopes
		auth.owner = false

		if expiresAt > 0 {
			auth.expiresAt = time.Unix(expiresAt, 0)
		}

		return auth, nil
	}

	if p.CredentialID != "" && p.Method != "token" {
		var expiresAt int64

		err := s.db.QueryRowContext(ctx, `SELECT MIN(b.idle_expires, b.absolute_expires) FROM browser_sessions b WHERE b.id=? AND b.user_id=? AND `+liveBrowserSession, p.CredentialID, p.UserID).Scan(&expiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			return eventAuth{}, access.ErrForbidden
		}

		if err != nil {
			return eventAuth{}, operationError("ReadEvents", err)
		}

		if expiresAt > 0 {
			auth.expiresAt = time.Unix(expiresAt, 0)
		}
	}

	return auth, nil
}

// eventVisible decides one event for a session (nil scopes) or a token.
func eventVisible(capability string, scopes []string, administrator, owner bool) bool {
	if scopes != nil {
		return slices.Contains(scopes, capability)
	}

	switch capability {
	case "instance:admin":
		return administrator
	case "library:owner":
		return owner
	default:
		return true
	}
}

// eventCursor resolves a stream position. "0" is before the library's first
// event, "seq:N" is the position a resync gave a library whose history was all
// pruned, and anything else is an event ID. The reader has missed history when
// a pruned or expired event of this library lies after that position.
func (s *core) eventCursor(ctx context.Context, after string) (event.Page, int64, error) {
	result := event.Page{Events: []event.Envelope{}}

	position, known, err := s.eventPosition(ctx, after)
	if err != nil {
		return result, 0, err
	}

	if known {
		var missed bool

		err := s.db.QueryRowContext(ctx, `
			SELECT EXISTS(SELECT 1 FROM event_horizons WHERE library_id=? AND sequence>?)
			    OR EXISTS(SELECT 1 FROM domain_events WHERE library_id=? AND sequence>? AND occurred_at<=unixepoch()-604800)`,
			scopeID(ctx), position, scopeID(ctx), position).Scan(&missed)
		if err != nil {
			return result, 0, operationError("ReadEvents", err)
		}

		if !missed {
			return result, position, nil
		}
	}

	var latest string

	err = s.db.QueryRowContext(ctx, `SELECT id FROM domain_events WHERE library_id=? ORDER BY sequence DESC LIMIT 1`, scopeID(ctx)).Scan(&latest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, 0, operationError("ReadEvents", err)
	}

	if latest == "" {
		var horizon int64
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0) FROM event_horizons WHERE library_id=?`, scopeID(ctx)).Scan(&horizon); err != nil {
			return result, 0, operationError("ReadEvents", err)
		}

		latest = "0"
		if horizon > 0 {
			latest = "seq:" + strconv.FormatInt(horizon, 10)
		}
	}

	result.Cursor, result.Resync = latest, true

	return result, 0, nil
}

func (s *core) eventPosition(ctx context.Context, after string) (int64, bool, error) {
	switch {
	case after == "":
		return 0, false, nil
	case after == "0":
		return 0, true, nil
	case strings.HasPrefix(after, "seq:"):
		position, err := strconv.ParseInt(strings.TrimPrefix(after, "seq:"), 10, 64)
		return position, err == nil && position >= 0, nil
	}

	var position int64

	err := s.db.QueryRowContext(ctx, `SELECT sequence FROM domain_events WHERE id=? AND library_id=?`, after, scopeID(ctx)).Scan(&position)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}

	if err != nil {
		return 0, false, operationError("ReadEvents", err)
	}

	return position, true, nil
}
