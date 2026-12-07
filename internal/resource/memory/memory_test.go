package memory

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/genai-io/san/internal/core/system"
	"github.com/genai-io/san/internal/resource"
)

func memoryTarget(path string) resource.Target { return resource.Target{Path: path} }

func memoryStore(t *testing.T) (context.Context, string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"build.md":                 "build notes",
		system.AutoMemoryIndexName: "# index", // the index is not a note
		"notes.txt":                "not markdown",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return WithStore(context.Background(), system.MemoryStore(dir)), dir
}

func TestMemoryListAndRead(t *testing.T) {
	ctx, dir := memoryStore(t)
	handler := &Handler{}

	list, err := handler.Read(ctx, memoryTarget(""), resource.ReadOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list.Text != "build.md" {
		t.Errorf("list = %q, want only the note", list.Text)
	}

	doc, err := handler.Read(ctx, memoryTarget("build.md"), resource.ReadOptions{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if doc.Text != "build notes" || doc.Path != "memory://build.md" {
		t.Errorf("document = %+v", doc)
	}
	if doc.FilePath != filepath.Join(dir, "build.md") || doc.Observed {
		t.Errorf("document = %+v, want a path and no observation", doc)
	}
}

func TestMemoryOff(t *testing.T) {
	if _, err := (&Handler{}).Read(context.Background(), memoryTarget("build.md"), resource.ReadOptions{}); err == nil {
		t.Fatal("read without a store succeeded, want auto memory off")
	}
}

func TestMemoryRejectsTraversal(t *testing.T) {
	ctx, _ := memoryStore(t)
	for _, target := range []string{"../build.md", "/etc/passwd", "nested/build.md", "build.txt"} {
		if _, err := (&Handler{}).Read(ctx, memoryTarget(target), resource.ReadOptions{}); err == nil {
			t.Errorf("Read(memory://%s) succeeded, want an error", target)
		}
	}
	// The index is excluded from the listing but remains readable by name.
	if _, err := (&Handler{}).Read(ctx, memoryTarget(system.AutoMemoryIndexName), resource.ReadOptions{}); err != nil {
		t.Errorf("index read failed: %v", err)
	}
}
