package fs

import (
	"fmt"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/infra/proc"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool"
)

// Schema returns the model-facing tool definition for Read. The limits and
// the truncation marker are formatted from the same constants read.go
// enforces, so the model's instructions can't drift from the behavior.
func (t *ReadTool) Schema() core.ToolSchema {
	return core.ToolSchema{
		Name: "Read",
		Description: fmt.Sprintf(`Reads a file or resource from the local filesystem.

- Prefer relative paths for files inside the session working directory; absolute for targets outside it
- Reads up to %d lines from the start by default; when you already know which part of a large file you need, read just that part with offset/limit
- Read output has a line-number and tab prefix; strip it for an Edit FIND body and preserve the rest exactly
- Lines over %d characters end with “%s” and cannot be copied into an Edit
- Do not re-read a file to verify your own Edit/Write — a failed change errors, and successful results keep your view current
- Image files are recognized but cannot be displayed yet; ask the user to attach the image to a message instead
- file_path accepts a plain path, file://, or a resource URI:
%s`, maxReadLines, maxLineLen, lineTruncationMarker, resource.Default().Describe()),
		Definition: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path": map[string]any{
					"type":        "string",
					"description": "Path or resource URI to read. Relative paths are resolved from the current session working directory.",
				},
				"offset": map[string]any{
					"type":        "integer",
					"description": "The line number to start reading from (1-based). Only provide if the file is too large to read at once.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "The number of lines to read. Only provide if the file is too large to read at once.",
				},
			},
			"required": []string{"file_path"},
		},
	}
}

// Schema returns the model-facing tool definition for Edit.
func (t *EditTool) Schema() core.ToolSchema {
	return core.ToolSchema{
		Name:        "Edit",
		Description: editDescription,
		Definition: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"payload": map[string]any{
					"type": "string",
					"description": "The sloppy edit payload: *** SM:EDIT / *** SM:FIND / *** SM:PUT or " +
						"*** SM:AFTER blocks. Example: *** SM:EDIT src/app.ts\n*** SM:FIND\nconst x = 1;\n" +
						"*** SM:PUT\nconst x = 2;",
				},
			},
			"required": []string{"payload"},
		},
	}
}

// editDescription is the contract the parser and engine enforce. The example
// and anti-pattern blocks are compiled by tests, so the advertised payloads
// cannot drift from what the engine accepts.
const editDescription = `Edit files with an anchored patch: quote current text under *** SM:FIND, replace it under *** SM:PUT, insert lines under *** SM:AFTER, or rewrite it in place with ⟪old│new⟫. Elide unchanged runs with ….

<ops>
- *** SM:EDIT relative/path.ts opens a file; bare *** SM:EDIT continues it. Repeat for more files: all edits apply atomically in one call. Append " all" to change every match; JSON-quote paths with spaces.
- *** SM:FIND body must match the file exactly once unless " all". Copy exact text and indentation from the latest read output — not from memory, diffs, or summaries. Use the smallest unique anchor; on ambiguity add parent context, never retry the bare line.
- Each action header needs its own *** SM:FIND. *** SM:PUT states the complete final text that replaces the whole FIND match; an empty body deletes it. *** SM:AFTER keeps the match and inserts its body after the last matched line. A FIND body carrying ⟪old│new⟫ selections needs no action header: each selection rewrites old to new in place, with exactly one "│" divider. Omitting an action without selections is an error.
- Anchors address the file as you read it, never as this payload rewrites it: an anchor cannot match text that an earlier operation in the same payload wrote. Plan every anchor against the current file, so earlier edits never shift later anchors.
- Headers stand alone; bodies are raw lines until the next header or EOF, no closing delimiter. Never use diff prefixes (+/-/space) or @@ hunks.
- In FIND, … captures omitted text: a gap with content after it on its line stays on that line; a gap at line end spans lines. In PUT, each … re-emits the next capture in order. A whole-line … with no capture is an error — type those lines out.
- PUT and AFTER indentation is written verbatim. Failure applies nothing: a match failure returns a copy-ready payload to resend verbatim, a syntax error returns error[SMxxx] with the payload line and the fix. For a new file or a whole-file rewrite use write.
- Requires a current view: Read first, unless successful Write/Edit already observed the file this session. Re-read after external changes.
</ops>

<example>
Keep skipped lines and rewrite one call — … captures in FIND replay in PUT order:
*** SM:EDIT src/users.ts
*** SM:FIND
function load(…) {
	…
	return old(…);
}
*** SM:PUT
function load(…) {
	…
	return fresh(…);
}

Small in-place rewrites ride inside FIND as ⟪old│new⟫; no action header:
*** SM:EDIT src/app.ts
*** SM:FIND
total := ⟪a + b│sum(a, b)⟫
if ⟪debug│verbose⟫ {
	log.Printf("total=%d", total)
}
</example>

<anti-patterns>
WRONG — the second action has no *** SM:FIND of its own, so the used-up PUT cannot host it.
*** SM:EDIT a.go
*** SM:FIND
x
*** SM:PUT
y
*** SM:AFTER
z
RIGHT — *** SM:PUT states the final text, so fold the inserted lines into it.
*** SM:EDIT a.go
*** SM:FIND
x
*** SM:PUT
y
z

WRONG — a body line that spells a recognized header ends the body there, so the anchor is lost.
*** SM:EDIT doc/tool.md
*** SM:FIND
Paste this example:
*** SM:EDIT b.go
*** SM:PUT
const b = 2
RIGHT — use write for files that document this syntax: a body line spelling a recognized header (*** SM:EDIT with a path, *** SM:FIND, *** SM:PUT, *** SM:AFTER) starts a new section and cannot be quoted.

WRONG — a ⟪⟫ selection needs both sides.
*** SM:EDIT a.go
*** SM:FIND
const A = ⟪1⟫
RIGHT — write ⟪old│new⟫, where ⟪old│⟫ deletes; to state whole lines instead, use a PUT body.
*** SM:EDIT a.go
*** SM:FIND
const A = ⟪1│2⟫
</anti-patterns>

<critical>
1. One anchor per action: an insert that belongs under text this payload writes goes into the *** SM:PUT body.
2. Anchors are copied verbatim from the latest read and match the file as read — never text this payload writes.
3. A failure applies nothing: rebuild the whole payload and resend it, never stack a follow-up edit on a rejected one.
</critical>`

