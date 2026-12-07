package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		result := (&ReadTool{}).Execute(context.Background(), map[string]any{"file_path": target}, dir)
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
