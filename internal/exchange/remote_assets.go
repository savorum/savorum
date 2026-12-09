package exchange

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/importer"
	"github.com/savorum/savorum/internal/recipe"
)

type stagedRemoteAsset struct {
	bytes      []byte
	mediaType  string
	sha256     string
	cropBank   assets.CropHashBank
	phashValid bool
	width      int
	height     int
}

func (s *stagedRemoteAsset) ensureMetadata() {
	if s.sha256 == "" && len(s.bytes) > 0 {
		sum := sha256.Sum256(s.bytes)
		s.sha256 = hex.EncodeToString(sum[:])
	}

	if !s.phashValid && len(s.bytes) > 0 {
		if bank, w, h, err := assets.ComputeBytesCropHashBank(s.bytes); err == nil {
			s.cropBank = bank
			s.phashValid = true
			s.width = w
			s.height = h
		}
	}
}

// RemoteImportLimits bound untrusted public-network work for one import.
// Redirects are additionally capped at webrecipe.MaximumRedirects per request,
// so Requests also bounds aggregate redirect amplification.
//
// Requests, Bytes, and Duration bound one batch of staging rather than a whole
// commit; a large import is staged as a sequence of batches so a single budget
// never silently discards the photographs at the back of the queue.
//
// AssetsPerRecipe keeps the aggregate proportional: outbound work for one
// commit cannot exceed the selected recipes times this number, so an uploaded
// file naming thousands of image URLs cannot turn one import into an
// amplifier. Preview retrieval is bounded separately in PreviewLimits.
type RemoteImportLimits struct {
	AssetsPerRecipe int
	Requests        int
	Bytes           int64
	Concurrent      int
	Duration        time.Duration
}

// DefaultRemoteImportLimits bounds remote fetch count, size, concurrency, and elapsed time.
func DefaultRemoteImportLimits() RemoteImportLimits {
	return RemoteImportLimits{
		AssetsPerRecipe: 12, Requests: 32, Bytes: 64 << 20,
		Concurrent: 2, Duration: time.Minute,
	}
}

// maximumRemoteAttempts bounds retries per photograph within one commit, so
// outbound work never exceeds the addresses in the selection times this number.
const maximumRemoteAttempts = 3

type remoteMaterialization int

const (
	remoteMaterialized remoteMaterialization = iota
	remoteMaterializationDeferred
	remoteMaterializationFailed
)

func (s *Service) materializeRemoteAssets(ctx context.Context, recipes []recipe.Document, items []ImportItem, decisions []bool, outcomes map[string]remoteStagingOutcome) ([]int, [][]importer.RemoteAsset, [][]importer.RemoteAsset) {
	dropped := make([]int, len(items))
	deferred := make([][]importer.RemoteAsset, len(items))

	unresolved := make([][]importer.RemoteAsset, len(items))
	for index := range items {
		if !decisions[index] {
			continue
		}

		for _, group := range remoteImageGroups(items[index], &recipes[index]) {
			switch s.materializeImageGroup(ctx, &recipes[index], items[index], group, outcomes) {
			case remoteMaterialized:
			case remoteMaterializationDeferred:
				for _, assetIndex := range group {
					deferred[index] = append(deferred[index], items[index].RemoteAssets[assetIndex])
				}
			case remoteMaterializationFailed:
				dropped[index]++
				for _, assetIndex := range group {
					unresolved[index] = append(unresolved[index], items[index].RemoteAssets[assetIndex])
				}
			}
		}
	}

	return dropped, deferred, unresolved
}

func (s *Service) materializeRemoteAsset(ctx context.Context, document *recipe.Document, item ImportItem, remote importer.RemoteAsset, index int, outcomes map[string]remoteStagingOutcome) remoteMaterialization {
	identity, err := canonicalRemoteURL(remote.URL)
	if err != nil || item.stagedRemote == nil {
		return remoteMaterializationFailed
	}

	staged, ok := item.stagedRemote[identity]
	if !ok {
		if outcomes[identity] == remoteDeferred {
			return remoteMaterializationDeferred
		}

		return remoteMaterializationFailed
	}

	fetched := FetchedAsset{Body: io.NopCloser(bytes.NewReader(staged.bytes)), MediaType: staged.mediaType, Size: int64(len(staged.bytes))}
	blob, ingestErr := s.storePhotograph(ctx, fetched)

	closeErr := fetched.Body.Close()
	if ingestErr != nil || closeErr != nil {
		if closeErr == nil && admissionRefused(ingestErr) {
			return remoteMaterializationDeferred
		}

		return remoteMaterializationFailed
	}

	logicalID := remote.LogicalID
	if logicalID == "" {
		logicalID = fmt.Sprintf("imported-image-%d", index+1)
	}

	document.Assets = append(document.Assets, recipe.Asset{ID: logicalID, Path: "assets/" + logicalID + extensionForMediaType(blob.MediaType), MediaType: blob.MediaType, SHA256: blob.ContentHash, Size: blob.Size, Role: remote.Role, Alt: remote.Alt, Caption: remote.Caption, Creator: remote.Creator, Credit: remote.Credit, Rights: remote.Rights, License: remote.License, SourceURL: remote.URL})
	if remote.RecipeImage {
		document.ImageRefs = append(document.ImageRefs, logicalID)
		if document.PrimaryImage == "" {
			document.PrimaryImage = logicalID
		}
	}

	return remoteMaterialized
}

