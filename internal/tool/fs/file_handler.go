package fs

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/genai-io/san/internal/infra/atomicfile"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool/toolresult"
)

// fileHandler is the router's file capability. It owns no state: every call
// resolves the target against the call's working directory and reads the disk
// on demand.
type fileHandler struct{}

func (h *fileHandler) Schemes() []string { return []string{resource.FileScheme} }
func (h *fileHandler) Describe() string  { return "" }

func (h *fileHandler) Read(ctx context.Context, t resource.Target, opts resource.ReadOptions) (*resource.Document, error) {
	return readFile(resolveResourcePath(ctx, t.Path), opts)
}

func (h *fileHandler) Write(ctx context.Context, t resource.Target, content string) (*resource.Document, error) {
	return writeFile(resolveResourcePath(ctx, t.Path), content)
}

func (h *fileHandler) Locate(ctx context.Context, t resource.Target) (string, bool) {
	return resolveResourcePath(ctx, t.Path), true
}

// resolveResourcePath joins a relative path to the call's working directory.
func resolveResourcePath(ctx context.Context, path string) string {
	if filepath.IsAbs(path) || resource.CWD(ctx) == "" {
		return path
	}
	return filepath.Join(resource.CWD(ctx), path)
}

// readFile is the one file reader: Read, Edit's diagnostics and any future host
// that locates a file all end here.
func readFile(filePath string, opts resource.ReadOptions) (*resource.Document, error) {
	offset := opts.Offset
	limit := opts.Limit
	if limit <= 0 {
		limit = maxReadLines
	}

	// Get file info
	info, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("file not found: %s", filePath)
		}
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}

	if info.IsDir() {
		return nil, fmt.Errorf("path is a directory: %s", filePath)
	}
	// Opening a FIFO or device can block forever.
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", filePath)
	}

	// Open file
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// Check for binary file by reading first 512 bytes
	header := make([]byte, 512)
	n, _ := file.Read(header)
	if n > 0 && bytes.IndexByte(header[:n], 0) >= 0 {
		binaryNote := "Binary file detected: " + filePath
		if isImagePath(filePath) {
			// Tool results are text-only for now, so be honest about the
			// gap instead of a bare "binary" that reads like failure.
			binaryNote = fmt.Sprintf("image file: %s (%s). Read cannot display images yet — ask the user to attach the image to a message instead", filePath, toolresult.FormatSize(info.Size()))
		}
		return &resource.Document{
			Path:     filePath + " (binary)",
			FilePath: filePath,
			Observed: true,
			Text:     binaryNote,
			Size:     info.Size(),
		}, nil
	}
	// Reset file position to beginning
	if _, err := file.Seek(0, 0); err != nil {
		return nil, fmt.Errorf("failed to seek file: %w", err)
	}

	// Read lines without a length limit: a line longer than any buffer (a
	// minified bundle) is cut to maxLineLen, never an error for the whole file.
	var lines []resource.Line
	reader := bufio.NewReader(file)
	lineNo := 0
	readCount := 0
	emittedBytes := 0
	truncated := false

	for {
		text, cut, err := readCappedLine(reader, maxLineLen*utf8.UTFMax)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("error reading file: %w", err)
		}
		lineNo++

		// Skip lines before offset
		if offset > 0 && lineNo < offset {
			continue
		}

		// Check limit
		if readCount >= limit || emittedBytes >= maxReadBytes {
			truncated = true
			break
		}

		// Truncate long lines (rune-aware to avoid splitting multi-byte characters)
		if cut || utf8.RuneCountInString(text) > maxLineLen {
			runes := []rune(text)
			text = string(runes[:min(len(runes), maxLineLen)]) + lineTruncationMarker
		}

		lines = append(lines, resource.Line{Number: lineNo, Text: text})
		readCount++
		emittedBytes += len(text) + 8 // content plus the line-number prefix
	}

	// resultNote makes states the line dump alone can't convey visible to
	// the model: an empty result would render as nothing, and a truncated
	// read must say where to continue.
	resultNote := ""
	switch {
	case len(lines) == 0 && lineNo > 0:
		unit := "lines"
		if lineNo == 1 {
			unit = "line"
		}
		resultNote = fmt.Sprintf("no lines at offset %d: %s has %d %s", offset, filePath, lineNo, unit)
	case len(lines) == 0:
		resultNote = "file exists but is empty: " + filePath
	case truncated:
		lastLine := lines[len(lines)-1].Number
		resultNote = fmt.Sprintf("(output truncated at line %d; continue with offset=%d)", lastLine, lastLine+1)
	}

	return &resource.Document{
		Path:       filePath,
		FilePath:   filePath,
		Observed:   true,
		Lines:      lines,
		Note:       resultNote,
		TotalLines: lineNo,
		Size:       info.Size(),
		Truncated:  truncated,
	}, nil
}

// writeFile is the one file writer. A new file gets 0644 less the umask; an
// existing one keeps its mode.
func writeFile(filePath, content string) (*resource.Document, error) {
	if err := atomicfile.WriteFile(filePath, []byte(content), 0o644); err != nil {
		return nil, fmt.Errorf("failed to write file: %w", err)
	}
	return &resource.Document{Path: filePath, FilePath: filePath, Observed: true, Text: content}, nil
}

// hookContent renders the read lines for the file hook payload.
func hookContent(lines []resource.Line) string {
	var sb strings.Builder
	for _, line := range lines {
		sb.WriteString(line.Text)
		sb.WriteByte('\n')
	}
	return sb.String()
}
