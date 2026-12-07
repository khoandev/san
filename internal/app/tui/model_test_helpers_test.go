package tui

import (
	"testing"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/mcp"
	"github.com/genai-io/san/internal/runtime"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/task"
)

func newTestModel(t *testing.T) *model {
	m := fixedComposerModel(80, 40)
	m.features.Agent, m.features.Task = &runtime.Runtime{}, task.NewRunSet()
	m.features.MCP = mcp.NewServerSetForTest(nil)
	m.env.LLMProvider = &autopilotStubProvider{}
	m.env.SessionPermissions = setting.NewSessionPermissions()
	m.env.ApplyModePermissions(t.TempDir())
	for range 3 {
		m.conv.Messages = append(m.conv.Messages,
			core.ChatMessage{Role: core.ChatUser, Content: "Fix it."},
			core.ChatMessage{Role: core.ChatAssistant, Content: "Done."})
	}
	return m
}
