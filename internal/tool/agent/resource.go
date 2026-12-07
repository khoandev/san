package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool"
)

// CatalogFunc renders the discovery summaries of enabled predefined agents.
type CatalogFunc func() string

// LookupFunc resolves one agent name to its discovery metadata.
type LookupFunc func(name string) (tool.AgentConfigInfo, bool)

// Handler exposes predefined-agent discovery metadata as agent:// targets.
// System prompts are never exposed: the catalog and AgentConfigInfo carry
// descriptions and policy only.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"agent"} }
func (h *Handler) Describe() string  { return "predefined agent discovery metadata" }
func (h *Handler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	if t.Path == "" {
		catalog := catalogFromContext(ctx)
		if catalog == nil {
			return nil, fmt.Errorf("agent catalog is not available")
		}
		return &resource.Document{Path: "agent://", Text: catalog()}, nil
	}

	lookup := lookupFromContext(ctx)
	if lookup == nil {
		return nil, fmt.Errorf("agent lookup is not available")
	}
	info, ok := lookup(t.Path)
	if !ok {
		return nil, fmt.Errorf("unknown or disabled agent: %s", t.Path)
	}
	return &resource.Document{Path: "agent://" + t.Path, Text: renderAgentInfo(info)}, nil
}

// renderAgentInfo is the discovery projection: name, description, model,
// permission mode, tools, and source.
func renderAgentInfo(info tool.AgentConfigInfo) string {
	var sb strings.Builder
	sb.WriteString("name: " + info.Name + "\n")
	sb.WriteString("description: " + oneLine(info.Description) + "\n")
	sb.WriteString("model: " + orDefault(info.Model, "inherit") + "\n")
	sb.WriteString("permission mode: " + orDefault(info.PermissionMode, "inherit") + "\n")
	tools := "all"
	if len(info.Tools) > 0 {
		tools = strings.Join(info.Tools, ", ")
	}
	sb.WriteString("tools: " + tools + "\n")
	source := info.Source
	if info.SourceFile != "" {
		if source == "" {
			source = info.SourceFile
		} else {
			source += " (" + info.SourceFile + ")"
		}
	}
	sb.WriteString("source: " + orDefault(source, "built-in"))
	return sb.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func orDefault(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

type catalogKey struct{}
type lookupKey struct{}

// WithCatalog binds the Agent tool's catalog getter to the tool context.
func WithCatalog(ctx context.Context, fn CatalogFunc) context.Context {
	return context.WithValue(ctx, catalogKey{}, fn)
}

// WithLookup binds the Agent tool's per-name lookup to the tool context.
func WithLookup(ctx context.Context, fn LookupFunc) context.Context {
	return context.WithValue(ctx, lookupKey{}, fn)
}

func catalogFromContext(ctx context.Context) CatalogFunc {
	catalog, _ := ctx.Value(catalogKey{}).(CatalogFunc)
	return catalog
}

func lookupFromContext(ctx context.Context) LookupFunc {
	lookup, _ := ctx.Value(lookupKey{}).(LookupFunc)
	return lookup
}

func init() {
	resource.Register(&Handler{})
}
