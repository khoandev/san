package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/genai-io/sdk-go/pkg/ai"

	"github.com/genai-io/san/internal/resource"
)

const schemeHistory = "history"

// ResourceHandler exposes the project's persisted sessions as history://
// targets. It opens the project store from the call's working directory and
// closes it after one read, so the handler owns no state between calls.
type ResourceHandler struct{}

func (h *ResourceHandler) Schemes() []string { return []string{schemeHistory} }
func (h *ResourceHandler) Describe() string {
	return "project session transcripts (history://, history://<id>)"
}
func (h *ResourceHandler) Policy() resource.Policy {
	// A transcript can carry sensitive data from other sessions, so a read
	// asks unless a session grant or allow rule covers it.
	return resource.Policy{Read: resource.AccessPrompt, Write: resource.AccessDeny}
}

func (h *ResourceHandler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	cwd := resource.CWD(ctx)
	if cwd == "" {
		return nil, errors.New("working directory is not configured")
	}
	store, err := OpenStore(ctx, cwd)
	if err != nil {
		return nil, err
	}
	defer func() { _ = store.Close() }()

	if t.Path == "" {
		page, err := store.List(ctx, ListQuery{})
		if err != nil {
			return nil, err
		}
		return &resource.Document{Path: "history://", Text: renderSessionList(page.Items)}, nil
	}

	projection, err := store.Read(ctx, t.Path)
	if err != nil {
		return nil, err
	}
	return &resource.Document{Path: "history://" + t.Path, Text: renderTranscript(t.Path, projection.Messages())}, nil
}

// renderSessionList is the recent live sessions, ID and title per row in the
// store's newest-first order.
func renderSessionList(items []ListItem) string {
	var sb strings.Builder
	for _, item := range items {
		title := item.DisplayTitle()
		if title == "" {
			title = "(untitled)"
		}
		fmt.Fprintf(&sb, "%s\t%s\n", item.SessionID, oneLineText(title))
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// renderTranscript renders the persisted messages: role headings, text, tool
// calls, and tool results. Images and opaque reasoning carry no readable text.
func renderTranscript(id string, messages []ai.Message) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "session: %s\n", id)
	if len(messages) == 0 {
		sb.WriteString("\n(no messages)")
		return sb.String()
	}
	for _, message := range messages {
		heading := ""
		writeHeading := func() {
			if heading == "" {
				heading = "\n## " + string(message.Role) + "\n"
				sb.WriteString(heading)
			}
		}
		for _, block := range message.Content {
			switch block.Type {
			case ai.BlockText:
				if strings.TrimSpace(block.Text) == "" {
					continue
				}
				writeHeading()
				sb.WriteString(strings.TrimSpace(block.Text))
				sb.WriteString("\n")
			case ai.BlockToolCall:
				if block.ToolCall == nil {
					continue
				}
				writeHeading()
				fmt.Fprintf(&sb, "\ntool call %s: %s\n", block.ToolCall.Name, block.ToolCall.Input)
			case ai.BlockToolResult:
				if block.ToolResult == nil {
					continue
				}
				writeHeading()
				label := "tool result"
				if block.ToolResult.IsError {
					label = "tool error"
				}
				fmt.Fprintf(&sb, "\n%s %s:\n%s\n", label, block.ToolResult.ToolName, strings.TrimSpace(block.ToolResult.Text()))
			}
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

// oneLineText keeps a title on one row.
func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }

func init() {
	resource.Register(&ResourceHandler{})
}
