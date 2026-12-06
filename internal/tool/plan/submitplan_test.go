package plan

import (
	"context"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/tool"
)

func params() map[string]any {
	return map[string]any{"title": "Ship plan mode", "plan": "# Steps\n\n1. Do it."}
}

func TestPrepareInteractionCarriesThePlan(t *testing.T) {
	req, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), params(), "/tmp")
	if err != nil {
		t.Fatalf("PrepareInteraction: %v", err)
	}
	question, ok := req.(*tool.QuestionRequest)
	if !ok {
		t.Fatalf("request type = %T, want *tool.QuestionRequest", req)
	}
	if question.Kind != tool.QuestionKindPlan {
		t.Errorf("Kind = %q, want %q", question.Kind, tool.QuestionKindPlan)
	}
	if !strings.Contains(question.Detail, "1. Do it.") {
		t.Errorf("Detail = %q, want the plan body", question.Detail)
	}
	if len(question.Questions) != 1 || question.Questions[0].Header != "Ship plan mode" {
		t.Errorf("questions = %+v, want the titled review", question.Questions)
	}
}

func TestPrepareInteractionDerivesAMissingTitleFromTheHeading(t *testing.T) {
	req, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), map[string]any{
		"plan": "# Add plan mode\n\n1. Do it.",
	}, "/tmp")
	if err != nil {
		t.Fatalf("PrepareInteraction: %v", err)
	}
	question := req.(*tool.QuestionRequest)
	if got := question.Questions[0].Header; got != "Add plan mode" {
		t.Errorf("header = %q, want the plan heading", got)
	}
}

func TestPrepareInteractionRejectsEmptyPlan(t *testing.T) {
	if _, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), map[string]any{}, "/tmp"); err == nil {
		t.Fatal("empty plan accepted")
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
		{name: "approve", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveLabel}}}, want: []string{"user approved", "1. Do it."}},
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
