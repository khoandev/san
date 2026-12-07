package plan

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
)

func planTarget(path string) resource.Target { return resource.Target{Path: path} }

func TestPlanListReadWrite(t *testing.T) {
	dir := t.TempDir()
	ctx := planfs.WithDir(context.Background(), dir)
	if err := os.WriteFile(planfs.Path(dir, "ship"), []byte("shipping"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planfs.DefaultPath(dir), []byte("alias"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := &Handler{}

	list, err := handler.Read(ctx, planTarget(""), resource.ReadOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, want := range []string{planfs.Path(dir, "ship"), planfs.DefaultPath(dir)} {
		if !strings.Contains(list.Text, want) {
			t.Errorf("list = %q, want %q", list.Text, want)
		}
	}

	doc, err := handler.Read(ctx, planTarget("ship"), resource.ReadOptions{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if doc.Text != "shipping" || doc.Path != "plan://ship" || !doc.Observed {
		t.Errorf("document = %+v, want the plan body", doc)
	}
	if doc.FilePath != planfs.Path(dir, "ship") {
		t.Errorf("FilePath = %q", doc.FilePath)
	}

	if _, err := handler.Write(ctx, planTarget("next"), "new plan"); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := os.ReadFile(planfs.Path(dir, "next"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new plan" {
		t.Errorf("file = %q, want the written plan", data)
	}

	if path, ok := handler.Locate(ctx, planTarget("ship")); !ok || path != planfs.Path(dir, "ship") {
		t.Errorf("Locate = %q, %v", path, ok)
	}
}

func TestPlanResourceErrors(t *testing.T) {
	dir := t.TempDir()
	ctx := planfs.WithDir(context.Background(), dir)
	handler := &Handler{}

	if _, err := handler.Read(ctx, planTarget("Bad Slug!"), resource.ReadOptions{}); err == nil {
		t.Error("invalid slug read succeeded, want an error")
	}
	if _, err := handler.Write(ctx, planTarget(".."), "x"); err == nil {
		t.Error("traversal write succeeded, want an error")
	}
	if _, err := handler.Read(context.Background(), planTarget("ship"), resource.ReadOptions{}); err == nil {
		t.Error("read without a plans directory succeeded, want an error")
	}
}

func TestPlanHandlerHasNoSchemeGate(t *testing.T) {
	if _, guarded := any(&Handler{}).(resource.Guarded); guarded {
		t.Error("plan handler overrides the default allow policy; plan mode alone gates it")
	}
}
