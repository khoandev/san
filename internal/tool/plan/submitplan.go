// Package plan provides SubmitPlan, the tool that hands a finished plan to the
// user for review. It edits nothing: the host renders the plan file, the user
// chooses how to proceed, and the response decides whether the turn continues
// into implementation.
package plan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/toolresult"
)

// IconSubmitPlan is the tool's transcript icon.
const IconSubmitPlan = "📋"

// Response labels the plan-review prompt offers. The host compares the answer
// against them with VerdictFor to decide what happens next. "Other" is the
// free-text row the question prompt turns into a refine answer.
const (
	ApproveLabel        = "Approve and keep context"
	ApproveFreshLabel   = "Approve and execute"
	ApproveCompactLabel = "Approve and compact context"
	SaveLabel           = "Save plan"
	ReviseLabel         = "Other"
)

// Verdict is the user's decision at the plan review.
type Verdict int

const (
	// VerdictRevise keeps plan mode on: the plan needs more work.
	VerdictRevise Verdict = iota
	// VerdictImplement approves and implements in this conversation.
	VerdictImplement
	// VerdictFresh approves and asks for a new session that starts from the
	// plan alone.
	VerdictFresh
	// VerdictCompact approves and asks to summarize the planning conversation
	// before implementing.
	VerdictCompact
	// VerdictSave writes the plan to disk and leaves the review open.
	VerdictSave
)

// Approved reports whether the verdict ends plan mode.
func (v Verdict) Approved() bool {
	return v == VerdictImplement || v == VerdictFresh || v == VerdictCompact
}

// VerdictFor maps one answer label to its verdict. Anything else — free-text
// feedback in particular — is a revision request.
func VerdictFor(answer string) Verdict {
	switch strings.TrimSpace(answer) {
	case ApproveLabel:
		return VerdictImplement
	case ApproveFreshLabel:
		return VerdictFresh
	case ApproveCompactLabel:
		return VerdictCompact
	case SaveLabel:
		return VerdictSave
	default:
		return VerdictRevise
	}
}

const description = "Submit a plan for user review before implementation."

// Required sections. SubmitPlan rejects a plan that lacks the checks the
// implementer needs to decide when the work is done.
var requiredSections = []string{"verification", "final acceptance"}

// SubmitPlanTool is the model-facing plan submission.
type SubmitPlanTool struct{}

// NewSubmitPlanTool creates the tool.
func NewSubmitPlanTool() *SubmitPlanTool { return &SubmitPlanTool{} }

func (t *SubmitPlanTool) Name() string        { return tool.ToolSubmitPlan }
func (t *SubmitPlanTool) Description() string { return description }
func (t *SubmitPlanTool) Icon() string        { return IconSubmitPlan }

func (t *SubmitPlanTool) Schema() core.ToolSchema {
	return core.ToolSchema{
		Name: tool.ToolSubmitPlan,
		Description: description + "\n\n" +
			"Plan mode is read-only research: read the code, inspect history, and settle open questions with the user. " +
			"The plan must already be written to `<plans dir>/<slug>-plan.md` with Write or Edit; SubmitPlan reads that file. There is no inline plan. " +
			"The slug is letters, numbers, hyphens, and underscores, and it must match the file name. " +
			"If the user approves, the host opens implementation from the reviewed file. " +
			"If they reject it, revise the plan and submit again. Do not call it outside plan mode.",
		Definition: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"slug": map[string]any{
					"type":        "string",
					"description": "The slug of the plan file: `<plans dir>/<slug>-plan.md`.",
				},
				"title": map[string]any{
					"type":        "string",
					"description": "Short title naming the subject, e.g. \"Add plan mode\".",
				},
			},
			"required": []string{"slug"},
		},
	}
}

func (t *SubmitPlanTool) RequiresInteraction() bool { return true }

// ReviewOptions is the five-answer plan review. The host may append context
// state to the question, but the answers and their order stay here.
func ReviewOptions() []tool.QuestionOption {
	return []tool.QuestionOption{
		{Label: ApproveFreshLabel, Description: "Start fresh: clear this conversation and build from the plan alone"},
		{Label: ApproveCompactLabel, Description: "Summarize this conversation, then build"},
		{Label: ApproveLabel, Description: "Carry out the plan here, reusing the research"},
		{Label: ReviseLabel, Description: "Refine plan — describe what should change"},
		{Label: SaveLabel, Description: "Write the plan to disk; the review stays open"},
	}
}

// PrepareInteraction builds the review prompt from the plan file named by the
// slug. The body rides in Detail so the host can render it as a transcript
// block instead of stuffing the prompt.
func (t *SubmitPlanTool) PrepareInteraction(ctx context.Context, params map[string]any, cwd string) (any, error) {
	dir := planfs.DirFromContext(ctx)
	if dir == "" {
		return nil, errors.New("SubmitPlan needs a session plan directory")
	}
	slug, err := planfs.Slug(tool.GetString(params, "slug"))
	if err != nil {
		return nil, err
	}
	body, err := readPlan(ctx, dir, slug)
	if err != nil {
		return nil, err
	}
	if missing := missingSections(body); len(missing) > 0 {
		return nil, fmt.Errorf("plan is missing the required section(s) %s; add them and call SubmitPlan again", strings.Join(missing, " and "))
	}
	title := planTitle(params, body)
	return &tool.QuestionRequest{
		ID:     tool.GenerateRequestID(),
		Kind:   tool.QuestionKindPlan,
		Detail: body,
		Path:   planfs.Path(dir, slug),
		Questions: []tool.Question{{
			Header:   title,
			Question: "How should this plan proceed?",
			Options:  ReviewOptions(),
		}},
	}, nil
}

