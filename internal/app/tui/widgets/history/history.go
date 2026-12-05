package history

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/genai-io/san/internal/infra/atomicfile"
	"github.com/genai-io/san/internal/infra/confdir"
)

const maxHistoryEntries = 500

func historyFilePath(cwd string) string {
	cacheDir := confdir.CacheDir()
	if cacheDir == "" {
		return filepath.Join(confdir.Dir(cwd), "history")
	}
	encoded := strings.ReplaceAll(strings.TrimSuffix(cwd, "/"), "/", "-")
	path := filepath.Join(cacheDir, "projects", encoded, "history")
	moveLegacyHistory(encoded, path)
	return path
}

// moveLegacyHistory moves a prompt history file written by earlier releases
// from the config directory to the cache. The legacy copy stays when the
// destination already exists or the move fails.
func moveLegacyHistory(encoded, path string) {
	userDir := confdir.UserDir()
	if userDir == "" {
		return
	}
	legacy := filepath.Join(userDir, "projects", encoded, "history")
	if _, err := os.Stat(path); err == nil {
		return
	}
	if _, err := os.Stat(legacy); err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	_ = os.Rename(legacy, path)
}

func escapeEntry(entry string) string {
	entry = strings.ReplaceAll(entry, "\\", "\\\\")
	return strings.ReplaceAll(entry, "\n", "\\n")
}

func unescapeEntry(line string) string {
	line = strings.ReplaceAll(line, "\\\\", "\x00")
	line = strings.ReplaceAll(line, "\\n", "\n")
	return strings.ReplaceAll(line, "\x00", "\\")
}

func truncate(entries []string) []string {
	if len(entries) > maxHistoryEntries {
		return entries[len(entries)-maxHistoryEntries:]
	}
	return entries
}

func Load(cwd string) []string {
	f, err := os.Open(historyFilePath(cwd))
	if err != nil {
		return nil
	}
	defer f.Close()

	var history []string
	r := bufio.NewReaderSize(f, 256*1024)
	var oversized bool
	for {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			oversized = true
			continue
		}
		if err != nil && err != io.EOF {
			break
		}
		if !oversized {
			text := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
			if text != "" {
				history = append(history, unescapeEntry(text))
			}
		}
		if err == io.EOF {
			break
		}
		oversized = false
	}
	return truncate(history)
}

func Save(cwd string, history []string) {
	var b strings.Builder
	for _, entry := range truncate(history) {
		b.WriteString(escapeEntry(entry))
		b.WriteByte('\n')
	}
	// Best-effort: losing shell history is not worth surfacing to the user.
	_ = atomicfile.Write(historyFilePath(cwd), []byte(b.String()), 0o644)
}
