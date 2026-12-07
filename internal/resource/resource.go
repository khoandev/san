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
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// FileScheme is the scheme of a plain path. Every string without "://" is a
// file target, so existing file reads keep their old spelling.
const FileScheme = "file"

// readOnlySelectorMessage is the refusal for a write or edit on a target that
// carries a read selector.
const readOnlySelectorMessage = "selectors are read-only; remove ?meta, ?ifVersion, or #L"

// Target is a parsed resource reference.
type Target struct {
	Scheme    string     // lower-case RFC 3986 scheme; FileScheme for a plain path
	Path      string     // percent-decoded path, without recognized selectors
	Raw       string     // the input as the caller wrote it
	Fragment  string     // recognized line-range fragment without "#"
	Query     url.Values // recognized control query: meta, ifVersion
	LineStart int        // 1-based; 0 when absent
	LineEnd   int        // 1-based inclusive; 0 when absent
}

// HasSelector reports whether the target carries a recognized read selector.
func (t Target) HasSelector() bool {
	return t.Fragment != "" || len(t.Query) > 0
}

// SelectorError reports an invalid line range. A target without a selector, or
// with a valid one, returns nil.
func (t Target) SelectorError() error {
	if t.LineStart > 0 && t.LineEnd < t.LineStart {
		return fmt.Errorf("invalid line range: #%s", t.Fragment)
	}
	return nil
}

// ApplyOptions folds a recognized line range into the read window.
func (t Target) ApplyOptions(opts ReadOptions) ReadOptions {
	if t.LineStart <= 0 {
		return opts
	}
	return ReadOptions{Offset: t.LineStart, Limit: t.LineEnd - t.LineStart + 1}
}

