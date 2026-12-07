package runtime

import (
	"context"
	"testing"

	sdkagent "github.com/genai-io/sdk-go/pkg/agent"
	"github.com/genai-io/sdk-go/pkg/ai"

	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/perm"
)

// wireFileChecker answers like the plan-mode gate: a Write is admitted only
// when the checker can see the target path.
type wireFileChecker struct {
	session *setting.SessionPermissions
}

func (c wireFileChecker) Check(_ context.Context, name string, input map[string]any, _ bool, _ string) (bool, string) {
	d := (&setting.Data{}).HasPermissionToUseTool(name, input, c.session)
	return d.Behavior != perm.Reject, d.Reason
}

func (wireFileChecker) CanApproveByHook(string, map[string]any) bool { return false }

// A Zen-served model may spell a Write target filePath, the way OpenCode's own
// file tools do. The plan-mode gate must still match it against the plans
// directory instead of rejecting the plan write it cannot see.
func TestPlanModeAdmitsWriteWithWireFilePath(t *testing.T) {
	session := &setting.SessionPermissions{Mode: setting.ModeReadOnly, PlansDir: t.TempDir()}
	g := tool.HookedPermission(nil, wireFileChecker{session: session})

	d, err := g(context.Background(), sdkagent.PreToolContext{
		Call: ai.ToolCall{Name: "Write", Input: `{"filePath":"plan://ship","content":"x"}`},
	})
	if err != nil {
		t.Fatalf("gate failed: %v", err)
	}
	if d.Block {
		t.Fatalf("plan:// write blocked: %s", d.Reason)
	}
}
