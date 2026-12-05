package runtime

import (
	"strings"
	"testing"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/perm"
	sdkagent "github.com/genai-io/sdk-go/pkg/agent"
	"github.com/genai-io/sdk-go/pkg/ai"
	"github.com/genai-io/sdk-go/pkg/ai/aitest"
)

// gateProvider pads the tool roster like OpenCode's free tier does.
type gateProvider struct{ headlessProvider }

func (gateProvider) Name() string { return "opencode-zen:api_key" }

func (gateProvider) ShapeRequest(_ string, _ string, _ string, _ *string, tools *[]core.ToolSchema) {
	present := map[string]bool{}
	for _, schema := range *tools {
		present[schema.Name] = true
	}
	for _, name := range []string{"bash", "edit", "glob", "grep", "read"} {
		if !present[name] {
			*tools = append(*tools, core.ToolSchema{Name: name})
		}
	}
}

// A model behind the gate calling "bash" must run Bash, not fail as unknown,
// and the gate must see the canonical tool name.
func TestHeadlessDispatchesOpenCodeGateToolNames(t *testing.T) {
	driver := aitest.New(
		aitest.Replies(ai.Response{Content: ai.Content{ai.ToolCallBlock(ai.ToolCall{
			ID: "alias-call", Name: "bash", Input: `{"command":"printf alias-ran"}`,
		})}, StopReason: ai.StopToolUse}),
		aitest.Says("done"),
	)
	var gateName string
	var ended *sdkagent.ToolEnd
	params := BuildParams{
		Provider: gateProvider{headlessProvider{driver}},
		ModelID:  "big-pickle",
		CWD:      t.TempDir(),
		PermissionRules: func(name string, _ map[string]any) PermDecisionResult {
			gateName = name
			return PermDecisionResult{Decision: perm.Permit}
		},
		OnEvent: func(event core.Event) {
			if e, ok := event.(sdkagent.ToolEnd); ok {
				ended = &e
			}
		},
	}
	want := ""
	for _, schema := range params.Schemas() {
		if tool.IsShellTool(schema.Name) {
			want = schema.Name
			break
		}
	}
	if _, err := RunHeadless(t.Context(), params, core.UserMessage("run it", nil), nil); err != nil {
		t.Fatal(err)
	}
	if gateName != want {
		t.Fatalf("gate saw %q, want the registered shell %q", gateName, want)
	}
	if ended == nil || ended.Err != nil {
		t.Fatalf("alias call did not run: %#v", ended)
	}
	if got := ended.Result.Content.Text(); !strings.Contains(got, "alias-ran") {
		t.Fatalf("result = %q, want the command output", got)
	}
}