// Schema returns the model-facing tool definition for Write.
func (t *WriteTool) Schema() core.ToolSchema {
	return core.ToolSchema{
		Name: "Write",
		Description: `Writes a file to the local filesystem, overwriting any existing content.

- To overwrite, Read the file first unless successful Write/Edit already observed it this session; re-read after external changes.
- Use Edit for every existing-file change; reserve Write for new files or wholesale regeneration.
- Create documentation only when requested or required by the task or repository instructions.
- file_path accepts a plain path, file://, plan://<slug> for the session plan file, or local://<path> for the session scratch space; other schemes are read-only.`,
		Definition: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path": map[string]any{
					"type":        "string",
					"description": "Path or writable resource URI. Relative paths are resolved from the current session working directory.",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "The content to write to the file",
				},
			},
			"required": []string{"file_path", "content"},
		},
	}
}

var _ tool.ShellDirectoryAwareTool = (*ShellTool)(nil)

// Schema describes the selected interpreter with the host's default cwd behavior.
func (t *ShellTool) Schema() core.ToolSchema {
	return t.SchemaWithDirectoryHelp("")
}

// SchemaWithDirectoryHelp keeps host-specific guidance local to this schema.
func (t *ShellTool) SchemaWithDirectoryHelp(help string) core.ToolSchema {
	if help == "" {
		help = "A successful cd updates the session working directory"
	}
	name := t.Name()
	shell, err := t.resolve()
	if err != nil {
		shell = proc.Shell{Kind: proc.ShellBash}
	}
	description := fmt.Sprintf(unixShellDescription, shell, help)
	if name == tool.ToolPowerShell {
		description = fmt.Sprintf(powerShellDescription, shell, help)
	} else if shell.Kind == proc.ShellZsh {
		description += "\n\nUses zsh -f (no user startup files) and inherited environment. Complex or native syntax requires review; Autopilot can review it. Tool/rule name stays Bash."
	} else if shell.Kind == proc.ShellFish {
		description += "\n\n" + fishDescription
	}
	// The second shell is only in play once the user turns it on, so the
	// division of labour is written there and never names a missing tool.
	if t.second {
		description += "\n\n" + secondShellNote(name)
	}
	description += "\n\nRun in the foreground by default. Use background_job only when requested or when you have an independent next step. Use background_service for persistent servers and verify readiness. Services stop when San exits, not on session changes; any self-exit (even code 0) is a failure."
	macro := macroCommandsEnabled()
	if macro {
		description += "\n\nBatch known work in one call: send `steps` instead of `command`. Whenever you already know two or more commands the task needs, send them together instead of one call each. Each inner array is a dependency group: independent read-only commands in it run together, and later arrays wait for every earlier one. Example: {\"steps\":[[\"git status\",\"git diff --stat\"],[\"go test ./...\"]]}. Complete all currently needed work in this batch. Do not invent probes that depend on output you do not have yet. Use `command` for one action or a simple lookup."
	}
	return core.ToolSchema{
		Name:        name,
		Description: description,
		Definition:  shellParameters(macro),
	}
}

