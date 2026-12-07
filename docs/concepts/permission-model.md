# Permission Model

Every tool call passes through one gate: `setting.HasPermissionToUseTool`.
This page documents the inputs, the decision pipeline, and how the
foreground TUI and subagents differ.

For the Claude-Code-compatible rule syntax see
[`guides/claude-permission-compat.md`](../guides/claude-permission-compat.md).

## Vocabulary

| Term | Meaning |
|---|---|
| **Behavior** | The intent: `allow`, `deny`, or `ask`. |
| **Decision** | Behavior + reason + suggested rule edits. The runtime returns one of these per call. |
| **Mode** | Session-wide policy. See the mode table below. |
| **Rule** | A pattern matched against `toolName + args`. E.g. `Bash(git status:*)`, `Write(./src/**)`. |
| **Session permissions** | Per-session rules accumulated from hook responses and approval modals. Reset on session end. |
| **Confirmation tier** | A check that outranks allow rules. Some require a human; others can be reviewed by Autopilot. |

## Modes

`setting.OperationMode` (`internal/setting/settings.go`) has six values:

| Mode | `String()` | Behavior |
|---|---|---|
| `ModeNormal` | `normal` | Safe tools auto-allow; everything else prompts. |
| `ModeAutoAccept` | `accept edits` | Edit/Write auto-allow; other gated tools prompt. |
| `ModeAutoPilot` | `autopilot` | Edits auto-allow; other gated calls go to the judge unless policy requires a human. |
| `ModeBypassPermissions` | `YOLO` | Allow everything except deny rules and the circuit breaker. |
| `ModeDontAsk` | `don't ask` | Coerce `ask` → `deny`; never prompt. |
| `ModeReadOnly` | `read-only` | Read-only tools, MCP tools, and shell commands that match no oh-my-pi destructive pattern (fail-open); write tools denied. |

The cycle steps through normal / accept-edits / autopilot / read-only, and
`cycleModesWithBypass` adds YOLO mode last. `ModeDontAsk` is entered
programmatically (headless runs), not by cycling.

Plan mode is not an operation mode. `/plan` (or `--plan`) switches the session
to `ModeReadOnly`; a TUI-level plan store, reminder, and `SubmitPlan` tool wrap
it. The review offers four answers: implement here, start a fresh session from
the plan alone, compact the conversation then implement, or keep planning.
Every approval returns to the mode the user planned from, and the approved plan
is re-emitted as a reminder — so it survives compaction and resume without
rebuilding the system prompt. Plan mode is TUI-only: the ACP host does not offer
`SubmitPlan`, so no approval reaches it.

The TUI starts in the last-used mode if one was saved, otherwise in
`permissions.defaultMode` if set, otherwise in YOLO. To start in normal mode,
switch to it with Shift+Tab (San remembers the choice), or set
`permissions.defaultMode` to `normal` if no last-used mode has been saved.

`allowBypass` is opt-out and can be toggled from `/settings › permissions`.
Locking it removes YOLO from the mode cycle and falls back to normal whenever
the startup mode would be YOLO. It also drops a session already running in
YOLO back to normal.

That gate covers the foreground cycle only. `allowBypass` is read in two
places — `OperationMode.NextWithBypass` and `env.ApplyDefaultPermissionMode`
— and the subagent path (`subagent.NormalizePermissionMode`) is not one of
them, so an agent declaring `mode: bypassPermissions` runs unrestricted
even while the gate is locked.

## Decision Pipeline

`HasPermissionToUseTool` walks nine steps in order; the first to produce a
decision wins. The step list here mirrors the comment block above the
function in `internal/setting/permission.go` — keep the two in sync.

1. **Deny rules** — `permissions.deny`, merged across user and project tiers.
2. **Circuit breaker** — a recursive removal of the filesystem root or the
   home directory. The one check no mode may skip, bypass included.
3. **BypassPermissions mode** — allow everything that got past 1 and 2.
4. **Confirmation checks** (skipped by bypass) — destruction, sensitive paths,
   data exfiltration, and out-of-working-directory edits require a human.
   Work-discarding git and native zsh syntax require review even with a grant,
   but Autopilot can review them unless an explicit ask rule matches.
5. **Ask rules** — `permissions.ask`. An explicit ask outranks Autopilot and
   grants.
6. **Session permissions** — rules accumulated during the run from approval
   modals and hook updates.
7. **Allow rules** — `permissions.allow`.
8. **Mode default** — `setting.ModeDefault`, the mode table above. This is
   where AutoPilot marks a prompt `Judgeable`.
9. **Headless / DontAsk coercion** — `ask` becomes `deny` when nobody can
   answer.

Hooks sit on either side of this gate rather than inside it:

- A **`PreToolUse`** hook runs before the gate. It can block the call,
  rewrite the input, force a prompt, or answer `allow`. An `allow` only
  waives the routine prompt — `setting.CanApproveByHook` re-checks it, so a
  deny rule, the circuit breaker, either confirmation tier or an explicit
  ask rule still sends the call through the gate. This boolean checks eligibility;
  it neither invokes a hook nor approves the call.
