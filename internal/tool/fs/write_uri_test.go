package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
)

type testWriteHandler struct {
	schemes []string
	path    string
	content *string
}

func (h *testWriteHandler) Schemes() []string { return h.schemes }
func (h *testWriteHandler) Describe() string  { return "" }
func (h *testWriteHandler) Locate(context.Context, resource.Target) (string, bool) {
	return h.path, true
}
func (h *testWriteHandler) Write(_ context.Context, _ resource.Target, content string) (*resource.Document, error) {
	if h.content != nil {
		*h.content = content
	}
	return &resource.Document{Path: h.path, FilePath: h.path, Observed: true, Text: content}, nil
}

func TestWriteFileURI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.txt")

	result := (&WriteTool{}).Execute(t.Context(), map[string]any{"file_path": "file://" + path, "content": "hello"}, dir)
	if !result.Success {
		t.Fatalf("Write(file://) failed: %s", result.Error)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Errorf("file = %q, want hello", data)
	}
}

func TestWriteHandlerScheme(t *testing.T) {
	var got string
	path := filepath.Join(t.TempDir(), "artifact.md")
	registerTestHandler(t, &testWriteHandler{schemes: []string{"plan"}, path: path, content: &got})

	result := (&WriteTool{}).Execute(t.Context(), map[string]any{"file_path": "plan://ship", "content": "plan body"}, "")
	if !result.Success {
		t.Fatalf("Write(plan://) failed: %s", result.Error)
	}
	if got != "plan body" {
		t.Errorf("handler content = %q, want the submitted plan", got)
	}
}

func TestWriteNonWritableScheme(t *testing.T) {
	registerTestHandler(t, &testReadHandler{schemes: []string{"https"}, doc: &resource.Document{}})

	result := (&WriteTool{}).Execute(t.Context(), map[string]any{"file_path": "https://example.com/doc", "content": "x"}, "")
	if result.Success || result.Error == "" {
		t.Fatalf("Write(https://) = %+v, want an error", result)
	}
	if !strings.Contains(result.Error, "not a writable resource") {
		t.Errorf("Error = %q, want the not-writable reason", result.Error)
	}
}
