package sloppyedit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/tool/fs/sloppy"
)

// benchContent builds a Go-like source file of at least n bytes with one
// unique anchor line.
func benchContent(n int) string {
	var b strings.Builder
	b.WriteString("package bench\n\nconst marker = 1\n\n")
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "func step%d(input int) int {\n\tvalue := input * %d\n\treturn value\n}\n\n", i, i)
	}
	return b.String()
}

func benchSections(b *testing.B, payload string) []sloppy.Section {
	b.Helper()
	sections, err := sloppy.Parse(payload)
	if err != nil {
		b.Fatal(err)
	}
	return sections
}

func benchApply(b *testing.B, size int, payload string) {
	b.Helper()
	content := benchContent(size)
	sections := benchSections(b, payload)
	b.SetBytes(int64(len(content)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Apply(content, sections[0], true); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkApplyExact anchors on text that matches byte for byte.
func BenchmarkApplyExact(b *testing.B) {
	benchApply(b, 256<<10, "*** SM:EDIT bench.go\n*** SM:FIND\nconst marker = 1\n*** SM:PUT\nconst marker = 2\n")
}

// BenchmarkApplyNormalized drops the spaces around "=", so only the
// whitespace-insensitive matching space finds the anchor.
func BenchmarkApplyNormalized(b *testing.B) {
	benchApply(b, 256<<10, "*** SM:EDIT bench.go\n*** SM:FIND\nconst marker=1\n*** SM:PUT\nconst marker=2\n")
}

// BenchmarkApplyBatch applies several sections, the shape a multi-file edit
// produces after the wrapper splits the payload.
func BenchmarkApplyBatch(b *testing.B) {
	content := benchContent(64 << 10)
	var payload strings.Builder
	for i := range 8 {
		fmt.Fprintf(&payload, "*** SM:EDIT bench%d.go\n*** SM:FIND\nconst marker = 1\n*** SM:PUT\nconst marker = %d\n", i, i+2)
	}
	sections := benchSections(b, payload.String())
	b.SetBytes(int64(len(content)) * int64(len(sections)))
	b.ReportAllocs()
	for b.Loop() {
		for _, section := range sections {
			if _, err := Apply(content, section, true); err != nil {
				b.Fatal(err)
			}
		}
	}
}