type remoteStagingOutcome int

const (
	remoteStaged remoteStagingOutcome = iota
	remoteDeferred
	remoteFailed
)

func (s *Service) stageDirectRemoteAssets(ctx context.Context, items []ImportItem, decisions []bool) map[string]remoteStagingOutcome {
	ctx, cancel := context.WithTimeout(ctx, s.remoteLimits.Duration)
	defer cancel()

	staged, outcomes, pending := s.prepareRemoteStaging(items, decisions)

	budget := remoteStagingBudget{requests: len(staged)}
	for _, asset := range staged {
		budget.used += int64(len(asset.bytes))
	}

	attempts := map[string]int{}

	for len(pending) > 0 {
		if ctx.Err() != nil || budget.requests >= s.remoteLimits.Requests || budget.used >= s.remoteLimits.Bytes {
			break
		}

		unreached, retry := s.stageRemoteBatch(ctx, pending, staged, outcomes, attempts, &budget)
		if len(unreached) >= len(pending) && len(retry) == 0 {
			outcomes[unreached[0]] = remoteDeferred
			unreached = unreached[1:]
		}

		pending = unreached
		pending = append(pending, retry...)
	}

	for _, identity := range pending {
		if _, seen := outcomes[identity]; !seen {
			outcomes[identity] = remoteDeferred
		}
	}

	return outcomes
}

func (s *Service) prepareRemoteStaging(items []ImportItem, decisions []bool) (map[string]stagedRemoteAsset, map[string]remoteStagingOutcome, []string) {
	staged := map[string]stagedRemoteAsset{}
	outcomes := map[string]remoteStagingOutcome{}

	for index := range items {
		if !decisions[index] {
			continue
		}

		for identity, asset := range items[index].stagedRemote {
			staged[identity] = asset
			outcomes[identity] = remoteStaged
		}
	}

	var pending []string

	queued := map[string]bool{}

	for index := range items {
		if !decisions[index] {
			continue
		}

		items[index].stagedRemote = staged
		pending = append(pending, s.queueRemoteAssets(items[index].RemoteAssets, staged, outcomes, queued)...)
	}

	return staged, outcomes, pending
}

func (s *Service) queueRemoteAssets(remotes []importer.RemoteAsset, staged map[string]stagedRemoteAsset, outcomes map[string]remoteStagingOutcome, queued map[string]bool) []string {
	var pending []string

	allowed := 0

	for _, remote := range remotes {
		identity, err := canonicalRemoteURL(remote.URL)
		if err != nil {
			continue
		}

		if _, already := staged[identity]; already {
			continue
		}

		if allowed >= s.remoteLimits.AssetsPerRecipe {
			if _, seen := outcomes[identity]; !seen {
				outcomes[identity] = remoteFailed
			}

			continue
		}

		allowed++

		if queued[identity] {
			continue
		}

		queued[identity] = true
		pending = append(pending, identity)
	}

	return pending
}

type remoteStagingBudget struct {
	requests int
	used     int64
}

func (s *Service) stageRemoteBatch(
	parent context.Context, pending []string, staged map[string]stagedRemoteAsset,
	outcomes map[string]remoteStagingOutcome, attempts map[string]int, budget *remoteStagingBudget,
) (unreached, retry []string) {
	ctx := parent

	record := func(identity string, cause error) {
		if errors.Is(cause, ErrRemoteAssetUnusable) {
			outcomes[identity] = remoteFailed
			return
		}

		if attempts[identity] < maximumRemoteAttempts {
			retry = append(retry, identity)
			return
		}

		outcomes[identity] = remoteDeferred
	}
	for index, identity := range pending {
		if parent.Err() != nil {
			return pending[index:], retry
		}

		if ctx.Err() != nil || budget.requests >= s.remoteLimits.Requests || budget.used >= s.remoteLimits.Bytes {
			return pending[index:], retry
		}

		budget.requests++
		attempts[identity]++

		fetched, err := s.inputs.fetchRemote(ctx, identity)
		if err != nil {
			if ctx.Err() != nil {
				return pending[index:], retry
			}

			record(identity, err)

			continue
		}

		data, readErr := io.ReadAll(io.LimitReader(fetched.Body, s.remoteLimits.Bytes-budget.used+1))

		remaining := s.remoteLimits.Bytes - budget.used
		budget.used += min(int64(len(data)), remaining)

		closeErr := fetched.Body.Close()
		if readErr != nil || closeErr != nil {
			if ctx.Err() != nil {
				return pending[index:], retry
			}

			record(identity, errors.Join(readErr, closeErr))

			continue
		}

		if int64(len(data)) > remaining {
			if remaining == s.remoteLimits.Bytes {
				outcomes[identity] = remoteFailed
				continue
			}

			return pending[index:], retry
		}

		staged[identity] = stagedRemoteAsset{bytes: data, mediaType: fetched.MediaType}
		outcomes[identity] = remoteStaged
	}

	return nil, retry
}

