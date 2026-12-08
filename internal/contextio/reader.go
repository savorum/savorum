// Package contextio adapts streams for cancellable operations.
package contextio

import (
	"context"
	"io"
)

// Reader checks cancellation before and after each bounded read.
func Reader(ctx context.Context, source io.Reader) io.Reader { return reader{ctx, source} }

type reader struct {
	ctx    context.Context //nolint:containedctx // reads share the enclosing operation's lifetime
	source io.Reader
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	n, err := r.source.Read(p[:min(len(p), 32<<10)])
	if canceled := r.ctx.Err(); canceled != nil {
		return 0, canceled
	}

	return n, err //nolint:wrapcheck // preserve EOF and underlying stream errors
}
