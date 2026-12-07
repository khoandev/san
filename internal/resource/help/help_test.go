package help

import (
	"context"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
)

func testCatalog() []Entry {
	return []Entry{
		{Name: "Write", Description: "Write content to a file\n\n- Read first."},
		{Name: "Read", Description: "Reads a file or resource.\n- Paging rules follow."},
	}
}

func TestReadIndex(t *testing.T) {
	ctx := WithCatalog(context.Background(), testCatalog)
	doc, err := resource.Default().Read(ctx, "help://", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(help://) failed: %v", err)
	}
	want := "Read — Reads a file or resource.\nWrite — Write content to a file"
	if doc.Text != want {
		t.Errorf("Text = %q, want %q", doc.Text, want)
	}
}

func TestReadTool(t *testing.T) {
	ctx := WithCatalog(context.Background(), testCatalog)
	doc, err := resource.Default().Read(ctx, "help://write", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(help://write) failed: %v", err)
	}
	if doc.Path != "help://Write" {
		t.Errorf("Path = %q", doc.Path)
	}
	if !strings.Contains(doc.Text, "Write content to a file") || !strings.Contains(doc.Text, "Read first.") {
		t.Errorf("Text = %q, want the full description", doc.Text)
	}
}

func TestReadUnknownTool(t *testing.T) {
	ctx := WithCatalog(context.Background(), testCatalog)
	if _, err := resource.Default().Read(ctx, "help://nope", resource.ReadOptions{}); err == nil {
		t.Error("Read(help://nope) = nil error, want unknown tool")
	}
}

func TestReadWithoutCatalogue(t *testing.T) {
	if _, err := resource.Default().Read(context.Background(), "help://", resource.ReadOptions{}); err == nil {
		t.Error("Read without a catalogue = nil error, want a refusal")
	}
}

func TestWriteDenied(t *testing.T) {
	ctx := WithCatalog(context.Background(), testCatalog)
	_, err := resource.Default().Write(ctx, "help://Read", "x")
	if err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("Write(help://) error = %v, want not writable", err)
	}
}
