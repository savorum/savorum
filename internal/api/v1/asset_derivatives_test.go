package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/devtools/testfixture"
)

func TestAssetDerivativeRouteScopeAndHTTPMetadata(t *testing.T) {
	data := derivativeTestPNG(t)
	handler, _, _ := testAPI(t)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	upload, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/v1/assets", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	upload.Header.Set("Content-Type", "application/octet-stream")
	upload.Header.Set("X-Asset-Media-Type", "image/png")

	result, err := server.Client().Do(upload)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()

	if result.StatusCode != http.StatusCreated {
		t.Fatalf("upload status %d", result.StatusCode)
	}

	var blob assetBlob
	if err := json.NewDecoder(result.Body).Decode(&blob); err != nil {
		t.Fatal(err)
	}

	digest := blob.SHA256
	doc := testfixture.Document()
	doc.Assets[0].SHA256 = digest
	doc.Assets[0].Size = int64(len(data))
	doc.Assets[0].MediaType = "image/png"
	doc.Assets[0].Path = "assets/derivative.png"
	entry := createRecipe(t, handler, doc)
	path := "/api/v1/recipes/" + entry.ID + "/assets/" + blob.ID + "/derivatives/card"
	get := doServerRequest(t, server, http.MethodGet, path, "")
	body, err := io.ReadAll(get.Body)
	_ = get.Body.Close()

	if err != nil {
		t.Fatal(err)
	}

	if get.StatusCode != http.StatusOK || len(body) == 0 || get.Header.Get("Cache-Control") != "private, no-cache, must-revalidate" {
		t.Fatalf("GET status=%d bytes=%d headers=%v", get.StatusCode, len(body), get.Header)
	}

	size, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || size.Width != 640 || size.Height != 320 {
		t.Fatalf("card derivative dimensions = %dx%d, err = %v", size.Width, size.Height, err)
	}

	original := doServerRequest(t, server, http.MethodGet, strings.TrimSuffix(path, "/derivatives/card"), "")
	originalBytes, readErr := io.ReadAll(original.Body)

	_ = original.Body.Close()
	if readErr != nil || original.StatusCode != http.StatusOK || !bytes.Equal(originalBytes, data) {
		t.Fatalf("original after rendering: status %d, read error %v", original.StatusCode, readErr)
	}

	head := doServerRequest(t, server, http.MethodHead, path, "")
	headBody, _ := io.ReadAll(head.Body)
	_ = head.Body.Close()

	if head.StatusCode != http.StatusOK || len(headBody) != 0 {
		t.Fatalf("HEAD status=%d body=%d", head.StatusCode, len(headBody))
	}

	for _, key := range []string{"Content-Type", "Content-Length", "Cache-Control", "Content-Security-Policy", "Cross-Origin-Resource-Policy", "X-Content-Type-Options"} {
		if head.Header.Get(key) != get.Header.Get(key) {
			t.Fatalf("%s GET=%q HEAD=%q", key, get.Header.Get(key), head.Header.Get(key))
		}
	}

	denied := doServerRequest(t, server, http.MethodGet, "/api/v1/recipes/nope/assets/sha256:"+digest+"/derivatives/card", "")
	_ = denied.Body.Close()

	if denied.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong recipe status=%d", denied.StatusCode)
	}

	for _, location := range []string{path, "/api/v1/recipes/nope/assets/sha256:" + digest + "/derivatives/card"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+location, nil)
		if err != nil {
			t.Fatal(err)
		}

		request.Header.Set("If-None-Match", "W/"+get.Header.Get("ETag"))

		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()

		if err != nil {
			t.Fatal(err)
		}

		want := http.StatusNotModified
		if location != path {
			want = http.StatusNotFound
		}

		if response.StatusCode != want {
			t.Fatalf("conditional read %s = %d", location, response.StatusCode)
		}

		if want == http.StatusNotModified && (len(body) != 0 || response.Header.Get("ETag") != get.Header.Get("ETag")) {
			t.Fatalf("revalidation returned bytes or lost its ETag: %v", response.Header)
		}
	}
}

func TestDerivativeCacheEvictionRegenerates(t *testing.T) {
	cache := derivativeCache{}
	// Three results of this size exceed the cache budget.
	data := make([]byte, derivativeCacheBytes/2)

	service := &derivativeAssetService{data: data}
	for _, id := range []assets.ID{"first", "second", "first", "third", "first"} {
		service.blob.ID = id
		if _, err := cache.getOrCreate(t.Context(), service, id, "card"); err != nil {
			t.Fatal(err)
		}
	}

	if service.calls != 4 {
		t.Fatalf("render calls = %d, want 4", service.calls)
	}
}

type derivativeAssetService struct {
	blob  assets.Blob
	data  []byte
	calls int
}

func (s *derivativeAssetService) Derivative(_ context.Context, id assets.ID, _ string) ([]byte, error) {
	if id != s.blob.ID {
		return nil, assets.ErrNotFound
	}

	s.calls++

	return s.data, nil
}

