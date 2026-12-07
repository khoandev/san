---
package: github.com/genai-io/san/internal/tool
layer: feature
---

# tool

Registry of built-in tools the agent can call, with their JSON schemas,
permission gate, side-effect plumbing, and per-call dispatch.

## Purpose

Built-ins register at init time. `Execute(name, params, cwd)` resolves the tool,
checks permissions, and returns output, side effects, and audit metadata.

Shell selection: `SAN_SHELL` → supported Unix `$SHELL` (bash, zsh, fish) →
platform default. Prompts name the interpreter; execution titles use stored
labels (`bash`, `zsh`, `fish`, `pwsh`, `PS`). Tool/rule identifiers are `Bash`
(including zsh), `Fish`, or `PowerShell`; a bare Bash or Fish rule names the
same shell slot, while a pattern stays its own shell's syntax. Windows
offers its other shell via `/tools`. Use `IsShellTool` to identify any of them.

## Contract

Built-in tool registry: tools register at init time; consumers fetch by name and dispatch through the permission gate. The package exposes `*Registry` directly — no Service interface.

```go
package tool

// Registry is the opaque handle. Type exported; fields unexported.
type Registry struct { /* internal fields */ }

func (r *Registry) Register(t Tool)
func (r *Registry) Get(name string) (Tool, bool)
func (r *Registry) List() []string
func (r *Registry) Execute(ctx context.Context, name string, params map[string]any, cwd string) toolresult.ToolResult

// Adapter side-effect handoff, keyed by tool call ID.
func PopSideEffect(toolCallID string) any

// Package-level access
func Initialize(opts Options)
func Default() *Registry
func SetDefaultRegistry(r *Registry)  // test-only
func ResetDefaultRegistry()           // test-only
```

## Agent delegation

Delegate only for a clear benefit and with little need for prior conversation
context; otherwise work directly.

## Shell arguments

The model-facing shell interfaces (`Bash`, `Fish`, `PowerShell`) accept one of
two call shapes: `command` (string) for one action, or `steps` (array of command
arrays) to batch known work into one tool call. The shapes are exclusive, and
`steps` cannot run in the background.

`steps` is a dependency list. Inner arrays are groups: commands in one group
declare no output dependency, so read-only commands in it run together; a
mutating command runs alone in order. Later groups wait for every earlier group.
At most 10 groups and 20 commands total are accepted. Each command starts in the
session cwd.

Permissions, deny and ask rules, hooks, and always-allow rules evaluate each
command in a macro call, not the wrapper. A macro may run without approval only
when every command is classified read-only. Batching is on by default; set
`macroCommands` to `false` in settings to reject `steps` and hide it from the
schema on the next session.

Both shapes also accept:

- `description`: optional short string describing the work.
- `execution_mode`: optional string, one of `foreground` (default),
  `background_job`, or `background_service`.
- `timeout_ms`: optional positive integer in milliseconds for finite foreground
  commands and background jobs (default 120000, maximum 600000). Omit it or use
  `null` for services. It limits execution, not how long to wait before returning.
  In a `steps` call it applies to each command.

JSON `null` for an optional argument is treated as omitted. Prefer leaving
`execution_mode` out for ordinary commands: foreground execution returns the
result before the next step. Use background jobs only for genuinely independent
work, and services only for long-running processes with an explicit readiness
check and cleanup plan. Starting a service does not prove it is healthy.

Batch known work in one call: put independent reads, searches, and listings in
the same group, and put dependent edits and validation in later groups. Do not
add probes that need output the call does not have yet. This replaces several
provider-visible tool turns with one while keeping dependency order.

