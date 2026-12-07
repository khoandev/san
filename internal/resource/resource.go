// Package resource is the single registry for the schemes the agent can read
// and write: plain file paths, file://, http(s)://, and the internal skill,
// plan, memory and agent namespaces. Capability is the interface a handler
// implements; policy says whether the scheme may be touched without asking.
//
// Handlers are stateless and read on demand, so a scheme can be registered from
// its owner's init() and the router never holds a cache of resource content.
// Describe output is sorted and deterministic: it is embedded in tool schemas,
// which sit at the prompt prefix and must stay byte-identical between turns.
package resource

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// FileScheme is the scheme of a plain path. Every string without "://" is a
// file target, so existing file reads keep their old spelling.
const FileScheme = "file"

// Target is a parsed resource reference.
type Target struct {
	Scheme string // lower-case RFC 3986 scheme; FileScheme for a plain path
	Path   string // percent-decoded path, or the raw string for a plain path
	Raw    string // the input as the caller wrote it
}

// Line is one line of a structured document.
type Line struct {
	Number int
	Text   string
}

// Document is one read or written resource. A handler fills only the fields it
// can observe: a web page has StatusCode, a file has Lines and FilePath.
type Document struct {
	Path       string // display target, e.g. "https://host/x" or "/abs/file"
	FilePath   string // backing file, empty when none
	Observed   bool   // participates in the read-before-write contract
	Text       string
	Lines      []Line
	Note       string
	Size       int64
	Truncated  bool
	StatusCode int
	TotalLines int // lines scanned by a paged reader, for the file hook payload
}

// ReadOptions keeps the file-shaped paging knobs. Handlers that do not page
// ignore them.
type ReadOptions struct {
	Offset int
	Limit  int
}

// Handler is the minimum a scheme owner registers.
type Handler interface {
	Schemes() []string
	Describe() string
}

// Reader is a handler that can produce a document.
type Reader interface {
	Handler
	Read(ctx context.Context, t Target, opts ReadOptions) (*Document, error)
}

// Writer is a handler that can replace a document.
type Writer interface {
	Handler
	Write(ctx context.Context, t Target, content string) (*Document, error)
}

// Locator resolves a scheme target to the file that backs it, for tools that
// must stat or diff before writing.
type Locator interface {
	Handler
	Locate(ctx context.Context, t Target) (string, bool)
}

// Access is the per-scheme authorization level.
type Access int

const (
	// AccessAllow needs no scheme-level confirmation.
	AccessAllow Access = iota
	// AccessPrompt asks the user before the operation runs.
	AccessPrompt
	// AccessDeny refuses the operation outright.
	AccessDeny
)

// Policy is a handler's read and write authorization.
type Policy struct {
	Read  Access
	Write Access
}

// Guarded is a handler that overrides the default allow policy.
type Guarded interface {
	Policy() Policy
}

// Router dispatches a raw target to the handler that owns its scheme.
type Router struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

// NewRouter creates an empty router. Hosts and tests may build their own;
// Default is the process-wide one the tools use.
func NewRouter() *Router {
	return &Router{handlers: make(map[string]Handler)}
}

// Register binds every scheme the handler declares.
func (r *Router) Register(h Handler) {
	if h == nil {
		return
	}
	schemes := h.Schemes()
	if len(schemes) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, scheme := range schemes {
		scheme = strings.ToLower(strings.TrimSpace(scheme))
		if !validScheme(scheme) {
			continue
		}
		r.handlers[scheme] = h
	}
}

// Unregister removes a scheme. It is meant for test cleanup and host overrides.
func (r *Router) Unregister(scheme string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.handlers, strings.ToLower(scheme))
}

// Handler returns the handler for a scheme.
func (r *Router) Handler(scheme string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[strings.ToLower(scheme)]
	return h, ok
}

// Policy returns the scheme's authorization, defaulting to allow when the
// handler is unknown or unguarded.
func (r *Router) Policy(scheme string) Policy {
	h, ok := r.Handler(scheme)
	if !ok {
		return Policy{}
	}
	if guarded, ok := h.(Guarded); ok {
		return guarded.Policy()
	}
	return Policy{}
}

// Read dispatches a read to the scheme's reader. A handler without Reader is
// not readable; a denied read is refused before the handler sees the target.
func (r *Router) Read(ctx context.Context, raw string, opts ReadOptions) (*Document, error) {
	t := Parse(raw)
	h, ok := r.Handler(t.Scheme)
	if !ok {
		return nil, fmt.Errorf("unknown resource scheme %q", t.Scheme)
	}
	reader, ok := h.(Reader)
	if !ok {
		return nil, fmt.Errorf("%s:// is not readable", t.Scheme)
	}
	if r.Policy(t.Scheme).Read == AccessDeny {
		return nil, fmt.Errorf("%s:// is not readable", t.Scheme)
	}
	return reader.Read(ctx, t, opts)
}

