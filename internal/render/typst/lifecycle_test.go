package typst

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/print"
	"github.com/savorum/savorum/internal/render/typst/compiler"
)

// fakeCompiler stands in for the WASM compiler so the renderer's locking,
// cancellation, and idle release run under the race detector. It records any
// use of a compiler after it was closed.
type fakeCompiler struct {
	cached bool
	// compile runs in place of typesetting; nil returns an empty PDF.
	compile func(context.Context) ([]byte, error)

	active   atomic.Int64
	closed   atomic.Bool
	misuse   atomic.Int64
	compiles atomic.Int64
}

func (f *fakeCompiler) Compile(ctx context.Context, _ compiler.CompileRequest) ([]byte, error) {
	f.active.Add(1)
	defer f.active.Add(-1)

	if f.closed.Load() {
		f.misuse.Add(1)
	}

	f.compiles.Add(1)

	if f.compile == nil {
		return []byte("%PDF-fake"), nil
	}

	return f.compile(ctx)
}

func (f *fakeCompiler) Cached() bool { return f.cached }

func (f *fakeCompiler) Close(context.Context) error {
	if f.active.Load() != 0 || f.closed.Swap(true) {
		f.misuse.Add(1)
	}

	return nil
}

// fakeCompilers is a renderer start function that records every compiler it
// prepares.
type fakeCompilers struct {
	mutex    sync.Mutex
	made     []*fakeCompiler
	template fakeCompiler
}

func (s *fakeCompilers) start(context.Context, compiler.Config) (documentCompiler, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	instance := &fakeCompiler{cached: s.template.cached, compile: s.template.compile}
	s.made = append(s.made, instance)

	return instance, nil
}

func (s *fakeCompilers) check(t *testing.T) []*fakeCompiler {
	t.Helper()
	s.mutex.Lock()
	defer s.mutex.Unlock()

	for index, instance := range s.made {
		if misuse := instance.misuse.Load(); misuse != 0 {
			t.Errorf("compiler %d was used after closing or closed while in use (%d times)", index, misuse)
		}
	}

	return append([]*fakeCompiler(nil), s.made...)
}

func fakeRenderer(t *testing.T, compilers *fakeCompilers) *Renderer {
	t.Helper()

	renderer := New()
	renderer.start = compilers.start

	t.Cleanup(func() {
		_ = renderer.Close()

		compilers.check(t)
	})

	return renderer
}

func loaded(renderer *Renderer) bool {
	renderer.mutex.Lock()
	defer renderer.mutex.Unlock()

	return renderer.compiler != nil
}

func TestACachedRendererReleasesItsCompilerWhenIdleAndLoadsItAgain(t *testing.T) {
	compilers := &fakeCompilers{template: fakeCompiler{cached: true}}
	renderer := NewCached(t.TempDir())
	renderer.start = compilers.start
	renderer.idle = 10 * time.Millisecond

	t.Cleanup(func() {
		_ = renderer.Close()

		compilers.check(t)
	})

	for range 2 {
		if err := renderer.Warm(context.Background()); err != nil {
			t.Fatal(err)
		}

		deadline := time.Now().Add(10 * time.Second)
		for loaded(renderer) {
			if time.Now().After(deadline) {
				t.Fatal("an idle compiler was kept")
			}

			time.Sleep(time.Millisecond)
		}
	}

	if made := compilers.check(t); len(made) != 2 || !made[0].closed.Load() || !made[1].closed.Load() {
		t.Fatalf("prepared %d compilers; each idle compiler must be closed and a new one loaded", len(made))
	}
}

func TestAnUncachedCompilerIsKeptWhenIdle(t *testing.T) {
	compilers := &fakeCompilers{}
	renderer := fakeRenderer(t, compilers)
	renderer.idle = time.Millisecond

	_, _, release, err := renderer.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	release()
	time.Sleep(20 * time.Millisecond)

	if !loaded(renderer) {
		t.Fatal("a compiler that cannot be reloaded from a cache was released")
	}
}

