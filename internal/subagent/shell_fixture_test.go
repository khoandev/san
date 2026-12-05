package subagent

import (
	"testing"

	"github.com/genai-io/san/internal/infra/proc"
)

// shellToolName is the shell tool this host registers, so tests do not assume
// Bash when the selected interpreter is fish or PowerShell.
func shellToolName(t *testing.T) string {
	t.Helper()
	shell, err := proc.DefaultShell()
	if err != nil {
		t.Fatal(err)
	}
	return shell.Kind.ToolName()
}
