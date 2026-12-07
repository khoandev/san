package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
)

var benchmarkResult resultSink

type resultSink struct {
	success bool
	lines   int
}

func benchmarkFile(b *testing.B) (dir, path string) {
	b.Helper()
	dir = b.TempDir()
	path = filepath.Join(dir, "sample.go")
	var sb strings.Builder
	for range 500 {
		sb.WriteString("func line")
		sb.WriteString(strings.Repeat("x", 40))
		sb.WriteString("() { return 1 }\n")
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	return dir, path
}

func runReadBench(b *testing.B, dir, target string) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		// A fresh owner starts cold: this measures the uncached path even
		// after the router gained its content cache.
		ctx := WithFileViews(context.Background(), NewFileViews())
		result := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": target}, dir)
		benchmarkResult = resultSink{success: result.Success, lines: len(result.Lines)}
	}
}

func BenchmarkReadPlainPath(b *testing.B) {
	dir, path := benchmarkFile(b)
	runReadBench(b, dir, path)
}

func BenchmarkReadFileURI(b *testing.B) {
	dir, path := benchmarkFile(b)
	runReadBench(b, dir, "file://"+path)
}

func BenchmarkReadCached(b *testing.B) {
	dir, path := benchmarkFile(b)
	views := NewFileViews()
	ctx := resource.WithCache(WithFileViews(context.Background(), views), views.Cache())
	ctx = resource.WithCWD(ctx, dir)
	opts := resource.ReadOptions{Offset: 0, Limit: maxReadLines}
	if _, err := resource.Default().Read(ctx, path, opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		doc, err := resource.Default().Read(ctx, path, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchmarkResult = resultSink{success: true, lines: len(doc.Lines)}
	}
}

func BenchmarkReadLineSelector(b *testing.B) {
	dir, path := benchmarkFile(b)
	runReadBench(b, dir, path+"#L100-L120")
}
