package resource

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		raw    string
		scheme string
		path   string
	}{
		{"/tmp/notes.txt", FileScheme, "/tmp/notes.txt"},
		{"relative/file.go", FileScheme, "relative/file.go"},
		{`C:\Users\me\file.go`, FileScheme, `C:\Users\me\file.go`},
		{"C:/Users/me/file.go", FileScheme, "C:/Users/me/file.go"},
		{"file:///tmp/a%20b.txt", FileScheme, "/tmp/a b.txt"},
		{"file:///C:/work/file.go", FileScheme, "C:/work/file.go"},
		{"file://host/share/file.go", FileScheme, "host/share/file.go"},
		{"file:///abs/file.go", FileScheme, "/abs/file.go"},
		{"https://example.com/a%20b?x=1", "https", "example.com/a b?x=1"},
		{"HTTP://example.com/", "http", "example.com/"},
		{"skill://git:commit/references/a.md", "skill", "git:commit/references/a.md"},
		{"plan://ship", "plan", "ship"},
		{"memory://notes.md", "memory", "notes.md"},
		{"agent://reviewer", "agent", "reviewer"},
		{"unknown://x", "unknown", "x"},
		{"1bad://x", FileScheme, "1bad://x"},
		{"not_a_scheme://x", FileScheme, "not_a_scheme://x"},
		{"", FileScheme, ""},
	}
	for _, tt := range tests {
		got := Parse(tt.raw)
		if got.Scheme != tt.scheme || got.Path != tt.path || got.Raw != tt.raw {
			t.Errorf("Parse(%q) = %+v, want scheme %q path %q", tt.raw, got, tt.scheme, tt.path)
		}
	}
}

func TestParseEncodedPathFailureFallsBack(t *testing.T) {
	got := Parse("skill://a%zz")
	if got.Scheme != "skill" || got.Path != "a%zz" {
		t.Errorf("Parse(invalid escape) = %+v, want the raw path", got)
	}
}

type stubHandler struct {
	schemes []string
	desc    string
	policy  *Policy
	read    *Document
	readErr error
	write   *Document
	locate  string
	located bool
}

func (h *stubHandler) Schemes() []string { return h.schemes }
func (h *stubHandler) Describe() string  { return h.desc }
func (h *stubHandler) Policy() Policy {
	if h.policy == nil {
		return Policy{}
	}
	return *h.policy
}
func (h *stubHandler) Read(context.Context, Target, ReadOptions) (*Document, error) {
	return h.read, h.readErr
}
func (h *stubHandler) Write(context.Context, Target, string) (*Document, error) {
	return h.write, nil
}
func (h *stubHandler) Locate(context.Context, Target) (string, bool) { return h.locate, h.located }

type readOnlyHandler struct{ schemes []string }

func (h *readOnlyHandler) Schemes() []string { return h.schemes }
func (h *readOnlyHandler) Describe() string  { return "" }
func (h *readOnlyHandler) Read(context.Context, Target, ReadOptions) (*Document, error) {
	return &Document{Text: "ok"}, nil
}

func TestRouterDispatch(t *testing.T) {
	r := NewRouter()
	h := &stubHandler{
		schemes: []string{"demo"},
		read:    &Document{Text: "body"},
		write:   &Document{Text: "written"},
		locate:  "/tmp/backing",
		located: true,
	}
	r.Register(h)

	doc, err := r.Read(context.Background(), "demo://thing", ReadOptions{Offset: 2, Limit: 3})
	if err != nil || doc.Text != "body" {
		t.Fatalf("Read = %+v, %v", doc, err)
	}
	doc, err = r.Write(context.Background(), "demo://thing", "new")
	if err != nil || doc.Text != "written" {
		t.Fatalf("Write = %+v, %v", doc, err)
	}
	if path, ok := r.Locate(context.Background(), "demo://thing"); !ok || path != "/tmp/backing" {
		t.Fatalf("Locate = %q, %v", path, ok)
	}
	if got := r.Schemes(); len(got) != 1 || got[0] != "demo" {
		t.Fatalf("Schemes = %v", got)
	}
}

func TestRouterCapabilityErrors(t *testing.T) {
	r := NewRouter()
	r.Register(&readOnlyHandler{schemes: []string{"readonly"}})

	if _, err := r.Read(context.Background(), "readonly://x", ReadOptions{}); err != nil {
		t.Fatalf("Read: %v", err)
	}
	_, err := r.Write(context.Background(), "readonly://x", "content")
	if err == nil || err.Error() != "readonly:// is not writable" {
		t.Fatalf("Write error = %v", err)
	}
	if _, err := r.Read(context.Background(), "missing://x", ReadOptions{}); err == nil || !strings.Contains(err.Error(), "unknown resource scheme") {
		t.Fatalf("unknown scheme error = %v", err)
	}
}

