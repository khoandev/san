package chat

import (
	"encoding/json"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/app/tui/widgets"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/toolresult"
)

type sendMessageInput struct {
	to, subject, body string
}

func parseSendMessage(tc core.ToolCall) sendMessageInput {
	if tc.Name != tool.ToolSendMessage {
		return sendMessageInput{}
	}
	var p struct{ To, Subject, Message string }
	if json.Unmarshal([]byte(tc.Input), &p) != nil {
		return sendMessageInput{}
	}
	return sendMessageInput{to: strings.TrimSpace(p.To), subject: strings.TrimSpace(p.Subject), body: p.Message}
}

func (m sendMessageInput) render(p ToolCallsParams, notes ...string) string {
	return renderAgentMessageLine(widgets.ReplaceIcons("●"), "To", m.to, m.subject, p.Width, p.AgentIdentities, p.AgentColors, notes...) + "\n"
}

func (m sendMessageInput) renderInput(width int) string {
	var input string
	if m.subject != "" {
		input = renderNestedToolBody("Subject: "+m.subject, width)
	}
	return input + renderNestedToolBody(m.body, width)
}

// Recognize successful SendMessage receipts, including saved results without details.
func sendMessageReceipt(result ToolResultData) (status string) {
	if result.IsError {
		return ""
	}
	if strings.HasPrefix(result.Content, toolresult.SendMessageQueuedPrefix) {
		return "Queued"
	}
	if strings.HasPrefix(result.Content, toolresult.SendMessageResumedPrefix) {
		return "Resumed"
	}
	return ""
}

func messagePreview(text string) string {
	return strings.Join(strings.Fields(ansi.Strip(text)), " ")
}
