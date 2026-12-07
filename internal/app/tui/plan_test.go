package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/hook"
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
		"Approve and start a fresh session", "Approve and compact context",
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
