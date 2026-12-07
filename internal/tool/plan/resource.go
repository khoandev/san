package plan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/genai-io/san/internal/infra/atomicfile"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
)

// Handler exposes the session's plan files as plan://<slug>. SubmitPlan reads
// through the same handler, so the tool and a plain Read share one loader.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"plan"} }
func (h *Handler) Describe() string  { return "session plan files (read/write <slug>)" }

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	dir := planfs.DirFromContext(ctx)
	if t.Path == "" {
		files, err := planfs.List(dir)
		if err != nil {
			return nil, err
		}
		return &resource.Document{Path: "plan://", Text: strings.Join(files, "\n")}, nil
	}
	if dir == "" {
		return nil, errors.New("plan directory is not configured")
	}
	slug, err := planfs.Slug(t.Path)
	if err != nil {
		return nil, err
	}
	path := planfs.Path(dir, slug)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return &resource.Document{
		Path:     "plan://" + slug,
		FilePath: path,
		Observed: true,
		Text:     string(data),
		Size:     int64(len(data)),
	}, nil
}

func (h *Handler) Write(ctx context.Context, t resource.Target, content string) (*resource.Document, error) {
	dir := planfs.DirFromContext(ctx)
	if dir == "" {
		return nil, errors.New("plan directory is not configured")
	}
	slug, err := planfs.Slug(t.Path)
	if err != nil {
		return nil, err
	}
	path := planfs.Path(dir, slug)
	if err := atomicfile.WriteFile(path, []byte(content), 0o644); err != nil {
		return nil, fmt.Errorf("failed to write plan file: %w", err)
	}
	return &resource.Document{
		Path:     "plan://" + slug,
		FilePath: path,
		Observed: true,
		Text:     content,
	}, nil
}

func (h *Handler) Locate(ctx context.Context, t resource.Target) (string, bool) {
	dir := planfs.DirFromContext(ctx)
	if dir == "" {
		return "", false
	}
	slug, err := planfs.Slug(t.Path)
	if err != nil {
		return "", false
	}
	return planfs.Path(dir, slug), true
}

func init() {
	resource.Register(&Handler{})
}
