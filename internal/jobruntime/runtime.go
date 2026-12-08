// Package jobruntime bounds background execution and restores job identity.
package jobruntime

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/identity"
)

// Runtime schedules accepted work on a bounded set of in-process workers.
type Runtime struct {
	mu             sync.Mutex
	limit, workers int
	queue          []func()
	recoveries     []func(context.Context) error
	queues         []queue
}

// New creates a worker pool with the configured concurrency.
func New(concurrency int) *Runtime {
	return &Runtime{limit: concurrency}
}

// OnStartup registers a workflow's durable recovery before the runtime starts.
func (r *Runtime) OnStartup(recoverJobs func(context.Context) error) {
	r.recoveries = append(r.recoveries, recoverJobs)
}

// Recover reconciles interrupted work before the application accepts requests.
func (r *Runtime) Recover(ctx context.Context) error {
	for _, recoverJobs := range r.recoveries {
		if err := recoverJobs(ctx); err != nil {
			return fmt.Errorf("recover jobs: %w", err)
		}
	}

	return nil
}

// Submit schedules a reserved job. Its callback records the outcome even during shutdown.
func (r *Runtime) Submit(run func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.queue = append(r.queue, run)
	if r.workers < r.limit {
		r.workers++
		go r.work()
	}
}

func (r *Runtime) work() {
	for {
		r.mu.Lock()
		if len(r.queue) == 0 {
			r.workers--
			r.mu.Unlock()

			return
		}

		run := r.queue[0]
		r.queue[0] = nil
		r.queue = r.queue[1:]
		r.mu.Unlock()
		run()
	}
}

type queue struct {
	recoverJobs, process func(context.Context) error
}

// RegisterQueue adds a persistent work source during application assembly.
func (r *Runtime) RegisterQueue(recoverJobs, process func(context.Context) error) {
	r.queues = append(r.queues, queue{recoverJobs, process})
}

// Run drains persistent queues and recovers interrupted checkpoints on worker restart.
func (r *Runtime) Run(ctx context.Context) error {
	for _, q := range r.queues {
		if err := q.recoverJobs(ctx); err != nil {
			return fmt.Errorf("recover queued jobs: %w", err)
		}
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		for _, q := range r.queues {
			if err := q.process(ctx); err != nil && ctx.Err() == nil {
				return fmt.Errorf("process pending jobs: %w", err)
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// ActorContext restores the identity and library bound to the job.
func ActorContext(ctx context.Context, id, library string, actor identity.Principal) context.Context {
	ctx = access.WithLibrary(identity.WithCorrelation(ctx, id), library)
	// Binding even an empty principal prevents inheriting system authority.
	return identity.WithPrincipal(ctx, actor)
}

// RevisionConflict records a failed conditional job transition.
type RevisionConflict struct{ Expected, Current uint64 }

func (*RevisionConflict) Error() string { return "job revision changed" }