// Closing unmaps guest memory, so it must never happen under a running
// compilation. Close cancels active renders and waits for them to end.
func TestCloseCancelsColdCompilerStartup(t *testing.T) {
	renderer := New()
	entered := make(chan struct{})
	renderer.start = func(ctx context.Context, _ compiler.Config) (documentCompiler, error) {
		close(entered)
		<-ctx.Done()

		return nil, ctx.Err()
	}

	// Bound the startup even if Close fails to cancel it.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	warmed := make(chan error, 1)
	go func() { warmed <- renderer.Warm(ctx) }()

	<-entered

	waitCtx, cancelWait := context.WithCancel(t.Context())
	cancelWait()

	if err := renderer.Warm(waitCtx); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled warm returned %v", err)
	}

	if err := renderer.Close(); err != nil {
		t.Fatal(err)
	}

	if err := <-warmed; !errors.Is(err, context.Canceled) {
		t.Errorf("interrupted startup returned %v", err)
	}
}

func TestClosingARendererWaitsForItsActiveRenders(t *testing.T) {
	compilers := &fakeCompilers{}
	renderer := fakeRenderer(t, compilers)

	_, ctx, release, err := renderer.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	closed := make(chan error, 1)

	go func() { closed <- renderer.Close() }()

	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("closing did not cancel the active render")
	}

	select {
	case err := <-closed:
		t.Fatalf("the compiler was closed while a render held it: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	release()

	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return after the render ended")
	}

	if _, _, _, err := renderer.acquire(context.Background()); err == nil {
		t.Fatal("a closed renderer handed out its compiler")
	}
}

func TestConcurrentRendersShareOneCompilerAndStopWhenClosed(t *testing.T) {
	const renders = 16

	started := make(chan struct{}, renders)
	compilers := &fakeCompilers{template: fakeCompiler{compile: func(ctx context.Context) ([]byte, error) {
		started <- struct{}{}

		<-ctx.Done()

		return nil, ctx.Err()
	}}}
	renderer := fakeRenderer(t, compilers)

	var group sync.WaitGroup

	errs := make(chan error, renders)
	for range renders {
		group.Go(func() {
			_, err := renderer.Render(context.Background(), print.PrintDocument{Title: "Soup"})
			errs <- err
		})
	}

	for range renders {
		<-started
	}

	if err := renderer.Close(); err != nil {
		t.Fatal(err)
	}

	group.Wait()
	close(errs)

	for err := range errs {
		if err == nil {
			t.Fatal("a render held by a closed renderer succeeded")
		}
	}

	if made := compilers.check(t); len(made) != 1 || !made[0].closed.Load() {
		t.Fatalf("prepared %d compilers for concurrent renders, want one, closed once", len(made))
	}
}

func TestIdleReleaseNeverClosesACompilerInUse(t *testing.T) {
	compilers := &fakeCompilers{template: fakeCompiler{cached: true, compile: func(context.Context) ([]byte, error) {
		time.Sleep(time.Millisecond)

		return []byte("%PDF-fake"), nil
	}}}
	renderer := fakeRenderer(t, compilers)
	renderer.idle = time.Microsecond

	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 25 {
				if _, err := renderer.Render(context.Background(), print.PrintDocument{Title: "Soup"}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}

	group.Wait()

	if made := compilers.check(t); len(made) == 0 {
		t.Fatal("no compiler was prepared")
	}
}

func TestRenderReportsTheCompilerMemoryLimitAsTooLarge(t *testing.T) {
	compilers := &fakeCompilers{template: fakeCompiler{compile: func(context.Context) ([]byte, error) {
		return nil, compiler.ErrMemoryLimit
	}}}
	renderer := fakeRenderer(t, compilers)

	if _, err := renderer.Render(context.Background(), print.PrintDocument{Title: "Soup"}); !errors.Is(err, print.ErrTooLarge) {
		t.Fatalf("error = %v, want print.ErrTooLarge", err)
	}
}

func TestACancelledRenderReportsItsOwnCancellation(t *testing.T) {
	compilers := &fakeCompilers{template: fakeCompiler{compile: func(ctx context.Context) ([]byte, error) {
		<-ctx.Done()

		return nil, errors.New("guest closed")
	}}}
	renderer := fakeRenderer(t, compilers)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := renderer.Render(ctx, print.PrintDocument{Title: "Soup"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
