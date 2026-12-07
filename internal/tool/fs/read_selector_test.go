package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
)

func writeNumberedFile(t *testing.T, lines int) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, "fixture.txt")
	var sb strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&sb, "line %d\n", i)
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func TestReadLineSelector(t *testing.T) {
	dir, path := writeNumberedFile(t, 20)
	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": path + "#L2-L4"}, dir)
	if !result.Success {
		t.Fatalf("Read(#L2-L4) failed: %s", result.Error)
	}
	if len(result.Lines) != 3 {
		t.Fatalf("lines = %+v, want lines 2-4", result.Lines)
	}
	for i, want := range []string{"line 2", "line 3", "line 4"} {
		line := result.Lines[i]
		if line.LineNo != i+2 || line.Text != want {
			t.Errorf("line %d = %+v, want %q", i, line, want)
		}
	}
}

func TestReadInvalidLineSelector(t *testing.T) {
	dir, path := writeNumberedFile(t, 20)
	result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": path + "#L5-L3"}, dir)
	if result.Success || result.Error != "invalid line range: #L5-L3" {
		t.Fatalf("Read(#L5-L3) = %+v, want the invalid range error", result)
	}
}

func TestReadMetaAndIfVersion(t *testing.T) {
	dir, path := writeNumberedFile(t, 20)
	meta := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": path + "?meta"}, dir)
	if !meta.Success {
		t.Fatalf("Read(?meta) failed: %s", meta.Error)
	}
	for _, field := range []string{"resource: ", "scheme: file", "path: " + path, "read: allow", "write: allow", "description: ", "size: ", "version: "} {
		if !strings.Contains(meta.Output, field) {
			t.Errorf("meta output missing %q:\n%s", field, meta.Output)
		}
	}
	version := ""
	for _, line := range strings.Split(meta.Output, "\n") {
		if value, ok := strings.CutPrefix(line, "version: "); ok {
			version = value
		}
	}
	if version == "" {
		t.Fatalf("meta output has no version:\n%s", meta.Output)
	}

	unchanged := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": path + "?ifVersion=" + version}, dir)
	if !unchanged.Success || !strings.HasPrefix(unchanged.Output, "unchanged: ") || len(unchanged.Output) >= 200 {
		t.Fatalf("Read(equal ifVersion) = %+v", unchanged)
	}

	if err := os.WriteFile(path, []byte("changed content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": path + "?ifVersion=" + version}, dir)
	if !changed.Success || len(changed.Lines) != 1 || changed.Lines[0].Text != "changed content" {
		t.Fatalf("Read(changed ifVersion) = %+v, want the file", changed)
	}
}

type countingLocator struct {
	schemes []string
	path    string
	reads   int
	doc     *resource.Document
}

func (h *countingLocator) Schemes() []string { return h.schemes }
func (h *countingLocator) Describe() string  { return "counted document" }
func (h *countingLocator) Read(context.Context, resource.Target, resource.ReadOptions) (*resource.Document, error) {
	h.reads++
	return h.doc, nil
}
func (h *countingLocator) Locate(context.Context, resource.Target) (string, bool) {
	return h.path, true
}

func registerCountingHandler(t *testing.T, handler *countingLocator) {
	t.Helper()
	resource.Register(handler)
	t.Cleanup(func() {
		for _, scheme := range handler.schemes {
			resource.Default().Unregister(scheme)
		}
	})
}

func TestMetaAndIfVersionSkipHandlerRead(t *testing.T) {
	dir, path := writeNumberedFile(t, 3)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := &countingLocator{
		schemes: []string{"counted"},
		path:    path,
		doc:     &resource.Document{Path: "counted://doc", FilePath: path, Text: "body"},
	}
	registerCountingHandler(t, handler)
	ctx := resource.WithCWD(t.Context(), dir)

	if _, err := resource.Default().Read(ctx, "counted://doc?meta", resource.ReadOptions{}); err != nil {
		t.Fatal(err)
	}
	version := fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
	if _, err := resource.Default().Read(ctx, "counted://doc?ifVersion="+version, resource.ReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if handler.reads != 0 {
		t.Fatalf("meta and equal ifVersion called handler Read %d times", handler.reads)
	}
	if _, err := resource.Default().Read(ctx, "counted://doc?ifVersion=0-0", resource.ReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if handler.reads != 1 {
		t.Fatalf("changed ifVersion called handler Read %d times, want 1", handler.reads)
	}
}

func TestReadToolCachesRepeatedTarget(t *testing.T) {
	dir, path := writeNumberedFile(t, 20)
	handler := &countingLocator{
		schemes: []string{"counted"},
		path:    path,
		doc:     &resource.Document{Path: "counted://doc", FilePath: path, Observed: true, Text: strings.Repeat("cached line\n", 1000)},
	}
	registerCountingHandler(t, handler)
	views := NewFileViews()
	ctx := WithFileViews(t.Context(), views)

	read := func() {
		t.Helper()
		result := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": "counted://doc"}, dir)
		if !result.Success {
			t.Fatalf("Read failed: %s", result.Error)
		}
	}
	read()
	read()
	if handler.reads != 1 {
		t.Fatalf("identical reads called handler %d times, want 1", handler.reads)
	}

	if err := os.WriteFile(path, []byte(strings.Repeat("changed line\n", 1000)), 0o644); err != nil {
		t.Fatal(err)
	}
	read()
	if handler.reads != 2 {
		t.Fatalf("changed version called handler %d times, want 2", handler.reads)
	}

	views.Cache().Clear()
	read()
	if handler.reads != 3 {
		t.Fatalf("cleared cache called handler %d times, want 3", handler.reads)
	}
}

func TestResetFileViewsClearsContentCache(t *testing.T) {
	dir, path := writeNumberedFile(t, 2)
	handler := &countingLocator{
		schemes: []string{"counted"},
		path:    path,
		doc:     &resource.Document{Path: "counted://doc", FilePath: path, Text: strings.Repeat("reset line\n", 1000)},
	}
	registerCountingHandler(t, handler)
	read := func() {
		t.Helper()
		if result := (&ReadTool{}).Execute(t.Context(), map[string]any{"file_path": "counted://doc"}, dir); !result.Success {
			t.Fatalf("Read failed: %s", result.Error)
		}
	}
	read()
	if handler.reads != 1 {
		t.Fatalf("first read called handler %d times", handler.reads)
	}
	ResetFileViews()
	read()
	if handler.reads != 2 {
		t.Fatalf("ResetFileViews kept the cached document: handler called %d times", handler.reads)
	}
}
