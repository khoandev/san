package input

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/command"
)

func TestHelpGroupsCommandsAndWrapsToWidth(t *testing.T) {
	reg := command.NewRegistry(command.Options{CWD: t.TempDir(), DynamicProviders: []func() []command.Info{
		func() []command.Info { return []command.Info{{Name: "audit", Description: "Review the model context"}} },
	}})
	out := ansi.Strip(renderHelp(reg, 60))
	flat := strings.Join(strings.Fields(out), "")
	for _, want := range []string{"Session", "Extensions", "Skills/audit", "Keys", "Shift+Tab"} {
		if !strings.Contains(flat, want) {
			t.Fatalf("help lost %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "/identity") {
		t.Fatalf("removed alias listed:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if lipgloss.Width(line) > 58 {
			t.Fatalf("help line exceeds width: %q", line)
		}
	}
}
