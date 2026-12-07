// Package conflict exposes the merge-conflict blocks the session's reads
// registered as read-only conflict:// targets: bare conflict:// lists them,
// conflict://<id> prints every side, and conflict://<id>/<side> prints one.
// Editing a block happens on the backing file with Edit, so no write is
// offered here.
package conflict

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	conflictreg "github.com/genai-io/san/internal/conflict"
	"github.com/genai-io/san/internal/resource"
)

// Handler is the conflict:// capability.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"conflict"} }
func (h *Handler) Describe() string {
	return "merge-conflict blocks seen by Read (read-only; conflict://, conflict://<id>, conflict://<id>/ours|theirs|base)"
}
func (h *Handler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	registry := conflictreg.FromContext(ctx)
	if t.Path == "" {
		blocks := registry.List()
		if len(blocks) == 0 {
			return &resource.Document{Path: "conflict://", Text: "no merge-conflict blocks registered; Read a conflicted file first"}, nil
		}
		lines := make([]string, len(blocks))
		for i, block := range blocks {
			lines[i] = fmt.Sprintf("#%d %s:%d-%d", block.ID, block.File, block.StartLine, block.EndLine)
		}
		return &resource.Document{Path: "conflict://", Text: strings.Join(lines, "\n")}, nil
	}

	idText, side, _ := strings.Cut(t.Path, "/")
	id, err := strconv.Atoi(strings.TrimPrefix(idText, "#"))
	if err != nil {
		return nil, fmt.Errorf("%q is not a conflict id", idText)
	}
	block, ok := registry.Get(id)
	if !ok {
		return nil, fmt.Errorf("unknown conflict: conflict://%d", id)
	}
	if side == "" {
		return &resource.Document{Path: fmt.Sprintf("conflict://%d", id), Text: renderBlock(block)}, nil
	}
	text, err := renderSide(block, side)
	if err != nil {
		return nil, err
	}
	return &resource.Document{Path: fmt.Sprintf("conflict://%d/%s", id, side), Text: text}, nil
}

// renderBlock prints every side with the file line each line came from.
func renderBlock(block conflictreg.Block) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "#%d %s:%d-%d\n", block.ID, block.File, block.StartLine, block.EndLine)
	writeSection(&sb, "ours", block.StartLine+1, block.Ours)
	writeSection(&sb, "theirs", block.SeparatorLine+1, block.Theirs)
	if len(block.Base) > 0 {
		// The ||||||| marker sits one line above the base content.
		writeSection(&sb, "base", block.SeparatorLine-len(block.Base), block.Base)
	}
	return strings.TrimRight(sb.String(), "\n")
}

func writeSection(sb *strings.Builder, name string, start int, lines []string) {
	if len(lines) == 0 {
		fmt.Fprintf(sb, "\n## %s\n(empty)\n", name)
		return
	}
	fmt.Fprintf(sb, "\n## %s (%d-%d)\n", name, start, start+len(lines)-1)
	writeNumbered(sb, start, lines)
}

func writeNumbered(sb *strings.Builder, start int, lines []string) {
	for i, line := range lines {
		fmt.Fprintf(sb, "%d: %s\n", start+i, line)
	}
}

// renderSide prints one side of a block.
func renderSide(block conflictreg.Block, side string) (string, error) {
	var sb strings.Builder
	switch strings.ToLower(side) {
	case "ours":
		fmt.Fprintf(&sb, "#%d ours %s\n", block.ID, span(block.File, block.StartLine+1, block.Ours))
		writeNumbered(&sb, block.StartLine+1, block.Ours)
	case "theirs":
		fmt.Fprintf(&sb, "#%d theirs %s\n", block.ID, span(block.File, block.SeparatorLine+1, block.Theirs))
		writeNumbered(&sb, block.SeparatorLine+1, block.Theirs)
	case "base":
		start := block.SeparatorLine - len(block.Base)
		fmt.Fprintf(&sb, "#%d base %s\n", block.ID, span(block.File, start, block.Base))
		writeNumbered(&sb, start, block.Base)
	default:
		return "", fmt.Errorf("unknown conflict side %q (ours, theirs, base)", side)
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

// span names the file range a side occupies; an empty side has no range.
func span(file string, start int, lines []string) string {
	if len(lines) == 0 {
		return file + ": (empty)"
	}
	return fmt.Sprintf("%s:%d-%d", file, start, start+len(lines)-1)
}

func init() {
	resource.Register(&Handler{})
}
