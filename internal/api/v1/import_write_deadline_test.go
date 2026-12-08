package v1

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/library"
)

type slowPreviewCommit struct {
	hold time.Duration
}

func (s slowPreviewCommit) CommitPreviewWithOptions(context.Context, string, []string, library.DuplicatePolicy, exchange.PreviewCommitOptions) (exchange.ImportCommitResult, error) {
	time.Sleep(s.hold)

	return exchange.ImportCommitResult{}, nil
}

func (slowPreviewCommit) ReconcilePreviewWithOptions(context.Context, string, []exchange.PreviewResolution, exchange.PreviewCommitOptions) (exchange.ImportCommitResult, error) {
	panic("unexpected reconciliation")
}

func TestImportPreviewCommitAnswersAfterTheServerWriteTimeout(t *testing.T) {
	mux := http.NewServeMux()
	registerPreviewCommit(humago.New(mux, huma.DefaultConfig("test", "1")), slowPreviewCommit{hold: 300 * time.Millisecond})

	listener, err := (&net.ListenConfig{}).Listen(access.SystemContext(t.Context()), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	server := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second, WriteTimeout: 100 * time.Millisecond}
	go func() { _ = server.Serve(listener) }()

	t.Cleanup(func() { _ = server.Close() })

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+listener.Addr().String()+"/api/v1/recipes/import-previews/preview/commit", strings.NewReader(`{"item_ids":["one"]}`))
	if err != nil {
		t.Fatal(err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("commit lost its response after the write timeout: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
}
