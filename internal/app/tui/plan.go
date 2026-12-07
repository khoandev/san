// Plan mode: a read-only turn that ends with a plan file and SubmitPlan, the
// approval kinds that leave it, the approved plan re-emitted as a reminder so
// compaction cannot drop it, and /plan-review to reopen the newest plan file.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"go.uber.org/zap"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/infra/confdir"
	"github.com/genai-io/san/internal/infra/log"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/tool"
	plantool "github.com/genai-io/san/internal/tool/plan"
)

// planReminderMax bounds the corrective turns planNudgeCmd may open per
// planning stretch.
const planReminderMax = 3

// planKeepContextDisablePercent is the context fill above which the
// approve-and-keep-context answer is withheld: the research it would reuse is
// about to be compacted away.
const planKeepContextDisablePercent = 95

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

// planEnabled reports whether plan mode is available in this session.
func (m *model) planEnabled() bool {
	return m.features.Setting == nil || m.features.Setting.PlanEnabled()
}

// plansDir is the session-local plan artifact directory, or "" when no session
// is open yet.
func (m *model) plansDir() string {
	if sp := m.env.SessionPermissions; sp != nil {
		if dir := sp.Snapshot().PlansDir; dir != "" {
			return dir
		}
	}
	if m.features.SessionStore != nil && m.features.Session != nil {
		return m.features.SessionStore.PlansDir(m.features.Session.ID())
	}
	return ""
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
	if p.Path != "" {
		plan += "\n\nDurable copy at " + p.Path + "; if the inline plan is compressed or lost, re-read that file."
	}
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
// prompt-prefix rebuild. The plans directory is interpolated so the model knows
// the one place it may write.
func (m *model) planModeReminder() string {
	if m.env.OperationMode != setting.ModeReadOnly || !m.planEnabled() {
		return ""
	}
	dir := m.plansDir()
	if dir == "" {
		dir = "the session plans directory"
	}
	reminder := fmt.Sprintf(planContract, dir)
	if m.planSnapshot().Body != "" {
		reminder += planReentryContract
	}
	return reminder
}

const planContract = "Plan mode is on: read-only research that ends with a plan file and SubmitPlan.\n\n" +
	"## Ground rules\n\n" +
	"- The working tree and the system are read-only: never create, edit, delete, or rename a working-tree file, and never run a state-changing command. Read, Grep, Glob, and inspection commands (`ls`, `cat`, `rg`, `git status`, `git log`, `git diff`) are allowed.\n" +
	"- The only writable location is the session plans directory `%s`. The canonical plan is `<plans dir>/<slug>-plan.md`, also readable and writable as `plan://<slug>`; `plan.md` is the default alias. Write it with Write or Edit. Never delete or rename a plan file.\n" +
	"- Submit with SubmitPlan and the slug; the slug must match the file name. Never ask for approval in prose or through AskUserQuestion.\n\n" +
	"## Ground every claim\n\n" +
	"- Discoverable facts — paths, symbols, signatures, behavior, config — come from Read, Grep, Glob, or read-only shell commands, read this session. Mark anything left unconfirmed as `unverified — confirm first`; never state a guess as settled.\n" +
	"- Preferences and tradeoffs — intent, UX, scope edges, simplicity versus performance — are not derivable from code. Ask for them early with AskUserQuestion: 2 to 4 mutually exclusive options, the recommended one first.\n\n" +
	"## Interview rules\n\n" +
	"- Every question must change the plan or settle a load-bearing choice. Batch one round into one AskUserQuestion call.\n" +
	"- Never ask what exploration can answer.\n" +
	"- Unanswered questions take the recommended default, recorded under Assumptions.\n\n" +
	"## What a plan must be\n\n" +
	"An execution spec, not a design doc. An engineer who never saw this conversation must execute it top to bottom without making a design decision. Decision-completeness beats brevity; depth follows the change, so a one-file fix is a few bullets. Record findings in the file as you learn them; never defer all writing to the end.\n\n" +
	"Required sections:\n\n" +
	"- `## Context` — the literal request and the end state it asks for, 2 to 4 sentences. Every requested outcome maps to a step; add nothing beyond the ask.\n" +
	"- `## Approach` — ordered steps grouped by behavior, never by file. Each step names the exact file and symbol, the new behavior, the existing code to reuse, and the exact signature or literal for anything new. A rename or signature change lists every callsite, or the exact `grep` that returns them. Every new path states its empty, missing, conflict, and error handling.\n" +
	"- `## Critical files` — at most five, each with the region and why it is non-obvious.\n" +
	"- `## Verification` — at least one check per new behavior: input, expected observable output, and the exact command that shows it.\n" +
	"- `## Final acceptance` — one line per requested outcome: the outcome in the user's words, then the exact check that proves it (command and expected observable output, or the manual step and what to look for). End with the whole-task gate: what must be true before you report completion. After implementation, report evidence per item; never claim done on a partial check.\n" +
	"- `## Assumptions` — user-overridable choices only, each with its default.\n\n" +
	"Omit decision-free filler: non-goals, alternatives considered, risks, future work, cleanup tails.\n\n" +
	"## Workflow\n\n" +
	"Use parallel work (understand, design, review, write) by default. Switch to iterative work (explore, interview, update, calibrate) when the request is large or unspecified.\n\n" +
	"## Ending the turn\n\n" +
	"- A turn ends two ways only: AskUserQuestion, or SubmitPlan.\n" +
	"- Never request approval in prose. Only SubmitPlan asks the user to approve.\n" +
	"- Keep asking until the plan is decision-complete, then submit it.\n" +
	"- The review offers five answers: Approve and execute (approve and start a fresh session from the plan alone), Approve and compact context (summarize this conversation first, then build), Approve and keep context (carry out the plan here, reusing the research), Other (refine the plan with free-text feedback), and Save plan (write the plan to disk; the review stays open).\n" +
	"- On approval, implement from the submitted plan. On rejection, revise and submit again. Never start editing while plan mode is on."

// planReentryContract keeps a new request primary when a plan from an earlier
// request is still on record.
const planReentryContract = "\n\n## Re-entry\n\n" +
	"An earlier plan for this session is on record. The new request is primary; the old plan is reference only, never a task to reconcile first.\n\n" +
	"- Continuing the same task: update that plan, deleting outdated sections.\n" +
	"- A different task: keep the plan as reference, plan the new request, and fold any needed correction into the new plan.\n" +
	"- Unfinished or broken old work: fix it inside the new plan; never replace the new request with the old fix."

// planNudgeCmd admits up to planReminderMax corrective turns when plan mode went
// idle without a question or a plan — the model answering in prose instead of
// working. It re-arms on the next AskUserQuestion or SubmitPlan, so a stubborn
// model cannot loop forever.
func (m *model) planNudgeCmd(turnUsedTool bool) tea.Cmd {
	if m.env.OperationMode != setting.ModeReadOnly || turnUsedTool || !m.planEnabled() ||
		m.planNudgeCount >= planReminderMax {
		return nil
	}
	m.planNudgeCount++
	msg, _ := m.conv.Append(core.ChatMessage{
		Role:    core.ChatUser,
		Content: planNudge,
	}).ToMessage()
	return m.submit(pendingMessage{Message: msg, Synthetic: true})
}

const planNudge = "Plan-mode turn ended without a required tool call. Choose exactly one next action now:\n\n" +
	"1. Call AskUserQuestion to settle a remaining preference or tradeoff, or\n" +
	"2. Call SubmitPlan with the slug of the complete, decision-complete plan file.\n\n" +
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
	if !m.planEnabled() {
		return "Plan mode is disabled in settings (planEnabled: false).", nil
	}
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
		return "Plan mode on: read-only research, write the plan file, then SubmitPlan for approval.", nil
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
	if err := os.WriteFile(path, []byte(planMarkdown(title, p.Body)), 0o644); err != nil {
		return "Plan not saved: " + err.Error(), nil
	}
	return "Plan saved to " + path + ".", nil
}

