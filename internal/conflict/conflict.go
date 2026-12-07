// Package conflict scans merge-conflict markers and keeps the blocks a Read
// registered, so conflict:// can address them without re-reading the file. The
// registry is bound to the tool context; the process-wide default serves hosts
// that bind nothing. It imports only the standard library so the reader, the
// router, and the hosts can share it.
package conflict

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Block is one merge-conflict hunk. Line numbers are 1-based file lines.
type Block struct {
	ID            int
	File          string
	StartLine     int // the <<<<<<< marker
	SeparatorLine int // the ======= marker
	EndLine       int // the >>>>>>> marker
	Ours          []string
	Theirs        []string
	Base          []string // diff3 common ancestor; empty for a 2-way conflict
}

// Scan finds the complete conflict blocks in lines, which are the file's lines
// starting at line 1. An unterminated block is ignored: its sides are not
// trustworthy.
func Scan(file string, lines []string) []Block {
	var blocks []Block
	for i := 0; i < len(lines); i++ {
		if !isMarker(lines[i], "<<<<<<<") {
			continue
		}
		block, end, ok := scanBlock(file, lines, i)
		if !ok {
			continue
		}
		blocks = append(blocks, block)
		i = end
	}
	return blocks
}

func scanBlock(file string, lines []string, start int) (Block, int, bool) {
	block := Block{File: file, StartLine: start + 1}
	separator := 0
	inBase := false
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		switch {
		case isMarker(line, "<<<<<<<"):
			// A nested opener means this block never terminated; let Scan
			// start over at the inner marker.
			return Block{}, 0, false
		case separator == 0 && isMarker(line, "|||||||"):
			inBase = true
		case separator == 0 && isMarker(line, "======="):
			separator = i + 1
		case separator > 0 && isMarker(line, ">>>>>>>"):
			block.SeparatorLine = separator
			block.EndLine = i + 1
			return block, i, true
		case separator > 0:
			block.Theirs = append(block.Theirs, line)
		case inBase:
			block.Base = append(block.Base, line)
		default:
			block.Ours = append(block.Ours, line)
		}
	}
	return Block{}, 0, false
}

// isMarker reports whether line opens a conflict marker.
func isMarker(line, marker string) bool {
	return strings.HasPrefix(line, marker)
}

// Registry holds the conflict blocks the session's reads registered.
type Registry struct {
	mu     sync.Mutex
	blocks map[int]Block
	nextID int
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{blocks: make(map[int]Block)}
}

// Register stores a file's blocks and returns them with their ids. Re-reading a
// file keeps the id a block already had for the same start line, so a
// conflict://<id> the model saw stays valid; this file's stale blocks are
// dropped.
func (r *Registry) Register(file string, blocks []Block) []Block {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.blocks == nil {
		r.blocks = make(map[int]Block)
	}
	existing := make(map[int]int, len(r.blocks))
	for id, block := range r.blocks {
		if block.File == file {
			existing[block.StartLine] = id
			delete(r.blocks, id)
		}
	}
	registered := make([]Block, 0, len(blocks))
	for _, block := range blocks {
		id, ok := existing[block.StartLine]
		if !ok {
			r.nextID++
			id = r.nextID
		}
		block.ID = id
		block.File = file
		r.blocks[id] = block
		registered = append(registered, block)
	}
	return registered
}

// Get returns one registered block.
func (r *Registry) Get(id int) (Block, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	block, ok := r.blocks[id]
	return block, ok
}

// List returns every registered block ordered by id.
func (r *Registry) List() []Block {
	r.mu.Lock()
	blocks := make([]Block, 0, len(r.blocks))
	for _, block := range r.blocks {
		blocks = append(blocks, block)
	}
	r.mu.Unlock()
	sort.Slice(blocks, func(i, j int) bool { return blocks[i].ID < blocks[j].ID })
	return blocks
}

// Reset drops every block and restarts the ids, so ids never cross sessions.
func (r *Registry) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.blocks = make(map[int]Block)
	r.nextID = 0
}

var defaultRegistry = NewRegistry()

// Default returns the process-wide registry.
func Default() *Registry { return defaultRegistry }

type registryKey struct{}

// WithRegistry binds a registry to the tool context.
func WithRegistry(ctx context.Context, registry *Registry) context.Context {
	return context.WithValue(ctx, registryKey{}, registry)
}

// FromContext returns the bound registry, or the default one when the context
// carries none.
func FromContext(ctx context.Context) *Registry {
	if registry, ok := ctx.Value(registryKey{}).(*Registry); ok && registry != nil {
		return registry
	}
	return defaultRegistry
}

// Summary names the blocks in one note line for a read output.
func Summary(blocks []Block) string {
	if len(blocks) == 0 {
		return ""
	}
	refs := make([]string, len(blocks))
	for i, block := range blocks {
		refs[i] = fmt.Sprintf("conflict://%d", block.ID)
	}
	unit := "blocks"
	if len(blocks) == 1 {
		unit = "block"
	}
	return fmt.Sprintf("conflicts: %d %s — %s", len(blocks), unit, strings.Join(refs, ", "))
}
