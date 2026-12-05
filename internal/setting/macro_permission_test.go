package setting

import (
	"reflect"
	"testing"

	"github.com/genai-io/san/internal/tool/perm"
)

func TestShellCommandsExpandsMacroSteps(t *testing.T) {
	want := []string{"ls", "pwd", "git status"}
	for name, args := range map[string]map[string]any{
		"typed":   {"steps": [][]string{{"ls", "pwd"}, {"git status"}}},
		"decoded": {"steps": []any{[]any{"ls", "pwd"}, []any{"git status"}}},
	} {
		if got := ShellCommands("Bash", args); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: commands = %v, want %v", name, got, want)
		}
	}
	if got := ShellCommands("Bash", map[string]any{"command": "ls"}); !reflect.DeepEqual(got, []string{"ls"}) {
		t.Errorf("single command = %v", got)
	}
	for _, args := range []map[string]any{
		nil,
		{"steps": [][]string{}},
		{"steps": [][]string{{"ls", " "}}},
		{"steps": []any{"ls"}},
	} {
		if got := ShellCommands("Bash", args); got != nil {
			t.Errorf("malformed steps %v accepted as %v", args, got)
		}
	}
	if got := ShellCommands("Read", map[string]any{"command": "ls"}); got != nil {
		t.Fatalf("non-shell tool expanded to %v", got)
	}
}

func TestMacroPermissionChecksEveryCommand(t *testing.T) {
	steps := map[string]any{"steps": [][]string{{"ls", "pwd"}, {"rm -rf build"}}}

	deny := &Data{Permissions: PermissionSettings{Deny: []string{"Bash(rm:*)"}}}
	if got := deny.HasPermissionToUseTool("Bash", steps, &SessionPermissions{Mode: ModeBypassPermissions}); got.Behavior != perm.Reject {
		t.Fatalf("deny rule missed a later step: %+v", got)
	}

	if _, matched := MatchAllowList("Bash", steps, []string{"Bash(ls)", "Bash(pwd)", "Bash(rm:*)"}); !matched {
		t.Fatal("allow rules covering every step did not match")
	}
	if _, matched := MatchAllowList("Bash", steps, []string{"Bash(ls)"}); matched {
		t.Fatal("allow rule covering one step admitted the macro")
	}

	reads := map[string]any{"steps": [][]string{{"ls", "pwd"}, {"git status"}}}
	if got := ModeDefaultForCall("Bash", reads, ModeReadOnly); got.Behavior != perm.Permit {
		t.Fatalf("read-only macro = %+v, want permit", got)
	}
	if got := ModeDefaultForCall("Bash", steps, ModeReadOnly); got.Behavior == perm.Permit {
		t.Fatal("mutating macro admitted by read-only mode")
	}

	if CircuitBreakerReason("Bash", map[string]any{"steps": [][]string{{"ls"}, {"rm -rf /"}}}) == "" {
		t.Fatal("circuit breaker missed a later step")
	}
	if RecoverableReason("Bash", map[string]any{"steps": [][]string{{"ls"}, {"git reset --hard"}}}) == "" {
		t.Fatal("confirmation tier missed a later step")
	}
}

func TestMacroAlwaysAllowRulesCoverEveryCommand(t *testing.T) {
	args := map[string]any{"steps": [][]string{{"ls"}, {"pwd"}}}
	rules := ExactAllowRules("Bash", args)
	if !reflect.DeepEqual(rules, []string{"Bash(ls)", "Bash(pwd)"}) {
		t.Fatalf("rules = %v", rules)
	}
	if _, matched := MatchAllowList("Bash", args, rules); !matched {
		t.Fatal("offered rules do not cover the macro")
	}
	if rules := ExactAllowRules("Bash", map[string]any{"steps": [][]string{{"ls"}, {"python build.py"}}}); rules != nil {
		t.Fatalf("unreviewable command offered rules %v", rules)
	}
}
