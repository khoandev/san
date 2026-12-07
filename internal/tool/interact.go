package tool

import "context"

// --- AskUser types ---

// QuestionOption represents a single option for a question.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Question represents a question to ask the user.
type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect"`
}

// Question kinds. An empty kind is a plain question; a host that does not
// recognize one still shows the questions and ignores Detail.
const (
	// QuestionKindPlan marks a plan-review prompt. Detail carries the plan
	// markdown for the host to render, and the response decides approval.
	QuestionKindPlan = "plan"
)

// QuestionRequest is sent to the TUI to display questions.
type QuestionRequest struct {
	ID        string
	Kind      string
	Detail    string // host-only body for Kind, never rendered inside the prompt
	Path      string // host-only artifact path for Kind (the reviewed plan file)
	Questions []Question
}

// QuestionResponse contains the user's answers.
type QuestionResponse struct {
	RequestID string
	Answers   map[int][]string
	Cancelled bool
}

// AskQuestionFunc requests a question response from an interactive caller.
type AskQuestionFunc func(ctx context.Context, req *QuestionRequest) (*QuestionResponse, error)
