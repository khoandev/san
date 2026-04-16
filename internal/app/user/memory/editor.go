package memory

import (
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
)

// startExternalEditor launches the user's preferred editor for the given file.
func startExternalEditor(filePath string, msgFn func(error) tea.Msg) tea.Cmd {
	editor := getEditor()
	cmd := exec.Command(editor, filePath)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return msgFn(err)
	})
}

// getEditor returns the user's preferred text editor.
func getEditor() string {
	if editor := os.Getenv("EDITOR"); editor != "" {
		return editor
	}
	if editor := os.Getenv("VISUAL"); editor != "" {
		return editor
	}
	for _, e := range []string{"vim", "nano", "vi"} {
		if _, err := exec.LookPath(e); err == nil {
			return e
		}
	}
	return "vi"
}
