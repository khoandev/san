# Context Management

San keeps the start of each request unchanged when it can, so the provider can reuse cached input. When something changes, San sends the new state instead of preserving a stale prompt for the sake of a cache hit.

## Principles

- **Keep the prefix predictable.** The same inputs should produce the same text and order. Don't reorder tools or rewrite old messages on a no-op reload.
- **Send details when needed.** Keep `AGENTS.md` to rules and pointers, and load skill bodies on demand. [Auto Memory Asides](auto-memory.md#index-preview) keep the `MEMORY.md` preview and lookups out of the main conversation; only selected note previews reach the main model.
- **Keep permissions live.** A schema tells the model what it can ask for, not what it may execute. Check permissions at execution time.

[Asides](aside.md#context-and-caching) follow these rules whether they reuse the main conversation's prefix or build their own request.

## Pruning without breaking the cache

[`contextprune`](../packages/contextprune.md) trims the request, never the
history. It removes a duplicate read-only tool output when a later call returns
the same answer, replaces the arguments of an old failed call with a short
marker while keeping the error text, and at the high-water mark replaces a
large old result of a replayable call with a marker that asks the model to
replay it. The latest duplicate always survives.

Pruning is deliberately conservative because a changed message invalidates the
provider's cached prefix from that point forward:

- It runs only at a user-turn boundary, or mid-turn when the prompt crosses
  75% of the budget, and no more often than the cooldown. A high-water pass
  ignores the cooldown so it can still run before compaction.
- It requires the prompt to be at least 35% of the budget and the removed
  tokens to be at least half of the tokens after the first changed message. A
  small saving early in a long prompt is rejected: the cache rewrite would cost
  more than the tokens saved. At 75% the ratio check is skipped, because
  compaction there rewrites the whole history and loses more.
- The current turn and the newest turns are protected, as are edits, writes,
  delegated results, skills, tasks, and todos. A high-water pass protects only
  the current turn: a long single-task session may keep all of its work inside
  one user turn.
- Decisions stick to call IDs, so a placeholder does not alternate between
  requests.

[RTK](../guides/configuration.md#rtk) already compresses shell output, Sloppy
Edit avoids retrying a bad edit payload, and
[Macro Commands](../guides/configuration.md#macrocommands) reduce the number of
shell round trips. Pruning only touches shell calls it can replay: a command
must be read-only, and a macro qualifies only when every step is read-only.
Pipes and quoting are fine; expansions, redirections, and fish chaining words
are not. Failed Sloppy Edit payloads are the main target of error purging.

A protected read is matched after its [selectors](resources.md#selectors) are
stripped, so `plan://ship?ifVersion=...` stays protected like `plan://ship`.
Selectors remain part of the call signature, so a conditional read and a full
read are not collapsed as duplicates.

An oversized tool result keeps a short preview plus a stable
`artifact://<call-id>` marker. The full body leaves the prompt, and the model
can read it on demand through the Read tool; the router's bounded content cache
serves a repeated read without touching the tool again.

## Request layout

| Request field | What goes in it |
|---|---|
| `tools` | Schemas for the tools San advertises, including enabled MCP tools. |
| `system` | **Agent instructions** first: identity, behavior, and San's rules. Then the **execution environment**: working directory, date, platform, and shell. A Persona can add guidance but cannot remove San's base rules. |
| `messages` | User input, assistant replies, tool results, and reminders such as project instructions, skill descriptions, or recalled note previews. |

A working directory change updates the environment without rewriting the agent instructions. Check the live Git branch and working tree on demand rather than freezing them in the prompt. The environment doesn't yet have a separate cache entry: sdk-go serializes the Anthropic system prompt as one block. Anthropic caches prefixes in `tools → system → messages` order. Changing a tool schema can invalidate the rest of the prefix; changing the environment can invalidate the system block. A cache breakpoint after the agent instructions needs SDK support. Use `cache_read` to verify reuse.

## Reminders and hot reload

San preserves the user input and appends each reminder as a separate `content[]` text block in the same user message. User and project instructions label each file by path and scope. San reads user instructions, then the `AGENTS.md` chain from the repository root to the working directory, plus rules and `AGENTS.local.md`, under a shared size cap. Skills and auto memory are separate sources; full skill bodies and memory notes load when needed.

The SDK's Anthropic driver keeps the block list. Its OpenAI Chat and Responses drivers, also used by Copilot, may flatten text-only messages on the wire. Blank lines preserve the boundaries in that case. Inspector's **Raw SDK request** shows the native block list before provider encoding.

On reload, unchanged reminder text isn't appended again. A new value supersedes the old one; a removal is explicit. Changes apply at the next inference boundary supported by the host, not to a request already in flight. The `<system-reminder>` tag formats the text; it does not confer authority.

## Compaction and resume

```text
summarize dialogue → commit context.compact → replace active messages → continue
```

Auto-compact can run near the [context limit](token-limits.md) or after a provider rejects an oversized request. It sends the summary and fresh reminders as separate blocks before continuing. With manual `/compact`, the next user input continues from the summary.

The full transcript stays intact. Resume loads only the active messages, adds any missing or changed reminders, and doesn't rerun old tools. The TUI reports changes to recorded agent instructions, not environment-only changes.

## Implementation and checks

| Where | Responsibility |
|---|---|
| `internal/core/system` and `internal/core/run.go` | Assemble and refresh the system prompt. |
| Hosts and [`reminder.Queue`](../packages/reminder.md) | Hosts register sources; the queue prepares reminder updates for input. |
| `internal/core/compact.go`, `internal/runtime/compaction.go` | Trigger compaction and restore context. |
| `internal/runtime/contextprune` | Trim request-only duplicate output and old failed arguments under a cache-cost gate. |
| `internal/resource` | Resolve selectors, metadata, conditional reads, and the bounded per-conversation content cache. |
| `internal/session` | Record requests and reconstruct active messages; persist oversized tool results for `artifact://`. |

Use the [Inspector](../guides/inspector.md) to check that no-op reloads preserve the prefix, published changes reach the next request, and compact or resume doesn't duplicate unchanged reminders. `contextPruning` is opt-out; turn it off when a stable prefix matters more than the tokens it removes.
