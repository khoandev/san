package fs

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/genai-io/san/internal/conflict"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/toolresult"
)

const (
	maxReadLines = 2000
	maxLineLen   = 2000

	// maxReadBytes caps the total content one Read emits into the context.
	// The line and line-length caps alone still admit ~4MB (2000 lines ×
	// 2000 chars); a busy minified file would blow the context in one call.
	maxReadBytes = 256 * 1024

	// lineTruncationMarker ends every line that was cut at maxLineLen. It
	// is documented in the Read schema so the model knows the marker is not
	// part of the file — a truncated line cannot be edited by copying the
	// shortened text.
	lineTruncationMarker = "… [line truncated]"
)

// ReadTool reads a resource: a plain file path, file://, or any registered
// scheme such as https:// or plan://. The file paging rules live in the file
// handler; this tool only adapts the document to the transcript and hook
// contracts.
type ReadTool struct{}

func (t *ReadTool) Name() string        { return "Read" }
func (t *ReadTool) Description() string { return "Read file contents" }
func (t *ReadTool) Icon() string        { return toolresult.IconRead }

func (t *ReadTool) Execute(ctx context.Context, params map[string]any, cwd string) toolresult.ToolResult {
	start := time.Now()

	raw, err := tool.RequireString(params, "file_path")
	if err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}

	offset := tool.GetInt(params, "offset", 0)
	limit := tool.GetInt(params, "limit", maxReadLines)

	target := resource.Parse(raw)
	if err := target.SelectorError(); err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}
	opts := target.ApplyOptions(resource.ReadOptions{Offset: offset, Limit: limit})
	offset, limit = opts.Offset, opts.Limit

	views := observations([]context.Context{ctx})
	ctx = resource.WithCWD(ctx, cwd)
	ctx = resource.WithCache(ctx, views.Cache())
	doc, err := resource.Default().Read(ctx, raw, opts)
	if err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}

	// Any handler-backed file participating in the read-before-write contract
	// feeds FileViews, so an Edit or a Write after Read sees a current view.
	if doc.Observed && doc.FilePath != "" {
		recordFileObserved(doc.FilePath, ctx)
	}

	// A virtual scheme returns text, not lines. Apply the same window, line
	// and byte caps the file reader uses so offset/limit work for every scheme.
	paginateText(doc, offset, limit)

	// A file read is the moment the session sees a merge conflict; register the
	// blocks so conflict:// can address them without a second read.
	if doc.Observed && doc.FilePath != "" && len(doc.Lines) > 0 {
		if note := registerConflicts(ctx, doc); note != "" {
			doc.Note = joinNote(doc.Note, note)
		}
	}

	lines := make([]toolresult.ContentLine, len(doc.Lines))
	for i, line := range doc.Lines {
		lines[i] = toolresult.ContentLine{LineNo: line.Number, Text: line.Text, Type: toolresult.LineNormal}
	}

	output := doc.Note
	if doc.Lines == nil {
		output = doc.Text
		if doc.Note != "" {
			if output != "" && !strings.HasSuffix(output, "\n") {
				output += "\n"
			}
			output += doc.Note
		}
	}

	result := toolresult.ToolResult{
		Success: true,
		Output:  output,
		Lines:   lines,
		Metadata: toolresult.ResultMetadata{
			Title:      t.Name(),
			Icon:       t.Icon(),
			Subtitle:   doc.Path,
			Size:       doc.Size,
			LineCount:  len(lines),
			Duration:   time.Since(start),
			Truncated:  doc.Truncated,
			StatusCode: doc.StatusCode,
		},
	}

	// A URL or an internal namespace has no backing file the hook contract can
	// name, so only an observed file emits the file payload. A URL read must
	// not touch the file cache.
	if doc.FilePath != "" && doc.Observed {
		startLine := 1
		if offset > 0 {
			startLine = offset
		}
		// A short text document keeps its Text; its lines are never split.
		content := hookContent(doc.Lines)
		if doc.Lines == nil {
			content = doc.Text
		}
		result.HookResponse = map[string]any{
			"type": "text",
			"file": map[string]any{
				"filePath":   doc.FilePath,
				"content":    content,
				"numLines":   len(doc.Lines),
				"startLine":  startLine,
				"totalLines": doc.TotalLines,
			},
		}
	}

	return result
}

