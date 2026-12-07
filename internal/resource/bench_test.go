package resource

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type benchHandler struct{}

func (benchHandler) Schemes() []string { return []string{FileScheme} }
func (benchHandler) Describe() string  { return "" }
func (benchHandler) Read(context.Context, Target, ReadOptions) (*Document, error) {
	return &Document{Path: "/tmp/bench/file.go", FilePath: "/tmp/bench/file.go", Observed: true}, nil
}

func BenchmarkParsePlain(b *testing.B) {
	for b.Loop() {
		Parse("/home/user/project/internal/tool/fs/read.go")
	}
}

func BenchmarkParseURI(b *testing.B) {
	for b.Loop() {
		Parse("https://example.com/path/to/page?query=value")
	}
}

func BenchmarkRouterReadFile(b *testing.B) {
	r := NewRouter()
	r.Register(benchHandler{})
	ctx := context.Background()
	for b.Loop() {
		_, _ = r.Read(ctx, "/home/user/project/internal/tool/fs/read.go", ReadOptions{Offset: 1, Limit: 100})
	}
}

func benchmarkRouterFixture(b *testing.B) (*Router, string, string) {
	b.Helper()
	dir := b.TempDir()
	path := filepath.Join(dir, "doc.txt")
	body := strings.Repeat("cached line\n", 1000)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		b.Fatal(err)
	}
	handler := &cacheHandler{
		schemes: []string{"cache"},
		base:    dir,
		doc:     &Document{Path: "cache://doc.txt", FilePath: path, Text: body},
	}
	router := NewRouter()
	router.Register(handler)
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	return router, "cache://doc.txt", versionOf(info)
}

func BenchmarkParseSelector(b *testing.B) {
	for b.Loop() {
		Parse("https://example.com/path/to/page?meta#L10-L20")
	}
}

func BenchmarkRouterReadCached(b *testing.B) {
	router, target, _ := benchmarkRouterFixture(b)
	ctx := WithCache(context.Background(), NewCache())
	opts := ReadOptions{Offset: 1, Limit: 2000}
	if _, err := router.Read(ctx, target, opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := router.Read(ctx, target, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRouterMeta(b *testing.B) {
	router, target, _ := benchmarkRouterFixture(b)
	ctx := context.Background()
	doc, err := router.Read(ctx, target+"?meta", ReadOptions{})
	if err != nil {
		b.Fatal(err)
	}
	if len(doc.Text) >= 200 {
		b.Fatalf("metadata is %d bytes, want under 200", len(doc.Text))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := router.Read(ctx, target+"?meta", ReadOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRouterIfVersion(b *testing.B) {
	router, target, version := benchmarkRouterFixture(b)
	ctx := context.Background()
	doc, err := router.Read(ctx, target+"?ifVersion="+version, ReadOptions{})
	if err != nil {
		b.Fatal(err)
	}
	if len(doc.Text) >= 200 {
		b.Fatalf("conditional read is %d bytes, want under 200", len(doc.Text))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := router.Read(ctx, target+"?ifVersion="+version, ReadOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}
