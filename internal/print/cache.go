package print

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"

	"github.com/hashicorp/golang-lru/v2/simplelru"
)

// The in-memory cache lets preview, download, and print of one specification
// reuse one set of bytes. Nothing is persisted.
const (
	defaultCacheEntries = 24
	defaultCacheBytes   = 96 << 20
)

type artifactCache struct {
	mutex    sync.Mutex
	entries  *simplelru.LRU[string, Artifact]
	bytes    int
	maxBytes int
}

func newArtifactCache(maxEntries, maxBytes int) *artifactCache {
	if maxEntries <= 0 {
		maxEntries = defaultCacheEntries
	}

	if maxBytes <= 0 {
		maxBytes = defaultCacheBytes
	}

	cache := &artifactCache{maxBytes: maxBytes}

	entries, err := simplelru.NewLRU(maxEntries, func(_ string, artifact Artifact) { cache.bytes -= len(artifact.PDF) })
	if err != nil {
		panic(err)
	}

	cache.entries = entries

	return cache
}

func (c *artifactCache) get(key, scope string) (Artifact, bool, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	entry, found := c.entries.Peek(key)
	if !found {
		return Artifact{}, false, nil
	}

	if entry.ID != key {
		return Artifact{}, false, fmt.Errorf("%w: held artifact does not match its key", ErrArtifactInvariant)
	}

	if entry.authorizationScope != scope {
		return Artifact{}, false, nil
	}

	c.entries.Get(key)

	return cloneArtifact(entry), true, nil
}

func (c *artifactCache) put(key string, artifact Artifact) error {
	if artifact.ID != key || artifact.authorizationScope == "" {
		return fmt.Errorf("%w: generated artifact does not match its key or scope", ErrArtifactInvariant)
	}

	if len(artifact.PDF) > c.maxBytes {
		return nil
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()

	if existing, found := c.entries.Peek(key); found {
		if !sameArtifact(existing, artifact) {
			return fmt.Errorf("%w: one key produced different artifacts", ErrArtifactInvariant)
		}

		c.entries.Get(key)

		return nil
	}

	artifact = cloneArtifact(artifact)
	c.bytes += len(artifact.PDF)
	c.entries.Add(key, artifact)

	for c.bytes > c.maxBytes {
		c.entries.RemoveOldest()
	}

	return nil
}

func cloneArtifact(artifact Artifact) Artifact {
	artifact.PDF = bytes.Clone(artifact.PDF)
	artifact.Warnings = append([]string(nil), artifact.Warnings...)
	artifact.Recipes = append([]ArtifactRecipe(nil), artifact.Recipes...)

	return artifact
}

func sameArtifact(left, right Artifact) bool {
	if !bytes.Equal(left.PDF, right.PDF) {
		return false
	}

	left.PDF, right.PDF = nil, nil

	return reflect.DeepEqual(left, right)
}
