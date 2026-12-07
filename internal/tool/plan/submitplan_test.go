package plan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/tool"
)

const fullPlan = "# Steps\n\n## Context\n\nDo it.\n\n## Approach\n\n1. Edit `a.go`.\n\n## Verification\n\n`go test ./...`\n\n## Final acceptance\n\n- The feature works: `go test ./...` passes."

func params() map[string]any {
	return map[string]any{"slug": "ship", "title": "Ship plan mode"}
}

// plansDir writes body to <dir>/<slug>-plan.md and returns dir and a context
// carrying it, the way the runtime hands the plans directory to the tool.
func plansDir(t *testing.T, slug, body string) (string, context.Context) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(planfs.Path(dir, slug), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, planfs.WithDir(context.Background(), dir)
}

func prepare(t *testing.T, ctx context.Context, p map[string]any) *tool.QuestionRequest {
	t.Helper()
	req, err := NewSubmitPlanTool().PrepareInteraction(ctx, p, "/tmp")
	if err != nil {
		t.Fatalf("PrepareInteraction: %v", err)
	}
	question, ok := req.(*tool.QuestionRequest)
	if !ok {
		t.Fatalf("request type = %T, want *tool.QuestionRequest", req)
	}
	return question
}

func TestPrepareInteractionReadsThePlanFile(t *testing.T) {
	dir, ctx := plansDir(t, "ship", fullPlan)
	question := prepare(t, ctx, params())
	if question.Kind != tool.QuestionKindPlan {
		t.Errorf("Kind = %q, want %q", question.Kind, tool.QuestionKindPlan)
	}
	if !strings.Contains(question.Detail, "## Final acceptance") {
		t.Errorf("Detail = %q, want the plan file body", question.Detail)
	}
	if want := planfs.Path(dir, "ship"); question.Path != want {
		t.Errorf("Path = %q, want %q", question.Path, want)
	}
	if len(question.Questions) != 1 || question.Questions[0].Header != "Ship plan mode" {
		t.Errorf("questions = %+v, want the titled review", question.Questions)
	}
	labels := make([]string, 0, 5)
	for _, opt := range question.Questions[0].Options {
		labels = append(labels, opt.Label)
	}
	want := []string{ApproveFreshLabel, ApproveCompactLabel, ApproveLabel, ReviseLabel, SaveLabel}
	if strings.Join(labels, "|") != strings.Join(want, "|") {
		t.Errorf("options = %v, want %v", labels, want)
	}
	if labels[3] != ReviseLabel || ReviseLabel != "Other" {
		t.Errorf("refine option = %q, want the free-text row fourth", labels[3])
	}
}

func TestPrepareInteractionDerivesAMissingTitleFromTheHeading(t *testing.T) {
	_, ctx := plansDir(t, "ship", fullPlan)
	question := prepare(t, ctx, map[string]any{"slug": "ship"})
	if got := question.Questions[0].Header; got != "Steps" {
		t.Errorf("header = %q, want the plan heading", got)
	}
}

func TestPrepareInteractionFallsBackToTheSlug(t *testing.T) {
	_, ctx := plansDir(t, "ship", "## Verification\n\nx\n\n## Final acceptance\n\ny")
	question := prepare(t, ctx, map[string]any{"slug": "ship"})
	if got := question.Questions[0].Header; got != "ship" {
		t.Errorf("header = %q, want the slug", got)
	}
}

func TestPrepareInteractionRejectsEmptyPlan(t *testing.T) {
	_, ctx := plansDir(t, "ship", "  \n")
	if _, err := NewSubmitPlanTool().PrepareInteraction(ctx, params(), "/tmp"); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty plan error = %v, want an empty-plan rejection", err)
	}
}

func TestPrepareInteractionRequiresThePlanFile(t *testing.T) {
	dir, ctx := plansDir(t, "other", fullPlan)
	// An inline plan is not a fallback: the tool reads the slug-addressed file.
	p := map[string]any{"slug": "ship", "plan": fullPlan}
	_, err := NewSubmitPlanTool().PrepareInteraction(ctx, p, "/tmp")
	if err == nil {
		t.Fatal("missing plan file accepted")
	}
	if !strings.Contains(err.Error(), "does not exist") || !strings.Contains(err.Error(), planfs.Path(dir, "ship")) {
		t.Fatalf("error = %q, want the missing path and a write hint", err)
	}
}

