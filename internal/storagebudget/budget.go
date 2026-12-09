// Package storagebudget serializes instance database and original-file growth.
package storagebudget

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/savorum/savorum/internal/contextkey"
	"github.com/savorum/savorum/internal/diskspace"
	"github.com/savorum/savorum/internal/resource"
)

// Backup byte bounds include the instance data ceiling and metadata allowance.
const (
	ManifestAllowance int64 = 32 << 20
)

// OriginalsReconcileInterval bounds how long the retained-file count is
// maintained incrementally before it is rescanned from disk.
const OriginalsReconcileInterval = 5 * time.Minute

// ErrCapacity reports a durable or native-format admission rejection.
var ErrCapacity = resource.CapacityError("instance durable storage capacity exhausted")

// Coordinator owns the shared database and retained-file writer fence.
type Coordinator struct {
	gate                  chan struct{}
	root                  string
	extraRoots            []string
	limit                 int64
	mu                    sync.RWMutex
	database              func(context.Context) (int64, error)
	warningActive         bool
	physicalWarningActive bool
	statusInspect         func(string) (diskspace.Space, error)
	countMu               sync.Mutex
	countGen              uint64
	counted               originalCount
	now                   func() time.Time
}

// originalCount is the last retained-file scan plus admitted growth since.
// Removals are not subtracted, so the count errs high until the next scan.
type originalCount struct {
	bytes   int64
	files   int
	scanned time.Time
	valid   bool
}
type (
	lease struct {
		owner *Coordinator
		mu    sync.Mutex
		refs  int
	}
)

var leaseKey contextkey.Key[*lease]

// New constructs an independent instance admission coordinator.
func New(root string, limit int64) *Coordinator {
	return &Coordinator{gate: make(chan struct{}, 1), root: root, limit: limit, now: time.Now}
}

// AddRetainedRoot counts backup-retained auxiliary files in the same ceiling.
func (c *Coordinator) AddRetainedRoot(root string) { c.extraRoots = append(c.extraRoots, root) }

// SetDatabaseUsage installs the SQLite allocated-page reader.
func (c *Coordinator) SetDatabaseUsage(f func(context.Context) (int64, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.database = f
}

// Acquire marks a lease in ctx so nested database and file operations share it.
func (c *Coordinator) Acquire(ctx context.Context) (context.Context, func(), error) {
	if c == nil {
		return ctx, func() {}, nil
	}

	if held, ok := leaseKey.Get(ctx); ok && held.owner == c {
		held.mu.Lock()
		if held.refs > 0 {
			held.refs++
			held.mu.Unlock()

			return ctx, held.release, nil
		}
		held.mu.Unlock()
	}

	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx, nil, ctx.Err()
	}

	held := &lease{owner: c, refs: 1}

	return leaseKey.With(ctx, held), held.release, nil
}

func (l *lease) release() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.refs--
	if l.refs == 0 {
		<-l.owner.gate
	}
}

// Originals counts retained files, including unregistered originals and
// quarantine. It rescans after OriginalsReconcileInterval or a removal and
// otherwise adds admitted growth to the previous scan.
func (c *Coordinator) Originals(ctx context.Context) (int64, error) {
	if c == nil {
		return 0, nil
	}

	c.countMu.Lock()
	cached := c.counted
	gen := c.countGen
	c.countMu.Unlock()

	if cached.valid && c.now().Sub(cached.scanned) < OriginalsReconcileInterval {
		if cached.files > NativeFiles()-16 {
			return 0, fmt.Errorf("scan retained files: %w", ErrCapacity)
		}

		return cached.bytes, nil
	}

	scanned := c.now()

	total, files, err := c.scanOriginals(ctx)
	if err != nil {
		return 0, err
	}

	c.countMu.Lock()
	if c.countGen == gen {
		c.counted = originalCount{bytes: total, files: files, scanned: scanned, valid: true}
	}
	c.countMu.Unlock()

	return total, nil
}

// ReconcileOriginals discards the maintained count so the next admission
// rescans retained files. Callers use it after removing retained files.
func (c *Coordinator) ReconcileOriginals() {
	if c == nil {
		return
	}

	c.countMu.Lock()
	c.countGen++
	c.counted.valid = false
	c.countMu.Unlock()
}

func (c *Coordinator) scanOriginals(ctx context.Context) (int64, int, error) {
	var total int64

	files := 0
	roots := []string{filepath.Join(c.root, "sha256"), filepath.Join(c.root, ".quarantine")}

	roots = append(roots, c.extraRoots...)
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}

			if err != nil {
				return err
			}

			if err = ctx.Err(); err != nil {
				return err
			}

			if entry.IsDir() {
				return nil
			}

			info, err := entry.Info()
			if err != nil {
				return fmt.Errorf("inspect retained file: %w", err)
			}

			if !info.Mode().IsRegular() {
				return fmt.Errorf("original is not a regular file: %s", path)
			}

			files++
			if files > NativeFiles()-16 {
				return ErrCapacity
			}

			if info.Size() > math.MaxInt64-total {
				return ErrCapacity
			}

			total += info.Size()

			return nil
		})
		if err != nil {
			return 0, 0, fmt.Errorf("scan retained files: %w", err)
		}
	}

	return total, files, nil
}

// RemainingDatabase excludes retained files and backup metadata from the ceiling.
func (c *Coordinator) RemainingDatabase(ctx context.Context) (int64, error) {
	original, err := c.Originals(ctx)
	if err != nil {
		return 0, err
	}

	return c.limit - ManifestAllowance - original, nil
}

// AdmitOriginal runs while the caller holds the shared lease.
func (c *Coordinator) AdmitOriginal(ctx context.Context, delta int64) error {
	if c == nil || delta <= 0 {
		return nil
	}

	remaining, err := c.RemainingDatabase(ctx)
	if err != nil {
		return err
	}

	c.mu.RLock()
	f := c.database
	c.mu.RUnlock()

	if f == nil {
		return errors.New("database usage reader is not configured")
	}

	database, err := f(ctx)
	if err != nil {
		return err
	}

	if database > remaining-delta {
		return ErrCapacity
	}

	c.countMu.Lock()
	defer c.countMu.Unlock()

	if c.counted.valid && c.counted.files >= NativeFiles()-16 {
		return ErrCapacity
	}

	c.countGen++
	if !c.counted.valid || delta > math.MaxInt64-c.counted.bytes {
		c.counted.valid = false
		return nil
	}

	c.counted.bytes += delta
	c.counted.files++

	return nil
}

// WithLease preserves a connection's lease while respecting the operation context.
func WithLease(ctx, held context.Context) context.Context {
	if value, ok := leaseKey.Get(held); ok {
		return leaseKey.With(ctx, value)
	}

	return ctx
}
