package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// benchSource builds a Go-like source file of at least n bytes with one
// unique anchor line, so an edit never hits the ambiguity path.
func benchSource(n int) string {
	var b strings.Builder
	b.WriteString("package bench\n\nconst marker = 1\n\n")
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "func step%d(input int) int {\n\tvalue := input * %d\n\treturn value\n}\n\n", i, i)
	}
	return b.String()
}

// benchmarkEdit measures the whole tool: read, match, splice, diff, write.
// Consecutive iterations alternate the anchor's value, so the payload stays
// unique and the edit is idempotent without resetting the files between runs.
func benchmarkEdit(b *testing.B, files, bytes int) {
	b.Helper()
	dir := b.TempDir()
	ctx := context.Background()
	content := benchSource(bytes)

	payload := func(from, to int) map[string]any {
		var p strings.Builder
		for i := range files {
			path := filepath.Join(dir, fmt.Sprintf("file%d.go", i))
			fmt.Fprintf(&p, "*** SM:EDIT %s\n*** SM:FIND\nconst marker = %d\n*** SM:PUT\nconst marker = %d\n", path, from, to)
		}
		return map[string]any{"payload": p.String()}
	}
	// Seed every file, then alternate the marker between 1 and 2.
	for i := 0; i < files; i++ {
		path := filepath.Join(dir, fmt.Sprintf("file%d.go", i))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
		RecordFileWritten(path, ctx)
	}
	params := [2]map[string]any{payload(1, 2), payload(2, 1)}

	b.ReportAllocs()
	b.SetBytes(int64(len(content)) * int64(files))
	i := 0
	for b.Loop() {
		result := (&EditTool{}).ExecuteApproved(ctx, params[i%2], dir)
		if !result.Success {
			b.Fatalf("edit failed: %s", result.Error)
		}
		i++
	}
}

func BenchmarkEditSmallFile(b *testing.B) { benchmarkEdit(b, 1, 2<<10) }
func BenchmarkEditLargeFile(b *testing.B) { benchmarkEdit(b, 1, 256<<10) }
func BenchmarkEditBatch8(b *testing.B)    { benchmarkEdit(b, 8, 32<<10) }
