package plan

import (
	"context"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/tool"
)

const fullPlan = "# Steps\n\n## Context\n\nDo it.\n\n## Approach\n\n1. Edit `a.go`.\n\n## Verification\n\n`go test ./...`\n\n## Final acceptance\n\n- The feature works: `go test ./...` passes."

func params() map[string]any {
	return map[string]any{"title": "Ship plan mode", "plan": fullPlan}
}

func prepare(t *testing.T, p map[string]any) *tool.QuestionRequest {
	t.Helper()
	req, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), p, "/tmp")
	if err != nil {
		t.Fatalf("PrepareInteraction: %v", err)
	}
	question, ok := req.(*tool.QuestionRequest)
	if !ok {
		t.Fatalf("request type = %T, want *tool.QuestionRequest", req)
	}
	return question
}

func TestPrepareInteractionCarriesThePlan(t *testing.T) {
	question := prepare(t, params())
	if question.Kind != tool.QuestionKindPlan {
		t.Errorf("Kind = %q, want %q", question.Kind, tool.QuestionKindPlan)
	}
	if !strings.Contains(question.Detail, "## Final acceptance") {
		t.Errorf("Detail = %q, want the full plan body", question.Detail)
	}
	if len(question.Questions) != 1 || question.Questions[0].Header != "Ship plan mode" {
		t.Errorf("questions = %+v, want the titled review", question.Questions)
	}
	labels := make([]string, 0, 4)
	for _, opt := range question.Questions[0].Options {
		labels = append(labels, opt.Label)
	}
	want := []string{ApproveLabel, ApproveFreshLabel, ApproveCompactLabel, ReviseLabel}
	if strings.Join(labels, "|") != strings.Join(want, "|") {
		t.Errorf("options = %v, want %v", labels, want)
	}
}

func TestPrepareInteractionDerivesAMissingTitleFromTheHeading(t *testing.T) {
	question := prepare(t, map[string]any{"plan": fullPlan})
	if got := question.Questions[0].Header; got != "Steps" {
		t.Errorf("header = %q, want the plan heading", got)
	}
}

func TestPrepareInteractionRejectsEmptyPlan(t *testing.T) {
	if _, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), map[string]any{"plan": "  "}, "/tmp"); err == nil {
		t.Fatal("empty plan accepted")
	}
}

func TestPrepareInteractionRequiresTheAcceptanceSections(t *testing.T) {
	for _, missing := range []string{"## Verification", "## Final acceptance"} {
		plan := strings.Replace(fullPlan, missing, "## Something else", 1)
		_, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), map[string]any{"plan": plan}, "/tmp")
		if err == nil {
			t.Fatalf("plan without %q accepted", missing)
		}
		name := strings.TrimPrefix(missing, "## ")
		if !strings.Contains(err.Error(), "`"+missing+"`") {
			t.Errorf("error = %q, want it to name %q", err, name)
		}
	}
}

func TestVerdictFor(t *testing.T) {
	tests := map[string]Verdict{
		ApproveLabel:         VerdictImplement,
		ApproveFreshLabel:    VerdictFresh,
		ApproveCompactLabel:  VerdictCompact,
		ReviseLabel:          VerdictRevise,
		"use a smaller diff": VerdictRevise,
	}
	for answer, want := range tests {
		if got := VerdictFor(answer); got != want {
			t.Errorf("VerdictFor(%q) = %v, want %v", answer, got, want)
		}
	}
	if VerdictRevise.Approved() {
		t.Error("revise approved")
	}
	for _, verdict := range []Verdict{VerdictImplement, VerdictFresh, VerdictCompact} {
		if !verdict.Approved() {
			t.Errorf("%v not approved", verdict)
		}
	}
}

func TestExecuteWithResponse(t *testing.T) {
	submitter := NewSubmitPlanTool()
	tests := []struct {
		name     string
		response *tool.QuestionResponse
		want     []string
		notWant  string
	}{
		{name: "approve", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveLabel}}}, want: []string{"user approved", "Final acceptance", "1. Edit"}},
		{name: "fresh", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveFreshLabel}}}, want: []string{"user approved", "fresh session", "Do not start implementing", "1. Edit"}},
		{name: "compact", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveCompactLabel}}}, want: []string{"user approved", "compact context", "Do not start implementing"}},
		{name: "revise", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ReviseLabel}}}, want: []string{"still on"}, notWant: "Feedback:"},
		{name: "feedback", response: &tool.QuestionResponse{Answers: map[int][]string{0: {"use a smaller diff"}}}, want: []string{"still on", "Feedback: use a smaller diff"}},
		{name: "cancelled", response: &tool.QuestionResponse{Cancelled: true}, want: []string{"dismissed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := submitter.ExecuteWithResponse(context.Background(), params(), tt.response, "/tmp")
			for _, want := range tt.want {
				if !strings.Contains(strings.ToLower(got.Output), strings.ToLower(want)) {
					t.Errorf("output %q does not contain %q", got.Output, want)
				}
			}
			if tt.notWant != "" && strings.Contains(got.Output, tt.notWant) {
				t.Errorf("output %q contains %q", got.Output, tt.notWant)
			}
		})
	}
}
