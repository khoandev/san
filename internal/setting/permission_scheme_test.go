package setting

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool/perm"
)

// schemeHandler is a stub capability: a scheme with a fixed policy.
type schemeHandler struct {
	schemes []string
	policy  resource.Policy
}

func (h *schemeHandler) Schemes() []string       { return h.schemes }
func (h *schemeHandler) Describe() string        { return "" }
func (h *schemeHandler) Policy() resource.Policy { return h.policy }
func (h *schemeHandler) Read(context.Context, resource.Target, resource.ReadOptions) (*resource.Document, error) {
	return &resource.Document{}, nil
}
func (h *schemeHandler) Write(context.Context, resource.Target, string) (*resource.Document, error) {
	return &resource.Document{}, nil
}

func registerScheme(t *testing.T, schemes []string, policy resource.Policy) {
	t.Helper()
	h := &schemeHandler{schemes: schemes, policy: policy}
	resource.Register(h)
	t.Cleanup(func() {
		for _, scheme := range schemes {
			resource.Default().Unregister(scheme)
		}
	})
}

func normalSession() *SessionPermissions {
	return &SessionPermissions{
		Mode:            ModeNormal,
		AllowedTools:    map[string]bool{},
		AllowedPatterns: map[string]bool{},
	}
}

func TestSchemePromptNeedsConfirmation(t *testing.T) {
	registerScheme(t, []string{"skill"}, resource.Policy{Read: resource.AccessPrompt})
	settings := &Data{}

	got := settings.HasPermissionToUseTool("Read", map[string]any{"file_path": "skill://demo"}, normalSession())
	if got.Behavior != perm.Prompt || !strings.Contains(got.Reason, "scheme: skill:// requires confirmation") {
		t.Fatalf("skill read = %+v, want a scheme prompt", got)
	}

	granted := normalSession()
	granted.AllowedPatterns["Read(skill://*)"] = true
	if got := settings.HasPermissionToUseTool("Read", map[string]any{"file_path": "skill://demo"}, granted); got.Behavior != perm.Permit || got.By != "grant" {
		t.Errorf("session grant = %+v, want a permit", got)
	}

	settings.Permissions.Allow = []string{"Read(skill://*)"}
	if got := settings.HasPermissionToUseTool("Read", map[string]any{"file_path": "skill://demo"}, normalSession()); got.Behavior != perm.Permit || got.By != "config" {
		t.Errorf("allow rule = %+v, want a permit", got)
	}

	if settings.CanApproveByHook("Read", map[string]any{"file_path": "skill://demo"}, normalSession()) {
		t.Error("a hook approved a scheme prompt")
	}
}

func TestSchemeDenyRejects(t *testing.T) {
	registerScheme(t, []string{"secret"}, resource.Policy{Read: resource.AccessDeny, Write: resource.AccessDeny})
	settings := &Data{}

	read := settings.HasPermissionToUseTool("Read", map[string]any{"file_path": "secret://x"}, normalSession())
	if read.Behavior != perm.Reject || !strings.Contains(read.Reason, "scheme: secret:// is not readable") {
		t.Errorf("secret read = %+v, want a scheme rejection", read)
	}
	write := settings.HasPermissionToUseTool("Write", map[string]any{"file_path": "secret://x"}, normalSession())
	if write.Behavior != perm.Reject || !strings.Contains(write.Reason, "scheme: secret:// is not writable") {
		t.Errorf("secret write = %+v, want a scheme rejection", write)
	}
	if settings.CanApproveByHook("Read", map[string]any{"file_path": "secret://x"}, normalSession()) {
		t.Error("a hook approved a denied scheme")
	}
}

func TestEditSchemePolicy(t *testing.T) {
	registerScheme(t, []string{"secret"}, resource.Policy{Write: resource.AccessDeny})
	settings := &Data{}
	payload := "*** SM:EDIT secret://doc\n*** SM:FIND\nx\n*** SM:PUT\ny"

	got := settings.HasPermissionToUseTool("Edit", map[string]any{"payload": payload}, normalSession())
	if got.Behavior != perm.Reject || !strings.Contains(got.Reason, "scheme: secret:// is not editable") {
		t.Errorf("secret edit = %+v, want a scheme rejection", got)
	}

	registerScheme(t, []string{"plan"}, resource.Policy{})
	planPayload := "*** SM:EDIT plan://ship\n*** SM:FIND\nx\n*** SM:PUT\ny"
	session := normalSession()
	session.Mode = ModeBypassPermissions
	if got := settings.HasPermissionToUseTool("Edit", map[string]any{"payload": planPayload}, session); got.Behavior != perm.Permit {
		t.Errorf("plan edit = %+v, want a permit", got)
	}
}

