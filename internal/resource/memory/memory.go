// Package memory exposes the Auto Memory store as memory:// targets. The store
// is injected into the tool context so the handler stays stateless and a host
// that runs without Auto Memory simply reads "auto memory is off".
package memory

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/genai-io/san/internal/core/system"
	"github.com/genai-io/san/internal/resource"
)

// maxNoteBytes caps one memory note read.
const maxNoteBytes = 64 * 1024

// Handler is the memory:// capability.
type Handler struct{}

func (h *Handler) Schemes() []string { return []string{"memory"} }
func (h *Handler) Describe() string  { return "auto-memory notes (memory://, memory://<note>.md)" }
func (h *Handler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *Handler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	store := StoreFromContext(ctx)
	if store.Off() {
		return nil, fmt.Errorf("auto memory is off")
	}

	if t.Path == "" {
		entries, err := os.ReadDir(string(store))
		if err != nil {
			if os.IsNotExist(err) {
				return &resource.Document{Path: "memory://"}, nil
			}
			return nil, err
		}
		var names []string
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() || name == system.AutoMemoryIndexName || !strings.HasSuffix(name, ".md") {
				continue
			}
			names = append(names, name)
		}
		return &resource.Document{Path: "memory://", Text: strings.Join(names, "\n")}, nil
	}

	name := t.Path
	if strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return nil, fmt.Errorf("%q is not a memory note", name)
	}
	if !strings.HasSuffix(name, ".md") {
		return nil, fmt.Errorf("%q is not a memory note (notes end with .md)", name)
	}
	path := filepath.Join(string(store), name)
	if !store.Contains(path) {
		return nil, fmt.Errorf("%q is not a memory note", name)
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular memory note: %s", name)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxNoteBytes+1))
	if err != nil {
		return nil, err
	}
	doc := &resource.Document{
		Path:     "memory://" + name,
		FilePath: path,
		Size:     info.Size(),
	}
	if len(data) > maxNoteBytes {
		data = data[:maxNoteBytes]
		doc.Truncated = true
	}
	doc.Text = string(data)
	return doc, nil
}

type storeKey struct{}

// WithStore binds the session's Auto Memory store to the tool context.
func WithStore(ctx context.Context, store system.MemoryStore) context.Context {
	return context.WithValue(ctx, storeKey{}, store)
}

// StoreFromContext returns the bound store; the zero value means off.
func StoreFromContext(ctx context.Context) system.MemoryStore {
	store, _ := ctx.Value(storeKey{}).(system.MemoryStore)
	return store
}

func init() {
	resource.Register(&Handler{})
}
