package conflict

import (
	"context"
	"strings"
	"testing"

	conflictreg "github.com/genai-io/san/internal/conflict"
	"github.com/genai-io/san/internal/resource"
)

func conflictedContext() context.Context {
	registry := conflictreg.NewRegistry()
	registry.Register("/tmp/merge.go", []conflictreg.Block{{
		File:          "/tmp/merge.go",
		StartLine:     2,
		SeparatorLine: 5,
		EndLine:       7,
		Ours:          []string{"ours one", "ours two"},
		Theirs:        []string{"theirs one"},
	}})
	return conflictreg.WithRegistry(context.Background(), registry)
}

func TestReadList(t *testing.T) {
	doc, err := resource.Default().Read(conflictedContext(), "conflict://", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(conflict://) failed: %v", err)
	}
	if doc.Text != "#1 /tmp/merge.go:2-7" {
		t.Errorf("Text = %q", doc.Text)
	}
}

func TestReadBlock(t *testing.T) {
	doc, err := resource.Default().Read(conflictedContext(), "conflict://1", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(conflict://1) failed: %v", err)
	}
	for _, want := range []string{
		"#1 /tmp/merge.go:2-7",
		"## ours (3-4)",
		"3: ours one",
		"4: ours two",
		"## theirs (6-6)",
		"6: theirs one",
	} {
		if !strings.Contains(doc.Text, want) {
			t.Errorf("Text missing %q:\n%s", want, doc.Text)
		}
	}
}

func TestReadSide(t *testing.T) {
	doc, err := resource.Default().Read(conflictedContext(), "conflict://1/ours", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("Read(conflict://1/ours) failed: %v", err)
	}
	if !strings.Contains(doc.Text, "3: ours one") || strings.Contains(doc.Text, "theirs one") {
		t.Errorf("Text = %q, want ours only", doc.Text)
	}
}

func TestReadUnknownSideAndID(t *testing.T) {
	ctx := conflictedContext()
	if _, err := resource.Default().Read(ctx, "conflict://1/both", resource.ReadOptions{}); err == nil {
		t.Error("Read(unknown side) = nil error")
	}
	if _, err := resource.Default().Read(ctx, "conflict://9", resource.ReadOptions{}); err == nil {
		t.Error("Read(unknown id) = nil error")
	}
	if _, err := resource.Default().Read(ctx, "conflict://x", resource.ReadOptions{}); err == nil {
		t.Error("Read(non-numeric id) = nil error")
	}
}

func TestWriteDenied(t *testing.T) {
	_, err := resource.Default().Write(conflictedContext(), "conflict://1", "x")
	if err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("Write(conflict://) error = %v, want not writable", err)
	}
}
