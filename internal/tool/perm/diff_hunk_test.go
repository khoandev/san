package perm

import (
	"strings"
	"testing"
)

func TestParseHunkHeader(t *testing.T) {
	tests := []struct {
		name string
		line string
		old  int
		new  int
		ok   bool
	}{
		{"with counts", "@@ -1,3 +1,4 @@", 1, 1, true},
		{"single line", "@@ -12 +34 @@", 12, 34, true},
		{"function context", "@@ -1,3 +1,4 @@ func foo()", 1, 1, true},
		{"extra spaces", "@@   -7,2   +9,2   @@", 7, 9, true},
		{"leading zeros", "@@ -007 +008 @@", 7, 8, true},
		{"no space after marker", "@@-1 +1 @@", 0, 0, false},
		{"no closing marker", "@@ -1,3 +1,4", 0, 0, false},
		{"no space before closing marker", "@@ -1 +1@@", 0, 0, false},
		{"wrong old sign", "@@ +1 +1 @@", 0, 0, false},
		{"non-numeric count", "@@ -1,x +1,4 @@", 0, 0, false},
		{"empty count", "@@ -1, +1,4 @@", 0, 0, false},
		{"not a header", " context line", 0, 0, false},
		{"marker only", "@@", 0, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			old, new, ok := parseHunkHeader(tc.line)
			if ok != tc.ok || old != tc.old || new != tc.new {
				t.Fatalf("parseHunkHeader(%q) = (%d, %d, %v), want (%d, %d, %v)",
					tc.line, old, new, ok, tc.old, tc.new, tc.ok)
			}
		})
	}
}

func TestParseUnifiedDiffNumbersLinesFromHunkHeader(t *testing.T) {
	diff := "--- a/file.go\n+++ b/file.go\n@@ -10,3 +20,3 @@\n context\n-old\n+new\n context\n"
	lines := ParseUnifiedDiff(diff)

	var added, removed, context []DiffLine
	for _, line := range lines {
		switch line.Type {
		case DiffLineAdded:
			added = append(added, line)
		case DiffLineRemoved:
			removed = append(removed, line)
		case DiffLineContext:
			context = append(context, line)
		}
	}
	if len(added) != 1 || added[0].NewLineNo != 21 || added[0].Content != "new" {
		t.Fatalf("added = %#v, want one line at 21", added)
	}
	if len(removed) != 1 || removed[0].OldLineNo != 11 || removed[0].Content != "old" {
		t.Fatalf("removed = %#v, want one line at 11", removed)
	}
	if len(context) != 2 || context[0].OldLineNo != 10 || context[0].NewLineNo != 20 ||
		context[1].OldLineNo != 12 || context[1].NewLineNo != 22 {
		t.Fatalf("context = %#v, want (10,20) then (12,22)", context)
	}
}

func TestCapUnifiedDiffMatchesLineSplit(t *testing.T) {
	for _, diff := range []string{"", "a", "a\nb\nc\n", "a\nb\nc", "\n\n\n", "a\n\nb\n"} {
		for _, max := range []int{0, 1, 2, 3, 4} {
			kept, hidden := CapUnifiedDiff(diff, max)
			want, wantHidden := capBySplit(diff, max)
			if kept != want || hidden != wantHidden {
				t.Fatalf("CapUnifiedDiff(%q, %d) = (%q, %d), want (%q, %d)",
					diff, max, kept, hidden, want, wantHidden)
			}
		}
	}
}

// capBySplit is the straightforward implementation CapUnifiedDiff replaced.
func capBySplit(diff string, maxLines int) (string, int) {
	lines := strings.Split(diff, "\n")
	if len(lines) <= maxLines {
		return diff, 0
	}
	return strings.Join(lines[:maxLines], "\n"), len(lines) - maxLines
}
