# Testing slash commands

## Slash commands

From the repository root, run the registry, command handler, and TUI tests:

```sh
go test ./internal/command ./internal/app/tui/input ./internal/app/tui
```

For a manual check of the [slash command guide](../guides/slash-commands.md), start the `san` build under test in a disposable workspace. Use a configured model for checks that need a completed turn.

```sh
work=$(mktemp -d)
tmux new-session -d -s t_cmds -c "$work" -x 220 -y 60 san
# Wait until capture-pane shows the input prompt before continuing.
tmux capture-pane -p -t t_cmds
tmux send-keys -t t_cmds -l '/mod'
tmux capture-pane -p -t t_cmds
```

Wait for the prompt before sending input. `/mod` should suggest `/models` before submission. Attach with `tmux attach -t t_cmds` for the remaining checks; dismiss each picker before entering another command.

| Input | What to check |
|---|---|
| `/help` | The available commands are listed. |
| `/models`, `/search`, `/skills`, `/agents`, `/mcp`, `/plugin`, `/memory`, `/resume`, `/tools` | Each opens its corresponding picker or panel. |
| `/think` | With multiple advertised efforts, the status bar changes to the next one. |
| `/context limit` | Usage explains how to set or reset the limit. |
| `/init` | Check for `AGENTS.md` in the disposable workspace after initialization. |
| `/fork`, `/compact`, `/clear` | Start with conversation history. Check that the fork retains it, compaction summarizes it, and clearing resets the visible conversation. |

End the test session with `tmux kill-session -t t_cmds`.
