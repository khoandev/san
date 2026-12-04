package persona

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/genai-io/san/internal/infra/confdir"
)

//go:embed README.md.tmpl
var readmeTemplate string

// UserDir returns the user-level personas root (~/.config/san/personas).
func UserDir() (string, error) {
	dir := confdir.UserDir()
	if dir == "" {
		return "", fmt.Errorf("failed to determine config directory")
	}
	return filepath.Join(dir, "personas"), nil
}

// EnsureUserDir creates ~/.config/san/personas/ and writes README.md if missing.
// Idempotent: an existing README is not overwritten.
func EnsureUserDir() error {
	dir, err := UserDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	readme := filepath.Join(dir, "README.md")
	if _, err := os.Stat(readme); err == nil {
		return nil // already exists, do not overwrite
	}
	return os.WriteFile(readme, []byte(readmeTemplate), 0o644)
}
