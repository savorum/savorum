package sqlite

import (
	"context"
	"database/sql/driver"
	"strings"
	"sync"
	"time"
)

type brokerSnapshot struct {
	libraryVersion uint64
	pruneGen       uint64
	authorityGen   uint64
}

// eventBroker coordinates post-commit in-process wake-ups for SSE streams.
// Writes are staged during a transaction and flushed only after SQLite commits.
type eventBroker struct {
	mu              sync.Mutex
	closed          bool
	authorityGen    uint64
	authorityCh     chan struct{}
	pruneGen        uint64
	pruneCh         chan struct{}
	libraryVersions map[string]uint64
	libraryCh       map[string]chan struct{}

	// Pending notifications for the single active write transaction.
	pendingLibraries map[string]struct{}
	pendingPrune     bool
	pendingAuthority bool
}

func newEventBroker() *eventBroker {
	return &eventBroker{
		authorityCh:      make(chan struct{}),
		pruneCh:          make(chan struct{}),
		libraryVersions:  make(map[string]uint64),
		libraryCh:        make(map[string]chan struct{}),
		pendingLibraries: make(map[string]struct{}),
	}
}

func (b *eventBroker) stageLibrary(libraryID string) {
	if b == nil {
		return
	}

	b.mu.Lock()
	b.pendingLibraries[libraryID] = struct{}{}
	b.mu.Unlock()
}

func (b *eventBroker) stagePrune() {
	if b == nil {
		return
	}

	b.mu.Lock()
	b.pendingPrune = true
	b.mu.Unlock()
}

func (b *eventBroker) stageAuthority() {
	if b == nil {
		return
	}

	b.mu.Lock()
	b.pendingAuthority = true
	b.mu.Unlock()
}

func (b *eventBroker) discardPending() {
	if b == nil {
		return
	}

	b.mu.Lock()
	clear(b.pendingLibraries)
	b.pendingPrune = false
	b.pendingAuthority = false
	b.mu.Unlock()
}

func (b *eventBroker) commitPending() {
	if b == nil {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	for libraryID := range b.pendingLibraries {
		b.libraryVersions[libraryID]++
		if ch := b.libraryCh[libraryID]; ch != nil {
			close(ch)
			delete(b.libraryCh, libraryID)
		}
	}

	clear(b.pendingLibraries)

	if b.pendingPrune {
		b.pendingPrune = false
		b.pruneGen++
		close(b.pruneCh)
		b.pruneCh = make(chan struct{})
	}

	if b.pendingAuthority {
		b.pendingAuthority = false
		b.authorityGen++
		close(b.authorityCh)
		b.authorityCh = make(chan struct{})
	}
}

func (b *eventBroker) close() {
	if b == nil {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	b.closed = true
	b.authorityGen++
	close(b.authorityCh)
	b.authorityCh = make(chan struct{})
}

func (b *eventBroker) snapshot(libraryID string) brokerSnapshot {
	if b == nil {
		return brokerSnapshot{}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	return brokerSnapshot{
		libraryVersion: b.libraryVersions[libraryID],
		pruneGen:       b.pruneGen,
		authorityGen:   b.authorityGen,
	}
}

func (b *eventBroker) wait(ctx context.Context, libraryID string, since brokerSnapshot, expiryCh <-chan time.Time) error {
	if b == nil {
		select {
		case <-expiryCh:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	b.mu.Lock()
	if b.closed ||
		b.libraryVersions[libraryID] != since.libraryVersion ||
		b.pruneGen != since.pruneGen ||
		b.authorityGen != since.authorityGen {
		b.mu.Unlock()
		return nil
	}

	libCh := b.libraryCh[libraryID]
	if libCh == nil {
		libCh = make(chan struct{})
		b.libraryCh[libraryID] = libCh
	}

	pruneCh := b.pruneCh
	authCh := b.authorityCh
	b.mu.Unlock()

	select {
	case <-libCh:
		return nil
	case <-pruneCh:
		return nil
	case <-authCh:
		return nil
	case <-expiryCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func resultRowsAffected(r driver.Result) int64 {
	if r == nil {
		return 0
	}

	n, err := r.RowsAffected()
	if err != nil {
		return 1
	}

	return n
}

func sqlSetClause(command string) string {
	before, _, _ := strings.Cut(command, " WHERE ")
	return before
}

func isAuthorityMutation(command string) bool {
	switch {
	case strings.HasPrefix(command, "UPDATE BROWSER_SESSIONS "):
		return !strings.HasPrefix(sqlSetClause(command), "UPDATE BROWSER_SESSIONS SET LAST_SEEN=")
	case strings.HasPrefix(command, "UPDATE PERSONAL_TOKENS "):
		return !strings.HasPrefix(sqlSetClause(command), "UPDATE PERSONAL_TOKENS SET LAST_USED_AT=")
	case strings.HasPrefix(command, "UPDATE USERS "):
		setClause := sqlSetClause(command)
		return strings.Contains(setClause, "STATUS") || strings.Contains(setClause, "INSTANCE_ADMIN")
	case strings.HasPrefix(command, "UPDATE LIBRARIES "):
		return strings.Contains(sqlSetClause(command), "DELETED_AT")
	case strings.HasPrefix(command, "UPDATE AUTH_PROVIDERS "):
		return strings.Contains(sqlSetClause(command), "ENABLED")
	case strings.HasPrefix(command, "INSERT INTO LIBRARY_MEMBERSHIPS"),
		strings.HasPrefix(command, "UPDATE LIBRARY_MEMBERSHIPS "),
		strings.HasPrefix(command, "DELETE FROM LIBRARY_MEMBERSHIPS"),
		strings.HasPrefix(command, "DELETE FROM BROWSER_SESSIONS"),
		strings.HasPrefix(command, "DELETE FROM PERSONAL_TOKENS"),
		strings.HasPrefix(command, "DELETE FROM USERS"),
		strings.HasPrefix(command, "DELETE FROM LIBRARIES"),
		strings.HasPrefix(command, "DELETE FROM AUTH_PROVIDERS"):
		return true
	default:
		return false
	}
}

func (c *capacityConn) stageBrokerWrite(command string, args []driver.NamedValue, r driver.Result) {
	if c.policy.events == nil {
		return
	}

	if strings.HasPrefix(command, "INSERT INTO DOMAIN_EVENTS(") {
		if len(args) >= 3 {
			if libraryID, ok := args[2].Value.(string); ok {
				c.policy.events.stageLibrary(libraryID)
				return
			}
		}

		c.policy.events.stagePrune()

		return
	}

	if resultRowsAffected(r) <= 0 {
		return
	}

	if strings.HasPrefix(command, "DELETE FROM DOMAIN_EVENTS") || strings.HasPrefix(command, "INSERT INTO EVENT_HORIZONS") {
		c.policy.events.stagePrune()
		return
	}

	if isAuthorityMutation(command) {
		c.policy.events.stageAuthority()
	}
}
