package fs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/genai-io/san/internal/infra/proc"
	"github.com/genai-io/san/internal/task"
	"github.com/genai-io/san/internal/tool/toolresult"
)

func fishTool(t *testing.T) *ShellTool {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("native fish is supported on Unix")
	}
	path, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish is not installed")
	}
	return &ShellTool{shell: proc.Shell{Kind: proc.ShellFish, Path: path}}
}

func TestFishTracksDirectoryAndExitStatus(t *testing.T) {
	shell := fishTool(t)
	cwd := t.TempDir()
	child := filepath.Join(cwd, "child dir")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, exit := range []int{0, 7} {
		t.Run(fmt.Sprint(exit), func(t *testing.T) {
			result := shell.ExecuteApproved(context.Background(), map[string]any{
				"command": fmt.Sprintf("cd 'child dir'; test -n \"$FISH_VERSION\"; or exit 99; printf 'fish\\n'; exit %d", exit),
			}, cwd)
			if result.Success != (exit == 0) || result.Output != "fish\n" {
				t.Fatalf("unexpected fish result: %+v", result)
			}
			if exit != 0 && result.Error != "exit code 7" {
				t.Fatalf("exit error = %q", result.Error)
			}
			got, err := filepath.EvalSymlinks(result.HookResponse.(map[string]any)["cwd"].(string))
			want, wantErr := filepath.EvalSymlinks(child)
			if err != nil || wantErr != nil || got != want {
				t.Fatalf("tracked cwd = %q, want %q (%v, %v)", got, want, err, wantErr)
			}
		})
	}
}

func TestFishSkipsUserConfigAndPreservesEnvironment(t *testing.T) {
	shell := fishTool(t)
	dir := t.TempDir()
	configDir := filepath.Join(dir, "fish")
	if err := os.Mkdir(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := "set -gx SAN_FISH_STARTUP loaded\nprintf 'unexpected startup output\\n'\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.fish"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := WithShellEnv(context.Background(), []string{
		"XDG_CONFIG_HOME=" + dir,
		"SAN_FISH_STARTUP=unset",
		"SAN_FISH_INHERITED=kept",
	})
	result := shell.ExecuteApproved(ctx, map[string]any{
		"command": `printf '%s:%s\n' "$SAN_FISH_STARTUP" "$SAN_FISH_INHERITED"`,
	}, dir)
	if !result.Success || result.Output != "unset:kept\n" {
		t.Fatalf("startup/environment contract changed: %+v", result)
	}
}

func TestBackgroundFishUsesSelectedInterpreter(t *testing.T) {
	shell := fishTool(t)
	manager := task.NewRunSet()
	t.Cleanup(func() { manager.Cancel(); manager.Join() })
	ctx := task.WithRunSet(context.Background(), manager)
	result := shell.ExecuteApproved(ctx, map[string]any{
		"command":        `test -n "$FISH_VERSION"; or exit 99; printf 'fish-background\n'`,
		"execution_mode": shellBackgroundJob,
	}, t.TempDir())
	if !result.Success {
		t.Fatal(result.Error)
	}
	id := result.Details.(toolresult.BashDetails).TaskID
	job, ok := manager.Get(id)
	if !ok || !job.WaitForCompletion(5*time.Second) {
		t.Fatal("background fish did not finish")
	}
	if info := job.GetStatus(); info.Status != task.StatusCompleted || job.GetOutput() != "fish-background\n" {
		t.Fatalf("background fish failed: %+v, %q", info, job.GetOutput())
	}
}

func TestFishSchemaNamesFishAndTeachesItsSyntax(t *testing.T) {
	shell := &ShellTool{shell: proc.Shell{Kind: proc.ShellFish, Path: "/usr/bin/fish"}}
	schema := shell.Schema()
	if schema.Name != "Fish" || !strings.Contains(schema.Description, "Executes a fish command") || !strings.Contains(schema.Description, "fish --no-config") {
		t.Fatalf("incorrect fish contract: %+v", schema)
	}
	for _, want := range []string{"set -l", "requires review", "Autopilot can review it"} {
		if !strings.Contains(schema.Description, want) {
			t.Fatalf("fish contract missing %q: %s", want, schema.Description)
		}
	}
	if request, err := shell.PreparePermission(context.Background(), map[string]any{"command": "true"}, t.TempDir()); err != nil ||
		request.ToolName != "Fish" || request.BashMeta.ShellLabel != "fish" {
		t.Fatalf("permission identity = %+v, %v", request, err)
	}
}
