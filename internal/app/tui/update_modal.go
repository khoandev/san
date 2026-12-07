// Operation-mode cycling (Shift+Tab) and the question-modal protocol used
// by AskUserQuestion-style prompts surfaced from tools.
package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"go.uber.org/zap"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/app/tui/input"
	"github.com/genai-io/san/internal/infra/log"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/tool"
	plantool "github.com/genai-io/san/internal/tool/plan"
)

func (m *model) cycleOperationMode() tea.Cmd {
	allowBypass := m.features.Setting.AllowBypass()
	previous := m.env.OperationMode
	next := previous.NextWithBypass(allowBypass)
	if next == setting.ModeReadOnly && !m.planEnabled() {
		// Read-only is plan mode; with the feature off it is not a stop in the
		// cycle. NextWithBypass never returns read-only twice in a row.
		next = next.NextWithBypass(allowBypass)
	}
	m.env.OperationMode = next
	if m.env.OperationMode == setting.ModeReadOnly {
		m.planReturnMode = previous
		m.preparePlansDir()
	}
	m.modeHintUntil = time.Now().Add(modeHintFor)
	m.applyOperationMode()
	// Read-only is a planning posture, not the mode a new session should start
	// in; keep the mode the user will return to.
	if m.env.OperationMode != setting.ModeReadOnly {
		m.persistOperationMode()
	}
	// Landing on AutoPilot surfaces the opening proposal (Suggest) — but debounce
	// it: the cycle wraps through AutoPilot, so a gesture that only passes through
	// it must not fire a wasted LLM call. Confirm the user actually rested here
	// (handleAutopilotModeSettled).
	if m.env.OperationMode == setting.ModeAutoPilot {
		return tea.Tick(autopilotSettleDelay, func(time.Time) tea.Msg { return autopilotModeSettledMsg{} })
	}
	return nil
}

// applyOperationMode re-applies the current mode's permission posture and hook
// mode — the shared tail of any mode change.
func (m *model) applyOperationMode() {
	m.env.ApplyModePermissions(m.env.CWD)
	m.features.Hook.SetPermissionMode(m.env.OperationModeName())
	// The plan-mode contract is a reminder, so it must be re-rendered here.
	if m.features.Reminder != nil {
		m.features.Reminder.RequeueSystemReminders()
	}
}

func (m *model) persistOperationMode() {
	if err := setting.UpdateLastOperationMode(m.env.OperationMode); err != nil {
		log.Logger().Warn("persist operation mode", zap.Error(err))
	}
}

// enterAutoPilotMode switches the operation posture to AutoPilot without cycling,
// so the /autopilot panel's Start button engages the copilot even from another
// mode (otherwise the kick's autopilotEngaged() gate would drop it).
func (m *model) enterAutoPilotMode() {
	m.env.OperationMode = setting.ModeAutoPilot
	m.applyOperationMode()
	m.persistOperationMode()
}

// autopilotSettleDelay is how long the mode must rest on AutoPilot before the
// kick/suggest fires — long enough to skip a pass-through cycle, short enough to
// feel immediate when the user deliberately stops here.
const autopilotSettleDelay = 250 * time.Millisecond

// autopilotModeSettledMsg fires autopilotSettleDelay after landing on AutoPilot.
type autopilotModeSettledMsg struct{}

// handleAutopilotModeSettled surfaces the Suggest steer's opening proposal once
// the mode has rested on AutoPilot. A mission waiting to start or resume shows
// its offer instead (see missionOfferVisible), so no proposal is fetched. It
// no-ops if the user has since cycled away, so a pass-through cycle costs
// nothing.
//
// A mid-turn landing skips it: the proposal is ghost text for an idle textarea
// (HandlePromptSuggestion drops it while streaming anyway), and OnTurnEnd
// re-arms the hint once the turn is over.
func (m *model) handleAutopilotModeSettled() tea.Cmd {
	if !m.autopilotEngaged() || m.conv.Stream.Active || m.missionOfferVisible() {
		return nil
	}
	return m.startPromptSuggestion()
}

func (m *model) updateMode(msg tea.Msg) (tea.Cmd, bool) {
	if msg, ok := msg.(chat.UserPromptRequestMsg); ok {
		return m.enqueueUserPrompt(msg.Request), true
	}
	return nil, false
}

func (m *model) handleQuestionResponse(msg chat.QuestionResponseMsg) tea.Cmd {
	req := m.userPrompts.active
	if !m.validUserPrompt(req) || req.Question == nil || req.Question.Request != msg.Request {
		return nil
	}
	response := msg.Response
	if msg.Cancelled {
		response = &tool.QuestionResponse{RequestID: msg.Request.ID, Cancelled: true}
	}
	if response == nil || response.RequestID != msg.Request.ID {
		return nil
	}
	// A host-owned review has no waiting tool call, so its answers are resolved
	// here instead of being forwarded.
	if host := m.planReview; host != nil && host.request == msg.Request {
		return m.handlePlanReviewResponse(host, response)
	}
	// Save writes the plan and leaves the review open: the waiting tool call
	// keeps its channel, and the same prompt comes back for a real decision.
	if msg.Request.Kind == tool.QuestionKindPlan && !response.Cancelled && len(response.Answers[0]) > 0 &&
		plantool.VerdictFor(response.Answers[0][0]) == plantool.VerdictSave {
		if path, err := m.saveApprovedPlan(msg.Request); err != nil {
			m.conv.AddNotice("Plan not saved: " + err.Error())
		} else {
			m.conv.AddNotice("Plan saved to " + path + "; the review is still open.")
		}
		m.conv.Modal.Question.ShowFrom(msg.Request, m.env.Width, req.Source.Label())
		return nil
	}
	verdict := m.handlePlanResponse(msg.Request, response)
	select {
	case req.Question.Reply <- response:
	default:
	}
	m.finishUserPrompt()
	return tea.Batch(m.applyPlanApproval(msg.Request, verdict), m.advanceUserPrompts())
}

func (m *model) handleSecretPromptResponse(msg input.SecretPromptResponseMsg) tea.Cmd {
	req := m.userPrompts.active
	if !m.validUserPrompt(req) || req.Secret == nil || req.ID != msg.RequestID {
		return nil
	}
	select {
	case req.Secret.Reply <- chat.SecretPromptResponse{Value: msg.Value, Cancelled: msg.Cancelled}:
	default:
	}
	m.finishUserPrompt()
	return m.advanceUserPrompts()
}
