package skill

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/skill"
)

// maxSkillResource caps one reference, script, or asset read.
const maxSkillResource = 256 * 1024

// Handler exposes skills and their reference files as skill:// targets.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"skill"} }
func (h *Handler) Describe() string  { return "skill instructions and reference files" }
func (h *Handler) Policy() resource.Policy {
	return resource.Policy{Read: resource.AccessPrompt, Write: resource.AccessDeny}
}

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	registry := skill.FromContext(ctx)
	if registry == nil {
		return nil, fmt.Errorf("skill registry not initialized")
	}

	if t.Path == "" {
		var sb strings.Builder
		for _, sk := range registry.ListEnabled() {
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(sk.FullName())
			if sk.Description != "" {
				sb.WriteString(" — ")
				sb.WriteString(sk.Description)
			}
		}
		return &resource.Document{Path: "skill://", Text: sb.String()}, nil
	}

	name, rel, _ := strings.Cut(t.Path, "/")
	sk, err := resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	doc := &resource.Document{Path: "skill://" + sk.FullName(), FilePath: sk.FilePath}

	if rel == "" {
		if alreadyInlined(ctx, sk.FullName()) {
			doc.Text = alreadyLoadedBody(sk.FullName())
			return doc, nil
		}
		if sk.Instructions() == "" {
			return nil, fmt.Errorf("skill has no instructions: %s", sk.FullName())
		}
		doc.Text = invocationBody(sk, "")
		return doc, nil
	}

	if err := checkSkillResource(rel); err != nil {
		return nil, err
	}
	if sk.SkillDir == "" {
		return nil, fmt.Errorf("skill has no resource directory: %s", sk.FullName())
	}
	root, err := os.OpenRoot(sk.SkillDir)
	if err != nil {
		return nil, fmt.Errorf("open skill directory: %w", err)
	}
	defer func() { _ = root.Close() }()

	file, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil, fmt.Errorf("read skill resource %s: %w", rel, err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("read skill resource %s: %w", rel, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular skill resource: %s", rel)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSkillResource+1))
	if err != nil {
		return nil, fmt.Errorf("read skill resource %s: %w", rel, err)
	}
	doc.Size = info.Size()
	if len(data) > maxSkillResource {
		data = data[:maxSkillResource]
		doc.Truncated = true
	}
	doc.Text = string(data)
	return doc, nil
}

// checkSkillResource accepts only the three resource folders and rejects any
// path that tries to climb out of the skill directory.
func checkSkillResource(rel string) error {
	parts := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) < 2 {
		return fmt.Errorf("unknown skill resource: %s", rel)
	}
	for _, part := range parts {
		if part == ".." || part == "" {
			return fmt.Errorf("invalid skill resource path: %s", rel)
		}
	}
	switch parts[0] {
	case "references", "scripts", "assets":
		return nil
	}
	return fmt.Errorf("unknown skill resource: %s", rel)
}

// resolve is the one skill lookup: exact name, then partial name, then the
// enabled check. The Skill tool and skill:// reads share it.
func resolve(ctx context.Context, name string) (*skill.Skill, error) {
	registry := skill.FromContext(ctx)
	if registry == nil {
		return nil, fmt.Errorf("skill registry not initialized")
	}
	sk, ok := registry.Get(name)
	if !ok {
		sk = registry.FindByPartialName(name)
		if sk == nil {
			return nil, fmt.Errorf("skill not found: %s", name)
		}
	}
	if !sk.IsEnabled() {
		return nil, fmt.Errorf("skill is disabled: %s", sk.FullName())
	}
	return sk, nil
}

// invocationBody renders the <skill-invocation> block the model receives.
func invocationBody(sk *skill.Skill, args string) string {
	instructions := sk.Instructions()
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("<skill-invocation name=\"%s\">\n", sk.FullName()))
	if args != "" {
		sb.WriteString(fmt.Sprintf("User arguments: %s\n\n", args))
	}
	if sk.SkillDir != "" {
		if len(sk.Scripts) > 0 {
			sb.WriteString("Available scripts (use the shell tool to execute):\n")
			for _, script := range sk.Scripts {
				sb.WriteString(fmt.Sprintf("  - %s/scripts/%s\n", sk.SkillDir, script))
			}
			sb.WriteString("\n")
		}
		if len(sk.References) > 0 {
			sb.WriteString("Reference files (use Read when needed):\n")
			for _, ref := range sk.References {
				sb.WriteString(fmt.Sprintf("  - %s/references/%s\n", sk.SkillDir, ref))
			}
			sb.WriteString("\n")
		}
	}
	sb.WriteString(instructions)
	sb.WriteString("\n</skill-invocation>")
	return sb.String()
}

// alreadyLoadedBody is the response for a skill the slash-command path already
// inlined in the current user message.
func alreadyLoadedBody(fullName string) string {
	return fmt.Sprintf("<skill-already-loaded name=%q>\nThis skill's body is already inlined in the current user message under <skill-invocation name=%q>. Follow those instructions directly.\n</skill-already-loaded>", fullName, fullName)
}

func init() {
	resource.Register(&Handler{})
}
