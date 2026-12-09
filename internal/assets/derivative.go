package assets

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/savorum/savorum/internal/imaging"
)

// ErrDerivativeUnavailable reports a source that cannot produce a safe presentation image.
var ErrDerivativeUnavailable = errors.New("asset derivative unavailable")

// Derivative opens the stored original and renders the requested presentation size.
func (s *Service) Derivative(ctx context.Context, id ID, preset string) ([]byte, error) {
	blob, reader, err := s.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	if blob.Size < 0 || blob.Size > imaging.DerivativeLimits.Bytes {
		return nil, ErrTooLarge
	}

	source, err := io.ReadAll(io.LimitReader(reader, blob.Size+1))
	if err != nil {
		return nil, fmt.Errorf("read derivative source: %w", err)
	}

	if int64(len(source)) > blob.Size {
		return nil, fmt.Errorf("%w: stored bytes exceed their recorded size", ErrIntegrity)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	value, err := imaging.DeriveImage(source, imaging.DerivativePreset(preset))
	if errors.Is(err, imaging.ErrTooLarge) {
		return nil, fmt.Errorf("%w: %w", ErrTooLarge, err)
	}

	if errors.Is(err, imaging.ErrInvalid) || errors.Is(err, imaging.ErrUnsupported) {
		return nil, fmt.Errorf("%w: %w", ErrDerivativeUnavailable, err)
	}

	if err != nil {
		return nil, fmt.Errorf("derive presentation image: %w", err)
	}

	return value, nil
}
