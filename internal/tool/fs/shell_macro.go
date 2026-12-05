package fs

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/genai-io/san/internal/optimization"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/toolresult"
)

type macroCommandResult struct {
	result toolresult.ToolResult
}

// macroCommandsEnabled reports whether shell calls may batch work into steps.
// Default on when settings are unavailable, matching the opt-out setting.
func macroCommandsEnabled() bool {
	settings := setting.DefaultIfInit()
	return settings == nil || settings.MacroCommands()
}

// macroNestedKey marks commands that executeMacro already dispatched. The
// macro reports the shell label once; nested calls must not race on it.
type macroNestedKey struct{}

func markMacroNested(ctx context.Context) context.Context {
	return context.WithValue(ctx, macroNestedKey{}, true)
}

func isMacroNested(ctx context.Context) bool {
	nested, _ := ctx.Value(macroNestedKey{}).(bool)
	return nested
}

// executeMacro runs dependency groups without another model round trip.
// Read-only commands inside one group run together; a mutating command flushes
// that batch and runs alone. Later groups always wait for earlier groups.
func (t *ShellTool) executeMacro(ctx context.Context, groups [][]string, options shellExecutionOptions, description, cwd string) (result toolresult.ToolResult) {
	shell, resolveErr := t.resolve()
	if resolveErr == nil {
		tool.ReportShellLabel(ctx, shell.Label())
	}
	defer func() { result = withShellLabel(result, shell.Label()) }()
	start := time.Now()

	if resolveErr != nil {
		return toolresult.ToolResult{
			Success: false,
			Error:   resolveErr.Error(),
			Metadata: toolresult.ResultMetadata{
				Title: t.Name(),
				Icon:  t.Icon(),
			},
		}
	}

	ctx = markMacroNested(ctx)
	items := make([]macroCommandResult, 0, len(flattenShellSteps(groups)))
	for _, group := range groups {
		items = append(items, t.runMacroGroup(ctx, group, options.timeout, cwd)...)
	}
	optimization.AddMacroCommands(len(items))

	output := formatMacroResults(items)
	output = truncateShellOutput(output)
	failed := 0
	lineCount := 0
	tail := ""
	for _, item := range items {
		if !item.result.Success {
			failed++
		}
		if details, ok := item.result.Details.(toolresult.BashDetails); ok {
			lineCount += details.LineCount
		}
		if item.result.Output != "" {
			tail = item.result.Output
		}
	}

	subtitle := description
	if subtitle == "" {
		subtitle = fmt.Sprintf("%d commands", len(items))
	}
	res := toolresult.ToolResult{
		Success: failed == 0,
		Output:  output,
		Details: toolresult.BashDetails{
			ShellLabel: shell.Label(),
			LineCount:  lineCount,
			Tail:       toolresult.LastLines(tail, previewTailLines),
			Error:      "",
		},
		HookResponse: map[string]any{
			"stdout":           output,
			"stderr":           "",
			"interrupted":      ctx.Err() == context.DeadlineExceeded,
			"isImage":          false,
			"noOutputExpected": false,
		},
		Metadata: toolresult.ResultMetadata{
			Title:     t.Name(),
			Icon:      t.Icon(),
			Subtitle:  subtitle,
			LineCount: lineCount,
			Duration:  time.Since(start),
		},
	}
	if failed > 0 {
		res.Error = fmt.Sprintf("%d of %d commands failed", failed, len(items))
		if details, ok := res.Details.(toolresult.BashDetails); ok {
			details.Error = res.Error
			res.Details = details
		}
	}
	return res
}

// macroBatch is one scheduling unit in a dependency group: independent
// read-only commands that run together, or one command that may mutate.
type macroBatch struct {
	commands []string
	parallel bool
}

// planMacroGroup splits a group at mutating commands. Commands sharing a group
// declared no output dependency, so reads may run together; each mutating
// command keeps its position and runs alone.
func planMacroGroup(toolName string, group []string) []macroBatch {
	batches := make([]macroBatch, 0, len(group))
	reads := make([]string, 0, len(group))
	flush := func() {
		if len(reads) == 0 {
			return
		}
		batches = append(batches, macroBatch{commands: reads, parallel: len(reads) > 1})
		reads = nil
	}
	for _, command := range group {
		if setting.IsReadOnlyShellCommand(toolName, command) {
			reads = append(reads, command)
			continue
		}
		flush()
		batches = append(batches, macroBatch{commands: []string{command}})
	}
	flush()
	return batches
}

func (t *ShellTool) runMacroGroup(ctx context.Context, group []string, timeout time.Duration, cwd string) []macroCommandResult {
	results := make([]macroCommandResult, 0, len(group))
	for _, batch := range planMacroGroup(t.Name(), group) {
		results = append(results, t.runMacroBatch(ctx, batch, timeout, cwd)...)
	}
	return results
}

func (t *ShellTool) runMacroBatch(ctx context.Context, batch macroBatch, timeout time.Duration, cwd string) []macroCommandResult {
	results := make([]macroCommandResult, len(batch.commands))
	run := func(i int) {
		results[i] = macroCommandResult{
			result: t.ExecuteApproved(ctx, map[string]any{
				"command":    batch.commands[i],
				"timeout_ms": timeout.Milliseconds(),
			}, cwd),
		}
	}
	if !batch.parallel {
		for i := range batch.commands {
			run(i)
		}
		return results
	}
	var wg sync.WaitGroup
	for i := range batch.commands {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run(i)
		}()
	}
	wg.Wait()
	return results
}

func formatMacroResults(items []macroCommandResult) string {
	var out strings.Builder
	for i, item := range items {
		if i > 0 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "[%d]", i+1)
		if !item.result.Success {
			reason := item.result.Error
			if reason == "" {
				reason = "failed"
			}
			out.WriteString(" failed: ")
			out.WriteString(reason)
		}
		out.WriteByte('\n')
		if item.result.Output != "" {
			out.WriteString(item.result.Output)
			if !strings.HasSuffix(item.result.Output, "\n") {
				out.WriteByte('\n')
			}
		}
	}
	return out.String()
}
