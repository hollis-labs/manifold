package inventory

import "sync"

// DefaultBlobCacheBytes bounds a BlobCache made by NewService.
const DefaultBlobCacheBytes = 32 << 20

// BlobCache keeps git blobs between builds, by repository and blob SHA. A blob is
// content-addressed, so a kept one is never stale: a build reads only the files that changed.
// It is what keeps the unmanaged detection and the shape checks, which read files of every
// repository, from costing GitHub calls on every build. When it holds more than its bound it
// starts again empty.
type BlobCache struct {
	mu    sync.Mutex
	max   int
	size  int
	blobs map[string][]byte
}

// NewBlobCache is a cache that holds up to max bytes.
func NewBlobCache(max int) *BlobCache {
	return &BlobCache{max: max, blobs: map[string][]byte{}}
}

func (b *BlobCache) get(repo, sha string) ([]byte, bool) {
	if b == nil || sha == "" {
		return nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, ok := b.blobs[repo+"@"+sha]
	return raw, ok
}

func (b *BlobCache) put(repo, sha string, raw []byte) {
	if b == nil || sha == "" || len(raw) > b.max {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.size+len(raw) > b.max {
		b.blobs, b.size = map[string][]byte{}, 0
	}
	if _, ok := b.blobs[repo+"@"+sha]; !ok {
		b.blobs[repo+"@"+sha] = raw
		b.size += len(raw)
	}
}
