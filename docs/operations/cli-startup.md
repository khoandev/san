# Testing CLI startup modes

## Overview

`cmd/san` dispatches interactive sessions to `tui.Run` and print mode to `cli.Print`. `san acp` starts the independent `acp.Run` host and reserves stdout for protocol frames; it does not start either terminal host.

| Flag | Behavior |
|------|----------|
| `san` | Launch interactive TUI |
| `san -p "prompt"` | Non-interactive: print response to stdout, no TUI |
| `san --plan "task"` | Start in plan (read-only), planning the task |
| `san -c` | Resume the most recent session |
| `san -r` | Pick a session from a list |
| `san -r <id>` | Resume a specific session directly |
| `san -c --fork` | Fork the most recent session |
| `san -r <id> --fork` | Fork a specific session |
| `san --plugin-dir PATH` | Load plugins from a directory |
| `san version` | Print version string |
| `san help` | Print help |

## UI Interactions

- **Interactive mode**: full TUI with input box, streaming output, and status bar.
- **Print mode (`-p`)**: `san -p ""` reads a prompt from stdin. An empty or whitespace-only prompt exits with an error instead of opening the TUI.
- **Plan mode**: the status bar shows `▤ read-only`; the working tree is denied while the session's plans directory stays writable, so the model writes `<session dir>/plans/<slug>-plan.md` and calls `SubmitPlan` with the slug. The plan file is drawn above a five-answer review: execute fresh, compact then execute, keep the research, refine with feedback, or save and keep the review open. Approve-and-keep-context is withheld above 95% context. Any approval returns to the previous mode; refine keeps plan mode on. Shift+Tab cycles normal → accept-edits → autopilot → plan (YOLO follows when enabled); the approved plan survives compaction and resume, and `/plan-review` reopens the newest file. In the TUI, `/plan` toggles the mode (a second `/plan` leaves it), `/plan <task>` enters it and starts planning that task, and `/plan off` leaves it. `--plan` and `planDefaultOnStartup` are ignored when `planEnabled` is false. Approval needs the TUI: a `-p` run has no review channel, so `SubmitPlan` reports the plan in its reply instead. See [plan mode](../features/plan-mode.md).
- **Session resume (`-r`)**: a scrollable session picker is shown before the TUI starts.

## Automated Tests

```bash
GOCACHE=/tmp/gocache go test ./tests/integration/cli/... ./tests/integration/session/...
```

Covered:

```
TestVersionCommand                — san version prints version string without provider
TestHelpCommand                   — san help shows usage text
TestNonInteractivePrintMode       — -p writes response to stdout, no TUI
TestSessionFork_IsIndependent     — --fork creates independent session with ParentSessionID
TestSession_ContinueRestoresMessages — -c restores all messages in correct order
```

Plan mode's gate is the read-only gate, covered by `TestReadOnlyMode_BlocksWriteTools`,
`TestReadOnlyMode_AllowsReadTools`, and `TestReadOnlyMode_ShellCommands` in
`internal/setting/permission_test.go`; `TestReadOnlyModePermitsOnlyThePlansDirectory`
covers the plan-directory exception. The submission flow is covered by
`internal/tool/plan/submitplan_test.go`, the review and `/plan-review` by
`internal/app/tui/plan_test.go`, and slug/containment by
`internal/planfs/planfs_test.go`.

## Interactive Tests (tmux)

For transcript-specific startup validation, including `-c`, `-r`, `--fork`, and project transcript layout, see `docs/packages/session.md`.

```bash
tmux new-session -d -s t_cli -x 200 -y 50

# Test 1: Basic TUI startup
tmux send-keys -t t_cli 'san' Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: TUI appears with input box and status bar

# Test 2: Non-interactive print mode
tmux send-keys -t t_cli C-c
tmux send-keys -t t_cli 'san -p "what is 1+1"' Enter
sleep 5
tmux capture-pane -t t_cli -p
# Expected: "2" on stdout; no TUI launched

# Test 3: Plan mode startup
tmux send-keys -t t_cli 'san --plan "analyze this project"' Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: [PLAN MODE] visible in status bar
tmux send-keys -t t_cli C-c

# Test 4: Session resume picker
tmux send-keys -t t_cli 'san -r' Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: session list sorted by recency; navigate with arrow keys
tmux send-keys -t t_cli C-c

# Test 5: Continue latest session
tmux send-keys -t t_cli 'san -c' Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: latest session opens immediately with prior history
tmux send-keys -t t_cli C-c

# Test 6: Resume specific session by ID
PROJECT_DIR=$(find ~/.cache/san/projects -mindepth 1 -maxdepth 1 -type d | head -1)
SESSION_ID=$(find "${PROJECT_DIR}/sessions" -mindepth 1 -maxdepth 1 -type d | head -1 | xargs basename)
tmux send-keys -t t_cli "san -r ${SESSION_ID}" Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: specified session loads directly without picker
tmux send-keys -t t_cli C-c

# Test 7: Version command (no provider needed)
tmux send-keys -t t_cli 'san version' Enter
sleep 1
tmux capture-pane -t t_cli -p
# Expected: version string printed to stdout

# Test 8: Help command
tmux send-keys -t t_cli 'san help' Enter
sleep 1
tmux capture-pane -t t_cli -p
# Expected: usage text with flags and subcommands

# Test 9: Plugin dir flag
mkdir -p /tmp/cli_plugin_test/.san-plugin
mkdir -p /tmp/cli_plugin_test/skills/hello
cat > /tmp/cli_plugin_test/.san-plugin/plugin.json << 'PEOF'
{"name": "cli-test", "version": "1.0.0", "description": "test"}
PEOF
cat > /tmp/cli_plugin_test/skills/hello/SKILL.md << 'PEOF'
---
name: hello
description: Say hello
allowed-tools: []
---
Say "plugin loaded" and nothing else.
PEOF
tmux send-keys -t t_cli 'san --plugin-dir /tmp/cli_plugin_test' Enter
sleep 2
tmux send-keys -t t_cli '/skills' Enter
sleep 1
tmux capture-pane -t t_cli -p
# Expected: "hello" skill listed from plugin
tmux send-keys -t t_cli C-c

# Test 10: Fork latest session
tmux send-keys -t t_cli 'san -c --fork' Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: new session with history from latest session

# Test 11: Fork specific session by ID
tmux send-keys -t t_cli C-c
tmux send-keys -t t_cli "san -r ${SESSION_ID} --fork" Enter
sleep 2
tmux capture-pane -t t_cli -p
# Expected: new session forked from the specified session

tmux kill-session -t t_cli
rm -rf /tmp/cli_plugin_test
```
