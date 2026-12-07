// Package localfs owns the session scratch directory: its location, canonical
// containment, and the recursive listing local:// serves. It imports only the
// standard library and planfs so the router, the session store, and the runtime
// can share it without cycles.
package localfs

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/genai-io/san/internal/planfs"
)

// DirName is the scratch directory under a session directory.
const DirName = "local"

// Dir returns the scratch directory under a session directory.
func Dir(sessionDir string) string {
	return filepath.Join(sessionDir, DirName)
}

// Resolve maps a local:// relative path to its absolute file and refuses any
// path that escapes root. An empty rel is root itself.
func Resolve(root, rel string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("local:// requires a session")
	}
	rel = strings.TrimPrefix(rel, "/")
	target := root
	if rel != "" {
		target = filepath.Join(root, filepath.FromSlash(rel))
	}
	if !planfs.Contains(root, target) {
		return "", fmt.Errorf("%q escapes the session scratch space", rel)
	}
	return target, nil
}

// List returns every regular file under root as "/"-separated names relative
// to root, sorted. A missing root is an empty list, not an error.
func List(root string) ([]string, error) {
	var names []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

type dirKey struct{}

// WithDir carries the session scratch directory to tools that need it.
func WithDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, dirKey{}, dir)
}

// DirFromContext returns the session scratch directory carried by ctx.
func DirFromContext(ctx context.Context) string {
	dir, _ := ctx.Value(dirKey{}).(string)
	return dir
}
