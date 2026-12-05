package perm

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/hexops/gotextdiff"
	"github.com/hexops/gotextdiff/myers"
	"github.com/hexops/gotextdiff/span"
)

// GenerateDiff creates a DiffMetadata from old and new file content
func GenerateDiff(filePath, oldContent, newContent string) *DiffMetadata {
	// Generate unified diff using myers algorithm
	edits := myers.ComputeEdits(span.URIFromPath(filePath), oldContent, newContent)
	unifiedDiff := gotextdiff.ToUnified(filePath, filePath, oldContent, edits)

	// Convert to string using fmt.Sprint
	diffStr := fmt.Sprint(unifiedDiff)

	// Parse the diff into structured lines
	lines := ParseUnifiedDiff(diffStr)

	// Count additions and removals
	addedCount := 0
	removedCount := 0
	for _, line := range lines {
		switch line.Type {
		case DiffLineAdded:
			addedCount++
		case DiffLineRemoved:
			removedCount++
		}
	}

	return &DiffMetadata{
		OldContent:   oldContent,
		NewContent:   newContent,
		UnifiedDiff:  diffStr,
		Lines:        lines,
		IsNewFile:    oldContent == "",
		AddedCount:   addedCount,
		RemovedCount: removedCount,
	}
}

// parseHunkHeader reads a "@@ -1,3 +1,4 @@" header and returns its old and
// new start lines. A hand parser instead of a regexp: a large diff has one
// header per hunk, and the regexp's backtracking dominated parsing.
func parseHunkHeader(line string) (oldStart, newStart int, ok bool) {
	if !strings.HasPrefix(line, "@@") {
		return 0, 0, false
	}
	// A header always separates "@@" from the old range with whitespace.
	afterMarker := line[2:]
	rest := strings.TrimLeft(afterMarker, hunkSpace)
	if rest == afterMarker {
		return 0, 0, false
	}
	oldField, rest, ok := cutHunkField(rest)
	if !ok {
		return 0, 0, false
	}
	newField, rest, ok := cutHunkField(rest)
	if !ok || !strings.HasPrefix(strings.TrimLeft(rest, hunkSpace), "@@") {
		return 0, 0, false
	}
	if oldStart, ok = hunkLineNumber(oldField, '-'); !ok {
		return 0, 0, false
	}
	if newStart, ok = hunkLineNumber(newField, '+'); !ok {
		return 0, 0, false
	}
	return oldStart, newStart, true
}

// hunkSpace is the regexp's \s, the separators a header may use.
const hunkSpace = " \t\n\f\r"

// cutHunkField splits off the field up to the next separator, requiring at
// least one separator after it.
func cutHunkField(s string) (field, rest string, ok bool) {
	i := strings.IndexAny(s, hunkSpace)
	if i <= 0 {
		return "", "", false
	}
	return s[:i], strings.TrimLeft(s[i:], hunkSpace), true
}

