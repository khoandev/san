package fs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/conflict"
	"github.com/genai-io/san/internal/resource"
	_ "github.com/genai-io/san/internal/resource/conflict"
)

const conflictedFile = `package x

<<<<<<< HEAD
ours
=======
theirs
>>>>>>> topic
`

func TestReadRegistersConflicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "merge.go")
	if err := os.WriteFile(path, []byte(conflictedFile), 0o644); err != nil {
		t.Fatal(err)
	}
	registry := conflict.NewRegistry()
	ctx := conflict.WithRegistry(t.Context(), registry)

	result := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": path}, "")
	if !result.Success {
		t.Fatalf("Read failed: %s", result.Error)
	}
	if !strings.Contains(result.Output, "conflicts: 1 block — conflict://1") {
		t.Errorf("Output = %q, want the conflict note", result.Output)
	}
	blocks := registry.List()
	if len(blocks) != 1 || blocks[0].StartLine != 3 || blocks[0].EndLine != 7 {
		t.Fatalf("registered blocks = %+v, want one block at 3-7", blocks)
	}

	doc, err := resource.Default().Read(ctx, "conflict://1/ours", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(conflict://1/ours) failed: %v", err)
	}
	if !strings.Contains(doc.Text, "4: ours") {
		t.Errorf("conflict://1/ours = %q, want the ours side with its file line", doc.Text)
	}
}

func TestReadConflictLineNumbersFollowOffset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "merge.go")
	if err := os.WriteFile(path, []byte(conflictedFile), 0o644); err != nil {
		t.Fatal(err)
	}
	registry := conflict.NewRegistry()
	ctx := conflict.WithRegistry(t.Context(), registry)

	result := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": path, "offset": float64(3)}, "")
	if !result.Success {
		t.Fatalf("Read(offset) failed: %s", result.Error)
	}
	blocks := registry.List()
	if len(blocks) != 1 || blocks[0].StartLine != 3 || blocks[0].EndLine != 7 {
		t.Fatalf("registered blocks = %+v, want file lines 3-7", blocks)
	}
}

func TestReadWithoutConflictHasNoNote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.go")
	if err := os.WriteFile(path, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	registry := conflict.NewRegistry()
	ctx := conflict.WithRegistry(t.Context(), registry)

	result := (&ReadTool{}).Execute(ctx, map[string]any{"file_path": path}, "")
	if !result.Success {
		t.Fatalf("Read failed: %s", result.Error)
	}
	if strings.Contains(result.Output, "conflicts:") {
		t.Errorf("Output = %q, want no conflict note", result.Output)
	}
	if len(registry.List()) != 0 {
		t.Errorf("registry = %+v, want empty", registry.List())
	}
}