// planMarkdown renders a plan for a durable file. A submitted plan body already
// opens with its own level-1 heading, so the title is only prepended when it is
// missing; otherwise the saved file would repeat the heading.
func planMarkdown(title, body string) string {
	if strings.HasPrefix(strings.TrimSpace(body), "# ") {
		return body + "\n"
	}
	return "# " + title + "\n\n" + body + "\n"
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

// planAutosaveCandidates bounds how many numbered variants autosave may try
// before it falls back to a timestamped name.
const planAutosaveCandidates = 1000

// saveApprovedPlan copies a reviewed plan to its durable autosave path: the
// configured directory, else <cwd>/.san/plans. It returns the written path.
func (m *model) saveApprovedPlan(req *tool.QuestionRequest) (string, error) {
	body := strings.TrimSpace(m.planSnapshot().Body)
	title := m.planSnapshot().Title
	if req != nil {
		// The review request is the plan the user saw; the session snapshot may
		// be an older draft.
		body = strings.TrimSpace(req.Detail)
		title = planTitle(req)
	}
	if body == "" {
		return "", errors.New("nothing to save yet: submit a plan first")
	}
	if title == "" {
		title = "Plan"
	}
	dir := m.planAutosaveDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return writePlanAutosave(dir, title, planMarkdown(title, body))
}

// planAutosaveDir resolves the configured autosave directory: "~" expanded and
// a relative path resolved against the working directory.
func (m *model) planAutosaveDir() string {
	dir := ""
	if m.features.Setting != nil {
		dir = strings.TrimSpace(m.features.Setting.PlanAutosaveDir())
	}
	if dir == "" {
		return filepath.Join(m.env.CWD, confdir.Name, "plans")
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
		}
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(m.env.CWD, dir)
	}
	return dir
}

