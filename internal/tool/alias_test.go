package tool

import (
	"context"
	"testing"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/sdk-go/pkg/agent"
	"github.com/genai-io/sdk-go/pkg/ai"
)

type stubTool struct {
	name string
	ran  bool
}

func (s *stubTool) Schema() core.ToolSchema {
	return core.ToolSchema{Name: s.name, Description: s.name}
}

func (s *stubTool) Run(context.Context, ai.ToolCall) (agent.Result, error) {
	s.ran = true
	return agent.Result{}, nil
}

// An alias dispatches to the canonical tool under the gate's spelling.
func TestWireAliasDispatchesToCanonicalTool(t *testing.T) {
	bash := &stubTool{name: ToolBash}
	tools := core.NewTools(bash)
	registered := AddWireAliases(tools)

	alias := tools.Get("bash")
	if alias == nil || alias.Schema().Name != "bash" {
		t.Fatalf("wire alias not registered: %#v", alias)
	}
	if registered["bash"] != ToolBash {
		t.Fatalf("bash alias targets %q, want %q", registered["bash"], ToolBash)
	}
	if _, err := alias.Run(context.Background(), ai.ToolCall{Name: "bash"}); err != nil || !bash.ran {
		t.Fatalf("alias run did not reach %s: err=%v ran=%v", ToolBash, err, bash.ran)
	}
	if tools.Get("glob") != nil {
		t.Fatal("registered an alias with no canonical tool")
	}
}

// The shell alias follows the slot the host actually registered.
func TestWireShellAliasFollowsRegisteredShell(t *testing.T) {
	fish := &stubTool{name: ToolFish}
	tools := core.NewTools(fish)
	if got := AddWireAliases(tools)["bash"]; got != ToolFish {
		t.Fatalf("bash alias targets %q, want %q", got, ToolFish)
	}
	if _, err := tools.Get("bash").Run(context.Background(), ai.ToolCall{Name: "bash"}); err != nil || !fish.ran {
		t.Fatalf("alias run did not reach %s: err=%v ran=%v", ToolFish, err, fish.ran)
	}
}

// A disabled canonical tool leaves no alias behind.
func TestWireAliasSkipsMissingCanonicalTool(t *testing.T) {
	tools := core.NewTools()
	if registered := AddWireAliases(tools); len(registered) != 0 {
		t.Fatalf("registered aliases without canonical tools: %v", registered)
	}
}

// The offered roster keeps the shaper's stubs, not the aliases' full schemas.
func TestWithoutWireAliasesDropsOnlyAliases(t *testing.T) {
	schemas := []core.ToolSchema{{Name: "bash"}, {Name: ToolBash}, {Name: "edit"}, {Name: ToolEdit}}
	got := WithoutWireAliases(schemas)
	if len(got) != 2 || got[0].Name != ToolBash || got[1].Name != ToolEdit {
		t.Fatalf("kept %v, want the canonical tools only", got)
	}
}