// registerConflicts scans the lines a file read observed and records the
// conflicts the registry can then address. It returns the note that points the
// model at them, or "" when the window holds none.
func registerConflicts(ctx context.Context, doc *resource.Document) string {
	texts := make([]string, len(doc.Lines))
	for i, line := range doc.Lines {
		texts[i] = line.Text
	}
	blocks := conflict.Scan(doc.FilePath, texts)
	// Scan numbers the window from line 1; shift the blocks onto the file.
	if base := doc.Lines[0].Number - 1; base > 0 {
		for i := range blocks {
			blocks[i].StartLine += base
			blocks[i].SeparatorLine += base
			blocks[i].EndLine += base
		}
	}
	return conflict.Summary(conflict.FromContext(ctx).Register(doc.FilePath, blocks))
}

// joinNote appends a second note line without disturbing the first.
func joinNote(note, extra string) string {
	if note == "" {
		return extra
	}
	return note + "\n" + extra
}

// paginateText applies the file paging rules to a handler document that
// returned text instead of lines. A short document keeps its Text untouched so
// its output stays byte-identical; a paged document carries numbered lines,
// TotalLines, and a continuation note.
func paginateText(doc *resource.Document, offset, limit int) {
	if doc.Text == "" {
		return
	}
	if limit <= 0 {
		limit = maxReadLines
	}
	if offset < 0 {
		offset = 0
	}
	raw := splitTextLines(doc.Text)
	paged := offset > 1 || len(raw) > limit || len(doc.Text) > maxReadBytes
	if !paged {
		for _, line := range raw {
			if utf8.RuneCountInString(line) > maxLineLen {
				paged = true
				break
			}
		}
	}
	if !paged {
		return
	}

	start := offset - 1
	if start < 0 {
		start = 0
	}
	lines := make([]resource.Line, 0, min(limit, len(raw)))
	emitted := 0
	truncated := false
	for i := start; i < len(raw); i++ {
		if len(lines) >= limit || emitted >= maxReadBytes {
			truncated = true
			break
		}
		text := raw[i]
		if utf8.RuneCountInString(text) > maxLineLen {
			runes := []rune(text)
			text = string(runes[:maxLineLen]) + lineTruncationMarker
		}
		lines = append(lines, resource.Line{Number: i + 1, Text: text})
		emitted += len(text) + 8 // content plus the line-number prefix
	}

	doc.Lines = lines
	doc.TotalLines = len(raw)
	doc.Truncated = doc.Truncated || truncated
	switch {
	case len(lines) == 0 && offset > len(raw):
		unit := "lines"
		if len(raw) == 1 {
			unit = "line"
		}
		doc.Note = fmt.Sprintf("no lines at offset %d: document has %d %s", offset, len(raw), unit)
	case truncated:
		last := lines[len(lines)-1].Number
		doc.Note = fmt.Sprintf("(output truncated at line %d; continue with offset=%d)", last, last+1)
	}
	doc.Text = ""
}

// splitTextLines splits handler text into the lines a reader counts: a
// trailing newline terminates the last line rather than starting an empty one.
func splitTextLines(text string) []string {
	text = strings.TrimSuffix(text, "\n")
	return strings.Split(text, "\n")
}

// readCappedLine reads one line without its line ending, keeping at most
// capBytes of it and discarding the rest. cut reports a discarded tail. It
// returns io.EOF only when no line is left.
func readCappedLine(r *bufio.Reader, capBytes int) (line string, cut bool, err error) {
	var buf []byte
	total := 0
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err == io.EOF && total > 0 {
			return string(buf), total > capBytes, nil
		}
		if err != nil {
			return "", false, err
		}
		total += len(chunk)
		if room := capBytes - len(buf); room > 0 {
			buf = append(buf, chunk[:min(len(chunk), room)]...)
		}
		if !isPrefix {
			return string(buf), total > capBytes, nil
		}
	}
}

// isImagePath reports whether the file is an image by extension, matching
// the formats the composer accepts as attachments (internal/image).
func isImagePath(filePath string) bool {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func init() {
	tool.Register(&ReadTool{})
	resource.Register(&fileHandler{})
}