// StripSelectors removes only recognized control selectors. It leaves every
// other fragment and query in the string.
func StripSelectors(raw string) string {
	base, _ := splitSelectors(raw)
	return base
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
// Recognized selectors are resolved here: a conditional read and metadata are
// served from a stat, and a line range becomes the read window.
func (r *Router) Read(ctx context.Context, raw string, opts ReadOptions) (*Document, error) {
	t := Parse(raw)
	if err := t.SelectorError(); err != nil {
		return nil, err
	}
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
	if version, ok := t.Query["ifVersion"]; ok {
		return r.conditionalRead(ctx, t, version[0], h, reader, opts)
	}
	if _, ok := t.Query["meta"]; ok {
		return r.metadataDocument(ctx, t, h), nil
	}
	opts = t.ApplyOptions(opts)
	if cache := CacheFromContext(ctx); cache != nil {
		if key, ok := cacheKey(ctx, t, h, opts); ok {
			if doc, hit := cache.Get(key); hit {
				return doc, nil
			}
			doc, err := reader.Read(ctx, t, opts)
			if err != nil {
				return nil, err
			}
			cache.Put(key, doc)
			return doc, nil
		}
	}
	return reader.Read(ctx, t, opts)
}

// conditionalRead answers ?ifVersion from a stat and falls through to the
// handler only when the backing file changed.
func (r *Router) conditionalRead(ctx context.Context, t Target, version string, h Handler, reader Reader, opts ReadOptions) (*Document, error) {
	locator, ok := h.(Locator)
	if !ok {
		return nil, fmt.Errorf("conditional read is not supported for %s://", t.Scheme)
	}
	backing, ok := locator.Locate(ctx, t)
	if !ok || backing == "" {
		return nil, fmt.Errorf("cannot stat %s: resource has no backing file", t.Path)
	}
	info, err := os.Stat(backing)
	if err != nil {
		return nil, fmt.Errorf("cannot stat %s: %w", backing, err)
	}
	if versionOf(info) == version {
		return &Document{
			Path:     t.Raw,
			Text:     "unchanged: " + t.Raw + " (version " + version + ")",
			FilePath: backing,
			Observed: true,
		}, nil
	}
	return reader.Read(ctx, t, opts)
}

// metadataDocument renders ?meta from the handler's description, policy and
// backing stat. A stat failure omits size and version; it does not fail the
// metadata read.
func (r *Router) metadataDocument(ctx context.Context, t Target, h Handler) *Document {
	policy := r.Policy(t.Scheme)
	lines := []string{
		"resource: " + t.Raw,
		"scheme: " + t.Scheme,
		"path: " + t.Path,
		"read: " + accessName(policy.Read),
		"write: " + accessName(policy.Write),
		"description: " + strings.TrimSpace(h.Describe()),
	}
	if locator, ok := h.(Locator); ok {
		if backing, located := locator.Locate(ctx, t); located && backing != "" {
			if info, err := os.Stat(backing); err == nil {
				lines = append(lines, fmt.Sprintf("size: %d", info.Size()), "version: "+versionOf(info))
			}
		}
	}
	return &Document{Path: t.Raw, Text: strings.Join(lines, "\n")}
}

// cacheKey names one cached document. Only a handler that names a backing file
// can be cached; the on-disk version makes a changed file miss.
func cacheKey(ctx context.Context, t Target, h Handler, opts ReadOptions) (string, bool) {
	locator, ok := h.(Locator)
	if !ok {
		return "", false
	}
	backing, ok := locator.Locate(ctx, t)
	if !ok || backing == "" {
		return "", false
	}
	backing = filepath.Clean(backing)
	info, err := os.Stat(backing)
	if err != nil {
		return "", false
	}
	return t.Scheme + "\x00" + backing + "\x00" + versionOf(info) + "\x00" +
		strconv.Itoa(opts.Offset) + "\x00" + strconv.Itoa(opts.Limit), true
}

// versionOf is the change token for a backing file. mtime plus size avoids the
// full read that metadata and conditional reads exist to skip.
func versionOf(info os.FileInfo) string {
	return fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
}

func accessName(a Access) string {
	switch a {
	case AccessPrompt:
		return "prompt"
	case AccessDeny:
		return "deny"
	default:
		return "allow"
	}
}

// Write dispatches a write to the scheme's writer.
func (r *Router) Write(ctx context.Context, raw, content string) (*Document, error) {
	t := Parse(raw)
	if t.HasSelector() {
		return nil, errors.New(readOnlySelectorMessage)
	}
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
// the separator still resolves as a file. Recognized selectors are removed from
// Path only: Raw stays exactly as the caller wrote it.
func Parse(raw string) Target {
	t := Target{Raw: raw}
	base, selectors := splitSelectors(raw)
	scheme, rest, ok := strings.Cut(base, "://")
	if !ok || !validScheme(scheme) {
		t.Scheme = FileScheme
		t.Path = base
	} else {
		t.Scheme = strings.ToLower(scheme)
		if t.Scheme == FileScheme {
			t.Path = filePath(base)
		} else {
			path, err := url.PathUnescape(rest)
			if err != nil {
				path = rest
			}
			t.Path = path
		}
	}
	t.Fragment = selectors.fragment
	t.Query = selectors.query
	t.LineStart = selectors.lineStart
	t.LineEnd = selectors.lineEnd
	return t
}

// selectorParts holds the recognized suffix of a raw target.
type selectorParts struct {
	fragment  string
	query     url.Values
	lineStart int
	lineEnd   int
}

// splitSelectors removes recognized trailing selectors. An unrecognized
// fragment or query stays in the returned base, which preserves paths and URLs
// that happen to contain "#" or "?".
func splitSelectors(raw string) (string, selectorParts) {
	var parts selectorParts
	base := raw
	if i := strings.LastIndexByte(base, '#'); i >= 0 {
		if start, end, ok := parseLineRange(base[i+1:]); ok {
			parts.fragment = base[i+1:]
			parts.lineStart, parts.lineEnd = start, end
			base = base[:i]
		}
	}
	if i := strings.LastIndexByte(base, '?'); i >= 0 {
		if values, ok := parseControlQuery(base[i+1:]); ok {
			parts.query = values
			base = base[:i]
		}
	}
	return base, parts
}

// parseLineRange parses L2 and L2-L4. A start of 0 clamps to 1.
func parseLineRange(fragment string) (start, end int, ok bool) {
	rest, found := strings.CutPrefix(fragment, "L")
	if !found || rest == "" {
		return 0, 0, false
	}
	if first, second, ranged := strings.Cut(rest, "-L"); ranged {
		start, ok = parseDigits(first)
		if !ok {
			return 0, 0, false
		}
		end, ok = parseDigits(second)
		if !ok {
			return 0, 0, false
		}
		if start == 0 {
			start = 1
		}
		return start, end, true
	}
	start, ok = parseDigits(rest)
	if !ok {
		return 0, 0, false
	}
	if start == 0 {
		start = 1
	}
	return start, start, true
}

func parseDigits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseControlQuery accepts only ?meta and ?ifVersion=<one value>. Validation
// runs without allocating so a selector-free URI parse stays allocation-free.
func parseControlQuery(query string) (url.Values, bool) {
	if query == "" {
		return nil, false
	}
	versions := 0
	for rest := query; ; {
		pair, next, more := strings.Cut(rest, "&")
		if pair != "" {
			key, _, _ := strings.Cut(pair, "=")
			switch key {
			case "meta":
			case "ifVersion":
				versions++
				if versions > 1 {
					return nil, false
				}
			default:
				return nil, false
			}
		}
		if !more {
			break
		}
		rest = next
	}
	values := url.Values{}
	for rest := query; ; {
		pair, next, more := strings.Cut(rest, "&")
		if pair != "" {
			key, value, _ := strings.Cut(pair, "=")
			values[key] = append(values[key], value)
		}
		if !more {
			break
		}
		rest = next
	}
	if len(values) == 0 || len(values["ifVersion"]) > 1 {
		return nil, false
	}
	return values, true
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
