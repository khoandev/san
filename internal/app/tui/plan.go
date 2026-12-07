// Plan mode: a read-only turn that ends with SubmitPlan, plus the approved
// plan re-emitted as a reminder so compaction cannot drop it.
package tui

import (
	"context"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"go.uber.org/zap"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/infra/log"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/tool"
	plantool "github.com/genai-io/san/internal/tool/plan"
)

// planSnapshot reads the recorded plan. A nil store means nothing was recorded,
// which is what a hand-built model in a test sees.
func (m *model) planSnapshot() session.PlanState {
	if m.plan == nil {
		return session.PlanState{}
	}
	if p := m.plan.Load(); p != nil {
		return *p
	}
	return session.PlanState{}
}

func (m *model) setPlan(p session.PlanState) {
	if m.plan == nil {
		m.plan = new(atomic.Pointer[session.PlanState])
	}
	m.plan.Store(&p)
}

// planReminder is the approved plan as the model sees it: once when approved,
// and again whenever compaction clears what came before.
func (m *model) planReminder() string {
	p := m.planSnapshot()
	if p.Body == "" {
		return ""
	}
	title := p.Title
	if title == "" {
		title = "Plan"
	}
	plan := "\n\n# " + title + "\n\n" + p.Body
	if m.env.OperationMode == setting.ModeReadOnly {
		// A draft survives compaction and resume so a revision never restarts
		// from nothing; an approved plan is reference, not an order.
		if p.Approved {
			return "An earlier plan from this session was approved and is on record below. It is reference only: plan the new request on its own terms, and fold any needed correction into the new plan." + plan
		}
		return "A draft plan from this session is on record below. Revise it, then submit it with SubmitPlan; do not treat it as settled." + plan
	}
	if !p.Approved {
		return ""
	}
	return "Approved plan: implement it now, in this conversation, with the research already here. The plan below is authoritative over earlier exploration; do not restate it.\n\n" +
		"Work the steps in order and verify each one before starting the next. Keep the task list current as steps complete." + plan
}

// planModeReminder is the working contract of plan mode. It rides a reminder
// rather than the system prompt so entering and leaving the mode costs no
// prompt-prefix rebuild.
func (m *model) planModeReminder() string {
	if m.env.OperationMode != setting.ModeReadOnly {
		return ""
	}
	return "Plan mode is on: the read-only posture. Reads and read-only shell commands are allowed — Read, Grep, Glob, and inspection such as `ls`, `cat`, `rg`, `git status`, `git log`, `git diff`, `go env`, `go list`. Anything that can write is denied.\n\n" +
		"## Ground every claim\n\n" +
		"- Discoverable facts — paths, symbols, signatures, behavior, config — come from Read, Grep, Glob, or read-only shell commands. Every claim in the plan must be grounded in what you read this session; mark anything left unconfirmed as `unverified — confirm first`.\n" +
		"- Preferences and tradeoffs — intent, UX, scope edges, simplicity versus performance — are not derivable from code. Ask for them early with AskUserQuestion: 2 to 4 mutually exclusive options, the recommended one first.\n\n" +
		"## Interview rules\n\n" +
		"- Every question must change the plan or settle a load-bearing choice. Batch the round into one AskUserQuestion call.\n" +
		"- Never ask what exploration can answer. Ask only when the code leaves real alternatives.\n" +
		"- Unanswered questions take the recommended default, recorded under Assumptions.\n\n" +
		"## What a plan must be\n\n" +
		"An execution spec, not a design doc. An engineer who never saw this conversation must execute it top to bottom without making a design decision.\n\n" +
		"- **Context** — the literal request and the end state it asks for. Two to four sentences.\n" +
		"- **Approach** — ordered steps grouped by behavior, not by file. Each step names the exact file and symbol, the new behavior, the existing code to reuse, and the exact signature or literal for anything new.\n" +
		"- **Critical files** — at most five, each with the region and why it is non-obvious.\n" +
		"- **Verification** — one check per new behavior: input, expected observable output, and the command that shows it.\n" +
		"- **Assumptions** — user-overridable choices only, each with its default.\n\n" +
		"Omit decision-free filler: non-goals, alternatives considered, risks, future work. Depth follows the change: a one-file fix is a few bullets; a cross-cutting change states step order and dependencies.\n\n" +
		"## Ending the turn\n\n" +
		"- A turn ends two ways only: AskUserQuestion, or SubmitPlan.\n" +
		"- Never request approval in prose. Only SubmitPlan asks the user to approve.\n" +
		"- Keep asking until the plan is decision-complete, then submit it.\n" +
		"- On approval, implement in this same conversation, reusing the research here; if the mode is still plan, the gate keeps denying writes. On rejection, revise and submit again. Never start editing."
}

