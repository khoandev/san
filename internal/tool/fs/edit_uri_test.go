package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/localfs"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/resource/local"
	"github.com/genai-io/san/internal/tool/plan"
)

// readOnlyEditHandler backs a scheme file but refuses every write, so an Edit
// must stop at the handler policy.
type readOnlyEditHandler struct{ path string }

func (h *readOnlyEditHandler) Schemes() []string { return []string{"secret"} }
func (h *readOnlyEditHandler) Describe() string  { return "" }
func (h *readOnlyEditHandler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}
func (h *readOnlyEditHandler) Locate(context.Context, resource.Target) (string, bool) {
	return h.path, true
}
func (h *readOnlyEditHandler) Write(context.Context, resource.Target, string) (*resource.Document, error) {
	return &resource.Document{Path: h.path, FilePath: h.path}, nil
}

func TestEditPlanURI(t *testing.T) {
	dir := t.TempDir()
	path := planfs.Path(dir, "ship")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The plan handler is registered at init; rebinding it here keeps this test
	// independent of another test that swapped the scheme for a stub.
	resource.Register(&plan.Handler{})

	ctx := planfs.WithDir(t.Context(), dir)
	if read := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": "plan://ship"}, ""); !read.Success {
		t.Fatalf("Read(plan://ship) failed: %s", read.Error)
	}

	result := (&EditTool{}).Execute(ctx, map[string]any{
		"payload": "*** SM:EDIT plan://ship\n*** SM:FIND\nold\n*** SM:PUT\nnew",
	}, "")
	if !result.Success {
		t.Fatalf("Edit(plan://ship) failed: %s", result.Error)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new\n" {
		t.Errorf("plan file = %q, want the edit applied", data)
	}
	if !strings.Contains(result.Output, "plan://ship") {
		t.Errorf("Output = %q, want the submitted URI", result.Output)
	}
	if result.Metadata.Subtitle != "plan://ship" {
		t.Errorf("Subtitle = %q, want the submitted URI", result.Metadata.Subtitle)
	}
}

func TestEditLocalURI(t *testing.T) {
	dir := t.TempDir()
	resource.Register(&local.Handler{})
	ctx := localfs.WithDir(t.Context(), dir)

	if write := (&WriteTool{}).Execute(ctx, map[string]any{"file_path": "local://note.md", "content": "old\n"}, ""); !write.Success {
		t.Fatalf("Write(local://note.md) failed: %s", write.Error)
	}
	if read := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": "local://note.md"}, ""); !read.Success {
		t.Fatalf("Read(local://note.md) failed: %s", read.Error)
	}

	result := (&EditTool{}).Execute(ctx, map[string]any{
		"payload": "*** SM:EDIT local://note.md\n*** SM:FIND\nold\n*** SM:PUT\nnew",
	}, "")
	if !result.Success {
		t.Fatalf("Edit(local://note.md) failed: %s", result.Error)
	}
	data, err := os.ReadFile(filepath.Join(dir, "note.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new\n" {
		t.Errorf("scratch file = %q, want the edit applied", data)
	}
}

func TestEditReadOnlySchemeRefused(t *testing.T) {
	path := planfs.Path(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	registerTestHandler(t, &readOnlyEditHandler{path: path})

	result := (&EditTool{}).Execute(t.Context(), map[string]any{
		"payload": "*** SM:EDIT secret://doc\n*** SM:FIND\nold\n*** SM:PUT\nnew",
	}, "")
	if result.Success || !strings.Contains(result.Error, "not an editable resource") {
		t.Fatalf("Edit(secret://) = %+v, want an editability refusal", result)
	}
}
