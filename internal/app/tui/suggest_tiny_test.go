package tui

import (
	"strings"
	"testing"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/sdk-go/pkg/ai"
)

func TestSuggestionMessagesSendOnlyTheLastUserTurn(t *testing.T) {
	chain := []core.Message{
		core.UserMessage("first question", nil),
		core.AssistantMessage("first answer", "", nil),
		core.UserMessage("second question", nil),
		core.AssistantMessage("second answer", "", nil),
	}
	messages, sidePrompt, ok := suggestionMessages(chain, "<system-reminder>predict</system-reminder>", "mission details")
	if !ok {
		t.Fatal("suggestionMessages rejected a conversation with a user turn")
	}
	if len(messages) != 3 {
		t.Fatalf("messages = %d, want the last user turn (2) plus the side prompt", len(messages))
	}
	if messages[0].Content.Text() != "second question" || messages[1].Content.Text() != "second answer" {
		t.Fatalf("tail = %q / %q, want the last user turn", messages[0].Content.Text(), messages[1].Content.Text())
	}
	if messages[2].Content.Text() != sidePrompt.Content.Text() {
		t.Fatal("side prompt is not the last message")
	}
	if !strings.Contains(sidePrompt.Content.Text(), "mission details") {
		t.Fatal("side prompt lost the mission details")
	}
	if sidePrompt.Role != ai.RoleUser {
		t.Fatalf("side prompt role = %v, want user", sidePrompt.Role)
	}
}

func TestSuggestionMessagesSkipToolResultsAndRejectEmptyConversation(t *testing.T) {
	if _, _, ok := suggestionMessages(nil, "prompt", ""); ok {
		t.Fatal("an empty conversation should not start a suggestion")
	}
	chain := []core.Message{
		core.UserMessage("question", nil),
		ai.ToolResultsMessage(ai.ToolResult{ToolCallID: "1", ToolName: "Read", Content: ai.TextContent("out")}),
	}
	messages, _, ok := suggestionMessages(chain, "prompt", "")
	if !ok || len(messages) != 3 || messages[0].Content.Text() != "question" {
		t.Fatalf("messages = %+v, want the last real user turn and the tool result", messages)
	}
}
