// Package help exposes the tool catalogue the model was offered as help://
// targets: bare help:// lists every tool with the first line of its
// description, and help://<tool> prints that tool's full description. The
// catalogue is injected into the tool context from the same schemas the agent
// sends, so it cannot drift from the offered toolset.
package help

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/genai-io/san/internal/resource"
)

// Entry is one tool in the catalogue.
type Entry struct {
	Name        string
	Description string
}

// Catalog returns the offered tools. A nil catalog means none is bound.
type Catalog func() []Entry

// Handler is the help:// capability.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"help"} }
func (h *Handler) Describe() string  { return "tool reference (help://, help://<tool>)" }
func (h *Handler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	catalog := CatalogFromContext(ctx)
	if catalog == nil {
		return nil, fmt.Errorf("help:// has no tool catalogue")
	}
	entries := catalog()
	if t.Path == "" {
		return &resource.Document{Path: "help://", Text: renderIndex(entries)}, nil
	}
	want := strings.ToLower(strings.TrimSpace(t.Path))
	for _, entry := range entries {
		if strings.ToLower(entry.Name) == want {
			return &resource.Document{Path: "help://" + entry.Name, Text: renderEntry(entry)}, nil
		}
	}
	return nil, fmt.Errorf("unknown tool: %s", t.Path)
}

// renderIndex lists every tool with the first line of its description, sorted
// by name so two reads of an unchanged catalogue are byte-identical.
func renderIndex(entries []Entry) string {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	lines := make([]string, 0, len(sorted))
	for _, entry := range sorted {
		lines = append(lines, entry.Name+" — "+firstLine(entry.Description))
	}
	return strings.Join(lines, "\n")
}

// renderEntry prints one tool's full description.
func renderEntry(entry Entry) string {
	return "# " + entry.Name + "\n\n" + strings.TrimSpace(entry.Description)
}

// firstLine keeps one tool on one row.
func firstLine(description string) string {
	for line := range strings.SplitSeq(strings.TrimSpace(description), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

type catalogKey struct{}

// WithCatalog binds the offered tool catalogue to the tool context.
func WithCatalog(ctx context.Context, catalog Catalog) context.Context {
	return context.WithValue(ctx, catalogKey{}, catalog)
}

// CatalogFromContext returns the bound catalogue; nil means none.
func CatalogFromContext(ctx context.Context) Catalog {
	catalog, _ := ctx.Value(catalogKey{}).(Catalog)
	return catalog
}

func init() {
	resource.Register(&Handler{})
}