// storePhotograph puts one fetched photograph away, waiting rather than
// failing when the asset service is momentarily busy.
//
// The per-minute upload meter is admission control for untrusted HTTP clients;
// an import's outbound work is already bounded, so it paces itself to the
// meter instead of dropping photographs it has fetched. Capacity bounds that
// protect the disk are still enforced by the asset service and never waited on.
func (s *Service) storePhotograph(ctx context.Context, fetched FetchedAsset) (assets.Blob, error) {
	body, err := io.ReadAll(io.LimitReader(fetched.Body, maximumRemoteImageBytes+1))
	if err != nil {
		return assets.Blob{}, fmt.Errorf("read fetched photograph: %w", err)
	}

	options := assets.IngestOptions{Size: sizeOrNil(int64(len(body))), MediaType: fetched.MediaType}

	var lastErr error

	attempts := max(1, s.ingestAttempts)
	for attempt := range attempts {
		if attempt > 0 && s.ingestRetryDelay > 0 {
			timer := time.NewTimer(s.ingestRetryDelay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return assets.Blob{}, fmt.Errorf("wait to ingest photograph: %w", ctx.Err())
			}
		}

		blob, err := s.assets.Ingest(ctx, bytes.NewReader(body), options)
		if err == nil {
			return blob, nil
		}

		lastErr = err
		if !admissionRefused(err) {
			return assets.Blob{}, err
		}
	}

	return assets.Blob{}, lastErr
}

func admissionRefused(err error) bool {
	return errors.Is(err, assets.ErrBusy) || errors.Is(err, assets.ErrCapacity)
}

// Only deferred references are retried automatically.
func retainRemoteReferences(document *recipe.Document, deferred, unresolved []importer.RemoteAsset) {
	if len(deferred) == 0 && len(unresolved) == 0 {
		return
	}

	retained := map[string]any{}
	if entries := remoteReferenceEntries(deferred); len(entries) > 0 {
		retained["deferred"] = entries
	}

	if entries := remoteReferenceEntries(unresolved); len(entries) > 0 {
		retained["unresolved"] = entries
	}

	if len(retained) == 0 {
		return
	}

	if document.Extensions == nil {
		document.Extensions = map[string]any{}
	}

	document.Extensions["x-org.savorum.pending-images"] = retained
}

func remoteReferenceEntries(assets []importer.RemoteAsset) []any {
	entries := make([]any, 0, len(assets))
	for _, asset := range assets {
		entry := map[string]any{"url": asset.URL}
		// Steps refer to the photograph by this ID.
		if asset.LogicalID != "" {
			entry["logical_id"] = asset.LogicalID
		}

		if asset.Alt != "" {
			entry["alt"] = asset.Alt
		}

		if asset.Caption != "" {
			entry["caption"] = asset.Caption
		}

		if asset.Role != "" {
			entry["role"] = asset.Role
		}

		for key, value := range map[string]string{"creator": asset.Creator, "credit": asset.Credit, "rights": asset.Rights} {
			if value != "" {
				entry[key] = value
			}
		}

		if asset.License != nil {
			entry["license"] = map[string]any{"name": asset.License.Name, "url": asset.License.URL}
		}

		if asset.RecipeImage {
			entry["recipe_image"] = true
		}

		entries = append(entries, entry)
	}

	return entries
}

// sizeOrNil passes a declared length through and says nothing when there was
// none, rather than asserting a zero the store would believe.
func sizeOrNil(size int64) *int64 {
	if size < 0 {
		return nil
	}

	return &size
}

func extensionForMediaType(mediaType string) string {
	if extensions, err := mime.ExtensionsByType(mediaType); err == nil && len(extensions) > 0 {
		for _, extension := range extensions {
			if extension == ".jpg" || extension == ".png" || extension == ".webp" || extension == ".gif" || extension == ".avif" {
				return extension
			}
		}
	}

	extension := filepath.Ext("image." + strings.TrimPrefix(mediaType, "image/"))
	if extension == ".jpeg" {
		return ".jpg"
	}

	return extension
}
