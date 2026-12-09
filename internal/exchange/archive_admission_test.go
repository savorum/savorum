package exchange

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
)

func TestArchiveReaderAdmissionIsGloballyBounded(t *testing.T) {
	service := NewService(nil, nil, WithConcurrentArchiveReaders(1))

	release, err := service.inputs.acquireArchiveReader(access.SystemContext(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	ctx, cancel := context.WithTimeout(access.SystemContext(t.Context()), 50*time.Millisecond)
	defer cancel()

	if _, err := service.Previews.inputs.acquireArchiveReader(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("preview reader admission = %v, want deadline exceeded while the only slot is held", err)
	}
}