- A **`PermissionRequest`** hook fires when a call has reached a prompt.

The pipeline lives in `internal/setting/permission.go`. The Unix shells share
one analysis: `bash_ast.go` parses the command and matches per-argv patterns
(`Bash(git status:*)` allows `git status -uall` but not `git push`). Fish
shares Bash's read-only classifier (both are fail-open), but it has its own
grammar and no parser here, so only plain commands — literal words and blanks,
with no quoting, expansion, substitution, redirection or operators — are used
to derive an exact allow rule; anything else yields no rule and is reviewed
against the session's rules instead. Zsh keeps Bash's tool identity, and
native zsh syntax requires review. Allow rules match the
executable as written, so `Bash(git:*)` does not cover `./x/git`, and a command
that expands at run time (`$VAR`, `$(...)`, `<(...)`, `$((...))`) matches no
narrow allow rule. Deny rules and the safety checks match by basename and look
inside substitutions, so neither form slips past them.

Shell invocations that match no destructive pattern short-circuit to allow at
the mode-default step (`setting.IsReadOnlyShellCommand`). The classifier is
oh-my-pi's `isSafeCommand`, ported verbatim from
`examples/extensions/plan-mode.ts`: a command is read-only unless one of its
`DESTRUCTIVE_PATTERNS` matches. The list names filesystem writers (`rm`,
`rmdir`, `mv`, `cp`, `mkdir`, `touch`, `chmod`, `chown`, `chgrp`, `ln`, `tee`,
`truncate`, `dd`, `shred`), output redirection (`>` unless it is `<>`, and
`>>`), package mutations, the destructive git verbs, privilege and process
control, service managers, and editors. Redirects that write nothing — output
to `/dev/null` and file-descriptor duplication such as `2>&1` or `2>&-` — are
stripped before the list is matched, so silencing or merging output stays a
read. Quoted text is matched only after masking: `rg "truncate"` searches for
the word, it does not run `truncate`. The exception is the operand text of a
command that executes what it is handed (`sh -c`, `eval`, `sudo`, `ssh`,
`xargs`, the interpreters), which is matched as written inside quotes too.
The classifier is fail-open, so a command the list does not name — a
compiler, a build tool, an interpreter, an infrastructure CLI, an
env-prefixed command — is treated as a read and runs unprompted, in every
mode. Bash and Fish share it.
This replaces the retired Grep/Glob tools — search runs through the shell tool
without approval prompts, in every mode including explore. MCP tools
(`mcp__<server>__<tool>`) are read-tier in read-only and explore for the same
reason: the SDK exposes no `readOnlyHint` to classify them, so the tier is
fail-open and `permissions.deny` is how to fence one. Deny/ask rules
and the safety checks still run first and override it, and they are what catches
what the fail-open classifier lets through. The safety checks
are layered: the circuit breaker (a recursive removal of the filesystem
root or the home directory, including literal directory changes followed by
recursive removal of its contents in the same shell scope) holds in every mode,
bypass included. Confirmation tiers are skipped by `bypassPermissions` mode.

The git subcommand table in `bash_ast.go` no longer classifies reads. It backs
one safety check — a literal `cd` followed by a mutating `git` in the same
scope, the bare-repository RCE vector — where git global path options (`-C`,
`--git-dir`, `--work-tree`), unknown options, configuration and executable
overrides, and `git grep -O` all disqualify a command from the exceptions.
`bash_git_options_test.go` and `bash_git_mutation_test.go` cover that table.

## Subagent Permission Resolution

The foreground and subagent gates both use `setting.ModeDefault` for
mode-specific default decisions, but otherwise have separate pipelines:
foreground requests may use settings, session rules, hooks, and the approval
bridge, while subagents apply their own `deny_tools`/`allow_tools` rules.
A live main-session UI can answer a subagent's ordinary `ask` decision; it cannot
override a backend `deny`.

- Main conversation: `agent.PermissionGate` waits for the UI, then routes the
  decision to the original tool call.
- Foreground and background subagents: `Executor.SetInteractions` binds the
  session UI. The backend forwards only ordinary prompts:
  - `explore` — reads only; mutations remain hard denials.
  - `default` — reads auto-allow; other ordinary actions require approval.
  - `acceptEdits` — Edit/Write auto-allow; other ordinary gated actions prompt.
  - `dontAsk` — prompting decisions remain denials.
  - `bypassPermissions` — ordinary actions skip approval after `deny_tools` and
    the root/home-removal circuit breaker; parent-only tools stay blocked.
- A subagent with no live UI fails a prompting tool call promptly. It never
  silently grants permission or waits on an unpolled channel.
- Existing worker safety/confirmation hard denials, read-only boundaries and
  constrained tool rules remain authoritative, including after a user approval.
- Worker approvals offer **Yes / No** for that invocation only. They do not
  add parent-session or persistent rules. The UI records the worker's identity,
  tool-call correlation, working directory and effective mode.
