package widgets

import (
	"testing"

	"github.com/genai-io/san/internal/infra/proc"
	"github.com/genai-io/san/internal/tool"
)

// A model's "bash" label reads as the interpreter San actually ran.
func TestToolDisplayNameResolvesWireShellAlias(t *testing.T) {
	want := tool.ToolBash
	if shell, err := proc.DefaultShell(); err == nil {
		want = shell.Kind.ToolName()
	}
	if got := ToolDisplayName("bash"); got != want {
		t.Fatalf("ToolDisplayName(bash) = %q, want %q", got, want)
	}
	if got := ToolDisplayName("mcp__server__bash"); got != "server · bash" {
		t.Fatalf("MCP name mangled: %q", got)
	}
}
