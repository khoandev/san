package resource

import (
	"container/list"
	"context"
	"crypto/sha256"
	"sync"
)

// Cache bounds the content the router keeps for repeated reads. One session
// owns one cache; a version change misses, so stale content is never served.
const (
	maxCacheBytes      = 8 << 20
	maxCacheEntries    = 64
	minCacheEntryBytes = 8 << 10
)

// Cache is a bounded LRU keyed by target, version and read window. Entries with
// identical content share one document.
type Cache struct {
	mu      sync.Mutex
	entries map[string]*cacheEntry
	byHash  map[[sha256.Size]byte]*cacheEntry
	lru     *list.List
	bytes   int
}

type cacheEntry struct {
	doc    *Document
	hash   [sha256.Size]byte
	hashed bool
	size   int
	keys   map[string]struct{}
	elem   *list.Element
}

// NewCache returns an empty bounded cache.
func NewCache() *Cache {
	return &Cache{
		entries: make(map[string]*cacheEntry),
		byHash:  make(map[[sha256.Size]byte]*cacheEntry),
		lru:     list.New(),
	}
}

type cacheKeyType struct{}

// WithCache binds a content cache to the call's context.
func WithCache(ctx context.Context, c *Cache) context.Context {
	return context.WithValue(ctx, cacheKeyType{}, c)
}

// CacheFromContext returns the content cache carried by ctx, or nil.
func CacheFromContext(ctx context.Context) *Cache {
	c, _ := ctx.Value(cacheKeyType{}).(*Cache)
	return c
}

// Get returns a clone of the cached document, because callers mutate the
// document they receive.
func (c *Cache) Get(key string) (*Document, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.lru.MoveToFront(entry.elem)
	return cloneDocument(entry.doc), true
}

// Put stores a document when its content is worth caching. Identical content
// already in the cache is shared instead of copied.
func (c *Cache) Put(key string, doc *Document) {
	if c == nil || doc == nil {
		return
	}
	size := documentBytes(doc)
	if size < minCacheEntryBytes || size > maxCacheBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.entries[key]; ok {
		c.detachKey(key, existing)
	}
	if entry := c.identicalLocked(doc, size); entry != nil {
		entry.keys[key] = struct{}{}
		c.entries[key] = entry
		c.lru.MoveToFront(entry.elem)
		return
	}
	entry := &cacheEntry{
		doc:  cloneDocument(doc),
		size: size,
		keys: map[string]struct{}{key: {}},
	}
	entry.elem = c.lru.PushFront(entry)
	c.entries[key] = entry
	c.bytes += size
	for c.lru.Len() > maxCacheEntries || c.bytes > maxCacheBytes {
		last := c.lru.Back()
		if last == nil {
			break
		}
		c.removeEntry(last.Value.(*cacheEntry))
	}
}

// identicalLocked returns the entry holding the same bytes as doc. Hashing is
// lazy: a document is hashed only when an entry of the same size exists, so the
// first read of a file pays no hash cost and sharing stays content-exact.
func (c *Cache) identicalLocked(doc *Document, size int) *cacheEntry {
	var candidates []*cacheEntry
	for e := c.lru.Front(); e != nil; e = e.Next() {
		if entry := e.Value.(*cacheEntry); entry.size == size {
			candidates = append(candidates, entry)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	hash := documentHash(doc)
	for _, entry := range candidates {
		if !entry.hashed {
			entry.hash = documentHash(entry.doc)
			entry.hashed = true
			c.byHash[entry.hash] = entry
		}
		if entry.hash == hash {
			return entry
		}
	}
	return nil
}

// Clear drops every cached document.
func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*cacheEntry)
	c.byHash = make(map[[sha256.Size]byte]*cacheEntry)
	c.lru.Init()
	c.bytes = 0
}

// detachKey removes one key from an entry and frees the entry when it was the
// last one pointing at it.
func (c *Cache) detachKey(key string, entry *cacheEntry) {
	delete(c.entries, key)
	delete(entry.keys, key)
	if len(entry.keys) == 0 {
		c.removeEntry(entry)
	}
}

func (c *Cache) removeEntry(entry *cacheEntry) {
	for key := range entry.keys {
		delete(c.entries, key)
	}
	if entry.hashed && c.byHash[entry.hash] == entry {
		delete(c.byHash, entry.hash)
	}
	c.lru.Remove(entry.elem)
	c.bytes -= entry.size
}

func documentBytes(doc *Document) int {
	size := len(doc.Text)
	for _, line := range doc.Lines {
		size += len(line.Text)
	}
	return size
}

func documentHash(doc *Document) [sha256.Size]byte {
	size := len(doc.Text)
	for _, line := range doc.Lines {
		size += len(line.Text) + 1
	}
	content := make([]byte, 0, size)
	content = append(content, doc.Text...)
	for _, line := range doc.Lines {
		content = append(content, line.Text...)
		content = append(content, 0)
	}
	return sha256.Sum256(content)
}

func cloneDocument(doc *Document) *Document {
	if doc == nil {
		return nil
	}
	clone := *doc
	if doc.Lines != nil {
		clone.Lines = make([]Line, len(doc.Lines))
		copy(clone.Lines, doc.Lines)
	}
	return &clone
}