The old `timeout`, `run_in_background`, and `lifetime` fields are runtime-only
compatibility inputs, not model-schema properties. Explicit conflicts between
canonical and legacy arguments are errors, not mode overrides. Validation errors
are rejected before human approval and checked again before process launch; they
must not be replaced with a generic approval prompt. This cleanup does
not change `Agent.run_in_background` or task lifecycle metadata. See
[task](task.md#shell-jobs-and-services) for service and session ownership rules.

## Read URL proxy

`Read` of an `http(s)` URL uses `HTTPS_PROXY` for HTTPS URLs, `HTTP_PROXY` for
HTTP URLs, and `NO_PROXY` for direct connections to matching hosts. Set these in
the terminal before starting San. For example, if the proxy listens on port 7890
and is reachable from the terminal at `127.0.0.1`:

```sh
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 san
```

In WSL, use an address reachable from the distro; Windows localhost is not
always shared. Direct connections still check the resolved IP. When a proxy
resolves the target hostname, it owns that check, so configure only a trusted
proxy that restricts outbound requests to public destinations.

## Internals

- `Registry` (`registry.go`) — name → `Tool` map plus alias map. The
  package-level `defaultRegistry` is the singleton; subpackages call
  `tool.Register(...)` from `init()`.
- Schemas (`schema_base.go`, `schema_agent.go`, `schema_task.go`) — JSON
  schema fragments shared by the built-in tools.
- Permission gate (`perm/`) — wraps tool execution with
  `setting.HasPermissionToUseTool`. Returns deny / ask / allow.
- Side-effect store — `Execute` may return a token; the consumer calls
  `PopSideEffect(token)` to retrieve a queued action (e.g. a pending
  file write).
- Subpackages own their tools: `fs/` for filesystem, `web/` for HTTP reads,
  `agent/` for the Agent tool, `task/` for task tools, `skill/` for skill
  invocation, etc.

## Lifecycle

- Registration: tools register from `init()` in their subpackages.
- `Initialize(Options{})` flips the singleton to `defaultRegistry` —
  before that, `Default()` already returns `defaultRegistry`, so
  `init()`-time registrations are not lost.
- Per-call: `Execute` is goroutine-safe; the registry uses an RWMutex.
- `Write` and `Edit` replace file contents through `atomicfile.WriteFile` so
  failed writes leave the original intact. Existing permissions and symlink
  targets are retained; new files honor the umask. Replacement changes the
  inode, so hard-link aliases retain their old contents; devices, pipes and
  other non-regular targets are rejected.
- `Edit` takes one `payload` of sloppy anchored patches (`*** SM:EDIT <path>`,
  `*** SM:FIND`, `*** SM:PUT`/`*** SM:AFTER`). A payload may carry several
  files' sections; each file is read, matched and written once, and a call
  writes nothing unless every section applies. Anchors always resolve against
  the bytes read before the call, never against earlier operations' output.
  `fs/sloppy` lexes and parses the payload and exposes `TargetPaths` for
  permission checks; `fs/sloppyedit` plans and applies it.
- Foreground shell capture is bounded while the full stream is drained and
  counted. Model output and hook stdout/stderr each retain at most 30,000 bytes
  plus a truncation notice. Interactive capture and unfinished prompt text are
  bounded too. Background output streams directly to the task log, with the
  existing 512 KiB in-memory preview; stdout/stderr share their arrival order.
- Shell progress and final display details use the same exact interleaved row
  count, including an unfinished last row. SDK `Report` carries `BashDetails`
  through `ToolUpdate` for the UI, not the model conversation. `TailTruncated`
  distinguishes a bounded byte suffix from complete output; omission counts
  must not be inferred from rounded counter text or retained newlines alone.

## Tests

```
internal/tool/execute_test.go         — dispatch and not-found behavior.
internal/tool/schema_registry_test.go — schema generation, including the Agent tool.
internal/tool/pretool_hook_test.go    — PreToolUse hook outcomes and the permission gate.
internal/tool/fs/write_failure_test.go — failed writes preserve original contents.
internal/tool/fs/shell_options_test.go — mode/default/null/legacy parsing and runtime execution.
internal/tool/fs/shell_schema_test.go — canonical nullable schemas sent through both OpenAI protocols.
internal/tool/fs/shell_output_test.go — bounded capture and complete background logs.
```

## See Also

- Code: `internal/tool/`
- Primitive: [`packages/core.md`](core.md) (`Tool` and `Tools` interfaces)
- Permission gate: [`packages/setting.md`](setting.md), [`concepts/permission-model.md`](../concepts/permission-model.md)
- MCP-registered tools: [`packages/mcp.md`](mcp.md)
- Layer: `feature`