func derivativeTestPNG(t *testing.T) []byte {
	t.Helper()

	picture := image.NewNRGBA(image.Rect(0, 0, 800, 400))

	for y := range 400 {
		for x := range 800 {
			picture.Set(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}

	var data bytes.Buffer
	if err := png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}

	return data.Bytes()
}

func TestDerivativeErrorsKeepUnsupportedFormatsApartFromStoreFailures(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		err    error
		status int
	}{
		{fmt.Errorf("decode derivative image: %w", assets.ErrDerivativeUnavailable), http.StatusUnsupportedMediaType},
		{assets.ErrNotFound, http.StatusNotFound},
		{fmt.Errorf("%w: stored bytes exceed their recorded size", assets.ErrIntegrity), http.StatusInternalServerError},
		{assets.ErrTooLarge, http.StatusRequestEntityTooLarge},
		{errors.New("disk failed"), http.StatusInternalServerError},
	} {
		var problem *Problem
		if !errors.As(derivativeError(testCase.err), &problem) || problem.Status != testCase.status {
			t.Errorf("derivativeError(%v) = %#v; want status %d", testCase.err, problem, testCase.status)
		}
	}
}

type waitingDerivativeService struct {
	derivativeAssetService
	entered chan struct{}
	release chan struct{}
}

func (s *waitingDerivativeService) Derivative(ctx context.Context, id assets.ID, preset string) ([]byte, error) {
	close(s.entered)

	select {
	case <-s.release:
		return s.derivativeAssetService.Derivative(ctx, id, preset)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestCachedImagesAndCancelledWaitersDoNotWaitForAnotherDecode(t *testing.T) {
	data := derivativeTestPNG(t)
	warm := &derivativeAssetService{blob: assets.Blob{ID: "sha256:warm", Size: int64(len(data))}, data: data}

	cache := derivativeCache{entries: make(map[string][]byte)}
	if _, err := cache.getOrCreate(access.SystemContext(t.Context()), warm, warm.blob.ID, "card"); err != nil {
		t.Fatal(err)
	}

	cold := &waitingDerivativeService{blob: assets.Blob{ID: "sha256:cold", Size: int64(len(data))}, data: data, entered: make(chan struct{}), release: make(chan struct{})}
	finished := make(chan error, 1)

	go func() {
		_, err := cache.getOrCreate(access.SystemContext(t.Context()), cold, cold.blob.ID, "card")
		finished <- err
	}()

	<-cold.entered
	defer func() {
		close(cold.release)

		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()

	ctx, cancel := context.WithCancel(access.SystemContext(t.Context()))
	cancel()

	if _, err := cache.getOrCreate(ctx, cold, cold.blob.ID, "card"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled duplicate: %v", err)
	}

	cached := make(chan error, 1)

	go func() {
		_, err := cache.getOrCreate(access.SystemContext(t.Context()), warm, warm.blob.ID, "card")
		cached <- err
	}()

	select {
	case err := <-cached:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("a cache hit waited behind image generation")
	}
}

type cancelFirstDerivativeService struct {
	derivativeAssetService
	once    sync.Once
	entered chan struct{}
}

func (s *cancelFirstDerivativeService) Derivative(ctx context.Context, id assets.ID, preset string) ([]byte, error) {
	first := false

	s.once.Do(func() { first = true; close(s.entered) })

	if first {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	return s.derivativeAssetService.Derivative(ctx, id, preset)
}

type observedWaitContext struct {
	context.Context //nolint:containedctx // A context decorator observes admission to a shared decode.
	once            sync.Once
	waiting         chan struct{}
}

func (ctx *observedWaitContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.waiting) })
	return ctx.Context.Done()
}

func TestCancelledImageGenerationDoesNotCancelAnotherCaller(t *testing.T) {
	data := derivativeTestPNG(t)
	service := &cancelFirstDerivativeService{blob: assets.Blob{ID: "sha256:cancel-first", Size: int64(len(data))}, data: data, entered: make(chan struct{})}
	cache := derivativeCache{}

	first, cancel := context.WithCancel(access.SystemContext(t.Context()))
	defer cancel()

	firstResult := make(chan error, 1)

	go func() {
		_, err := cache.getOrCreate(first, service, service.blob.ID, "card")
		firstResult <- err
	}()

	<-service.entered

	second := &observedWaitContext{Context: access.SystemContext(t.Context()), waiting: make(chan struct{})}
	secondResult := make(chan error, 1)

	go func() {
		_, err := cache.getOrCreate(second, service, service.blob.ID, "card")
		secondResult <- err
	}()

	<-second.waiting
	cancel()

	if err := <-firstResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller: %v", err)
	}

	if err := <-secondResult; err != nil {
		t.Fatalf("live caller inherited another caller's cancellation: %v", err)
	}
}
