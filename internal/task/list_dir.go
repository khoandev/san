package task

import (
	"path/filepath"

	"github.com/genai-io/san/internal/infra/confdir"
)

// ListDir holds tracker items and task outputs for a task list. It is empty
// when the user config directory cannot be determined.
func ListDir(listID string) string {
	userDir := confdir.UserDir()
	if userDir == "" {
		return ""
	}
	return filepath.Join(userDir, "tasks", listID)
}
