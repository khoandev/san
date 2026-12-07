package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/hook"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/subagent"
	"github.com/genai-io/san/internal/todo"
	"github.com/genai-io/san/internal/tool"
	plantool "github.com/genai-io/san/internal/tool/plan"
)

func TestPlanReminderOnlyCarriesApprovedPlans(t *testing.T) {
	m := &model{}
	m.setPlan(session.PlanState{Title: "Draft", Body: "- a step"})
	if got := m.planReminder(); got != "" {
		t.Fatalf("unapproved plan emitted %q, want nothing", got)
	}
	m.setPlan(session.PlanState{Title: "Ship it", Body: "- a step", Approved: true})
	got := m.planReminder()
	if !strings.Contains(got, "Ship it") || !strings.Contains(got, "- a step") {
		t.Fatalf("approved plan reminder = %q, want title and body", got)
	}
	if !strings.Contains(got, "Final acceptance") {
		t.Fatalf("approved plan reminder = %q, want the acceptance gate", got)
	}
}

func TestPlanReminderKeepsTheDraftWhilePlanning(t *testing.T) {
	m := &model{}
	m.env.OperationMode = setting.ModeReadOnly
	m.setPlan(session.PlanState{Title: "Draft", Body: "- a step"})
	got := m.planReminder()
	if !strings.Contains(got, "draft plan") || !strings.Contains(got, "- a step") {
		t.Fatalf("draft reminder = %q, want the draft re-emitted for revision", got)
	}
}

func planTestModel(t *testing.T) *model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m := &model{}
	m.env.CWD = t.TempDir()
	m.env.SessionPermissions = setting.NewSessionPermissions()
	m.features.Setting = setting.New(setting.NewData())
	m.features.Hook = hook.NewEngine(setting.NewData(), "", m.env.CWD, "")
	return m
}

func TestHandlePlanResponseKeepsThePlanAndRecordsTheVerdict(t *testing.T) {
	tests := []struct {
		name     string
		response *tool.QuestionResponse
		approved bool
		verdict  plantool.Verdict
	}{
		{"implement", &tool.QuestionResponse{Answers: map[int][]string{0: {plantool.ApproveLabel}}}, true, plantool.VerdictImplement},
		{"fresh", &tool.QuestionResponse{Answers: map[int][]string{0: {plantool.ApproveFreshLabel}}}, true, plantool.VerdictFresh},
		{"compact", &tool.QuestionResponse{Answers: map[int][]string{0: {plantool.ApproveCompactLabel}}}, true, plantool.VerdictCompact},
		{"revise", &tool.QuestionResponse{Answers: map[int][]string{0: {"shrink step 2"}}}, false, plantool.VerdictRevise},
		{"cancelled", &tool.QuestionResponse{Cancelled: true}, false, plantool.VerdictRevise},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := planTestModel(t)
			m.env.OperationMode = setting.ModeReadOnly
			m.planReturnMode = setting.ModeNormal
			req := &tool.QuestionRequest{
				Kind:   tool.QuestionKindPlan,
				Detail: "- a step",
				Questions: []tool.Question{{
					Header: "Ship it",
				}},
			}
			if got := m.handlePlanResponse(req, tt.response); got != tt.verdict {
				t.Fatalf("verdict = %v, want %v", got, tt.verdict)
			}
			if got := m.planSnapshot(); got.Approved != tt.approved || got.Body != "- a step" || got.Title != "Ship it" {
				t.Fatalf("plan = %+v, want approved=%v with the submitted body", got, tt.approved)
			}
			if approvedMode := m.env.OperationMode != setting.ModeReadOnly; approvedMode != tt.approved {
				t.Fatalf("mode = %v after approval=%v, want plan mode left only on approval", m.env.OperationMode, tt.approved)
			}
		})
	}
}

