package task

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/genai-io/san/internal/infra/confdir"
)

func TestListDirMigratesLegacyTasks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	cacheDir := confdir.CacheDir()
	if cacheDir == "" {
		t.Skip("user cache directory unavailable")
	}
	const id = "list"
	legacy := filepath.Join(confdir.UserDir(), "tasks", id)
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "item.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := ListDir(id)
	if want := filepath.Join(cacheDir, "tasks", id); dir != want {
		t.Fatalf("ListDir() = %q, want %q", dir, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "item.json")); err != nil {
		t.Fatalf("task list not moved to cache: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy task list still present: %v", err)
	}
}
