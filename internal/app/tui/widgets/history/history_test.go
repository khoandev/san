package history

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/infra/confdir"
)

func TestLoadContinuesAfterLargePaste(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cwd := t.TempDir()
	Save(cwd, []string{"first", strings.Repeat("x", 300*1024), "later\nreply"})
	if got := Load(cwd); !slices.Equal(got, []string{"first", "later\nreply"}) {
		t.Fatalf("loaded %d entries; want both ordinary prompts", len(got))
	}
}

func TestLoadMigratesLegacyHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	cacheDir := confdir.CacheDir()
	if cacheDir == "" {
		t.Skip("user cache directory unavailable")
	}
	cwd := t.TempDir()
	encoded := strings.ReplaceAll(strings.TrimSuffix(cwd, "/"), "/", "-")
	legacy := filepath.Join(confdir.UserDir(), "projects", encoded, "history")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("old prompt\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := Load(cwd); !slices.Equal(got, []string{"old prompt"}) {
		t.Fatalf("loaded %v, want the legacy prompt", got)
	}
	path := filepath.Join(cacheDir, "projects", encoded, "history")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("history not moved to cache: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy history still present: %v", err)
	}
}

func TestEscapeUnescapeRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"simple", "hello world"},
		{"newline", "line1\nline2"},
		{"backslash", `a\b`},
		{"backslash-n literal", `a\nb`},
		{"double backslash", `a\\b`},
		{"backslash before newline", "a\\\nb"},
		{"multiple newlines", "a\nb\nc"},
		{"trailing backslash", `end\`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			escaped := escapeEntry(tt.input)
			got := unescapeEntry(escaped)
			if got != tt.input {
				t.Errorf("roundtrip failed:\n  input:   %q\n  escaped: %q\n  got:     %q", tt.input, escaped, got)
			}
		})
	}
}
