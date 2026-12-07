package local

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/localfs"
	"github.com/genai-io/san/internal/resource"
)

func scratchContext(root string) context.Context {
	return localfs.WithDir(context.Background(), root)
}

func TestRoundTripThroughRouter(t *testing.T) {
	root := t.TempDir()
	ctx := scratchContext(root)

	doc, err := resource.Default().Write(ctx, "local://note.md", "hello scratch\n")
	if err != nil {
		t.Fatalf("Write(local://note.md) failed: %v", err)
	}
	if doc.FilePath != filepath.Join(root, "note.md") {
		t.Errorf("FilePath = %q, want the scratch file", doc.FilePath)
	}
	data, err := os.ReadFile(filepath.Join(root, "note.md"))
	if err != nil || string(data) != "hello scratch\n" {
		t.Fatalf("file = %q, %v", data, err)
	}

	doc, err = resource.Default().Read(ctx, "local://note.md", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(local://note.md) failed: %v", err)
	}
	if doc.Text != "hello scratch\n" || !doc.Observed || doc.FilePath == "" {
		t.Errorf("Read = %+v, want the observed scratch file", doc)
	}

	doc, err = resource.Default().Read(ctx, "local://", resource.ReadOptions{})
	if err != nil || doc.Text != "note.md" {
		t.Fatalf("Read(local://) = %+v, %v, want the listing", doc, err)
	}
}

func TestWriteCreatesParents(t *testing.T) {
	root := t.TempDir()
	doc, err := resource.Default().Write(scratchContext(root), "local://nested/dir/note.md", "body")
	if err != nil {
		t.Fatalf("Write(nested) failed: %v", err)
	}
	if doc.Path != "local://nested/dir/note.md" {
		t.Errorf("Path = %q", doc.Path)
	}
	if _, err := os.Stat(filepath.Join(root, "nested", "dir", "note.md")); err != nil {
		t.Fatalf("nested file missing: %v", err)
	}
}

func TestWriteRefusesEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "escaped.md")
	_, err := resource.Default().Write(scratchContext(root), "local://../escaped.md", "x")
	if err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("Write(escape) error = %v, want an escape refusal", err)
	}
	if _, statErr := os.Stat(outside); statErr == nil {
		t.Fatalf("escape wrote %s", outside)
	}
}

func TestReadDirectoryLists(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "a.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := resource.Default().Read(scratchContext(root), "local://notes", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(directory) failed: %v", err)
	}
	if doc.Text != "a.md" {
		t.Errorf("Text = %q, want the directory listing", doc.Text)
	}
}

func TestRequiresSession(t *testing.T) {
	if _, err := resource.Default().Read(context.Background(), "local://note.md", resource.ReadOptions{}); err == nil {
		t.Error("Read without a bound directory = nil error, want a session refusal")
	}
	if _, err := resource.Default().Write(context.Background(), "local://note.md", "x"); err == nil {
		t.Error("Write without a bound directory = nil error, want a session refusal")
	}
}

func TestLocate(t *testing.T) {
	root := t.TempDir()
	path, ok := resource.Default().Locate(scratchContext(root), "local://nested/note.md")
	if !ok || path != filepath.Join(root, "nested", "note.md") {
		t.Fatalf("Locate = %q, %v", path, ok)
	}
	if _, ok := resource.Default().Locate(scratchContext(root), "local://../escape"); ok {
		t.Error("Locate(escape) = ok, want a refusal")
	}
}
