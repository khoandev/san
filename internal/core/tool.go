package core

import (
	"strings"

	sdkagent "github.com/genai-io/sdk-go/pkg/agent"
	"github.com/genai-io/sdk-go/pkg/ai"
)

// ReviewSkillToolName identifies the Auto Skill review trigger.
const ReviewSkillToolName = "ReviewSkill"

// IsMCPToolName reports whether name is an MCP tool, spelled mcp__<server>__<tool>.
// It lives here, not in the MCP package, so the permission gate can ask without
// importing the MCP client stack.
func IsMCPToolName(name string) bool {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return false
	}
	server, tool, ok := strings.Cut(rest, "__")
	return ok && server != "" && tool != ""
}

// Tool is one thing an agent can do, and it is the SDK's: what the model is
// told, and what answers a call.
//
// It carries no Name or Description of its own. Those are Schema().Name and
// Schema().Description — one fact with one home, where before a tool could
// answer one thing to a caller and declare another to the model.
type Tool = sdkagent.Tool

// ToolSchema is what the model is told a tool takes. It is ai.Schema: the
// same three things — a name, a description, and the JSON Schema itself —
// which is what the SDK sends and what it validates arguments against.
type ToolSchema = ai.Schema
