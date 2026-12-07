// Suggest: the next input, predicted after each turn and shown as ghost text
// (Tab accepts it). It runs on the tiny model with only the tail of the
// conversation, so it never touches the main request's cache prefix.
package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/aside"
	"github.com/genai-io/san/internal/autopilot"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/llm"
	"github.com/genai-io/san/internal/runtime/reminder"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/sdk-go/pkg/ai"
)

// onBlur records when the terminal lost focus, deferring the input hint.
func (m *model) onBlur() tea.Cmd {
	m.unfocusedSince = time.Now()
	return nil
}

// onFocus ends an absence: the input hint skipped meanwhile is fetched.
func (m *model) onFocus() tea.Cmd {
	m.unfocusedSince = time.Time{}
	return m.owedSuggestion()
}

// startPromptSuggestion fires the input hint. With Suggest off it never runs,
// in or out of AutoPilot mode.
// Under AutoPilot with a mission it proposes the next step toward it;
// otherwise it predicts the human's next input, once the conversation has
// something to go on.
func (m *model) startPromptSuggestion() tea.Cmd {
	if m.env.LLMProvider == nil || !m.env.AutoPilot.Steers.SuggestOn() {
		return nil
	}
	// Nobody reads ghost text in an unfocused terminal; it is fetched on return.
	if !m.unfocusedSince.IsZero() {
		m.suggestOwed = true
		return nil
	}
	mission := m.drivenMission()
	var steering string
	if mission != "" {
		steering = m.autopilotSteeringInstructions()
	} else if m.assistantReplies() < 2 {
		return nil
	}
	prompt, details := autopilot.SuggestionPrompt(steering, mission)
	target := m.tinyTarget()
	messages, sidePrompt, ok := suggestionMessages(m.features.Agent.Messages(), prompt, details)
	if !ok || target.Provider == nil {
		return nil
	}
	scope := m.features.Session.Completion(session.PurposeSuggest, sidePrompt)
	return m.userInput.PromptSuggestion.Start(func(ctx context.Context) (string, error) {
		opts := llm.CompletionOptions{Model: target.Model, Messages: messages, ThinkingEffort: target.Effort}
		resp, err := aside.Complete(ctx, target.Provider, opts, scope)
		if err != nil {
			closeAside(scope)
			return "", err
		}
		if finishErr := scope.Finish(context.WithoutCancel(ctx)); finishErr != nil {
			return "", finishErr
		}
		return resp.Content.Text(), nil
	})
}

// suggestionMessages takes the conversation tail from the last user turn and
// appends the one-off prompt. Only that prompt is recorded as the side request.
func suggestionMessages(chain []core.Message, prompt, details string) ([]core.Message, core.Message, bool) {
	start := -1
	for i := len(chain) - 1; i >= 0; i-- {
		if chain[i].Role == ai.RoleUser && !chain[i].Content.Has(ai.BlockToolResult) {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, core.Message{}, false
	}
	sidePrompt := core.UserMessage(prompt, nil)
	if details != "" {
		sidePrompt.Content = reminder.AppendBlocks(sidePrompt.Content, details)
	}
	messages := append(make([]core.Message, 0, len(chain)-start+1), chain[start:]...)
	messages = append(messages, sidePrompt)
	return messages, sidePrompt, true
}

// owedSuggestion fetches the hint skipped while the terminal was unfocused,
// unless a turn is at work: its end fetches one anyway.
func (m *model) owedSuggestion() tea.Cmd {
	owed := m.suggestOwed
	m.suggestOwed = false
	if !owed || m.conv.Stream.Active {
		return nil
	}
	return m.startPromptSuggestion()
}

// drivenMission is the live mission while AutoPilot drives, else "": what
// Suggest proposes the next step toward. Read fresh every call, so clearing
// the mission takes effect immediately.
func (m *model) drivenMission() string {
	if !m.autopilotEngaged() {
		return ""
	}
	return strings.TrimSpace(m.env.AutoPilot.ActiveMission())
}

// assistantReplies counts the assistant's messages in the conversation.
func (m *model) assistantReplies() int {
	n := 0
	for _, msg := range m.conv.Messages {
		if msg.Role == core.ChatAssistant {
			n++
		}
	}
	return n
}
