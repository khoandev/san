//go:build unix

package fs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func fakeRTK(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rtk")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestRewriteWithRTKUsesRTKOutput(t *testing.T) {
	fakeRTK(t, `if [ "$1" = rewrite ]; then printf 'rtk %s\n' "$3"; exit 3; fi; exit 1`)
	if got := rewriteWithRTK(context.Background(), "git status", t.TempDir()); got != "rtk git status" {
		t.Fatalf("rewriteWithRTK = %q, want %q", got, "rtk git status")
	}
}

func TestRewriteWithRTKKeepsCommandWhenNoRewrite(t *testing.T) {
	fakeRTK(t, `exit 1`)
	if got := rewriteWithRTK(context.Background(), "git status", t.TempDir()); got != "git status" {
		t.Fatalf("rewriteWithRTK = %q, want the original command", got)
	}
}

func TestRewriteWithRTKDoesNotDoublePrefix(t *testing.T) {
	fakeRTK(t, `if [ "$1" = rewrite ]; then printf 'rtk %s\n' "$3"; exit 3; fi; exit 1`)
	if got := rewriteWithRTK(context.Background(), "rtk git status", t.TempDir()); got != "rtk git status" {
		t.Fatalf("rewriteWithRTK = %q, want it unchanged", got)
	}
}

// Exit 2 may print a deny message; it is not a command rewrite.
func TestRewriteWithRTKIgnoresDenyMessage(t *testing.T) {
	fakeRTK(t, `if [ "$1" = rewrite ]; then printf 'blocked by rtk pipeline'; exit 2; fi; exit 1`)
	if got := rewriteWithRTK(context.Background(), "git status", t.TempDir()); got != "git status" {
		t.Fatalf("rewriteWithRTK = %q, want the original command", got)
	}
}
