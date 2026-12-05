//go:build unix

package fs

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	coretool "github.com/genai-io/san/internal/tool"
)

func fishCommand(t *testing.T, script string) *exec.Cmd {
	t.Helper()
	return exec.Command(fishTool(t).shell.Path, "--no-config", "-c", script)
}

// Fish draws its own line-editor prompt after the command's prompt and accepts
// CR rather than LF; the responder must still see the question and the answer
// must reach the read builtin.
func TestFishAnswersInteractivePrompt(t *testing.T) {
	for _, tc := range []struct {
		name     string
		command  string
		respond  fakeResponder
		want     string
		answers  int
		secrets  int
	}{
		{
			name:    "ordinary",
			command: `printf 'Continue? [y/N] '; read a; echo "answer=$a"`,
			respond: fakeResponder{answer: "yes", answerOK: true},
			want:    "answer=yes",
			answers: 1,
		},
		{
			name:    "secret declined",
			command: `printf 'Password: '; read -s a; and echo unexpected; or echo refused`,
			respond: fakeResponder{secretOK: false},
			want:    "refused",
			secrets: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responder := tc.respond
			ctx := coretool.ContextWithBashPromptResponderProvider(context.Background(), func(context.Context) coretool.BashPromptResponder {
				return &responder
			})
			result := fishTool(t).ExecuteApproved(ctx, map[string]any{
				"command":    tc.command,
				"timeout_ms": 5000,
			}, t.TempDir())
			if !result.Success {
				t.Fatalf("fish interactive run failed: %q", result.Error)
			}
			if !strings.Contains(result.Output, tc.want) {
				t.Fatalf("output %q missing %q", result.Output, tc.want)
			}
			if responder.answerCalls != tc.answers || responder.secretCalls != tc.secrets {
				t.Fatalf("calls answer=%d secret=%d, want %d/%d", responder.answerCalls, responder.secretCalls, tc.answers, tc.secrets)
			}
		})
	}
}

func TestFishInteractivePromptKeepsQuestion(t *testing.T) {
	responder := &fakeResponder{answer: "yes", answerOK: true}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	script := `printf 'Continue? [y/N] '; read a; echo "answer=$a"`
	out, _ := runInteractive(ctx, script, fishCommand(t, script), responder, &outputProgress{})
	if !strings.Contains(responder.lastPrompt, "Continue?") {
		t.Fatalf("prompt seen = %q, want the question, not just the line-editor prompt", responder.lastPrompt)
	}
	if !strings.Contains(out, "answer=yes") {
		t.Fatalf("output %q missing answer=yes", out)
	}
}