const unixShellDescription = `Executes a %s command and returns its output.

- Starts in the session cwd; do not prepend cd to it. %s; other shell state does not persist.
- Use for discovery (rg/find/ls); bound large output with head/wc. Use Read/Edit/Write for file contents.
- No TTY or interactive stdin: use non-interactive flags or piped input. Read-only commands may run without approval.
- Background processes detach; results include the process-group ID and stop commands.`

const powerShellDescription = `Executes a %s command and returns its output.

- Use PowerShell syntax: $env:NAME and backtick escaping. On 5.1, no && or ||; use ";" or "if ($?) { ... }".
- Starts in the session cwd; do not prepend Set-Location to it. %s; other shell state does not persist.
- Use for discovery (Get-ChildItem/Select-String/rg); limit output with Select-Object -First. Use Read/Edit/Write for file contents.
- No interactive console: use non-interactive flags. Simple read-only pipelines may run without approval.`

// fishDescription teaches fish's language: it is not POSIX sh, and a bash
// command usually fails rather than silently doing something else.
const fishDescription = `Uses fish --no-config (no user startup files) and inherited environment; the tool and rule name is Fish. Write fish syntax, not POSIX sh:

- Assign with set: set -l name value; read with $name. No VAR=value prefixes.
- Command substitution is (command); arithmetic is math. No heredocs.
- Use and/or/not or ; to chain commands; && and || work but are not idiomatic.
- Read-only plain commands may run without approval. Anything with expansions, substitutions, quoting, redirections or operators requires review; Autopilot can review it.`

func shellParameters(macro bool) map[string]any {
	properties := map[string]any{
		"command": map[string]any{
			"type":        []string{"string", "null"},
			"description": "The single command to execute. When you already know two or more commands, prefer one steps call and omit this field.",
		},
		"description": map[string]any{
			"type":        []string{"string", "null"},
			"description": "Short action label for approvals/tasks; omit or null to show the command.",
		},
		"timeout_ms": map[string]any{
			"type":        []string{"integer", "null"},
			"minimum":     1,
			"maximum":     maxShellTimeoutMS,
			"description": fmt.Sprintf("Execution deadline in ms (default %d, max %d), not a backgrounding threshold. Omit or null for background_service.", defaultShellTimeoutMS, maxShellTimeoutMS),
		},
		"execution_mode": map[string]any{
			"type":        []string{"string", "null"},
			"enum":        []any{shellForeground, shellBackgroundJob, shellBackgroundService, nil},
			"description": "foreground (default/null) waits for completion; background_job returns a task ID immediately; background_service runs a managed service without a deadline.",
		},
	}
	if macro {
		properties["steps"] = map[string]any{
			"type":        []string{"array", "null"},
			"description": "Dependency groups of commands, at most 10 groups and 20 commands total. Prefer this over repeated single-command calls when two or more commands are already known. Commands in one inner array have no output dependency and may run together; later arrays wait. Each command starts in the session cwd.",
			"minItems":    1,
			"maxItems":    maxShellSteps,
			"items": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": maxShellCommands,
				"items": map[string]any{
					"type":      "string",
					"minLength": 1,
				},
			},
		}
	}
	return map[string]any{
		"type":       "object",
		"properties": properties,
		"required":   []string{},
	}
}

// secondShellNote divides work between the two Windows shells.
func secondShellNote(name string) string {
	if name == tool.ToolPowerShell {
		return "Bash (Git for Windows) is also available for POSIX tools/scripts; use PowerShell for Windows-specific work."
	}
	return "PowerShell is also available for Windows-specific work; use Bash for POSIX tools/scripts."
}
