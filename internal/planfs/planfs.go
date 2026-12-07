// Package planfs owns the session-local plan artifact layout: the plans
// directory, slug-addressed file names, listing, and canonical containment.
// It imports only the standard library so the permission gate, the session
// store, the SubmitPlan tool, and the runtime can share it without cycles.
package planfs

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// DefaultName is the canonical alias every plans directory may carry, like
// oh-my-pi's local://PLAN.md.
const DefaultName = "plan.md"

var planFilePattern = regexp.MustCompile(`(?i)plan\.md$`)

// Dir returns the plans directory under a session directory.
func Dir(sessionDir string) string {
	return filepath.Join(sessionDir, "plans")
}

// Slug validates and normalizes a plan slug. A slug is letters, numbers,
// hyphens, and underscores; a trailing ".md" is stripped and the rest is
// lowercased. Empty names, "." and "..", and a leading hyphen or underscore
// are rejected.
func Slug(raw string) (string, error) {
	slug := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasSuffix(slug, ".md") {
		slug = strings.TrimSpace(strings.TrimSuffix(slug, ".md"))
	}
	if slug == "" || slug == "." || slug == ".." {
		return "", errInvalidSlug(slug)
	}
	if strings.HasPrefix(slug, "-") || strings.HasPrefix(slug, "_") {
		return "", errInvalidSlug(slug)
	}
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return "", errInvalidSlug(slug)
	}
	return slug, nil
}

type slugError string

func (e slugError) Error() string { return "invalid plan slug " + string(e) }

func errInvalidSlug(slug string) error { return slugError(slug) }

// Path returns the canonical plan file for a slug.
func Path(dir, slug string) string {
	return filepath.Join(dir, slug+"-plan.md")
}

// DefaultPath returns the canonical alias file in a plans directory.
func DefaultPath(dir string) string {
	return filepath.Join(dir, DefaultName)
}

// List returns the plan files in dir, newest modification first. A missing
// directory is an empty list, not an error.
func List(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type planFile struct {
		path    string
		modTime int64
		name    string
	}
	files := make([]planFile, 0, len(entries))
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !planFilePattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, planFile{
			path:    filepath.Join(absDir, entry.Name()),
			modTime: info.ModTime().UnixNano(),
			name:    entry.Name(),
		})
	}
	slices.SortFunc(files, func(a, b planFile) int {
		if a.modTime != b.modTime {
			return cmpInt64(b.modTime, a.modTime)
		}
		return strings.Compare(a.name, b.name)
	})
	out := make([]string, len(files))
	for i, file := range files {
		out[i] = file.path
	}
	return out, nil
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// Read returns the plan file for a slug.
func Read(dir, slug string) (string, error) {
	data, err := os.ReadFile(Path(dir, slug))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Contains reports whether target resolves inside dir. Both paths are made
// canonical the way a write resolves them: the deepest existing ancestor is
// evaluated through symlinks and the missing tail is re-joined. A dangling
// symlink ancestor cannot be proven contained, so it returns false.
func Contains(dir, target string) bool {
	if dir == "" || target == "" {
		return false
	}
	canonicalDir, ok := canonicalWritePath(dir)
	if !ok {
		return false
	}
	canonicalTarget, ok := canonicalWritePath(target)
	if !ok {
		return false
	}
	rel, err := filepath.Rel(canonicalDir, canonicalTarget)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func canonicalWritePath(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	tail := []string{}
	for current := abs; ; current = filepath.Dir(current) {
		if real, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(append([]string{real}, tail...)...), true
		} else if !os.IsNotExist(err) {
			return "", false
		}
		if _, err := os.Lstat(current); err == nil {
			// The path exists but resolves nowhere: a dangling symlink or a loop.
			return "", false
		} else if !os.IsNotExist(err) {
			return "", false
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		tail = append([]string{filepath.Base(current)}, tail...)
	}
}

type dirKey struct{}

// WithDir carries the session plans directory to tools that need it.
func WithDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, dirKey{}, dir)
}

// DirFromContext returns the session plans directory carried by ctx.
func DirFromContext(ctx context.Context) string {
	dir, _ := ctx.Value(dirKey{}).(string)
	return dir
}
