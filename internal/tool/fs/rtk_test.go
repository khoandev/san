package fs

import (
	"context"
	"testing"
)

// With settings uninitialized, optimization is off and the command is untouched.
func TestRewriteShellCommandOffByDefault(t *testing.T) {
	const command = "git status"
	if got := rewriteShellCommand(context.Background(), command, t.TempDir()); got != command {
		t.Fatalf("rewriteShellCommand = %q, want unchanged %q", got, command)
	}
}