// writePlanAutosave claims a file without overwriting an earlier plan:
// <STEM>_PLAN.md, then <STEM>-<n>_PLAN.md, then a timestamped fallback.
func writePlanAutosave(dir, title, content string) (string, error) {
	stem := strings.ToUpper(planSaveStem(title))
	for i := 0; i < planAutosaveCandidates; i++ {
		name := stem + "_PLAN.md"
		if i > 0 {
			name = fmt.Sprintf("%s-%d_PLAN.md", stem, i)
		}
		path := filepath.Join(dir, name)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return "", err
		}
		_, writeErr := file.WriteString(content)
		closeErr := file.Close()
		if writeErr != nil {
			return path, writeErr
		}
		return path, closeErr
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%s_PLAN.md", time.Now().UnixNano(), stem))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// enterPlanMode switches to the read-only posture, remembering where to return.
// The read-only mode is not persisted as the next session's default: it is a
// planning posture, not a working one.
func (m *model) enterPlanMode() {
	if m.env.OperationMode == setting.ModeReadOnly || !m.planEnabled() {
		return
	}
	m.preparePlansDir()
	m.planReturnMode = m.env.OperationMode
	m.planNudgeCount = 0
	m.env.OperationMode = setting.ModeReadOnly
	m.applyOperationMode()
}

// preparePlansDir points the permission policy at the session's plans
// directory, the only location plan mode may write.
func (m *model) preparePlansDir() {
	if m.features.Session == nil {
		return
	}
	if dir, err := m.features.Session.PlansDir(context.Background()); err == nil && dir != "" {
		m.env.SessionPermissions.SetPlansDir(dir)
	}
}

// exitPlanMode returns to the mode the user planned from. It is a no-op when
// plan mode is already off: an approval leaves the mode before its execution
// handoff, so a second call must not overwrite the restored mode with the
// reset return mode.
func (m *model) exitPlanMode() {
	if m.env.OperationMode != setting.ModeReadOnly {
		return
	}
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
	m.adjustPlanOptions(req)
	m.conv.AddNotice(chat.PlanNotice(planTitle(req), req.Detail))
}

// adjustPlanOptions withholds approve-and-keep-context once the context is
// nearly full: the research it would reuse is about to be compacted away. It is
// idempotent, so a re-shown review keeps the same answers.
func (m *model) adjustPlanOptions(req *tool.QuestionRequest) {
	adjustPlanOptionsAt(req, m.planContextPercent())
}

// adjustPlanOptionsAt applies the context rule to a known fill, so a caller can
// test the threshold without a live agent.
func adjustPlanOptionsAt(req *tool.QuestionRequest, percent int) {
	if len(req.Questions) == 0 || percent <= planKeepContextDisablePercent {
		return
	}
	options := req.Questions[0].Options
	kept := make([]tool.QuestionOption, 0, len(options))
	for _, option := range options {
		if option.Label != plantool.ApproveLabel {
			kept = append(kept, option)
		}
	}
	if len(kept) == len(options) {
		return
	}
	req.Questions[0].Options = kept
	req.Questions[0].Question += fmt.Sprintf("\n\nContext is over %d%% full; approve-and-keep-context is unavailable.", planKeepContextDisablePercent)
}

// planContextPercent is the context-window fill, or 0 when the window or the
// live agent is unavailable.
func (m *model) planContextPercent() int {
	if m.features.LLM == nil || m.features.Agent == nil || m.features.MCP == nil {
		return 0
	}
	usage := m.contextUsage()
	if usage.ContextWindow <= 0 {
		return 0
	}
	used := usage.ContextTokens
	if used <= 0 {
		used = usage.SystemPrompt + usage.Tools + usage.MCPTools + usage.Skills + usage.MemoryFiles + usage.Messages
	}
	return used * 100 / usage.ContextWindow
}

// planReviewHost is a plan review opened by /plan-review. It has no waiting
// tool call, so its answers are resolved by the model itself.
type planReviewHost struct {
	request *tool.QuestionRequest
}

// planReviewCommand reopens the newest plan file for review while plan mode is
// on. The answer is handled by handlePlanReviewResponse.
func (m *model) planReviewCommand() (string, tea.Cmd) {
	if !m.planEnabled() {
		return "Plan mode is disabled in settings (planEnabled: false).", nil
	}
	if m.env.OperationMode != setting.ModeReadOnly {
		return "Plan mode is not active.", nil
	}
	dir := m.plansDir()
	if dir == "" {
		return "No plan to review yet — write <plans dir>/<slug>-plan.md first.", nil
	}
	files, err := planfs.List(dir)
	if err != nil {
		return "Cannot list plans: " + err.Error(), nil
	}
	if len(files) == 0 {
		return "No plan to review yet — write " + dir + "/<slug>-plan.md first.", nil
	}
	path := files[0]
	data, err := os.ReadFile(path)
	if err != nil {
		return "Cannot read " + path + ": " + err.Error(), nil
	}
	body := strings.TrimSpace(string(data))
	if body == "" {
		return "Plan file " + path + " is empty.", nil
	}
	req := &tool.QuestionRequest{
		ID:     tool.GenerateRequestID(),
		Kind:   tool.QuestionKindPlan,
		Detail: body,
		Path:   path,
		Questions: []tool.Question{{
			Header:   planFileTitle(path, body),
			Question: "How should this plan proceed?",
			Options:  plantool.ReviewOptions(),
		}},
	}
	m.adjustPlanOptions(req)
	m.planReview = &planReviewHost{request: req}
	prompt := &chat.UserPromptRequest{
		Question: &chat.QuestionRequestMsg{
			Request: req,
			Reply:   make(chan *tool.QuestionResponse, 1),
		},
	}
	return "", m.enqueueUserPrompt(prompt)
}

// planFileTitle names a plan file by its first level-1 heading, else its slug.
func planFileTitle(path, body string) string {
	for line := range strings.SplitSeq(body, "\n") {
		if heading, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
			if heading = strings.TrimSpace(heading); heading != "" {
				return heading
			}
		}
	}
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	name = strings.TrimSuffix(name, "-plan")
	if name == "" {
		return "Plan"
	}
	return name
}

