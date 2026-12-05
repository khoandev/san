package task

import (
	"os"
	"path/filepath"

	"github.com/genai-io/san/internal/infra/confdir"
)

// ListDir holds tracker items and task outputs for a task list. It is empty
// when the user cache directory cannot be determined.
func ListDir(listID string) string {
	cacheDir := confdir.CacheDir()
	if cacheDir == "" {
		return ""
	}
	dir := filepath.Join(cacheDir, "tasks", listID)
	moveLegacyTaskDir(listID, dir)
	return dir
}

// moveLegacyTaskDir moves a task list written by earlier releases from the
// config directory to the cache. The legacy copy stays when the destination
// already exists or the move fails.
func moveLegacyTaskDir(listID, dir string) {
	userDir := confdir.UserDir()
	if userDir == "" {
		return
	}
	legacy := filepath.Join(userDir, "tasks", listID)
	if _, err := os.Stat(dir); err == nil {
		return
	}
	if _, err := os.Stat(legacy); err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return
	}
	_ = os.Rename(legacy, dir)
}