func TestPrepareInteractionRejectsInvalidSlugs(t *testing.T) {
	_, ctx := plansDir(t, "ship", fullPlan)
	for _, slug := range []string{"", " ", ".", "..", "-plan", "_plan", "a/b", "../x", "Ship Plan"} {
		if _, err := NewSubmitPlanTool().PrepareInteraction(ctx, map[string]any{"slug": slug}, "/tmp"); err == nil {
			t.Errorf("slug %q accepted", slug)
		}
	}
}

func TestPrepareInteractionNeedsAPlansDirectory(t *testing.T) {
	_, err := NewSubmitPlanTool().PrepareInteraction(context.Background(), params(), "/tmp")
	if err == nil || !strings.Contains(err.Error(), "plan directory") {
		t.Fatalf("error = %v, want a missing plans directory", err)
	}
}

func TestPrepareInteractionRequiresTheAcceptanceSections(t *testing.T) {
	for _, missing := range []string{"## Verification", "## Final acceptance"} {
		plan := strings.Replace(fullPlan, missing, "## Something else", 1)
		_, ctx := plansDir(t, "ship", plan)
		_, err := NewSubmitPlanTool().PrepareInteraction(ctx, params(), "/tmp")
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
		SaveLabel:            VerdictSave,
		ReviseLabel:          VerdictRevise,
		"use a smaller diff": VerdictRevise,
	}
	for answer, want := range tests {
		if got := VerdictFor(answer); got != want {
			t.Errorf("VerdictFor(%q) = %v, want %v", answer, got, want)
		}
	}
	for _, verdict := range []Verdict{VerdictRevise, VerdictSave} {
		if verdict.Approved() {
			t.Errorf("%v approved", verdict)
		}
	}
	for _, verdict := range []Verdict{VerdictImplement, VerdictFresh, VerdictCompact} {
		if !verdict.Approved() {
			t.Errorf("%v not approved", verdict)
		}
	}
}

func TestExecuteWithResponse(t *testing.T) {
	_, ctx := plansDir(t, "ship", fullPlan)
	submitter := NewSubmitPlanTool()
	tests := []struct {
		name     string
		response *tool.QuestionResponse
		want     []string
		notWant  string
	}{
		{name: "approve", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveLabel}}}, want: []string{"user approved", "Final acceptance", "1. Edit"}},
		{name: "fresh", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveFreshLabel}}}, want: []string{"user approved", "clears or compacts", "Do not start implementing", "1. Edit"}},
		{name: "compact", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveCompactLabel}}}, want: []string{"user approved", "compact context", "Do not start implementing"}},
		{name: "save", response: &tool.QuestionResponse{Answers: map[int][]string{0: {SaveLabel}}}, want: []string{"saved", "review is still open", "Do not implement"}},
		{name: "revise", response: &tool.QuestionResponse{Answers: map[int][]string{0: {ReviseLabel}}}, want: []string{"still on"}, notWant: "Feedback:"},
		{name: "feedback", response: &tool.QuestionResponse{Answers: map[int][]string{0: {"use a smaller diff"}}}, want: []string{"still on", "Feedback: use a smaller diff"}},
		{name: "cancelled", response: &tool.QuestionResponse{Cancelled: true}, want: []string{"dismissed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := submitter.ExecuteWithResponse(ctx, params(), tt.response, "/tmp")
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

func TestExecuteWithResponseNeedsThePlanFile(t *testing.T) {
	got := NewSubmitPlanTool().ExecuteWithResponse(context.Background(), params(), &tool.QuestionResponse{Answers: map[int][]string{0: {ApproveLabel}}}, "/tmp")
	if got.Success || got.Error == "" {
		t.Fatalf("result = %+v, want an error without a plans directory", got)
	}
}

func TestSchemaTakesASlugOnly(t *testing.T) {
	def, ok := NewSubmitPlanTool().Schema().Definition.(map[string]any)
	if !ok {
		t.Fatalf("Definition = %T, want a JSON schema object", NewSubmitPlanTool().Schema().Definition)
	}
	props, ok := def["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties = %T, want a JSON schema object", def["properties"])
	}
	if _, ok := props["plan"]; ok {
		t.Error("schema still offers an inline plan")
	}
	if _, ok := props["slug"]; !ok {
		t.Error("schema lacks the slug")
	}
	if filepath.Base(planfs.Path("plans", "ship")) != "ship-plan.md" {
		t.Error("slug path shape changed")
	}
}
