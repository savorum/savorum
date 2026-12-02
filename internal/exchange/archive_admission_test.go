package exchange

import (
	"context"
	"errors"
	"testing"

	"github.com/savorum/savorum/internal/access"
)

func TestArchiveReaderAdmissionIsGloballyBounded(t *testing.T) {
	service := NewService(nil, nil, WithConcurrentArchiveReaders(1))

	release, err := service.acquireArchiveReader(access.SystemContext(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	ctx, cancel := context.WithCancel(access.SystemContext(context.Background()))
	cancel()

	if _, err := service.acquireArchiveReader(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("second reader admission = %v, want cancellation while the only slot is held", err)
	}
}