func TestApprovedPlanAutosavesOnlyWhenEnabled(t *testing.T) {
	newModel := func(autosave bool) *model {
		m := planTestModel(t)
		data := setting.NewData()
		data.PlanAutosave = &autosave
		m.features.Setting = setting.New(data)
		m.env.OperationMode = setting.ModeReadOnly
		m.planReturnMode = setting.ModeNormal
		return m
	}
	approve := &tool.QuestionResponse{Answers: map[int][]string{0: {plantool.ApproveLabel}}}
	req := func() *tool.QuestionRequest {
		return &tool.QuestionRequest{
			Kind:      tool.QuestionKindPlan,
			Detail:    "# Ship it\n\nbody",
			Questions: []tool.Question{{Header: "Ship it"}},
		}
	}

	off := newModel(false)
	off.handlePlanResponse(req(), approve)
	if files, err := planfs.List(off.planAutosaveDir()); err != nil || len(files) != 0 {
		t.Fatalf("autosave off wrote %v, %v", files, err)
	}

	on := newModel(true)
	on.handlePlanResponse(req(), approve)
	files, err := planfs.List(on.planAutosaveDir())
	if err != nil || len(files) != 1 {
		t.Fatalf("autosave on wrote %v, %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || strings.Count(string(data), "# Ship it") != 1 {
		t.Fatalf("autosaved plan = %q, %v; want one title", data, err)
	}
}

func TestHandlePlanResponseIgnoresPlainQuestions(t *testing.T) {
	m := &model{}
	if got := m.handlePlanResponse(&tool.QuestionRequest{}, &tool.QuestionResponse{}); got != plantool.VerdictRevise {
		t.Fatalf("plain question verdict = %v, want revise", got)
	}
	if got := m.planSnapshot(); got != (session.PlanState{}) {
		t.Fatalf("plain question recorded plan %+v", got)
	}
}

func TestPlanCommandEntersAndLeavesPlanMode(t *testing.T) {
	m := planTestModel(t)
	m.conv = chat.NewModel(100)

	if notice, cmd := m.planCommand(""); cmd != nil || !strings.Contains(notice, "Plan mode on") {
		t.Fatalf("/plan notice = %q cmd = %v, want plan mode on", notice, cmd)
	}
	if m.env.OperationMode != setting.ModeReadOnly || m.planReturnMode != setting.ModeNormal {
		t.Fatalf("mode = %v return = %v, want plan from normal", m.env.OperationMode, m.planReturnMode)
	}
	if notice, cmd := m.planCommand(""); cmd != nil || !strings.Contains(notice, "Plan mode off") {
		t.Fatalf("second /plan notice = %q, want the toggle to leave plan mode", notice)
	}
	if m.env.OperationMode != setting.ModeNormal {
		t.Fatalf("second /plan mode = %v, want normal", m.env.OperationMode)
	}
	if notice, cmd := m.planCommand("off"); cmd != nil || !strings.Contains(notice, "already off") {
		t.Fatalf("/plan off notice = %q, want already-off hint", notice)
	}
	if notice, cmd := m.planCommand("off"); cmd != nil || m.env.OperationMode != setting.ModeNormal {
		t.Fatalf("/plan off notice = %q mode = %v, want normal", notice, m.env.OperationMode)
	}
}

func TestPlanCommandStartsPlanningTheTask(t *testing.T) {
	m := planTestModel(t)
	m.conv = chat.NewModel(100)
	// The no-provider path still renders a notice through the conversation.
	m.features.Subagent = subagent.NewRegistry()
	m.features.Tracker = todo.NewStore()

	notice, cmd := m.planCommand("  add plan mode  ")
	if notice != "" || cmd == nil {
		t.Fatalf("/plan task notice = %q cmd = %v, want a started turn", notice, cmd)
	}
	if m.env.OperationMode != setting.ModeReadOnly {
		t.Fatalf("mode = %v, want read-only", m.env.OperationMode)
	}
	found := false
	for _, msg := range m.conv.Messages {
		if msg.Role == core.ChatUser && msg.Content == "add plan mode" {
			found = true
		}
	}
	if !found {
		t.Fatalf("conversation = %+v, want the task as the user turn", m.conv.Messages)
	}
}

func TestPlanModeReminderStatesTheContract(t *testing.T) {
	m := &model{}
	if got := m.planModeReminder(); got != "" {
		t.Fatalf("reminder outside plan mode = %q, want nothing", got)
	}
	m.env.OperationMode = setting.ModeReadOnly
	got := m.planModeReminder()
	for _, want := range []string{
		"AskUserQuestion", "SubmitPlan", "Never request approval in prose",
		"without making a design decision", "unverified — confirm first",
		"## Approach", "## Verification", "## Final acceptance",
		"Approve and execute", "Approve and compact context", "Save plan",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plan-mode reminder missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "## Re-entry") {
		t.Fatalf("reminder for a fresh plan carries re-entry:\n%s", got)
	}
	m.setPlan(session.PlanState{Title: "Earlier", Body: "- a step"})
	if got := m.planModeReminder(); !strings.Contains(got, "## Re-entry") || !strings.Contains(got, "new request is primary") {
		t.Fatalf("re-entry reminder = %q, want the new-request rule", got)
	}
}

func TestPlanSaveWritesThePlan(t *testing.T) {
	m := &model{}
	m.env.CWD = t.TempDir()
	if notice, _ := m.planCommand("save"); !strings.Contains(notice, "Nothing to save") {
		t.Fatalf("empty save notice = %q, want nothing-to-save", notice)
	}
	m.setPlan(session.PlanState{Title: "Ship It Now", Body: "## Context\n\nbody"})
	if notice, cmd := m.planCommand("save"); cmd != nil || !strings.Contains(notice, "Plan saved") {
		t.Fatalf("save notice = %q cmd = %v, want a saved plan", notice, cmd)
	}
	path := filepath.Join(m.env.CWD, "notes", "active", "ship-it-now.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved plan: %v", err)
	}
	if !strings.Contains(string(data), "# Ship It Now") || !strings.Contains(string(data), "## Context") {
		t.Fatalf("saved plan = %q, want title and body", data)
	}
	if notice, _ := m.planCommand("save docs/plan.md"); !strings.Contains(notice, "docs/plan.md") {
		t.Fatalf("explicit save notice = %q, want the target path", notice)
	}
	if _, err := os.Stat(filepath.Join(m.env.CWD, "docs", "plan.md")); err != nil {
		t.Fatalf("explicit save: %v", err)
	}
}

