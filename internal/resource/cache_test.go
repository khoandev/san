package resource

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cacheBody() string { return strings.Repeat("cached line\n", 1000) }

func cacheDoc(text string) *Document {
	return &Document{Text: text, Lines: []Line{{Number: 1, Text: "line"}, {Number: 2, Text: "line"}}}
}

func TestCacheMinimumAndLimits(t *testing.T) {
	cache := NewCache()
	cache.Put("small", &Document{Text: "tiny"})
	if _, ok := cache.Get("small"); ok {
		t.Fatal("a document below the minimum was cached")
	}
	cache.Put("nil", nil)
	if _, ok := cache.Get("nil"); ok {
		t.Fatal("a nil document was cached")
	}

	body := cacheBody()
	for i := range maxCacheEntries + 1 {
		cache.Put(string(rune('a'+i)), cacheDoc(body+string(rune('a'+i))))
	}
	if got := len(cache.entries); got != maxCacheEntries {
		t.Fatalf("entries = %d, want %d", got, maxCacheEntries)
	}
	if _, ok := cache.Get("a"); ok {
		t.Fatal("the least recently used entry survived eviction")
	}
}

func TestCacheDeduplicatesContent(t *testing.T) {
	cache := NewCache()
	cache.Put("first", cacheDoc(cacheBody()))
	cache.Put("second", cacheDoc(cacheBody()))
	if len(cache.entries) != 2 {
		t.Fatalf("entries = %d, want 2 keys", len(cache.entries))
	}
	if cache.entries["first"] != cache.entries["second"] {
		t.Fatal("equal content was stored twice")
	}
	if len(cache.byHash) != 1 || cache.bytes != documentBytes(cacheDoc(cacheBody())) {
		t.Fatalf("hash entries = %d bytes = %d, want one shared copy", len(cache.byHash), cache.bytes)
	}
	if _, ok := cache.Get("first"); !ok {
		t.Fatal("shared entry missing")
	}
	if _, ok := cache.Get("second"); !ok {
		t.Fatal("shared entry missing after the first key read")
	}
}

func TestCacheGetReturnsClone(t *testing.T) {
	cache := NewCache()
	cache.Put("doc", cacheDoc(cacheBody()))
	first, ok := cache.Get("doc")
	if !ok {
		t.Fatal("cache miss")
	}
	first.Note = "mutated by the Read tool"
	first.Lines[0].Text = "changed"
	second, _ := cache.Get("doc")
	if second.Note != "" || second.Lines[0].Text != "line" {
		t.Fatalf("stored document was mutated through Get: %+v", second)
	}
}

func TestCacheClear(t *testing.T) {
	cache := NewCache()
	cache.Put("doc", cacheDoc(cacheBody()))
	cache.Clear()
	if _, ok := cache.Get("doc"); ok {
		t.Fatal("Clear kept a document")
	}
	if len(cache.entries) != 0 || len(cache.byHash) != 0 || cache.bytes != 0 {
		t.Fatalf("Clear left state: entries=%d byHash=%d bytes=%d", len(cache.entries), len(cache.byHash), cache.bytes)
	}
}

type cacheHandler struct {
	schemes []string
	base    string
	reads   int
	doc     *Document
}

func (h *cacheHandler) Schemes() []string { return h.schemes }
func (h *cacheHandler) Describe() string  { return "cached document" }
func (h *cacheHandler) Read(context.Context, Target, ReadOptions) (*Document, error) {
	h.reads++
	return h.doc, nil
}
func (h *cacheHandler) Locate(_ context.Context, t Target) (string, bool) {
	if filepath.IsAbs(t.Path) {
		return filepath.Clean(t.Path), true
	}
	return filepath.Clean(filepath.Join(h.base, t.Path)), true
}

func TestRouterCacheCountsReadsAndVersions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.txt")
	if err := os.WriteFile(path, []byte(cacheBody()), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := &cacheHandler{
		schemes: []string{"cache"},
		base:    dir,
		doc:     &Document{Path: "cache://doc", FilePath: path, Text: cacheBody() + "cache://doc"},
	}
	router := NewRouter()
	router.Register(handler)
	ctx := WithCache(context.Background(), NewCache())
	opts := ReadOptions{Offset: 0, Limit: 2000}

	for range 2 {
		if _, err := router.Read(ctx, "cache://doc.txt", opts); err != nil {
			t.Fatal(err)
		}
	}
	if handler.reads != 1 {
		t.Fatalf("identical reads called handler %d times, want 1", handler.reads)
	}

	if err := os.WriteFile(path, []byte(cacheBody()+"changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := router.Read(ctx, "cache://doc.txt", opts); err != nil {
		t.Fatal(err)
	}
	if handler.reads != 2 {
		t.Fatalf("changed version called handler %d times, want 2", handler.reads)
	}
}

func TestRouterCacheNormalizesPathSpellings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.txt")
	if err := os.WriteFile(path, []byte(cacheBody()), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := &cacheHandler{
		schemes: []string{"cache"},
		base:    dir,
		doc:     &Document{Path: "cache://doc", FilePath: path, Text: cacheBody() + "normalized"},
	}
	router := NewRouter()
	router.Register(handler)
	ctx := WithCache(context.Background(), NewCache())
	opts := ReadOptions{Offset: 0, Limit: 2000}

	for _, target := range []string{"cache://doc.txt", "cache://./doc.txt", "cache://" + filepath.ToSlash(path)} {
		if _, err := router.Read(ctx, target, opts); err != nil {
			t.Fatalf("Read(%q): %v", target, err)
		}
	}
	if handler.reads != 1 {
		t.Fatalf("path spellings called handler %d times, want 1", handler.reads)
	}
}
