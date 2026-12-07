// Package local exposes the session scratch directory as local:// targets:
// bare lists the tree, a directory path lists it, and a file path reads or
// writes it. The directory is injected into the tool context, so the handler
// stays stateless and a host without a session says so plainly.
package local

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/genai-io/san/internal/infra/atomicfile"
	"github.com/genai-io/san/internal/localfs"
	"github.com/genai-io/san/internal/resource"
)

// maxFileBytes caps one scratch-file read.
const maxFileBytes = 1024 * 1024

// Handler is the local:// capability.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"local"} }
func (h *Handler) Describe() string  { return "session scratch space (read/write <path>)" }

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	root := localfs.DirFromContext(ctx)
	if root == "" {
		return nil, fmt.Errorf("local:// requires a session")
	}
	if t.Path == "" {
		names, err := localfs.List(root)
		if err != nil {
			return nil, err
		}
		return &resource.Document{Path: "local://", Text: strings.Join(names, "\n")}, nil
	}

	path, err := localfs.Resolve(root, t.Path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("file not found: local://%s", t.Path)
		}
		return nil, err
	}
	if info.IsDir() {
		names, err := localfs.List(path)
		if err != nil {
			return nil, err
		}
		return &resource.Document{Path: "local://" + t.Path, Text: strings.Join(names, "\n")}, nil
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: local://%s", t.Path)
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	header := make([]byte, 512)
	n, _ := file.Read(header)
	if n > 0 && bytes.IndexByte(header[:n], 0) >= 0 {
		return &resource.Document{
			Path:     "local://" + t.Path + " (binary)",
			FilePath: path,
			Observed: true,
			Text:     "Binary file detected: local://" + t.Path,
			Size:     info.Size(),
		}, nil
	}
	if _, err := file.Seek(0, 0); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	doc := &resource.Document{
		Path:     "local://" + t.Path,
		FilePath: path,
		Observed: true,
		Size:     info.Size(),
	}
	if len(data) > maxFileBytes {
		data = data[:maxFileBytes]
		doc.Truncated = true
	}
	doc.Text = string(data)
	return doc, nil
}

func (h *Handler) Write(ctx context.Context, t resource.Target, content string) (*resource.Document, error) {
	root := localfs.DirFromContext(ctx)
	if root == "" {
		return nil, fmt.Errorf("local:// requires a session")
	}
	if t.Path == "" {
		return nil, fmt.Errorf("local:// needs a file path to write")
	}
	path, err := localfs.Resolve(root, t.Path)
	if err != nil {
		return nil, err
	}
	if err := atomicfile.WriteFile(path, []byte(content), 0o644); err != nil {
		return nil, fmt.Errorf("failed to write file: %w", err)
	}
	return &resource.Document{Path: "local://" + t.Path, FilePath: path, Observed: true, Text: content}, nil
}

func (h *Handler) Locate(ctx context.Context, t resource.Target) (string, bool) {
	root := localfs.DirFromContext(ctx)
	if root == "" || t.Path == "" {
		return "", false
	}
	path, err := localfs.Resolve(root, t.Path)
	if err != nil {
		return "", false
	}
	return path, true
}

func init() {
	resource.Register(&Handler{})
}
