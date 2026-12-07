package tui

import (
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

func TestHandlePlanResponseKeepsThePlanAndRecordsApproval(t *testing.T) {
	tests := []struct {
		name     string
		response *tool.QuestionResponse
		approved bool
	}{
		{"approve", &tool.QuestionResponse{Answers: map[int][]string{0: {plantool.ApproveLabel}}}, true},
		{"revise", &tool.QuestionResponse{Answers: map[int][]string{0: {"shrink step 2"}}}, false},
		{"cancelled", &tool.QuestionResponse{Cancelled: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			m := &model{}
			m.env.CWD = t.TempDir()
			m.env.SessionPermissions = setting.NewSessionPermissions()
			m.features.Setting = setting.New(setting.NewData())
			m.features.Hook = hook.NewEngine(setting.NewData(), "", m.env.CWD, "")
			req := &tool.QuestionRequest{
				Kind:   tool.QuestionKindPlan,
				Detail: "- a step",
				Questions: []tool.Question{{
					Header: "Ship it",
				}},
			}
			m.handlePlanResponse(req, tt.response)
			if got := m.planSnapshot(); got.Approved != tt.approved || got.Body != "- a step" || got.Title != "Ship it" {
				t.Fatalf("plan = %+v, want approved=%v with the submitted body", got, tt.approved)
			}
		})
	}
}

func TestHandlePlanResponseIgnoresPlainQuestions(t *testing.T) {
	m := &model{}
	m.handlePlanResponse(&tool.QuestionRequest{}, &tool.QuestionResponse{})
	if got := m.planSnapshot(); got != (session.PlanState{}) {
		t.Fatalf("plain question recorded plan %+v", got)
	}
}

func TestPlanCommandEntersAndLeavesPlanMode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := &model{conv: chat.NewModel(100)}
	m.env.CWD = t.TempDir()
	m.env.SessionPermissions = setting.NewSessionPermissions()
	m.features.Setting = setting.New(setting.NewData())
	m.features.Hook = hook.NewEngine(setting.NewData(), "", m.env.CWD, "")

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
	t.Setenv("HOME", t.TempDir())
	m := &model{conv: chat.NewModel(100)}
	m.env.CWD = t.TempDir()
	m.env.SessionPermissions = setting.NewSessionPermissions()
	m.features.Setting = setting.New(setting.NewData())
	m.features.Hook = hook.NewEngine(setting.NewData(), "", m.env.CWD, "")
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
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plan-mode reminder missing %q:\n%s", want, got)
		}
	}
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