// Write dispatches a write to the scheme's writer.
func (r *Router) Write(ctx context.Context, raw, content string) (*Document, error) {
	t := Parse(raw)
	h, ok := r.Handler(t.Scheme)
	if !ok {
		return nil, fmt.Errorf("unknown resource scheme %q", t.Scheme)
	}
	writer, ok := h.(Writer)
	if !ok {
		return nil, fmt.Errorf("%s:// is not writable", t.Scheme)
	}
	if r.Policy(t.Scheme).Write == AccessDeny {
		return nil, fmt.Errorf("%s:// is not writable", t.Scheme)
	}
	return writer.Write(ctx, t, content)
}

// Locate resolves a raw target to its backing file.
func (r *Router) Locate(ctx context.Context, raw string) (string, bool) {
	t := Parse(raw)
	h, ok := r.Handler(t.Scheme)
	if !ok {
		return "", false
	}
	locator, ok := h.(Locator)
	if !ok {
		return "", false
	}
	return locator.Locate(ctx, t)
}

// Schemes returns every registered scheme, sorted.
func (r *Router) Schemes() []string {
	r.mu.RLock()
	schemes := make([]string, 0, len(r.handlers))
	for scheme := range r.handlers {
		schemes = append(schemes, scheme)
	}
	r.mu.RUnlock()
	slices.Sort(schemes)
	return schemes
}

// Describe renders the scheme catalogue embedded in tool schemas. Handlers are
// deduplicated (http and https share one line) and sorted by scheme so the
// prompt prefix does not change between turns.
func (r *Router) Describe() string {
	r.mu.RLock()
	byDesc := make(map[string][]string, len(r.handlers))
	for scheme, h := range r.handlers {
		desc := strings.TrimSpace(h.Describe())
		if desc == "" {
			continue
		}
		byDesc[desc] = append(byDesc[desc], scheme)
	}
	r.mu.RUnlock()

	lines := make([]string, 0, len(byDesc))
	for desc, schemes := range byDesc {
		slices.Sort(schemes)
		schemes = slices.Compact(schemes)
		labels := make([]string, len(schemes))
		for i, scheme := range schemes {
			labels[i] = scheme + "://"
		}
		lines = append(lines, "- "+strings.Join(labels, ", ")+": "+desc)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

var defaultRouter = NewRouter()

// Default returns the process-wide router.
func Default() *Router { return defaultRouter }

// Register binds a handler on the process-wide router.
func Register(h Handler) { defaultRouter.Register(h) }

type cwdKey struct{}

// WithCWD carries the call's working directory so a handler can resolve
// relative paths without a second parameter.
func WithCWD(ctx context.Context, cwd string) context.Context {
	return context.WithValue(ctx, cwdKey{}, cwd)
}

// CWD returns the working directory carried by ctx.
func CWD(ctx context.Context) string {
	cwd, _ := ctx.Value(cwdKey{}).(string)
	return cwd
}

// Parse splits a raw target on "://". A string without it is a plain file path;
// an invalid scheme is treated the same way so a path that happens to contain
// the separator still resolves as a file.
func Parse(raw string) Target {
	t := Target{Raw: raw}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok || !validScheme(scheme) {
		t.Scheme = FileScheme
		t.Path = raw
		return t
	}
	t.Scheme = strings.ToLower(scheme)
	if t.Scheme == FileScheme {
		t.Path = filePath(raw)
		return t
	}
	path, err := url.PathUnescape(rest)
	if err != nil {
		path = rest
	}
	t.Path = path
	return t
}

// validScheme is RFC 3986: ALPHA *( ALPHA / DIGIT / "+" / "-" / "." ).
func validScheme(scheme string) bool {
	if scheme == "" {
		return false
	}
	for i, r := range scheme {
		switch {
		case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z':
		case i > 0 && ('0' <= r && r <= '9' || r == '+' || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return true
}

// filePath normalizes a file:// URL to the path the OS understands:
// file:///C:/x becomes C:/x, file://host/path becomes host/path, and
// file:///abs stays /abs.
func filePath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.TrimPrefix(raw, "file://")
	}
	path := u.Path
	if u.Host != "" {
		if path == "" {
			return u.Host
		}
		return u.Host + "/" + strings.TrimPrefix(path, "/")
	}
	if isDrivePath(path) {
		return path[1:]
	}
	return path
}

// isDrivePath reports whether path is "/C:/..." or "/C:\...".
func isDrivePath(path string) bool {
	if len(path) < 3 || path[0] != '/' || path[2] != ':' {
		return false
	}
	c := path[1]
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}
