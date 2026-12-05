package acp

import (
	"testing"

	"github.com/genai-io/san/internal/infra/proc"
)

// shellTool is the shell tool the host offers in this environment. Tests name
// the interpreter's own tool (Fish on a fish default) so they exercise the
// selected shell rather than a hard-coded Bash.
func shellTool(t testing.TB) proc.Shell {
	t.Helper()
	shell, err := proc.DefaultShell()
	if err != nil {
		t.Fatal(err)
	}
	return shell
}

// readScripts returns the ordinary and secret interactive scripts in the
// selected shell's syntax. Fish has no -r and spells conditionals differently.
func readScripts(shell proc.Shell) (ordinary, secret string) {
	if shell.Kind == proc.ShellFish {
		return `printf 'Continue? [y/N] '; read a; echo "answer=$a"`,
			`printf 'Password: '; read -s a; and echo unexpected; or echo refused`
	}
	return `printf 'Continue? [y/N] '; read -r a; echo "answer=$a"`,
		`printf 'Password: '; if read -s a; then echo unexpected; else echo refused; fi`
}
