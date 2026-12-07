package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
)

// registerTestHandler installs a handler on the process-wide router for one
// test and removes its schemes afterwards.
func registerTestHandler(t *testing.T, h resource.Handler) {
	t.Helper()
	resource.Register(h)
	t.Cleanup(func() {
		for _, scheme := range h.Schemes() {
			resource.Default().Unregister(scheme)
		}
	})
}

type testReadHandler struct {
	schemes []string
	doc     *resource.Document
}

func (h *testReadHandler) Schemes() []string { return h.schemes }
func (h *testReadHandler) Describe() string  { return "" }
func (h *testReadHandler) Read(context.Context, resource.Target, resource.ReadOptions) (*resource.Document, error) {
	return h.doc, nil
}

func TestReadFileURI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "file://" + path, "offset": float64(2), "limit": float64(1)}, dir)
	if !result.Success {
		t.Fatalf("Read(file://) failed: %s", result.Error)
	}
	if len(result.Lines) != 1 || result.Lines[0].LineNo != 2 || result.Lines[0].Text != "two" {
		t.Fatalf("lines = %+v, want line 2 only", result.Lines)
	}
	if result.Metadata.Subtitle != path {
		t.Errorf("Subtitle = %q, want %q", result.Metadata.Subtitle, path)
	}
	hook, ok := result.HookResponse.(map[string]any)
	if !ok {
		t.Fatalf("HookResponse = %T, want the file payload", result.HookResponse)
	}
	file, _ := hook["file"].(map[string]any)
	if file["filePath"] != path {
		t.Errorf("hook filePath = %v, want %q", file["filePath"], path)
	}
}

func TestReadURLHasNoFileHook(t *testing.T) {
	registerTestHandler(t, &testReadHandler{
		schemes: []string{"https"},
		doc:     &resource.Document{Path: "https://example.com/doc", Text: "# Title\n", Size: 8, StatusCode: 200},
	})

	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "https://example.com/doc"}, "")
	if !result.Success {
		t.Fatalf("Read(https://) failed: %s", result.Error)
	}
	if result.HookResponse != nil {
		t.Fatalf("URL read emitted a file hook: %#v", result.HookResponse)
	}
	if result.Output != "# Title\n" {
		t.Errorf("Output = %q, want the document text", result.Output)
	}
	if result.Metadata.StatusCode != 200 {
		t.Errorf("StatusCode = %d, want 200", result.Metadata.StatusCode)
	}
	if result.Metadata.Subtitle != "https://example.com/doc" {
		t.Errorf("Subtitle = %q", result.Metadata.Subtitle)
	}
	if len(result.Lines) != 0 {
		t.Errorf("Lines = %+v, want none for a text document", result.Lines)
	}
}

func TestReadUnknownSchemeFails(t *testing.T) {
	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "nope://x"}, "")
	if result.Success || result.Error == "" {
		t.Fatalf("unknown scheme read = %+v, want an error", result)
	}
}

func TestReadTextHandlerPagination(t *testing.T) {
	registerTestHandler(t, &testReadHandler{
		schemes: []string{"memory"},
		doc:     &resource.Document{Path: "memory://notes", Text: "a\nb\nc\nd\n"},
	})

	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "memory://notes", "offset": float64(2), "limit": float64(2)}, "")
	if !result.Success {
		t.Fatalf("Read(memory://) failed: %s", result.Error)
	}
	if len(result.Lines) != 2 || result.Lines[0].LineNo != 2 || result.Lines[0].Text != "b" || result.Lines[1].LineNo != 3 || result.Lines[1].Text != "c" {
		t.Fatalf("lines = %+v, want lines 2 and 3", result.Lines)
	}
	if !result.Metadata.Truncated {
		t.Error("Truncated = false, want the paged window")
	}
	if !strings.Contains(result.Output, "continue with offset=4") {
		t.Errorf("Output = %q, want the continuation note", result.Output)
	}
}

func TestReadShortTextHandlerUnchanged(t *testing.T) {
	registerTestHandler(t, &testReadHandler{
		schemes: []string{"memory"},
		doc:     &resource.Document{Path: "memory://notes", Text: "one\ntwo\n"},
	})

	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "memory://notes"}, "")
	if !result.Success {
		t.Fatalf("Read(memory://) failed: %s", result.Error)
	}
	if result.Output != "one\ntwo\n" {
		t.Errorf("Output = %q, want the handler text unchanged", result.Output)
	}
	if len(result.Lines) != 0 || result.Metadata.Truncated {
		t.Errorf("short document was paged: lines=%+v truncated=%v", result.Lines, result.Metadata.Truncated)
	}
}

func TestReadTextPaginationCaps(t *testing.T) {
	registerTestHandler(t, &testReadHandler{
		schemes: []string{"capped"},
		doc:     &resource.Document{Path: "capped://line", Text: strings.Repeat("x", maxLineLen+50) + "\n"},
	})
	line := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "capped://line"}, "")
	if !line.Success || len(line.Lines) != 1 {
		t.Fatalf("long line read = %+v, want one line", line)
	}
	if !strings.HasSuffix(line.Lines[0].Text, lineTruncationMarker) {
		t.Errorf("line = %q, want the truncation marker", line.Lines[0].Text)
	}

	registerTestHandler(t, &testReadHandler{
		schemes: []string{"bulk"},
		doc:     &resource.Document{Path: "bulk://doc", Text: strings.Repeat(strings.Repeat("y", 999)+"\n", 600)},
	})
	bulk := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "bulk://doc"}, "")
	if !bulk.Success || !bulk.Metadata.Truncated {
		t.Fatalf("bulk read = %+v, want a truncated page", bulk)
	}
	if len(bulk.Lines) >= 600 || len(bulk.Lines) > maxReadBytes/(999+8)+1 {
		t.Errorf("emitted %d lines, want the byte cap to stop the page", len(bulk.Lines))
	}
	if !strings.Contains(bulk.Output, "output truncated") {
		t.Errorf("Output = %q, want the truncation note", bulk.Output)
	}
}

func TestReadObservedTextHookUsesText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("note"), 0o644); err != nil {
		t.Fatal(err)
	}
	registerTestHandler(t, &testReadHandler{
		schemes: []string{"memory"},
		doc:     &resource.Document{Path: "memory://note.txt", FilePath: path, Observed: true, Text: "note"},
	})

	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "memory://note.txt"}, "")
	hook, ok := result.HookResponse.(map[string]any)
	if !ok {
		t.Fatalf("HookResponse = %T, want the file payload", result.HookResponse)
	}
	file, _ := hook["file"].(map[string]any)
	if file["content"] != "note" {
		t.Errorf("hook content = %v, want the document text", file["content"])
	}
}
