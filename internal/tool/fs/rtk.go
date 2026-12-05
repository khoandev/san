// RTK integration: when the user enables token optimization, ask rtk to
// rewrite a shell command before the shell runs it. The rewrite is delegated
// to `rtk rewrite` rather than a local heuristic, so chains, pipelines and
// unsafe constructs keep RTK's own safety rules.
package fs

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/genai-io/san/internal/setting"
)

// rtkRewriteTimeout bounds the helper, which only inspects the command string.
const rtkRewriteTimeout = 2 * time.Second

// rewriteShellCommand applies the configured RTK rewrite. With optimization
// off (the default) or no initialized settings, it returns command unchanged.
func rewriteShellCommand(ctx context.Context, command, cwd string) string {
	if command == "" {
		return command
	}
	settings := setting.DefaultIfInit()
	if settings == nil || !settings.RTK() {
		return command
	}
	return rewriteWithRTK(ctx, command, cwd)
}

// rewriteWithRTK runs `rtk rewrite` and returns its output when rtk offers a
// rewrite. Any failure keeps the original command: optimization must never
// block a command or change it without RTK's consent.
func rewriteWithRTK(ctx context.Context, command, cwd string) string {
	if fields := strings.Fields(command); len(fields) > 0 && fields[0] == setting.RTKBinary {
		return command
	}

	ctx, cancel := context.WithTimeout(ctx, rtkRewriteTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, setting.RTKBinary, "rewrite", "--", command)
	cmd.Dir = cwd
	cmd.Env = shellEnv(ctx)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	// Exit 0 and 3 print a rewrite; 1 prints nothing; 2 may print a deny
	// message that must never replace the command.
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
			return command
		}
	}

	rewritten := strings.TrimRight(stdout.String(), "\r\n")
	if strings.TrimSpace(rewritten) == "" {
		return command
	}
	return rewritten
}