- Real `AskUserQuestion` requests still need an answer in YOLO. The parent's
  copilot does not invent answers to worker questions.

The UI owns one FIFO across approvals, questions and secret prompts. An answer
resumes exactly the suspended caller. Cancellation removes its request without
canceling independent background workers; session reset/close invalidates the
transport and all its outstanding requests. Stale answers cannot resolve a
successor request. Both gates retain `setting.ModeDefault` as their mode table.

One subagent-specific rule composes with the pipeline:

- **Flat spawning** — only the main conversation spawns subagents. The `Agent`
  tool is parent-only, so a subagent never sees its schema; there is no
  spawn-permission logic on the subagent side at all. `SendMessage` (main ↔ a
  running subagent) follows the ordinary mode pipeline like any other tool.
  See [`packages/mail.md`](../packages/mail.md).

## The Gray Zone: The Judge

In `ModeAutoPilot`, a call that would prompt is offered to a judge
before it is offered to the user. One flag decides which calls those are,
and the judge has no say in it:

- `PermissionDecision.Judgeable` (`internal/setting/permission.go`) marks a
  prompt the judge may weigh.
- The mode default and judgeable confirmation checks set it only in Autopilot mode.
- `PermissionGate.Check` (`internal/runtime/permission.go`) offers a judgeable
  prompt to the judge; `allow` short-circuits, anything else falls through to
  the human prompt.
- The judge fails closed: `PermJudgeFunc` must return the zero value on any
  error, so a broken or slow judge escalates rather than approves.

The circuit breaker and human-only confirmation checks never reach the judge.
Native zsh syntax (including `$(...)`) can reach Autopilot for review of the
whole command, but cannot create an exact allow rule or be pre-approved by a
hook or existing grant. Outside Autopilot it requires human confirmation
unless bypass is active.

The judge itself lives in `internal/autopilot/judge/`.

## Hooks Can Mutate Permissions

In the main conversation, the `PermissionRequest` hook fires before the modal
is shown. The hook can:

- Force `allow` or `deny` for this single call.
- Append session-scope rules to be applied to subsequent calls.
- Switch the mode (e.g. flip to `acceptEdits` for the rest of the
  session).
- Rewrite the tool args (e.g. canonicalize a path).

See [`packages/hook.md`](../packages/hook.md) for the request/response
shape, and `PermissionUpdate` in `internal/hook/types.go` for the
mutation payload.

## PowerShell

Where the shell is PowerShell (the Windows default, or `SAN_SHELL`),
shell calls go to the `PowerShell` tool and are classified in PowerShell's own
terms — there is no PowerShell parser, so every judgment errs one way:

- **Read-only** runs without asking: one pipeline of read-only cmdlets
  (`Get-ChildItem`, `Get-Content`, `Select-String`, `Sort-Object`, …) or
  read-only `git`/`rg`, with nothing that could hide more — no `;`, `&&`, `||`,
  `&`, `(`, `{`, `$`, `@`, `[`, backtick, redirection or newline — and no UNC
  path.
- **Rules** name the exact command, or `PowerShell(name:args-glob)` like Bash's.
  An allow rule broader than the exact command covers a simple command only, so
  a prefix never waves through a chained one; deny and ask fire on any statement
  anywhere in the command.
- **Confirmation** — a recursive `Remove-Item` (any alias, any `-r…`
  abbreviation, `rd /s`), disk and partition cmdlets, scheduled tasks, services
  and elevation — is found anywhere in a statement, so wrapping it in
  `cmd /c` or `pwsh -c` does not hide it. A recursive removal of a drive root
  or the home directory trips the circuit breaker, even in bypass mode.
- A bare `Bash`, `Fish` or `PowerShell` in an allow, deny or `allow_tools` list
  names the shell tool, whichever the platform has; a bare Bash or Fish names
  the same Unix shell slot. A pattern is its shell's syntax: `Bash(git status)`
  never applies to PowerShell or to fish.

## Implementation Pointers

- Decision gate: `internal/setting/permission.go` → `HasPermissionToUseTool`.
- Rule parser + Bash AST: `internal/setting/bash_ast.go`.
- Approval modal flow: `internal/runtime/permission.go` (`PermissionGate`).
- Gray-zone judge: `internal/autopilot/judge/`.
- Hook-allow invariant: `internal/setting/permission.go` → `CanApproveByHook`,
  applied in `internal/tool/gate.go`.
- Subagent permission resolution: `internal/subagent/executor.go`.
- Hook integration: `internal/hook/executor.go` → `applyPermissionDecision`.

## See Also

- Packages: [`setting`](../packages/setting.md), [`tool`](../packages/tool.md), [`runtime`](../packages/runtime.md), [`subagent`](../packages/subagent.md), [`hook`](../packages/hook.md)
- Compatibility note for Claude Code rule files: [`guides/claude-permission-compat.md`](../guides/claude-permission-compat.md)
