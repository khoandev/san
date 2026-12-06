// Package plan provides SubmitPlan, the tool that hands a finished plan to the
// user for review. It edits nothing: the host renders the plan, the user
// approves or asks for changes, and the response decides whether the turn
// continues into implementation.
package plan

import (
	"context"
	"fmt"
	"strings"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/toolresult"
)

// IconSubmitPlan is the tool's transcript icon.
const IconSubmitPlan = "📋"

// Response labels the plan-review prompt offers. The host compares the answer
// against ApproveLabel to decide whether plan mode ends.
const (
	ApproveLabel = "Approve and start building"
	ReviseLabel  = "Keep planning"
)

const description = "Submit a plan for user review before implementation."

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
			"When the work is clear, send the complete plan here in one call. This tool writes nothing to disk — it shows the plan to the user. " +
			"If they approve it, you implement the plan in the same conversation, reusing the research you already did. " +
			"If they reject it, revise the plan and submit again. Do not call it outside plan mode.",
		Definition: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title": map[string]any{
					"type":        "string",
					"description": "Short title naming the subject, e.g. \"Add plan mode\".",
				},
				"plan": map[string]any{
					"type": "string",
					"description": "The complete plan in markdown, self-contained: Context, Approach (ordered steps naming exact files and symbols), " +
						"Critical files, Verification (input, expected output, command), and Assumptions. " +
						"An engineer who never saw this conversation must execute it without making a design decision. " +
						"Mark anything unconfirmed as `unverified — confirm first`.",
				},
			},
			"required": []string{"plan"},
		},
	}
}

func (t *SubmitPlanTool) RequiresInteraction() bool { return true }

// PrepareInteraction builds the review prompt. The plan rides in Detail so the
// host can render it as a transcript block instead of stuffing the prompt.
func (t *SubmitPlanTool) PrepareInteraction(ctx context.Context, params map[string]any, cwd string) (any, error) {
	body := strings.TrimSpace(tool.GetString(params, "plan"))
	if body == "" {
		return nil, fmt.Errorf("plan must not be empty")
	}
	title := planTitle(params, body)
	return &tool.QuestionRequest{
		ID:     tool.GenerateRequestID(),
		Kind:   tool.QuestionKindPlan,
		Detail: body,
		Questions: []tool.Question{{
			Header:   title,
			Question: "Approve this plan and start implementing?",
			Options: []tool.QuestionOption{
				{Label: ApproveLabel, Description: "Carry out the plan"},
				{Label: ReviseLabel, Description: "Stay in planning; type what should change"},
			},
		}},
	}, nil
}

// ExecuteWithResponse turns the user's verdict into the instruction the model
// sees next.
func (t *SubmitPlanTool) ExecuteWithResponse(ctx context.Context, params map[string]any, response any, cwd string) toolresult.ToolResult {
	resp, ok := response.(*tool.QuestionResponse)
	if !ok {
		return toolresult.NewErrorResult(tool.ToolSubmitPlan, "invalid response type")
	}
	body := strings.TrimSpace(tool.GetString(params, "plan"))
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
	if answer == ApproveLabel {
		// Say what the user decided, not what the host did with the mode: the
		// host owns that, and a non-TUI host may keep plan mode on.
		return result("The user approved the plan. Implement it now, reusing the research already in this conversation. "+
			"Do not restate the plan. If a write tool is still denied, the session is still in plan mode: report that instead of retrying.\n\n"+
			"# "+title+"\n\n"+body,
			"Approved")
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
// heading, so a plan submitted without a title still names itself.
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
