// Plan mode: a read-only turn that ends with SubmitPlan, the approval kinds
// that leave it, and the approved plan re-emitted as a reminder so compaction
// cannot drop it.
package tui

import (
	"context"
	"os"
	"path/filepath"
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
		"Work the steps in order and verify each one before starting the next. Keep the task list current as steps complete. " +
		"Before reporting done, complete the plan's Final acceptance items and report their evidence; never claim done on a partial check." + plan
}

// planModeReminder is the working contract of plan mode. It rides a reminder
// rather than the system prompt so entering and leaving the mode costs no
// prompt-prefix rebuild.
func (m *model) planModeReminder() string {
	if m.env.OperationMode != setting.ModeReadOnly {
		return ""
	}
	reminder := planContract
	if m.planSnapshot().Body != "" {
		reminder += planReentryContract
	}
	return reminder
}

const planContract = "Plan mode is on: the read-only posture. Reads and read-only shell commands are allowed — Read, Grep, Glob, and inspection such as `ls`, `cat`, `rg`, `git status`, `git log`, `git diff`. Anything that can write is denied: never create, edit, delete, or rename a working-tree file, and never ask the user to leave plan mode.\n\n" +
	"## Ground every claim\n\n" +
	"- Discoverable facts — paths, symbols, signatures, behavior, config — come from Read, Grep, Glob, or read-only shell commands, read this session. Mark anything left unconfirmed as `unverified — confirm first`; never state a guess as settled.\n" +
	"- Preferences and tradeoffs — intent, UX, scope edges, simplicity versus performance — are not derivable from code. Ask for them early with AskUserQuestion: 2 to 4 mutually exclusive options, the recommended one first.\n\n" +
	"## Interview rules\n\n" +
	"- Every question must change the plan or settle a load-bearing choice. Batch one round into one AskUserQuestion call.\n" +
	"- Never ask what exploration can answer.\n" +
	"- Unanswered questions take the recommended default, recorded under Assumptions.\n\n" +
	"## What a plan must be\n\n" +
	"An execution spec, not a design doc. An engineer who never saw this conversation must execute it top to bottom without making a design decision. Depth follows the change: a one-file fix is a few bullets.\n\n" +
	"Required sections:\n\n" +
	"- `## Context` — the literal request and the end state it asks for, 2 to 4 sentences. Every requested outcome maps to a step; add nothing beyond the ask.\n" +
	"- `## Approach` — ordered steps grouped by behavior, never by file. Each step names the exact file and symbol, the new behavior, the existing code to reuse, and the exact signature or literal for anything new. A rename or signature change lists every callsite, or the exact `grep` that returns them. Every new path states its empty, missing, conflict, and error handling.\n" +
	"- `## Critical files` — at most five, each with the region and why it is non-obvious.\n" +
	"- `## Verification` — at least one check per new behavior: input, expected observable output, and the exact command that shows it.\n" +
	"- `## Final acceptance` — one line per requested outcome: the outcome in the user's words, then the exact check that proves it (command and expected observable output, or the manual step and what to look for). End with the whole-task gate: what must be true before you report completion. After implementation, report evidence per item; never claim done on a partial check.\n" +
	"- `## Assumptions` — user-overridable choices only, each with its default.\n\n" +
	"Omit decision-free filler: non-goals, alternatives considered, risks, future work, cleanup tails.\n\n" +
	"## Ending the turn\n\n" +
	"- A turn ends two ways only: AskUserQuestion, or SubmitPlan.\n" +
	"- Never request approval in prose. Only SubmitPlan asks the user to approve.\n" +
	"- Keep asking until the plan is decision-complete, then submit it.\n" +
	"- The review offers four answers: Approve and implement (this conversation, with the research), Approve and start a fresh session (a new session from the plan alone), Approve and compact context (summarize this conversation first, then build), Keep planning (revise).\n" +
	"- On approval, implement from the submitted plan. On rejection, revise and submit again. Never start editing while plan mode is on."

// planReentryContract keeps a new request primary when a plan from an earlier
// request is still on record.
const planReentryContract = "\n\n## Re-entry\n\n" +
	"An earlier plan for this session is on record. The new request is primary; the old plan is reference only, never a task to reconcile first.\n\n" +
	"- Continuing the same task: update that plan, deleting outdated sections.\n" +
	"- A different task: keep the plan as reference, plan the new request, and fold any needed correction into the new plan.\n" +
	"- Unfinished or broken old work: fix it inside the new plan; never replace the new request with the old fix."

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

// planExecutionPrompt opens execution after an approval that cleared or
// compacted the planning conversation. The plan itself rides the reminder.
func planExecutionPrompt() string {
	return "Implement the approved plan. It is the whole specification for this work: work the steps in order, " +
		"verify each step before starting the next, then complete the Final acceptance items and report their evidence."
}

// planCompactionFocus is the summary focus used when the user approves with
// "compact context": the executor needs the reasoning, not the tool noise.
const planCompactionFocus = "Prepare to execute the approved plan. Distill the plan-mode discussion. " +
	"Preserve the plan rationale, explicitly rejected alternatives, key decisions, driving constraints, discovered files and symbols the executor needs, and the user preferences expressed during planning. " +
	"Drop tool-call noise, superseded plan drafts, and anything already stated in the plan. The plan itself is authoritative."