// handlePlanReviewResponse resolves an answer to a host-owned review. It keeps
// the review open on Save, drives the execution handoff on approval, and turns
// refine feedback into the next planning turn.
func (m *model) handlePlanReviewResponse(host *planReviewHost, response *tool.QuestionResponse) tea.Cmd {
	if response == nil || response.Cancelled {
		m.planReview = nil
		m.finishUserPrompt()
		m.conv.AddNotice("Plan review dismissed; plan mode is still on.")
		return m.advanceUserPrompts()
	}
	answer := ""
	if len(response.Answers[0]) > 0 {
		answer = strings.Join(response.Answers[0], ", ")
	}
	verdict := plantool.VerdictFor(answer)
	if verdict == plantool.VerdictSave {
		if path, err := m.saveApprovedPlan(host.request); err != nil {
			m.conv.AddNotice("Plan not saved: " + err.Error())
		} else {
			m.conv.AddNotice("Plan saved to " + path + "; the review is still open.")
		}
		m.conv.Modal.Question.ShowFrom(host.request, m.env.Width, "")
		return nil
	}
	m.planReview = nil
	m.handlePlanResponse(host.request, response)
	m.finishUserPrompt()
	advance := m.advanceUserPrompts()
	switch verdict {
	case plantool.VerdictFresh, plantool.VerdictCompact:
		return tea.Batch(m.applyPlanApproval(host.request, verdict), advance)
	case plantool.VerdictImplement:
		msg, _ := m.conv.Append(core.ChatMessage{Role: core.ChatUser, Content: planExecutionPrompt()}).ToMessage()
		return tea.Batch(m.SubmitToAgent(msg), advance)
	default:
		feedback := strings.TrimSpace(answer)
		if feedback == plantool.ReviseLabel {
			feedback = ""
		}
		if feedback == "" {
			m.conv.AddNotice("Plan mode is still on: say what should change, then submit the plan again.")
			return advance
		}
		msg, _ := m.conv.Append(core.ChatMessage{Role: core.ChatUser, Content: feedback}).ToMessage()
		return tea.Batch(m.SubmitToAgent(msg), advance)
	}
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
	m.recordPlan(session.PlanState{Title: planTitle(req), Body: req.Detail, Path: req.Path, Approved: verdict.Approved()})
	if verdict.Approved() {
		if m.features.Setting != nil && m.features.Setting.PlanAutosave() {
			if path, err := m.saveApprovedPlan(req); err != nil {
				m.conv.AddNotice("Plan not autosaved: " + err.Error())
			} else {
				m.conv.AddNotice("Plan autosaved to " + path + ".")
			}
		}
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
	m.recordPlan(session.PlanState{Title: planTitle(req), Body: req.Detail, Path: req.Path, Approved: true})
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
