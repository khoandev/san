package fs

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/tool"
)

func TestMacroStepsRunInOrderAndReportEveryCommand(t *testing.T) {
	sh := bashTool(t)
	cwd := t.TempDir()
	result := sh.ExecuteApproved(context.Background(), map[string]any{
		"steps": [][]string{
			{"printf 'one\\n'", "printf 'two\\n'"},
			{"printf 'three\\n'"},
		},
	}, cwd)

	if !result.Success {
		t.Fatalf("macro failed: %s", result.Error)
	}
	want := "[1]\none\n\n[2]\ntwo\n\n[3]\nthree\n"
	if result.Output != want {
		t.Fatalf("output = %q, want %q", result.Output, want)
	}
	if result.Metadata.Title != tool.ToolBash {
		t.Fatalf("title = %q, want %q", result.Metadata.Title, tool.ToolBash)
	}
}

func TestMacroStepFailureKeepsLaterResults(t *testing.T) {
	sh := bashTool(t)
	result := sh.ExecuteApproved(context.Background(), map[string]any{
		"steps": [][]string{
			{"exit 3"},
			{"printf 'after\\n'"},
		},
	}, t.TempDir())

	if result.Success || !strings.Contains(result.Error, "1 of 2 commands failed") {
		t.Fatalf("result = %+v, want one failed command", result)
	}
	if !strings.Contains(result.Output, "[1] failed: exit code 3") ||
		!strings.Contains(result.Output, "[2]\nafter\n") {
		t.Fatalf("later step did not run after a failure: %q", result.Output)
	}
}

func TestMacroRejectsMixedShapeAndBackground(t *testing.T) {
	sh := bashTool(t)
	cwd := t.TempDir()
	for name, params := range map[string]map[string]any{
		"mixed":      {"command": "true", "steps": [][]string{{"true"}}},
		"empty":      {"steps": [][]string{}},
		"background": {"steps": [][]string{{"true"}, {"true"}}, "execution_mode": shellBackgroundJob},
	} {
		t.Run(name, func(t *testing.T) {
			result := sh.ExecuteApproved(context.Background(), params, cwd)
			if result.Success || result.Error == "" {
				t.Fatalf("params %v succeeded, want an error", params)
			}
		})
	}
}

func TestMacroPermissionPreviewNamesSteps(t *testing.T) {
	sh := bashTool(t)
	request, err := sh.PreparePermission(context.Background(), map[string]any{
		"steps": [][]string{{"ls", "pwd"}, {"git status"}},
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := "# step 1\nls\npwd\n# step 2\ngit status"
	if request.BashMeta.Command != want || request.BashMeta.LineCount != 5 {
		t.Fatalf("preview = %q, lines = %d", request.BashMeta.Command, request.BashMeta.LineCount)
	}
}

func TestMacroGroupKeepsMutationExclusiveAndReadsTogether(t *testing.T) {
	batches := planMacroGroup(tool.ToolBash, []string{"ls", "pwd"})
	if len(batches) != 1 || !batches[0].parallel || len(batches[0].commands) != 2 {
		t.Fatalf("read-only group = %+v, want one parallel batch", batches)
	}

	batches = planMacroGroup(tool.ToolBash, []string{"cat a", "go test ./...", "ls", "pwd", "go build ./..."})
	want := []macroBatch{
		{commands: []string{"cat a"}, parallel: false},
		{commands: []string{"go test ./..."}},
		{commands: []string{"ls", "pwd"}, parallel: true},
		{commands: []string{"go build ./..."}},
	}
	if !reflect.DeepEqual(batches, want) {
		t.Fatalf("batches = %+v, want %+v", batches, want)
	}
}
