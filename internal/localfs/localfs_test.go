package localfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	if got, want := Dir("/sessions/s1"), filepath.Join("/sessions/s1", DirName); got != want {
		t.Errorf("Dir = %q, want %q", got, want)
	}
}

func TestResolveContainment(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "nested", "note.md")

	got, err := Resolve(root, "nested/note.md")
	if err != nil || got != inside {
		t.Fatalf("Resolve(nested/note.md) = %q, %v", got, err)
	}
	if got, err := Resolve(root, ""); err != nil || got != root {
		t.Fatalf("Resolve(empty) = %q, %v", got, err)
	}
	if _, err := Resolve(root, "../escape.md"); err == nil {
		t.Error("Resolve(../escape.md) = nil error, want an escape refusal")
	}
	if _, err := Resolve("", "note.md"); err == nil {
		t.Error("Resolve without a root = nil error, want a refusal")
	}
}

func TestResolveRefusesSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Resolve(root, "link/note.md"); err == nil {
		t.Error("Resolve through an escaping symlink = nil error, want a refusal")
	}
}

func TestList(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"b.md", "a/z.txt", "a/deep/c.txt"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/deep/c.txt", "a/z.txt", "b.md"}
	if len(names) != len(want) {
		t.Fatalf("List = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("List = %v, want %v", names, want)
		}
	}
}

func TestListMissingRootIsEmpty(t *testing.T) {
	names, err := List(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(names) != 0 {
		t.Fatalf("List(missing) = %v, %v, want empty", names, err)
	}
}
