package resource

import (
	"context"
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