// planCommand runs /plan: a bare /plan toggles read-only planning, "/plan off"
// or "/plan exit" leaves it explicitly, "/plan save [path]" writes the recorded
// plan to a durable markdown file, and any other argument enters the mode and
// starts planning that task. Entering before submitting puts the gate in place
// for the very first research step.
func (m *model) planCommand(args string) (string, tea.Cmd) {
	task := strings.TrimSpace(args)
	lower := strings.ToLower(task)
	if lower == "save" || strings.HasPrefix(lower, "save ") {
		return m.savePlan(strings.TrimSpace(task[len("save"):]))
	}
	switch lower {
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

// planSaveStemMaxLength bounds the derived filename, so a long title cannot
// produce an unwieldy path.
const planSaveStemMaxLength = 32

// savePlan writes the recorded plan to a durable markdown file, defaulting to
// notes/active/<slug>.md. It is a host-side action of an explicit user command,
// like /clear, so it does not pass through the permission gate.
func (m *model) savePlan(target string) (string, tea.Cmd) {
	p := m.planSnapshot()
	if strings.TrimSpace(p.Body) == "" {
		return "Nothing to save yet: submit a plan first.", nil
	}
	path := target
	if path == "" {
		path = filepath.Join("notes", "active", planSaveStem(p.Title)+".md")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.env.CWD, path)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "Plan not saved: " + err.Error(), nil
		}
	}
	title := p.Title
	if title == "" {
		title = "Plan"
	}
	if err := os.WriteFile(path, []byte("# "+title+"\n\n"+p.Body+"\n"), 0o644); err != nil {
		return "Plan not saved: " + err.Error(), nil
	}
	return "Plan saved to " + path + ".", nil
}

// planSaveStem derives a kebab-case filename stem from a plan title.
func planSaveStem(title string) string {
	var b strings.Builder
	dashed := false
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dashed = false
		case b.Len() > 0 && !dashed:
			b.WriteByte('-')
			dashed = true
		}
	}
	stem := strings.Trim(b.String(), "-")
	if stem == "" {
		return "plan"
	}
	if len(stem) > planSaveStemMaxLength {
		stem = strings.Trim(stem[:planSaveStemMaxLength], "-")
	}
	return stem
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

// handlePlanResponse records the verdict and leaves plan mode on approval. The
// session work an approval asks for belongs to applyPlanApproval, which runs
// after the waiting tool call has its answer.
func (m *model) handlePlanResponse(req *tool.QuestionRequest, resp *tool.QuestionResponse) plantool.Verdict {
	if req.Kind != tool.QuestionKindPlan || resp == nil {
		return plantool.VerdictRevise
	}
	verdict := plantool.VerdictRevise
	if !resp.Cancelled && len(resp.Answers[0]) > 0 {
		verdict = plantool.VerdictFor(resp.Answers[0][0])
	}
	m.recordPlan(session.PlanState{Title: planTitle(req), Body: req.Detail, Approved: verdict.Approved()})
	if verdict.Approved() {
		m.exitPlanMode()
	}
	return verdict
}

// planExecStage tracks the compact-then-implement handoff. Planning is over and
// the turn is being cancelled; execution starts on the far side of compaction.
type planExecStage int

const (
	planExecCompacting planExecStage = iota
	planExecExecuting
)

// planExecution is an approval waiting on the host to reach the execution turn.
type planExecution struct {
	request *tool.QuestionRequest
	stage   planExecStage
}

// applyPlanApproval carries out what the approval asked for. The answer has
// already reached the waiting tool call, so the planning turn can end.
func (m *model) applyPlanApproval(req *tool.QuestionRequest, verdict plantool.Verdict) tea.Cmd {
	switch verdict {
	case plantool.VerdictFresh:
		return m.restartFromPlan(req)
	case plantool.VerdictCompact:
		m.planExec = &planExecution{request: req, stage: planExecCompacting}
		cancelCmd := m.handleStreamCancel()
		if m.pendingMessages.Cancelling() != nil {
			// The finalized turn resumes the handoff in advancePlanExecution.
			return cancelCmd
		}
		return tea.Batch(cancelCmd, m.advancePlanExecution())
	default:
		return nil
	}
}

// restartFromPlan starts a brand-new session from the approved plan alone. It
// reuses /clear for the same reset the command performs, then records the plan
// in the new session and opens the execution turn.
func (m *model) restartFromPlan(req *tool.QuestionRequest) tea.Cmd {
	m.exitPlanMode()
	notice, clearCmd, _ := m.executeCommand(context.Background(), "/clear")
	if notice != "" {
		// /clear reports refusals as text; a silent success returns "".
		m.conv.AddNotice(notice)
		return clearCmd
	}
	// Re-record the plan after the session switch: /clear reset the plan state
	// along with the old conversation.
	m.recordPlan(session.PlanState{Title: planTitle(req), Body: req.Detail, Approved: true})
	m.showPlanRequest(req)
	msg, _ := m.conv.Append(core.ChatMessage{Role: core.ChatUser, Content: planExecutionPrompt()}).ToMessage()
	return tea.Batch(clearCmd, m.SubmitToAgent(msg))
}

// advancePlanExecution moves an approval handoff forward one stage: start the
// compaction, then open the execution turn once it lands.
func (m *model) advancePlanExecution() tea.Cmd {
	p := m.planExec
	if p == nil {
		return nil
	}
	if p.stage == planExecCompacting {
		if len(m.BuildCompactRequest("", "manual").Messages) < core.MinMessagesToCompact {
			m.conv.AddNotice("Conversation too short to compact; implementing from the plan.")
		} else {
			p.stage = planExecExecuting
			if notice, cmd, _ := m.executeCommand(context.Background(), "/compact "+planCompactionFocus); cmd != nil {
				return cmd
			} else if notice != "" {
				m.conv.AddNotice(notice)
			}
		}
	}
	m.planExec = nil
	msg, _ := m.conv.Append(core.ChatMessage{Role: core.ChatUser, Content: planExecutionPrompt()}).ToMessage()
	return m.SubmitToAgent(msg)
}