func TestPlanSaveDoesNotDuplicateTheTitle(t *testing.T) {
	m := &model{}
	m.env.CWD = t.TempDir()
	m.setPlan(session.PlanState{Title: "Add hello.txt", Body: "# Add hello.txt\n\n## Context\n\nbody"})
	if notice, _ := m.planCommand("save"); !strings.Contains(notice, "Plan saved") {
		t.Fatalf("save notice = %q", notice)
	}
	saved, err := os.ReadFile(filepath.Join(m.env.CWD, "notes", "active", "add-hello-txt.md"))
	if err != nil {
		t.Fatalf("read saved plan: %v", err)
	}
	if got := strings.Count(string(saved), "# Add hello.txt"); got != 1 {
		t.Fatalf("saved plan repeats the title %d times:\n%s", got, saved)
	}
	if path, err := m.saveApprovedPlan(nil); err != nil {
		t.Fatalf("autosave: %v", err)
	} else if data, err := os.ReadFile(path); err != nil || strings.Count(string(data), "# Add hello.txt") != 1 {
		t.Fatalf("autosaved plan = %q, %v; want one title", data, err)
	}
}

func TestPlanSaveStem(t *testing.T) {
	tests := map[string]string{
		"Ship It Now":           "ship-it-now",
		"  Add plan mode  ":     "add-plan-mode",
		"":                      "plan",
		"!!!":                   "plan",
		strings.Repeat("a", 40): strings.Repeat("a", planSaveStemMaxLength),
	}
	for title, want := range tests {
		if got := planSaveStem(title); got != want {
			t.Errorf("planSaveStem(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestAdvancePlanExecutionSubmitsAfterCompact(t *testing.T) {
	m, _ := resumedModel(t, nil)
	m.setPlan(session.PlanState{Title: "Ship it", Body: "- a step", Approved: true})
	m.planExec = &planExecution{stage: planExecExecuting}
	if cmd := m.advancePlanExecution(); cmd == nil {
		t.Fatal("advance after compaction returned no command")
	}
	if m.planExec != nil {
		t.Fatal("plan handoff survived the execution turn")
	}
	if m.pendingMessages.Len() != 1 {
		t.Fatalf("pending messages = %d, want the execution prompt", m.pendingMessages.Len())
	}
	if !conversationHas(m, planExecutionPrompt()) {
		t.Fatalf("conversation = %+v, want the execution prompt", m.conv.Messages)
	}
}

func TestFinishPlanCompactionResumesTheHandoff(t *testing.T) {
	m, _ := resumedModel(t, nil)
	m.planExec = &planExecution{stage: planExecExecuting}
	if cmd := m.finishPlanCompaction("Compaction failed: boom; implementing from the plan."); cmd == nil {
		t.Fatal("failed compaction stranded the approved plan")
	}
	if m.planExec != nil {
		t.Fatal("plan handoff survived the fallback")
	}
	found := false
	for _, msg := range m.conv.Messages {
		if strings.Contains(msg.Content, "Compaction failed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("conversation = %+v, want the compaction-failure notice", m.conv.Messages)
	}
}

func TestRestartFromPlanStartsANewSession(t *testing.T) {
	m, _ := resumedModel(t, nil)
	before := m.sessionID()
	req := &tool.QuestionRequest{
		Kind:      tool.QuestionKindPlan,
		Detail:    "## Context\n\nbody",
		Questions: []tool.Question{{Header: "Ship it"}},
	}
	m.env.OperationMode = setting.ModeReadOnly
	m.planReturnMode = setting.ModeNormal
	m.restartFromPlan(req)

	if after := m.sessionID(); after == "" || after == before {
		t.Fatalf("session id = %q, want a new session after %q", after, before)
	}
	if got := m.planSnapshot(); !got.Approved || got.Body != req.Detail || got.Title != "Ship it" {
		t.Fatalf("new session plan = %+v, want the approved plan", got)
	}
	if m.env.OperationMode == setting.ModeReadOnly {
		t.Fatal("new session stayed in plan mode")
	}
	if m.pendingMessages.Len() != 1 {
		t.Fatalf("pending messages = %d, want the execution prompt", m.pendingMessages.Len())
	}
	if !conversationHas(m, planExecutionPrompt()) {
		t.Fatalf("conversation = %+v, want the execution prompt", m.conv.Messages)
	}
	if !conversationHas(m, "/plan Ship it") {
		t.Fatalf("conversation = %+v, want the plan notice in the new session", m.conv.Messages)
	}
}

func TestApproveAndExecuteKeepsTheReturnMode(t *testing.T) {
	m, _ := resumedModel(t, nil)
	// YOLO is the launch default in these settings; approving with fresh
	// execution must leave plan mode back in it, not in normal mode.
	m.env.OperationMode = setting.ModeReadOnly
	m.planReturnMode = setting.ModeBypassPermissions
	req := &tool.QuestionRequest{
		Kind:      tool.QuestionKindPlan,
		Detail:    "## Context\n\nbody",
		Questions: []tool.Question{{Header: "Ship it"}},
	}
	response := &tool.QuestionResponse{
		RequestID: req.ID,
		Answers:   map[int][]string{0: {plantool.ApproveFreshLabel}},
	}

	verdict := m.handlePlanResponse(req, response)
	if verdict != plantool.VerdictFresh {
		t.Fatalf("verdict = %v, want fresh execution", verdict)
	}
	m.applyPlanApproval(req, verdict)

	if got := m.env.OperationMode; got != setting.ModeBypassPermissions {
		t.Fatalf("mode after approve-and-execute = %v, want YOLO", got)
	}
}

func TestResumedPlanModeReturnsToTheLaunchMode(t *testing.T) {
	m := planTestModel(t)
	m.env.OperationMode = setting.ModeBypassPermissions
	m.applyResumedOperationMode(setting.ModeReadOnly.PersistenceName())

	if m.env.OperationMode != setting.ModeReadOnly {
		t.Fatalf("resumed mode = %v, want read-only", m.env.OperationMode)
	}
	if m.planReturnMode != setting.ModeBypassPermissions {
		t.Fatalf("return mode = %v, want the launch YOLO mode", m.planReturnMode)
	}

	req := &tool.QuestionRequest{
		Kind:      tool.QuestionKindPlan,
		Detail:    "## Context\n\nbody",
		Questions: []tool.Question{{Header: "Ship it"}},
	}
	response := &tool.QuestionResponse{Answers: map[int][]string{0: {plantool.ApproveLabel}}}
	m.handlePlanResponse(req, response)

	if got := m.env.OperationMode; got != setting.ModeBypassPermissions {
		t.Fatalf("mode after resuming and approving = %v, want YOLO", got)
	}
}

func TestAgentRuntimeResetKeepsPlanReturnMode(t *testing.T) {
	m, _ := resumedModel(t, nil)
	m.env.OperationMode = setting.ModeReadOnly
	m.planReturnMode = setting.ModeBypassPermissions

	if err := m.ResetAgentRuntime(); err != nil {
		t.Fatal(err)
	}
	if m.env.OperationMode != setting.ModeReadOnly || m.planReturnMode != setting.ModeBypassPermissions {
		t.Fatalf("mode = %v return = %v, want plan still returning to YOLO", m.env.OperationMode, m.planReturnMode)
	}
}

func TestAdjustPlanOptionsWithholdsKeepNearFullContext(t *testing.T) {
	hasKeep := func(req *tool.QuestionRequest) bool {
		for _, option := range req.Questions[0].Options {
			if option.Label == plantool.ApproveLabel {
				return true
			}
		}
		return false
	}

	atLimit := &tool.QuestionRequest{Questions: []tool.Question{{Question: "How should this plan proceed?", Options: plantool.ReviewOptions()}}}
	adjustPlanOptionsAt(atLimit, planKeepContextDisablePercent)
	if !hasKeep(atLimit) {
		t.Fatalf("keep option dropped at %d%%", planKeepContextDisablePercent)
	}

	over := &tool.QuestionRequest{Questions: []tool.Question{{Question: "How should this plan proceed?", Options: plantool.ReviewOptions()}}}
	adjustPlanOptionsAt(over, planKeepContextDisablePercent+1)
	if hasKeep(over) {
		t.Fatal("keep option survived above the threshold")
	}
	if len(over.Questions[0].Options) != 4 {
		t.Fatalf("options = %d, want the other four", len(over.Questions[0].Options))
	}
	if !strings.Contains(over.Questions[0].Question, "over 95% full") {
		t.Fatalf("question = %q, want the context notice", over.Questions[0].Question)
	}
	// Idempotent: a re-shown review keeps the same answers.
	adjustPlanOptionsAt(over, planKeepContextDisablePercent+1)
	if len(over.Questions[0].Options) != 4 || strings.Count(over.Questions[0].Question, "over 95% full") != 1 {
		t.Fatal("second adjustment duplicated the removal or the notice")
	}
}

func TestPlanSaveKeepsTheReviewOpen(t *testing.T) {
	m := userPromptModel()
	m.features.Setting = setting.New(setting.NewData())
	m.env.CWD = t.TempDir()
	m.env.OperationMode = setting.ModeReadOnly
	m.setPlan(session.PlanState{Title: "Ship it", Body: "## Context\n\nbody"})

	req := &tool.QuestionRequest{
		ID:        "plan",
		Kind:      tool.QuestionKindPlan,
		Detail:    "## Context\n\nbody",
		Questions: []tool.Question{{Header: "Ship it", Question: "How should this plan proceed?", Options: plantool.ReviewOptions()}},
	}
	request := &chat.UserPromptRequest{
		Context: context.Background(),
		Owner:   m.conv.AgentToUI,
		Question: &chat.QuestionRequestMsg{
			Request: req,
			Reply:   make(chan *tool.QuestionResponse, 1),
		},
	}
	m.enqueueUserPrompt(request)

	m.handleQuestionResponse(chat.QuestionResponseMsg{Request: req, Response: &tool.QuestionResponse{
		RequestID: req.ID,
		Answers:   map[int][]string{0: {plantool.SaveLabel}},
	}})

	select {
	case response := <-request.Question.Reply:
		t.Fatalf("Save answered the waiting tool call with %+v", response)
	default:
	}
	if m.userPrompts.active != request {
		t.Fatal("Save closed the active prompt")
	}
	if !m.conv.Modal.Question.IsActive() {
		t.Fatal("Save did not re-show the review")
	}
	files, err := planfs.List(m.planAutosaveDir())
	if err != nil || len(files) != 1 {
		t.Fatalf("autosave files = %v, %v; want the saved plan", files, err)
	}
}

func TestPlanReviewRefusals(t *testing.T) {
	m := userPromptModel()
	m.features.Setting = setting.New(setting.NewData())
	if notice, _ := m.planReviewCommand(); !strings.Contains(notice, "not active") {
		t.Fatalf("outside plan mode = %q", notice)
	}
	m.env.OperationMode = setting.ModeReadOnly
	if notice, _ := m.planReviewCommand(); !strings.Contains(notice, "No plan to review") {
		t.Fatalf("without a plans directory = %q", notice)
	}
	m.env.SessionPermissions.SetPlansDir(t.TempDir())
	if notice, _ := m.planReviewCommand(); !strings.Contains(notice, "No plan to review") {
		t.Fatalf("with an empty plans directory = %q", notice)
	}
}

func TestPlanReviewOpensTheNewestPlan(t *testing.T) {
	m := userPromptModel()
	m.features.Setting = setting.New(setting.NewData())
	m.env.OperationMode = setting.ModeReadOnly
	dir := t.TempDir()
	m.env.SessionPermissions.SetPlansDir(dir)

	base := time.Unix(1_700_000_000, 0)
	write := func(name string, mod time.Time) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("# "+name+"\n\n## Context\n\nbody"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("older-plan.md", base)
	newest := write("newer-plan.md", base.Add(time.Minute))

	notice, _ := m.planReviewCommand()
	if notice != "" {
		t.Fatalf("review notice = %q, want a shown review", notice)
	}
	if m.planReview == nil || m.planReview.request == nil || m.planReview.request.Path != newest {
		t.Fatalf("review = %+v, want %s", m.planReview, newest)
	}
}

func TestShiftTabIntoPlanModePreparesThePlansDirectory(t *testing.T) {
	m, _ := resumedModel(t, nil)
	m.features.Setting = setting.New(setting.NewData())
	m.env.OperationMode = setting.ModeAutoPilot
	m.cycleOperationMode()

	if m.env.OperationMode != setting.ModeReadOnly {
		t.Fatalf("mode = %v, want read-only", m.env.OperationMode)
	}
	if dir := m.env.SessionPermissions.Snapshot().PlansDir; dir == "" {
		t.Fatal("Shift+Tab into plan mode left no writable plans directory")
	}
	if m.planReturnMode != setting.ModeAutoPilot {
		t.Fatalf("return mode = %v, want autopilot", m.planReturnMode)
	}
}

func TestPlanNudgeCapAndReset(t *testing.T) {
	m := userPromptModel()
	m.features.Setting = setting.New(setting.NewData())
	m.env.OperationMode = setting.ModeReadOnly

	for i := 1; i <= planReminderMax; i++ {
		m.planNudgeCmd(false)
		if m.planNudgeCount != i {
			t.Fatalf("count after nudge %d = %d", i, m.planNudgeCount)
		}
	}
	m.planNudgeCmd(false)
	if m.planNudgeCount != planReminderMax {
		t.Fatal("nudge budget did not stop at the cap")
	}
	m.planNudgeCmd(true)
	if m.planNudgeCount != planReminderMax {
		t.Fatal("a turn that used a plan tool was nudged")
	}

	// A new user turn re-arms the budget.
	m.submit(pendingMessage{Message: core.UserMessage("next", nil), FromUser: true})
	if m.planNudgeCount != 0 {
		t.Fatalf("count = %d, want a reset on the new user turn", m.planNudgeCount)
	}
	m.planNudgeCmd(false)
	if m.planNudgeCount != 1 {
		t.Fatal("nudge budget was not re-armed")
	}
}

// conversationHas reports whether any rendered message carries want.
func conversationHas(m *model, want string) bool {
	for _, msg := range m.conv.Messages {
		if strings.Contains(msg.Content, want) {
			return true
		}
	}
	return false
}

func TestApprovedPlanIsReferenceWhilePlanning(t *testing.T) {
	m := &model{}
	m.setPlan(session.PlanState{Title: "Ship it", Body: "- a step", Approved: true})
	if got := m.planReminder(); !strings.Contains(got, "implement it now") {
		t.Fatalf("approved plan reminder = %q, want an implementation order", got)
	}
	m.env.OperationMode = setting.ModeReadOnly
	if got := m.planReminder(); strings.Contains(got, "implement it now") || !strings.Contains(got, "reference only") {
		t.Fatalf("plan reminder while planning = %q, want reference framing", got)
	}
}
