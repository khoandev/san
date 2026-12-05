package perm

import (
	"fmt"
	"strings"
	"testing"
)

// benchDiff builds a unified diff of hunks hunks, each replacing one line, so
// parsing walks the same number of lines a large rewrite would.
func benchDiff(hunks int) string {
	var b strings.Builder
	b.WriteString("--- a/file.go\n+++ b/file.go\n")
	for i := range hunks {
		fmt.Fprintf(&b, "@@ -%d,3 +%d,3 @@\n", i*10+1, i*10+1)
		b.WriteString(" context one\n")
		b.WriteString("-old line\n")
		b.WriteString("+new line\n")
		b.WriteString(" context two\n")
	}
	return b.String()
}

func BenchmarkParseUnifiedDiffLarge(b *testing.B) {
	diff := benchDiff(20_000)
	b.SetBytes(int64(len(diff)))
	b.ReportAllocs()
	for b.Loop() {
		if lines := ParseUnifiedDiff(diff); len(lines) == 0 {
			b.Fatal("no lines parsed")
		}
	}
}

func BenchmarkCapUnifiedDiffLarge(b *testing.B) {
	diff := benchDiff(20_000)
	b.SetBytes(int64(len(diff)))
	b.ReportAllocs()
	for b.Loop() {
		if kept, hidden := CapUnifiedDiff(diff, 400); len(kept) == 0 || hidden == 0 {
			b.Fatalf("kept %d bytes, hidden %d lines", len(kept), hidden)
		}
	}
}