func TestPermissionPathsKeepSchemeTargets(t *testing.T) {
	payload := "*** SM:EDIT src/app.go\n*** SM:FIND\nx\n*** SM:PUT\ny\n*** SM:EDIT plan://ship\n*** SM:FIND\nold\n*** SM:PUT\nnew"
	resolved := PermissionPaths("Edit", map[string]any{"payload": payload}, "/work")
	paths, ok := resolved[editPathsKey].([]string)
	if !ok {
		t.Fatalf("resolved paths = %#v, want an edit path list", resolved)
	}
	want := []string{filepath.Join("/work", "src/app.go"), "plan://ship"}
	if !slices.Equal(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}

	read := PermissionPaths("Read", map[string]any{"file_path": "history://case"}, "/work")
	if read["file_path"] != "history://case" {
		t.Errorf("scheme read path = %q, want it unchanged", read["file_path"])
	}
}

func TestPlanURIPermittedInReadOnlyMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plans")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	settings := &Data{}
	session := normalSession()
	session.Mode = ModeReadOnly
	session.PlansDir = dir

	got := settings.HasPermissionToUseTool("Write", map[string]any{"file_path": "plan://ship"}, session)
	if got.Behavior != perm.Permit || got.Reason != "mode: read-only plan artifact" {
		t.Errorf("plan write = %+v, want the plan artifact permit", got)
	}
	selected := settings.HasPermissionToUseTool("Write", map[string]any{"file_path": "plan://ship?ifVersion=1-2"}, session)
	if selected.Behavior != perm.Permit || selected.Reason != "mode: read-only plan artifact" {
		t.Errorf("plan write with selector = %+v, want the plan artifact permit", selected)
	}
	// The resource parser accepts an upper-case scheme, so the gate must resolve
	// the same target instead of reading it as an unknown path.
	upper := settings.HasPermissionToUseTool("Write", map[string]any{"file_path": "Plan://ship"}, session)
	if upper.Behavior != perm.Permit || upper.Reason != "mode: read-only plan artifact" {
		t.Errorf("Plan:// write = %+v, want the plan artifact permit", upper)
	}
	outside := settings.HasPermissionToUseTool("Write", map[string]any{"file_path": "plan://../escape"}, session)
	if outside.Behavior != perm.Reject {
		t.Errorf("escaping plan write = %+v, want a rejection", outside)
	}

	// Loading a skill only reads its instructions, so planning may use one.
	skill := settings.HasPermissionToUseTool("Skill", map[string]any{"skill": "go-guidelines"}, session)
	if skill.Behavior != perm.Permit || skill.Reason != "mode: read-only skill load" {
		t.Errorf("plan skill load = %+v, want the read-only permit", skill)
	}
}

func TestReadURLMatchesLegacyWebFetchRules(t *testing.T) {
	settings := &Data{}
	args := map[string]any{"file_path": "https://github.com/genai-io/san"}
	session := normalSession()

	settings.Permissions.Allow = []string{"WebFetch(domain:github.com)"}
	if got := settings.HasPermissionToUseTool("Read", args, session); got.Behavior != perm.Permit || !strings.Contains(got.Reason, "allow rule") {
		t.Errorf("legacy allow = %+v, want a permit", got)
	}
	settings.Permissions.Allow = nil

	settings.Permissions.Deny = []string{"WebFetch(domain:github.com)"}
	if got := settings.HasPermissionToUseTool("Read", args, session); got.Behavior != perm.Reject || !strings.Contains(got.Reason, "deny rule") {
		t.Errorf("legacy deny = %+v, want a rejection", got)
	}
	settings.Permissions.Deny = nil

	settings.Permissions.Ask = []string{"WebFetch(domain:github.com)"}
	if got := settings.HasPermissionToUseTool("Read", args, session); got.Behavior != perm.Prompt || !strings.Contains(got.Reason, "ask rule") {
		t.Errorf("legacy ask = %+v, want a prompt", got)
	}
	settings.Permissions.Ask = nil

	granted := normalSession()
	granted.AllowedPatterns["WebFetch(domain:github.com)"] = true
	if got := settings.HasPermissionToUseTool("Read", args, granted); got.Behavior != perm.Permit || got.By != "grant" {
		t.Errorf("legacy session grant = %+v, want a permit", got)
	}

	other := map[string]any{"file_path": "https://gitlab.com/x"}
	if got := settings.HasPermissionToUseTool("Read", other, granted); got.By == "grant" || strings.Contains(got.Reason, "allow rule") {
		t.Errorf("domain mismatch = %+v, want no legacy rule match", got)
	}
}

func TestSchemePathsAreNotCleaned(t *testing.T) {
	args := map[string]any{"file_path": "https://example.com/a/../b?q=1"}
	cleaned := cleanPathArgs("Read", args)
	if cleaned["file_path"] != args["file_path"] {
		t.Errorf("URL was rewritten: %q", cleaned["file_path"])
	}
	for _, form := range pathForms("Read", args) {
		if form["file_path"] != args["file_path"] {
			t.Errorf("path form was rewritten: %q", form["file_path"])
		}
	}

	plain := map[string]any{"file_path": "/a/../b"}
	if got := cleanPathArgs("Read", plain)["file_path"]; got != "/b" {
		t.Errorf("plain path = %q, want the cleaned path", got)
	}
}
