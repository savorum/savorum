package v1

import (
	"io"
	"net/http"
	"time"
)

const (
	importBodyReadTimeout = 15 * time.Second
	importBodySlotLimit   = 2
)

// importBodyGate reserves upload memory per handler instance before reading
// multipart bodies.
type importBodyGate struct {
	slots chan struct{}
}

func newImportBodyGate() *importBodyGate {
	return &importBodyGate{slots: make(chan struct{}, importBodySlotLimit)}
}

func (g *importBodyGate) limit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case g.slots <- struct{}{}:
			defer func() { <-g.slots }()

			control := http.NewResponseController(w)
			_ = control.SetReadDeadline(time.Now().Add(importBodyReadTimeout))
			r.Body = &importBodyReader{ReadCloser: r.Body, control: control, remaining: r.ContentLength}

			next(w, r)
		default:
			w.Header().Set("Retry-After", "1")
			writeAssetHTTPError(w, http.StatusServiceUnavailable, "import-busy", "Other imports are using the available capacity. Try again shortly.")
		}
	}
}

type importBodyReader struct {
	io.ReadCloser
	control   *http.ResponseController
	remaining int64
}

func (b *importBodyReader) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)

	if err == io.EOF || b.remaining == 0 {
		_ = b.control.SetReadDeadline(time.Time{})
	}

	return n, err //nolint:wrapcheck // Preserve the io.Reader EOF contract.
}
