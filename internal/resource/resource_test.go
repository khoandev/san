package resource

import (
	"context"
	"errors"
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