func TestRouterPolicy(t *testing.T) {
	r := NewRouter()
	readDeny := &stubHandler{schemes: []string{"deny"}, policy: &Policy{Read: AccessDeny, Write: AccessAllow}}
	r.Register(readDeny)
	r.Register(&readOnlyHandler{schemes: []string{"plain"}})

	if got := r.Policy("deny"); got.Read != AccessDeny {
		t.Fatalf("Policy(deny).Read = %v", got.Read)
	}
	if got := r.Policy("plain"); got != (Policy{}) {
		t.Fatalf("Policy(plain) = %+v", got)
	}
	if _, err := r.Read(context.Background(), "deny://x", ReadOptions{}); err == nil || err.Error() != "deny:// is not readable" {
		t.Fatalf("policy-denied read error = %v", err)
	}
}

func TestDescribeIsStableAndSorted(t *testing.T) {
	build := func(order []Handler) string {
		r := NewRouter()
		for _, h := range order {
			r.Register(h)
		}
		return r.Describe()
	}
	webHandler := &stubHandler{schemes: []string{"http", "https"}, desc: "fetch a web page as markdown"}
	skill := &stubHandler{schemes: []string{"skill"}, desc: "skill instructions and reference files"}
	plan := &stubHandler{schemes: []string{"plan"}, desc: "session plan files"}

	want := "- http://, https://: fetch a web page as markdown\n" +
		"- plan://: session plan files\n" +
		"- skill://: skill instructions and reference files"
	if got := build([]Handler{skill, webHandler, plan}); got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
	if got := build([]Handler{plan, skill, webHandler}); got != want {
		t.Errorf("Describe(reordered) = %q, want %q", got, want)
	}
	if got := build([]Handler{webHandler}); strings.Count(got, "\n") != 0 {
		t.Errorf("Describe deduplicated = %q", got)
	}
}

func TestCWD(t *testing.T) {
	ctx := WithCWD(context.Background(), "/work")
	if got := CWD(ctx); got != "/work" {
		t.Fatalf("CWD = %q", got)
	}
	if got := CWD(context.Background()); got != "" {
		t.Fatalf("CWD(empty) = %q", got)
	}
}

func TestHandlerErrorPassesThrough(t *testing.T) {
	want := errors.New("boom")
	r := NewRouter()
	r.Register(&stubHandler{schemes: []string{"fail"}, readErr: want})
	if _, err := r.Read(context.Background(), "fail://x", ReadOptions{}); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestParseSelectors(t *testing.T) {
	tests := []struct {
		raw       string
		path      string
		fragment  string
		lineStart int
		lineEnd   int
		meta      bool
		version   string
	}{
		{"notes.txt#L2-L4", "notes.txt", "L2-L4", 2, 4, false, ""},
		{"./notes.txt#L5", "./notes.txt", "L5", 5, 5, false, ""},
		{"https://host/a?x=1", "host/a?x=1", "", 0, 0, false, ""},
		{"https://host/a?meta", "host/a", "", 0, 0, true, ""},
		{"plan://ship?ifVersion=12-34#L2-L3", "ship", "L2-L3", 2, 3, false, "12-34"},
		{"plan://ship?ifVersion=1&ifVersion=2", "ship?ifVersion=1&ifVersion=2", "", 0, 0, false, ""},
		{"plan://ship?meta&x=1", "ship?meta&x=1", "", 0, 0, false, ""},
		{"notes.txt#section", "notes.txt#section", "", 0, 0, false, ""},
		{"notes.txt#L0", "notes.txt", "L0", 1, 1, false, ""},
		{"notes.txt#L5-L3", "notes.txt", "L5-L3", 5, 3, false, ""},
	}
	for _, tt := range tests {
		got := Parse(tt.raw)
		if got.Raw != tt.raw || got.Path != tt.path || got.Fragment != tt.fragment ||
			got.LineStart != tt.lineStart || got.LineEnd != tt.lineEnd {
			t.Errorf("Parse(%q) = %+v, want path %q fragment %q range %d-%d", tt.raw, got, tt.path, tt.fragment, tt.lineStart, tt.lineEnd)
		}
		if _, ok := got.Query["meta"]; ok != tt.meta {
			t.Errorf("Parse(%q) meta = %v, want %v", tt.raw, ok, tt.meta)
		}
		if version := got.Query.Get("ifVersion"); version != tt.version {
			t.Errorf("Parse(%q) ifVersion = %q, want %q", tt.raw, version, tt.version)
		}
	}
}

func TestSelectorHelpers(t *testing.T) {
	if err := (Target{Fragment: "L5-L3", LineStart: 5, LineEnd: 3}).SelectorError(); err == nil || err.Error() != "invalid line range: #L5-L3" {
		t.Errorf("SelectorError = %v", err)
	}
	if err := (Target{}).SelectorError(); err != nil {
		t.Errorf("SelectorError(no selector) = %v", err)
	}
	got := Target{LineStart: 2, LineEnd: 4}.ApplyOptions(ReadOptions{Offset: 9, Limit: 9})
	if got != (ReadOptions{Offset: 2, Limit: 3}) {
		t.Errorf("ApplyOptions = %+v", got)
	}
	if got := (Target{}).ApplyOptions(ReadOptions{Offset: 9, Limit: 9}); got != (ReadOptions{Offset: 9, Limit: 9}) {
		t.Errorf("ApplyOptions(no selector) = %+v", got)
	}
	for raw, want := range map[string]string{
		"plan://ship?ifVersion=x#L2-L3": "plan://ship",
		"notes.txt?meta":                "notes.txt",
		"https://host/a?x=1":            "https://host/a?x=1",
		"notes.txt#section":             "notes.txt#section",
	} {
		if got := StripSelectors(raw); got != want {
			t.Errorf("StripSelectors(%q) = %q, want %q", raw, got, want)
		}
	}
	if (Target{Query: map[string][]string{"meta": {""}}}).HasSelector() != true {
		t.Error("HasSelector(query) = false")
	}
}

type locatedHandler struct {
	schemes []string
	path    string
	desc    string
	reads   int
	doc     *Document
}

func (h *locatedHandler) Schemes() []string { return h.schemes }
func (h *locatedHandler) Describe() string  { return h.desc }
func (h *locatedHandler) Read(context.Context, Target, ReadOptions) (*Document, error) {
	h.reads++
	return h.doc, nil
}
func (h *locatedHandler) Locate(context.Context, Target) (string, bool) { return h.path, true }

func locatedFixture(t *testing.T) (*Router, *locatedHandler, string, os.FileInfo) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := &locatedHandler{
		schemes: []string{"demo"},
		path:    path,
		desc:    "located document",
		doc:     &Document{Path: "demo://thing", FilePath: path, Text: "hello\n"},
	}
	router := NewRouter()
	router.Register(handler)
	return router, handler, path, info
}

