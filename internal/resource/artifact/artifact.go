// Package artifact exposes persisted tool results as artifact://<call-id>
// targets. The session store owns the blobs; this handler only resolves one
// call ID inside the caller's current session.
package artifact

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/san/internal/task"
)

// maxArtifactBytes caps one artifact read. Persisted results larger than this
// are rare; the document reports the truncation instead of streaming unbounded
// bytes into the context.
const maxArtifactBytes = 5 << 20

// Handler is the artifact:// capability.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"artifact"} }
func (h *Handler) Describe() string {
	return "full tool output persisted from a preview (artifact://<call-id>)"
}

// Policy refuses writes: a persisted tool result is evidence, not a document
// the model may replace.
func (h *Handler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	sessionID := task.SessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, fmt.Errorf("artifact:// requires a session")
	}
	cwd := resource.CWD(ctx)
	if cwd == "" {
		return nil, fmt.Errorf("artifact:// requires a working directory")
	}
	store, err := session.OpenStore(ctx, cwd)
	if err != nil {
		return nil, err
	}
	defer func() { _ = store.Close() }()

	if t.Path == "" {
		ids, err := store.ListToolResults(sessionID)
		if err != nil {
			return nil, err
		}
		return &resource.Document{Path: "artifact://", Text: strings.Join(ids, "\n")}, nil
	}

	path, err := store.ToolResultPath(sessionID, t.Path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("tool result not found: artifact://%s", t.Path)
		}
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxArtifactBytes+1))
	if err != nil {
		return nil, err
	}
	doc := &resource.Document{
		Path:     "artifact://" + t.Path,
		FilePath: path,
		Size:     int64(len(data)),
	}
	if len(data) > maxArtifactBytes {
		data = data[:maxArtifactBytes]
		doc.Size = maxArtifactBytes
		doc.Truncated = true
	}
	doc.Text = string(data)
	return doc, nil
}

// Locate names the blob behind a call ID, so metadata can stat it.
func (h *Handler) Locate(ctx context.Context, t resource.Target) (string, bool) {
	sessionID := task.SessionIDFromContext(ctx)
	cwd := resource.CWD(ctx)
	if sessionID == "" || cwd == "" || t.Path == "" {
		return "", false
	}
	store, err := session.OpenStore(ctx, cwd)
	if err != nil {
		return "", false
	}
	defer func() { _ = store.Close() }()
	path, err := store.ToolResultPath(sessionID, t.Path)
	if err != nil {
		return "", false
	}
	return path, true
}

func init() {
	resource.Register(&Handler{})
}