// hunkLineNumber parses "-12,3" or "+12" into 12.
func hunkLineNumber(field string, sign byte) (int, bool) {
	if len(field) < 2 || field[0] != sign {
		return 0, false
	}
	field = field[1:]
	if comma := strings.IndexByte(field, ','); comma >= 0 {
		if !allDigits(field[comma+1:]) {
			return 0, false
		}
		field = field[:comma]
	}
	if !allDigits(field) {
		return 0, false
	}
	n, err := strconv.Atoi(field)
	return n, err == nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ParseUnifiedDiff parses unified diff text into structured DiffLine slices.
func ParseUnifiedDiff(unifiedDiff string) []DiffLine {
	if unifiedDiff == "" {
		return nil
	}

	// One DiffLine per newline, at most: pre-sizing keeps a large diff from
	// growing and copying the slice a dozen times.
	lines := make([]DiffLine, 0, strings.Count(unifiedDiff, "\n"))
	// A trailing newline would split into a final empty element; dropping it
	// keeps it from rendering as a phantom numbered context row.
	body := strings.TrimSuffix(unifiedDiff, "\n")

	var oldLineNo, newLineNo int
	inHunk := false

	for line := range strings.SplitSeq(body, "\n") {
		// A Windows file's lines keep their \r; a renderer would print it
		// and send the cursor back over the row.
		line = strings.TrimSuffix(line, "\r")

		// Within a hunk, +++ and --- are also valid marked source lines.
		if !inHunk && (strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++")) {
			continue
		}

		// Handle metadata lines (e.g., "\ No newline at end of file")
		// These should not increment line numbers. The no-newline marker gets
		// its own type: it is unified-diff bookkeeping renderers want to hide,
		// and classifying it here keeps them from matching on its wording.
		if strings.HasPrefix(line, "\\") {
			content := strings.TrimPrefix(line, "\\ ")
			lineType := DiffLineMetadata
			if content == "No newline at end of file" {
				lineType = DiffLineNoNewline
			}
			lines = append(lines, DiffLine{
				Type:    lineType,
				Content: content,
			})
			continue
		}

		// Handle hunk headers
		if oldStart, newStart, hunk := parseHunkHeader(line); hunk {
			inHunk = true
			oldLineNo, newLineNo = oldStart, newStart
			lines = append(lines, DiffLine{
				Type:    DiffLineHunk,
				Content: line,
			})
			continue
		}

		// Handle content lines
		if len(line) == 0 {
			// Empty line in context
			lines = append(lines, DiffLine{
				Type:      DiffLineContext,
				Content:   "",
				OldLineNo: oldLineNo,
				NewLineNo: newLineNo,
			})
			oldLineNo++
			newLineNo++
			continue
		}

		prefix := line[0]
		content := ""
		if len(line) > 1 {
			content = line[1:]
		}

		switch prefix {
		case '+':
			lines = append(lines, DiffLine{
				Type:      DiffLineAdded,
				Content:   content,
				NewLineNo: newLineNo,
			})
			newLineNo++
		case '-':
			lines = append(lines, DiffLine{
				Type:      DiffLineRemoved,
				Content:   content,
				OldLineNo: oldLineNo,
			})
			oldLineNo++
		case ' ':
			lines = append(lines, DiffLine{
				Type:      DiffLineContext,
				Content:   content,
				OldLineNo: oldLineNo,
				NewLineNo: newLineNo,
			})
			oldLineNo++
			newLineNo++
		default:
			// Unknown prefix, treat as context
			lines = append(lines, DiffLine{
				Type:      DiffLineContext,
				Content:   line,
				OldLineNo: oldLineNo,
				NewLineNo: newLineNo,
			})
			oldLineNo++
			newLineNo++
		}
	}

	return lines
}

// CapUnifiedDiff truncates a unified diff to at most maxLines lines and
// reports how many lines were dropped, so callers persist the count as data
// instead of freezing presentation text into the stored diff.
func CapUnifiedDiff(diff string, maxLines int) (string, int) {
	total := strings.Count(diff, "\n") + 1
	if maxLines < 1 {
		return "", total
	}
	if total <= maxLines {
		return diff, 0
	}
	// Walk to the cut instead of splitting the whole diff: a full rewrite can
	// produce hundreds of thousands of lines to drop.
	cut := 0
	for range maxLines {
		next := strings.IndexByte(diff[cut:], '\n')
		if next < 0 {
			return diff, 0
		}
		cut += next + 1
	}
	return diff[:cut-1], total - maxLines
}

// GeneratePreview creates a DiffMetadata for content preview (used by Write tool)
// Shows the content directly without diff format
func GeneratePreview(filePath, content string, isNewFile bool) *DiffMetadata {
	lines := strings.Split(content, "\n")
	previewLines := make([]DiffLine, 0, len(lines))

	// Create preview lines (all as context for display purposes)
	for i, line := range lines {
		previewLines = append(previewLines, DiffLine{
			Type:      DiffLineContext,
			Content:   line,
			NewLineNo: i + 1,
		})
	}

	return &DiffMetadata{
		OldContent:   "",
		NewContent:   content,
		Lines:        previewLines,
		IsNewFile:    isNewFile,
		PreviewMode:  true,
		AddedCount:   len(lines),
		RemovedCount: 0,
	}
}