func TestRouterMetaUsesStatOnly(t *testing.T) {
	router, handler, _, info := locatedFixture(t)
	doc, err := router.Read(context.Background(), "demo://thing?meta", ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := "resource: demo://thing?meta\n" +
		"scheme: demo\n" +
		"path: thing\n" +
		"read: allow\n" +
		"write: allow\n" +
		"description: located document\n" +
		"size: 6\n" +
		"version: " + versionOf(info)
	if doc.Text != want {
		t.Errorf("meta = %q, want %q", doc.Text, want)
	}
	if doc.Observed {
		t.Error("meta marked the document observed")
	}
	if handler.reads != 0 {
		t.Errorf("meta called handler Read %d times", handler.reads)
	}
}

func TestRouterIfVersionUsesStatOnly(t *testing.T) {
	router, handler, path, info := locatedFixture(t)
	doc, err := router.Read(context.Background(), "demo://thing?ifVersion="+versionOf(info), ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(doc.Text, "unchanged: demo://thing?ifVersion=") || len(doc.Text) >= 200 {
		t.Errorf("unchanged text = %q", doc.Text)
	}
	if !doc.Observed || doc.FilePath != path {
		t.Errorf("unchanged document = %+v", doc)
	}
	if handler.reads != 0 {
		t.Errorf("equal version called handler Read %d times", handler.reads)
	}

	if _, err := router.Read(context.Background(), "demo://thing?ifVersion=0-0", ReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if handler.reads != 1 {
		t.Errorf("changed version called handler Read %d times, want 1", handler.reads)
	}
}

func TestConditionalReadNeedsLocator(t *testing.T) {
	router := NewRouter()
	router.Register(&readOnlyHandler{schemes: []string{"readonly"}})
	_, err := router.Read(context.Background(), "readonly://x?ifVersion=1-2", ReadOptions{})
	if err == nil || err.Error() != "conditional read is not supported for readonly://" {
		t.Fatalf("error = %v", err)
	}
}

func TestWriteRejectsSelectors(t *testing.T) {
	router, _, _, _ := locatedFixture(t)
	for _, raw := range []string{"demo://thing?meta", "demo://thing#L2"} {
		_, err := router.Write(context.Background(), raw, "x")
		if err == nil || err.Error() != "selectors are read-only; remove ?meta, ?ifVersion, or #L" {
			t.Errorf("Write(%q) error = %v", raw, err)
		}
	}
}
