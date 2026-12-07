package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/sdk-go/pkg/ai"

	"github.com/genai-io/san/internal/resource"
)

func TestHistoryResourceListAndRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	cwd := t.TempDir()
	ctx := context.Background()

	store, err := OpenStore(ctx, cwd)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Create(ctx, CreateOptions{ID: "history-case"})
	if err != nil {
		t.Fatal(err)
	}
	message := ai.Message{ID: "m1", Role: ai.RoleUser, Content: ai.TextContent("hello transcript")}
	if err := s.Append(ctx, Event{Payload: &MessageAppendPayload{Messages: []ai.Message{message}}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAttrs(ctx, s.ID(), AttrsPatch{Title: SetField("Transcript")}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	handler := &ResourceHandler{}
	hctx := resource.WithCWD(context.Background(), cwd)

	list, err := handler.Read(hctx, resource.Target{}, resource.ReadOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(list.Text, "history-case") || !strings.Contains(list.Text, "Transcript") {
		t.Errorf("list = %q, want the session ID and title", list.Text)
	}

	doc, err := handler.Read(hctx, resource.Target{Path: "history-case"}, resource.ReadOptions{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if doc.Path != "history://history-case" {
		t.Errorf("Path = %q", doc.Path)
	}
	for _, want := range []string{"session: history-case", "## user", "hello transcript"} {
		if !strings.Contains(doc.Text, want) {
			t.Errorf("transcript = %q, want %q", doc.Text, want)
		}
	}

	// The handler registers itself, so the router resolves history:// in the app.
	routed, err := resource.Default().Read(hctx, "history://history-case", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("router Read(history://): %v", err)
	}
	if !strings.Contains(routed.Text, "hello transcript") {
		t.Errorf("router transcript = %q, want the message", routed.Text)
	}
}

func TestRenderTranscriptToolBlocks(t *testing.T) {
	messages := []ai.Message{
		{Role: ai.RoleAssistant, Content: ai.Content{
			ai.TextBlock("checking"),
			ai.ToolCallBlock(ai.ToolCall{ID: "1", Name: "Read", Input: `{"file_path":"x"}`}),
		}},
		{Role: ai.RoleUser, Content: ai.Content{
			ai.ToolResultBlock(ai.ToolResult{ToolCallID: "1", ToolName: "Read", Content: ai.TextContent("contents")}),
		}},
	}

	got := renderTranscript("case", messages)
	for _, want := range []string{"## assistant", "checking", "tool call Read:", "## user", "tool result Read:\ncontents"} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript = %q, want %q", got, want)
		}
	}
}
