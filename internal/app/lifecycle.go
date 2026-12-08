package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/jobruntime"
	"github.com/savorum/savorum/internal/storage/sqlite"
)

// Start recovers interrupted imports and starts the configured background workers.
func (a *Application) Start(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.closed || a.cancel != nil {
		return errors.New("application already started or closed")
	}

	ctx, a.cancel = context.WithCancel(access.SystemContext(ctx))

	var runtime *jobruntime.Runtime
	if a.automation != nil {
		runtime = a.automation.Runtime()
	} else if a.importJobs != nil {
		runtime = a.importJobs.Runtime()
	}

	if runtime != nil {
		if err := runtime.Recover(ctx); err != nil {
			a.cancel()
			return fmt.Errorf("recover durable jobs: %w", err)
		}
	}

	if a.exchange != nil {
		if err := a.exchange.FetchPendingPhotographs(ctx); err != nil {
			slog.Warn("could not look for deferred photographs", "error", err)
		}
	}

	start := func(run func(context.Context) error) {
		a.workers.Go(func() {
			err := runIntegrationWorker(ctx, run)
			if ctx.Err() == nil {
				if err == nil {
					err = errors.New("background worker stopped unexpectedly")
				}

				select {
				case a.workerErrors <- err:
				default:
				}
			}
		})
	}
	if a.automation != nil {
		start(runtime.Run)
	}

	if a.webhooks != nil {
		start(a.webhooks.Run)
	}

	return nil
}

// WorkerErrors reports unexpected integration worker exits.
func (a *Application) WorkerErrors() <-chan error { return a.workerErrors }

// Busy reports in-memory work that should postpone idle standby.
func (a *Application) Busy() bool {
	stats := a.printing.WorkloadStats()
	return stats.Active > 0 || stats.Queued > 0 || a.exchange != nil && a.exchange.FetchingPhotographs()
}

// Shutdown drains application work and releases owned resources, including before Start.
func (a *Application) Shutdown(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.closed {
		return a.shutdownErr
	}

	a.closed = true
	if a.cancel != nil {
		a.cancel()
	}

	if a.importJobs != nil {
		a.importJobs.Close()
	}

	a.workers.Wait()

	if a.exchange != nil {
		a.exchange.Close()
	}

	a.shutdownErr = errors.Join(a.printing.Shutdown(ctx), a.renderer.Close())
	if a.automation != nil {
		a.shutdownErr = errors.Join(a.shutdownErr, a.automation.Close())
	}

	if a.webhooks != nil {
		a.shutdownErr = errors.Join(a.shutdownErr, a.webhooks.Close())
	}

	return a.shutdownErr
}

// Integration workers back off this long after exhausting storage capacity,
// doubling up to the maximum while it stays exhausted.
const (
	capacityBackoff        = 5 * time.Second
	maximumCapacityBackoff = 5 * time.Minute
)

func runIntegrationWorker(ctx context.Context, run func(context.Context) error) error {
	backoff := capacityBackoff

	for {
		started := time.Now()
		err := run(ctx)

		capacity := sqlite.IsCapacity(err)
		if !sqlite.IsBusy(err) && !capacity {
			return err
		}

		// Cancellation can land while an attempt is still contending for the
		// writer; that attempt's busy error is then a shutdown, not a failure.
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Each worker resumes through its durable recovery contract.
		delay := time.Second

		if capacity {
			if time.Since(started) >= backoff {
				backoff = capacityBackoff
			}

			delay = backoff
			backoff = min(2*backoff, maximumCapacityBackoff)

			slog.Warn("integration worker paused: storage capacity exhausted", "retry_in", delay, "error", err)
		} else {
			backoff = capacityBackoff

			slog.Warn("integration worker waiting for SQLite writer")
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
