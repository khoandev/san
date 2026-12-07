package artifact

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/san/internal/task"
)

func artifactFixture(t *testing.T) (context.Context, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	cwd := t.TempDir()

	store, err := session.OpenStore(context.Background(), cwd)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	owner, err := store.Create(context.Background(), session.CreateOptions{ID: "artifacts"})
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := task.WithSessionID(resource.WithCWD(context.Background(), cwd), "artifacts")
	return ctx, cwd
}

func persist(t *testing.T) (context.Context, string) {
	t.Helper()
	ctx, cwd := artifactFixture(t)
	store, err := session.OpenStore(context.Background(), cwd)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.PersistToolResult("artifacts", "call-1", "full body"); err != nil {
		t.Fatal(err)
	}
	return ctx, cwd
}

func TestReadArtifactBlob(t *testing.T) {
	ctx, _ := persist(t)
	doc, err := (&Handler{}).Read(ctx, resource.Target{Scheme: "artifact", Path: "call-1"}, resource.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Text != "full body" || doc.Path != "artifact://call-1" || filepath.Base(doc.FilePath) != "call-1" {
		t.Fatalf("artifact = %+v", doc)
	}
}

func TestReadArtifactListsCallIDs(t *testing.T) {
	ctx, _ := persist(t)
	doc, err := (&Handler{}).Read(ctx, resource.Target{Scheme: "artifact"}, resource.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Text != "call-1" {
		t.Fatalf("list = %q", doc.Text)
	}
	if _, ok := (&Handler{}).Locate(ctx, resource.Target{Scheme: "artifact", Path: "call-1"}); !ok {
		t.Fatal("Locate failed for a persisted call")
	}
}

func TestReadArtifactErrors(t *testing.T) {
	ctx, _ := persist(t)
	if _, err := (&Handler{}).Read(ctx, resource.Target{Path: "missing"}, resource.ReadOptions{}); err == nil ||
		err.Error() != "tool result not found: artifact://missing" {
		t.Errorf("missing call error = %v", err)
	}
	if _, err := (&Handler{}).Read(ctx, resource.Target{Path: "../escape"}, resource.ReadOptions{}); err == nil ||
		!strings.Contains(err.Error(), "invalid session or attachment ID") {
		t.Errorf("invalid call error = %v", err)
	}
	if _, err := (&Handler{}).Read(context.Background(), resource.Target{Path: "call-1"}, resource.ReadOptions{}); err == nil ||
		err.Error() != "artifact:// requires a session" {
		t.Errorf("missing session error = %v", err)
	}
	withSession := task.WithSessionID(context.Background(), "artifacts")
	if _, err := (&Handler{}).Read(withSession, resource.Target{Path: "call-1"}, resource.ReadOptions{}); err == nil ||
		err.Error() != "artifact:// requires a working directory" {
		t.Errorf("missing cwd error = %v", err)
	}
}

func TestReadArtifactCapsAtFiveMiB(t *testing.T) {
	ctx, cwd := persist(t)
	store, err := session.OpenStore(context.Background(), cwd)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.PersistToolResult("artifacts", "call-1", strings.Repeat("x", maxArtifactBytes+1)); err != nil {
		t.Fatal(err)
	}
	doc, err := (&Handler{}).Read(ctx, resource.Target{Path: "call-1"}, resource.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Truncated || len(doc.Text) != maxArtifactBytes {
		t.Fatalf("capped artifact = %d bytes truncated=%v", len(doc.Text), doc.Truncated)
	}
}
