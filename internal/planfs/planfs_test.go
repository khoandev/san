package planfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlug(t *testing.T) {
	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"ship", "ship", true},
		{"  SHIP  ", "ship", true},
		{"ship-it_2", "ship-it_2", true},
		{"ship-plan.md", "ship-plan", true},
		{"PLAN.MD", "plan", true},
		{"", "", false},
		{"   ", "", false},
		{".", "", false},
		{"..", "", false},
		{"-ship", "", false},
		{"_ship", "", false},
		{"Ship It", "", false},
		{"a/b", "", false},
		{"../x", "", false},
		{"ship.plan", "", false},
	}
	for _, tt := range tests {
		got, err := Slug(tt.raw)
		if tt.ok {
			if err != nil || got != tt.want {
				t.Errorf("Slug(%q) = %q, %v; want %q", tt.raw, got, err, tt.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("Slug(%q) = %q, want a rejection", tt.raw, got)
		}
	}
}

func TestPathAndDefaultPath(t *testing.T) {
	dir := filepath.Join("session", "plans")
	if got, want := Path(dir, "ship"), filepath.Join(dir, "ship-plan.md"); got != want {
		t.Errorf("Path = %q, want %q", got, want)
	}
	if got, want := DefaultPath(dir), filepath.Join(dir, "plan.md"); got != want {
		t.Errorf("DefaultPath = %q, want %q", got, want)
	}
	if DefaultName != "plan.md" {
		t.Errorf("DefaultName = %q", DefaultName)
	}
}

func TestListNewestFirstAndFiltersPlanFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, mod time.Time) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("body"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Unix(1_700_000_000, 0)
	write("older-plan.md", base)
	write("newer-plan.md", base.Add(time.Minute))
	write("PLAN.md", base.Add(2*time.Minute))
	write("notes.md", base.Add(3*time.Minute))
	write("not-a-plan.txt", base.Add(4*time.Minute))

	got, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(dir, "PLAN.md"),
		filepath.Join(dir, "newer-plan.md"),
		filepath.Join(dir, "older-plan.md"),
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("List = %v, want %v", got, want)
	}

	if got, err := List(filepath.Join(dir, "missing")); err != nil || len(got) != 0 {
		t.Errorf("List(missing) = %v, %v; want an empty list", got, err)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir, "ship"), []byte("# Ship"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(dir, "ship"); err != nil || got != "# Ship" {
		t.Errorf("Read = %q, %v", got, err)
	}
	if _, err := Read(dir, "missing"); err == nil {
		t.Error("Read(missing) succeeded")
	}
}

func TestContains(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plans")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "plans-evil"), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		target string
		want   bool
	}{
		{"new file inside", filepath.Join(dir, "ship-plan.md"), true},
		{"nested inside", filepath.Join(dir, "nested", "ship-plan.md"), true},
		{"directory itself", dir, true},
		{"sibling prefix", filepath.Join(root, "plans-evil", "ship-plan.md"), false},
		{"parent escape", filepath.Join(dir, "..", "outside.md"), false},
		{"absolute outside", filepath.Join(root, "outside.md"), false},
		{"empty target", "", false},
	}
	for _, tt := range tests {
		if got := Contains(dir, tt.target); got != tt.want {
			t.Errorf("%s: Contains(%q, %q) = %v, want %v", tt.name, dir, tt.target, got, tt.want)
		}
	}
	if Contains("", filepath.Join(dir, "x")) {
		t.Error("empty dir contained a target")
	}
}

func TestContainsFollowsSymlinkedAncestors(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real", "plans")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "real"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if !Contains(real, filepath.Join(link, "plans", "ship-plan.md")) {
		t.Error("symlinked ancestor outside the canonical dir was rejected")
	}
	if Contains(real, filepath.Join(link, "elsewhere", "ship-plan.md")) {
		t.Error("symlinked ancestor escape was accepted")
	}

	dangling := filepath.Join(root, "dangling")
	if err := os.Symlink(filepath.Join(root, "missing"), dangling); err != nil {
		t.Fatal(err)
	}
	if Contains(real, filepath.Join(dangling, "ship-plan.md")) {
		t.Error("dangling symlink ancestor was accepted")
	}
}

func TestContextDir(t *testing.T) {
	ctx := WithDir(t.Context(), "/tmp/plans")
	if got := DirFromContext(ctx); got != "/tmp/plans" {
		t.Errorf("DirFromContext = %q", got)
	}
	if got := DirFromContext(t.Context()); got != "" {
		t.Errorf("DirFromContext(empty) = %q", got)
	}
}
