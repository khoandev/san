package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool"
)

func agentTarget(path string) resource.Target { return resource.Target{Path: path} }

func agentContext() context.Context {
	ctx := WithCatalog(context.Background(), func() string {
		return "Available predefined agents:\n\n- reviewer: Reviews changes"
	})
	return WithLookup(ctx, func(name string) (tool.AgentConfigInfo, bool) {
		if name != "reviewer" {
			return tool.AgentConfigInfo{}, false
		}
		return tool.AgentConfigInfo{
			Name:           "reviewer",
			Description:    "Reviews changes\nbefore merging",
			Model:          "sonnet",
			PermissionMode: "explore",
			Tools:          []string{"Read", "Bash(git diff*)"},
			Source:         "project",
			SourceFile:     "/repo/.san/agents/reviewer.md",
		}, true
	})
}

func TestAgentCatalogAndLookup(t *testing.T) {
	ctx := agentContext()
	handler := &Handler{}

	catalog, err := handler.Read(ctx, agentTarget(""), resource.ReadOptions{})
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if !strings.Contains(catalog.Text, "reviewer") {
		t.Errorf("catalog = %q", catalog.Text)
	}

	doc, err := handler.Read(ctx, agentTarget("reviewer"), resource.ReadOptions{})
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	for _, want := range []string{
		"name: reviewer",
		"description: Reviews changes before merging",
		"model: sonnet",
		"permission mode: explore",
		"tools: Read, Bash(git diff*)",
		"source: project (/repo/.san/agents/reviewer.md)",
	} {
		if !strings.Contains(doc.Text, want) {
			t.Errorf("document = %q, want %q", doc.Text, want)
		}
	}
	if doc.FilePath != "" {
		t.Errorf("FilePath = %q, want discovery metadata only", doc.FilePath)
	}
}

func TestAgentUnknownAndUnbound(t *testing.T) {
	ctx := agentContext()
	handler := &Handler{}

	if _, err := handler.Read(ctx, agentTarget("missing"), resource.ReadOptions{}); err == nil {
		t.Error("unknown agent read succeeded, want an error")
	}
	if _, err := handler.Read(context.Background(), agentTarget(""), resource.ReadOptions{}); err == nil {
		t.Error("catalog read without a binding succeeded, want an error")
	}
	if _, err := handler.Read(context.Background(), agentTarget("reviewer"), resource.ReadOptions{}); err == nil {
		t.Error("lookup without a binding succeeded, want an error")
	}
}
