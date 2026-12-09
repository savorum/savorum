package exchange

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/imaging"
	"github.com/savorum/savorum/internal/importer/webrecipe"
)

// FetchedAsset is an asset fetched from a remote recipe source.
type FetchedAsset struct {
	Body      io.ReadCloser
	MediaType string
	Size      int64
}

// ErrRemoteAssetUnusable marks a fetch failure no retry can change: an address
// that is not a usable address, a server that says the photograph is not there,
// or a response that is not an image.
//
// Everything else is transient and retried, including errors from a fetcher
// that does not classify them, so a photograph one attempt away is never
// reported as lost.
var ErrRemoteAssetUnusable = errors.New("remote address cannot yield a photograph")

// RemoteAssetFetcher retrieves assets referenced by remote recipe sources.
type RemoteAssetFetcher interface {
	Fetch(ctx context.Context, rawURL string) (FetchedAsset, error)
}

func (s *importInputs) fetchRemote(ctx context.Context, rawURL string) (FetchedAsset, error) {
	select {
	case s.remoteSlots <- struct{}{}:
		defer func() { <-s.remoteSlots }()
	case <-ctx.Done():
		return FetchedAsset{}, fmt.Errorf("wait for remote fetch capacity: %w", ctx.Err())
	}

	return s.fetcher.Fetch(ctx, rawURL)
}

func canonicalRemoteURL(rawURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("invalid remote image URL")
	}

	parsed.Fragment = ""
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)

	return parsed.String(), nil
}

const maximumRemoteImageBytes = webrecipe.MaximumImageBytes

type httpRemoteAssetFetcher struct{ client *http.Client }

func newHTTPRemoteAssetFetcher() httpRemoteAssetFetcher {
	return httpRemoteAssetFetcher{client: &http.Client{
		Transport:     webrecipe.SafeTransport(),
		Timeout:       30 * time.Second,
		CheckRedirect: webrecipe.SafeRedirectPolicy,
	}}
}

func (fetcher httpRemoteAssetFetcher) Fetch(ctx context.Context, rawURL string) (FetchedAsset, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return FetchedAsset{}, fmt.Errorf("%w: invalid remote image URL", ErrRemoteAssetUnusable)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return FetchedAsset{}, fmt.Errorf("create remote image request: %w", err)
	}

	request.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,image/gif")
	request.Header.Set("User-Agent", webrecipe.UserAgent)

	response, err := fetcher.client.Do(request)
	if err != nil {
		return FetchedAsset{}, fmt.Errorf("fetch remote image: %w", err)
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		if response.StatusCode >= 400 && response.StatusCode < 500 && response.StatusCode != http.StatusTooManyRequests {
			return FetchedAsset{}, fmt.Errorf("%w: remote server returned %s", ErrRemoteAssetUnusable, response.Status)
		}

		return FetchedAsset{}, fmt.Errorf("remote server returned %s", response.Status)
	}

	if response.ContentLength > maximumRemoteImageBytes {
		_ = response.Body.Close()
		return FetchedAsset{}, fmt.Errorf("%w: remote image exceeds 16 MiB", ErrRemoteAssetUnusable)
	}
	// Read one byte past the ceiling before returning an asset. Returning a
	// merely truncated stream would let a chunked response larger than the
	// policy masquerade as a valid image exactly at the limit.
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maximumRemoteImageBytes+1))
	closeErr := response.Body.Close()

	if readErr != nil {
		return FetchedAsset{}, fmt.Errorf("read remote image response: %w", readErr)
	}

	if closeErr != nil {
		return FetchedAsset{}, fmt.Errorf("close remote image response: %w", closeErr)
	}

	if len(data) > maximumRemoteImageBytes {
		return FetchedAsset{}, fmt.Errorf("%w: remote image exceeds 16 MiB", ErrRemoteAssetUnusable)
	}

	if len(data) == 0 {
		return FetchedAsset{}, fmt.Errorf("%w: remote image is empty", ErrRemoteAssetUnusable)
	}

	mediaType := imaging.Detect(data)
	if !imaging.Decodable(mediaType) {
		return FetchedAsset{}, fmt.Errorf("%w: remote content is not a supported image", ErrRemoteAssetUnusable)
	}

	return FetchedAsset{Body: io.NopCloser(bytes.NewReader(data)), MediaType: mediaType, Size: int64(len(data))}, nil
}
