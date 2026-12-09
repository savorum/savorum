package exchange

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/savorum/savorum/internal/importer/webrecipe"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
)

// PreviewSourceRefreshURL fetches and interprets the current source through
// the same outbound policy as ordinary URL imports, then hands the candidate
// to the library's semantic refresh planner. It performs no write.
func (s *Service) PreviewSourceRefreshURL(ctx context.Context, id library.EntryID, rawURL string, expectedRevision uint64) (library.SourceRefreshPreview, error) {
	preview, err := s.Previews.PreviewURL(ctx, rawURL)
	if err != nil {
		return library.SourceRefreshPreview{}, err
	}

	if len(preview.Items) != 1 {
		s.Previews.CancelPreview(preview.ID)
		return library.SourceRefreshPreview{}, &webrecipe.Failure{Code: webrecipe.NoRecipeStructuredData, Message: "source refresh requires exactly one recipe on the page"}
	}

	current, err := s.library.Get(ctx, id)
	if err != nil {
		s.Previews.CancelPreview(preview.ID)
		return library.SourceRefreshPreview{}, err
	}
	// A source may publish a new portable ID when it is refreshed. The local
	// library entry remains the trusted identity for this operation.
	candidate := preview.Items[0].Recipe

	candidate.ID = current.Recipe.ID
	if err := s.materializeRefreshAssets(ctx, preview.ID, &candidate); err != nil {
		s.Previews.CancelPreview(preview.ID)
		return library.SourceRefreshPreview{}, err
	}

	s.Previews.CancelPreview(preview.ID)

	return s.library.CheckSourceUpdates(ctx, id, candidate, expectedRevision)
}

// Stored bytes are content-addressed and collectable if the caller abandons the refresh review.
func (s *Service) materializeRefreshAssets(ctx context.Context, previewID string, document *recipe.Document) error {
	item, err := s.Previews.refreshItem(ctx, previewID)
	if err != nil {
		return err
	}

	items := []ImportItem{item}

	stagedOutcomes := s.stageDirectRemoteAssets(ctx, items, []bool{true})
	for index, remote := range items[0].RemoteAssets {
		identity, err := canonicalRemoteURL(remote.URL)
		if err != nil {
			continue
		}

		staged, ok := items[0].stagedRemote[identity]
		if !ok || stagedOutcomes[identity] != remoteStaged {
			continue
		}

		fetched := FetchedAsset{Body: io.NopCloser(bytes.NewReader(staged.bytes)), MediaType: staged.mediaType, Size: int64(len(staged.bytes))}
		blob, ingestErr := s.storePhotograph(ctx, fetched)
		closeErr := fetched.Body.Close()

		if ingestErr != nil {
			return fmt.Errorf("store refreshed photograph: %w", ingestErr)
		}

		if closeErr != nil {
			return fmt.Errorf("close refreshed photograph: %w", closeErr)
		}

		logicalID := remote.LogicalID
		if logicalID == "" {
			logicalID = fmt.Sprintf("refreshed-image-%d", index+1)
		}

		document.Assets = append(document.Assets, recipe.Asset{ID: logicalID, Path: "assets/" + logicalID + extensionForMediaType(blob.MediaType), MediaType: blob.MediaType, SHA256: blob.ContentHash, Size: blob.Size, Role: remote.Role, Alt: remote.Alt, Caption: remote.Caption, Creator: remote.Creator, Credit: remote.Credit, Rights: remote.Rights, License: remote.License, SourceURL: remote.URL})
		if remote.RecipeImage {
			document.ImageRefs = append(document.ImageRefs, logicalID)
			if document.PrimaryImage == "" {
				document.PrimaryImage = logicalID
			}
		}
	}

	return nil
}

func (s *PreviewStore) refreshItem(ctx context.Context, previewID string) (ImportItem, error) {
	s.previewsMu.Lock()
	defer s.previewsMu.Unlock()

	session := s.previews[previewID]
	if session == nil || session.scope != s.previewScope(ctx) || session.candidates["item-1"] == nil {
		return ImportItem{}, ErrPreviewNotFound
	}

	return session.candidates["item-1"].item, nil
}
