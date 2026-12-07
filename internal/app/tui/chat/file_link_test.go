package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/localfs"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
	_ "github.com/genai-io/san/internal/resource/local"
	_ "github.com/genai-io/san/internal/tool/plan"
)

func TestResolveHrefRelativePath(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "note.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := resource.WithCWD(context.Background(), cwd)

	if got, want := ResolveHref(ctx, "note.md"), "file://"+filepath.ToSlash(filepath.Join(cwd, "note.md")); got != want {
		t.Errorf("ResolveHref(note.md) = %q, want %q", got, want)
	}
	if got := ResolveHref(ctx, "missing.md"); got != "missing.md" {
		t.Errorf("ResolveHref(missing.md) = %q, want unchanged", got)
	}
	if got, want := ResolveHref(ctx, "file://note.md"), "file://"+filepath.ToSlash(filepath.Join(cwd, "note.md")); got != want {
		t.Errorf("ResolveHref(file://note.md) = %q, want %q", got, want)
	}
}

func TestResolveHrefLeavesWebAndUnknownTargets(t *testing.T) {
	ctx := resource.WithCWD(context.Background(), t.TempDir())
	for _, href := range []string{
		"https://example.com/a?b=c",
		"http://example.com",
		"mailto:dev@example.com",
		"#section",
		"//example.com/path",
		"unknown://thing",
	} {
		if got := ResolveHref(ctx, href); got != href {
			t.Errorf("ResolveHref(%q) = %q, want unchanged", href, got)
		}
	}
}

func TestResolveHrefInternalSchemes(t *testing.T) {
	root := t.TempDir()
	plansDir := filepath.Join(root, "plans")
	localDir := filepath.Join(root, "local")
	ctx := resource.WithCWD(context.Background(), root)
	ctx = planfs.WithDir(ctx, plansDir)
	ctx = localfs.WithDir(ctx, localDir)
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got, want := ResolveHref(ctx, "note.md#L2-L3"), "file://"+filepath.ToSlash(filepath.Join(root, "note.md")); got != want {
		t.Errorf("ResolveHref(note.md#L2-L3) = %q, want %q", got, want)
	}
	if got, want := ResolveHref(ctx, "plan://demo"), "file://"+filepath.ToSlash(filepath.Join(plansDir, "demo-plan.md")); got != want {
		t.Errorf("ResolveHref(plan://demo) = %q, want %q", got, want)
	}
	if got, want := ResolveHref(ctx, "plan://demo?meta"), "file://"+filepath.ToSlash(filepath.Join(plansDir, "demo-plan.md")); got != want {
		t.Errorf("ResolveHref(plan://demo?meta) = %q, want %q", got, want)
	}
	if got, want := ResolveHref(ctx, "local://notes/todo.md"), "file://"+filepath.ToSlash(filepath.Join(localDir, "notes", "todo.md")); got != want {
		t.Errorf("ResolveHref(local://notes/todo.md) = %q, want %q", got, want)
	}
	// A host without a session cannot locate a local:// file.
	if got := ResolveHref(resource.WithCWD(context.Background(), root), "local://note.md"); got != "local://note.md" {
		t.Errorf("ResolveHref(local:// without dir) = %q, want unchanged", got)
	}
}

func TestResolveLinkTargetsRewritesTargetOnly(t *testing.T) {
	SetLinkResolver(func(string) string { return "file:///tmp/resolved" })
	t.Cleanup(func() { SetLinkResolver(nil) })

	in := "before " + hyperlink("relative.md", "visible") + " after"
	got := resolveLinkTargets(in)
	if !strings.Contains(got, "\x1b]8;;file:///tmp/resolved\x1b\\visible") {
		t.Errorf("resolveLinkTargets = %q, want the rewritten target", got)
	}
	if !strings.HasPrefix(got, "before ") || !strings.HasSuffix(got, " after") {
		t.Errorf("resolveLinkTargets changed surrounding text: %q", got)
	}
}

func TestRenderResolvesLinksAndInvalidatesCache(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "note.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := resource.WithCWD(context.Background(), cwd)
	SetLinkResolver(func(href string) string { return ResolveHref(ctx, href) })
	t.Cleanup(func() { SetLinkResolver(nil) })

	r := NewMDRenderer(80)
	const src = "See [note](note.md)."
	out, err := r.Render(src)
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}
	want := "file://" + filepath.ToSlash(filepath.Join(cwd, "note.md"))
	if !strings.Contains(out, ";"+want+"\a") {
		t.Errorf("Render = %q, want OSC 8 target %q", out, want)
	}

	// An internal scheme link resolves through its handler to the backing file.
	plansDir := filepath.Join(cwd, "plans")
	planCtx := planfs.WithDir(ctx, plansDir)
	SetLinkResolver(func(href string) string { return ResolveHref(planCtx, href) })
	out, err = r.Render("Plan: [demo](plan://demo)")
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}
	planWant := "file://" + filepath.ToSlash(filepath.Join(plansDir, "demo-plan.md"))
	if !strings.Contains(out, ";"+planWant+"\a") {
		t.Errorf("Render(plan://demo) = %q, want OSC 8 target %q", out, planWant)
	}

	// A resolver change must miss the cached render even for identical source.
	SetLinkResolver(func(string) string { return "file:///elsewhere" })
	out, err = r.Render(src)
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}
	if !strings.Contains(out, ";file:///elsewhere\a") {
		t.Errorf("Render after resolver change = %q, want the new target", out)
	}
}