// planNudgeCmd admits one corrective turn when plan mode went idle without a
// question or a plan — the model answering in prose instead of working. It fires
// once per planning stretch and re-arms on the next AskUserQuestion or
// SubmitPlan, so a stubborn model cannot loop.
func (m *model) planNudgeCmd(turnUsedTool bool) tea.Cmd {
	if m.env.OperationMode != setting.ModeReadOnly || turnUsedTool || m.planNudged {
		return nil
	}
	m.planNudged = true
	msg, _ := m.conv.Append(core.ChatMessage{
		Role:    core.ChatUser,
		Content: planNudge,
	}).ToMessage()
	return m.submit(pendingMessage{Message: msg, Synthetic: true})
}

const planNudge = "Plan-mode turn ended without a required tool call. Choose exactly one next action now:\n\n" +
	"1. Call AskUserQuestion to settle a remaining preference or tradeoff, or\n" +
	"2. Call SubmitPlan with the complete, decision-complete plan.\n\n" +
	"Never answer in prose."

// planCommand runs /plan: a bare /plan toggles read-only planning, "/plan off"
// or "/plan exit" leaves it explicitly, and any other argument enters the mode
// and starts planning that task. Entering before submitting puts the gate in
// place for the very first research step.
func (m *model) planCommand(args string) (string, tea.Cmd) {
	task := strings.TrimSpace(args)
	switch strings.ToLower(task) {
	case "off", "exit":
		if m.env.OperationMode != setting.ModeReadOnly {
			return "Plan mode is already off.", nil
		}
		m.exitPlanMode()
		return "Plan mode off.", nil
	case "":
		if m.env.OperationMode == setting.ModeReadOnly {
			m.exitPlanMode()
			return "Plan mode off.", nil
		}
		m.enterPlanMode()
		return "Plan mode on: read-only research, then SubmitPlan for approval.", nil
	}
	if m.env.OperationMode != setting.ModeReadOnly {
		m.enterPlanMode()
	}
	msg, _ := m.conv.Append(core.ChatMessage{Role: core.ChatUser, Content: task}).ToMessage()
	return "", m.SubmitToAgent(msg)
}

// enterPlanMode switches to the read-only posture, remembering where to return.
func (m *model) enterPlanMode() {
	if m.env.OperationMode == setting.ModeReadOnly {
		return
	}
	m.planReturnMode = m.env.OperationMode
	m.planNudged = false
	m.env.OperationMode = setting.ModeReadOnly
	m.applyOperationMode()
	m.persistOperationMode()
}

// exitPlanMode returns to the mode the user planned from.
func (m *model) exitPlanMode() {
	mode := m.planReturnMode
	if mode == setting.ModeReadOnly {
		mode = setting.ModeNormal
	}
	m.env.OperationMode = mode
	m.planReturnMode = setting.ModeNormal
	m.applyOperationMode()
	m.persistOperationMode()
}

// recordPlan keeps the plan in session state and re-emits it as a reminder.
// Session state is what survives compaction and resume.
func (m *model) recordPlan(p session.PlanState) {
	m.setPlan(p)
	if m.features.Reminder != nil {
		m.features.Reminder.RequeueSystemReminders()
	}
	opened, err := m.openCurrentSession()
	if err != nil {
		return
	}
	payload := session.SessionUpdatePayload{State: &session.StatePatch{Plan: session.SetField(p)}}
	if err := opened.Append(context.Background(), session.Event{Payload: payload}); err != nil {
		log.Logger().Warn("session plan append failed", zap.Error(err))
	}
}

func planTitle(req *tool.QuestionRequest) string {
	if len(req.Questions) > 0 && req.Questions[0].Header != "" {
		return req.Questions[0].Header
	}
	return "Plan"
}

// showPlanRequest puts the submitted plan in the scrollback before the
// approval prompt, so a long plan stays readable and reviewable.
func (m *model) showPlanRequest(req *tool.QuestionRequest) {
	m.conv.AddNotice(chat.PlanNotice(planTitle(req), req.Detail))
}

// handlePlanResponse records the verdict and leaves plan mode on approval.
func (m *model) handlePlanResponse(req *tool.QuestionRequest, resp *tool.QuestionResponse) {
	if req.Kind != tool.QuestionKindPlan || resp == nil {
		return
	}
	approved := !resp.Cancelled && len(resp.Answers[0]) > 0 && resp.Answers[0][0] == plantool.ApproveLabel
	m.recordPlan(session.PlanState{Title: planTitle(req), Body: req.Detail, Approved: approved})
	if approved {
		m.exitPlanMode()
	}
}