func readPlan(ctx context.Context, dir, slug string) (string, error) {
	doc, err := resource.Default().Read(ctx, "plan://"+slug, resource.ReadOptions{})
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("plan file %s does not exist; write it with Write before submitting", planfs.Path(dir, slug))
		}
		return "", fmt.Errorf("read plan file %s: %w", planfs.Path(dir, slug), err)
	}
	body := strings.TrimSpace(doc.Text)
	if body == "" {
		return "", fmt.Errorf("plan must not be empty")
	}
	return body, nil
}

// missingSections returns the required section names the plan does not carry
// as a level-2 or level-3 markdown heading.
func missingSections(body string) []string {
	have := map[string]bool{}
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		heading, ok := strings.CutPrefix(trimmed, "## ")
		if !ok {
			heading, ok = strings.CutPrefix(trimmed, "### ")
		}
		if !ok {
			continue
		}
		have[strings.ToLower(strings.TrimSpace(heading))] = true
	}
	var missing []string
	for _, name := range requiredSections {
		if !have[name] {
			missing = append(missing, "`## "+strings.ToUpper(name[:1])+name[1:]+"`")
		}
	}
	return missing
}

// ExecuteWithResponse turns the user's verdict into the instruction the model
// sees next. It re-reads the plan file so the model sees exactly what was
// reviewed.
func (t *SubmitPlanTool) ExecuteWithResponse(ctx context.Context, params map[string]any, response any, cwd string) toolresult.ToolResult {
	resp, ok := response.(*tool.QuestionResponse)
	if !ok {
		return toolresult.NewErrorResult(tool.ToolSubmitPlan, "invalid response type")
	}
	dir := planfs.DirFromContext(ctx)
	slug, err := planfs.Slug(tool.GetString(params, "slug"))
	if dir == "" || err != nil {
		return toolresult.NewErrorResult(tool.ToolSubmitPlan, "plan file not found: SubmitPlan needs a valid slug and a session plan directory")
	}
	body, err := readPlan(ctx, dir, slug)
	if err != nil {
		return toolresult.NewErrorResult(tool.ToolSubmitPlan, err.Error())
	}
	title := planTitle(params, body)

	result := func(output, subtitle string) toolresult.ToolResult {
		return toolresult.ToolResult{
			Success:  true,
			Output:   output,
			Metadata: toolresult.ResultMetadata{Title: tool.ToolSubmitPlan, Icon: IconSubmitPlan, Subtitle: subtitle},
		}
	}

	if resp.Cancelled {
		return result("The user dismissed the plan review without deciding. Plan mode is still on. "+
			"Ask what should change, or revise the plan and call SubmitPlan again.", "Dismissed")
	}

	answer := strings.Join(resp.Answers[0], ", ")
	switch VerdictFor(answer) {
	case VerdictImplement:
		// Say what the user decided, not what the host did with the mode: the
		// host owns that, and a non-TUI host may keep plan mode on.
		return result("The user approved the plan. Implement it now, reusing the research already in this conversation. "+
			"Do not restate the plan. Work the steps in order, verify each step before starting the next, then complete the Final acceptance items and report their evidence. "+
			"If a write tool is still denied, the session is still in plan mode: report that instead of retrying.\n\n"+
			"# "+title+"\n\n"+body,
			"Approved")
	case VerdictFresh, VerdictCompact:
		return result(fmt.Sprintf("The user approved the plan with %q. The host clears or compacts this conversation and opens execution from the plan. "+
			"Do not start implementing in this turn.\n\n# %s\n\n%s", answer, title, body),
			"Approved")
	case VerdictSave:
		return result("The user chose Save. The host saved the plan and the review is still open. Do not implement yet.",
			"Saved")
	}

	feedback := strings.TrimSpace(answer)
	if feedback == ReviseLabel {
		feedback = ""
	}
	out := "The user did not approve the plan; plan mode is still on."
	if feedback != "" {
		out += "\nFeedback: " + feedback
	}
	out += "\nRevise the plan, settle anything unclear with AskUserQuestion, then call SubmitPlan again."
	return result(out, "Not approved")
}

// planTitle prefers the model's title and falls back to the plan's first level-1
// heading, then the slug, so a plan submitted without a title still names
// itself.
func planTitle(params map[string]any, body string) string {
	if title := strings.TrimSpace(tool.GetString(params, "title")); title != "" {
		return title
	}
	for line := range strings.SplitSeq(body, "\n") {
		if heading, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
			if heading = strings.TrimSpace(heading); heading != "" {
				return heading
			}
		}
	}
	if slug := strings.TrimSpace(tool.GetString(params, "slug")); slug != "" {
		return slug
	}
	return "Plan"
}

// Execute is unreachable: the adapter routes interactive tools to
// PrepareInteraction and ExecuteWithResponse.
func (t *SubmitPlanTool) Execute(ctx context.Context, params map[string]any, cwd string) toolresult.ToolResult {
	return toolresult.NewErrorResult(tool.ToolSubmitPlan,
		"SubmitPlan needs an interactive session to show the plan; this run has no review channel. "+
			"Report the plan in your reply and stop instead of retrying.")
}

func init() {
	tool.Register(NewSubmitPlanTool())
}
