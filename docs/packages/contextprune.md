---
package: github.com/genai-io/san/internal/runtime/contextprune
layer: feature
---

# contextprune

Trims request-only copies of old tool traffic before inference.

## Purpose

Long conversations repeat the same read or shell output, and failed calls keep
the arguments that caused them. Sending all of it again wastes prompt tokens,
but rewriting messages also invalidates the provider's cached prefix. This
package owns the trade-off: it removes only safe duplicates and old failed
arguments, then gates the change on prompt pressure and expected saving.

Stored history is never modified. The session and the transcript keep every
message; only the request assembled in `core.preInfer` is trimmed.

## Contract

```go
package contextprune

type Options struct {
    Enabled         func() bool
    ProtectTurns    int
    PurgeErrorTurns int
    MinPromptRatio  float64
    HighWaterRatio  float64
    MinSavingRatio  float64
    CooldownTurns   int
}

func DefaultOptions() Options
func New(opts Options) *Pruner

func (p *Pruner) Apply(msgs []core.Message, budget int) []core.Message
```

`Apply` is safe to call for every inference and is goroutine-safe.

## Internals

- Duplicate detection pairs each tool result with its call, keeps only
  idempotent calls (`Read`, `WebSearch`, read-only shell calls, and
  all-read-only macros), and canonicalizes JSON arguments before comparison.
  `WebFetch` stays on the idempotent list so historical transcripts replay; the
  tool itself is retired.
  The latest occurrence always survives. A shell signature ignores `description`
  and `timeout_ms`, and a fish command stays read-only when it only adds pipes
  or quoting.
- Error purging replaces the arguments of a failed call older than
  `PurgeErrorTurns` with a short JSON marker. The error output stays readable.
  Arguments of delegated or user-authored tools (`Agent`, `Skill`, and similar)
  are never removed.
- At the high-water mark the pass also replaces a text result larger than
  `minStaleOutputChars` with a replay marker, but only for a replayable call
  outside the current turn. The alternative at that point is compaction, which
  rewrites the whole history. A long single-task session can keep all of its
  work inside one user turn, so protecting the usual `ProtectTurns` there would
  disable the pass.
- The current turn and the newest `ProtectTurns` turns are never pruned.
  `Edit`, `Write`, `Agent`, `Skill`, task, todo, and plan tools are protected.
- A pass runs at a user-turn boundary, or mid-turn when the prompt crosses
  `HighWaterRatio`, and no more often than `CooldownTurns`. A high-water pass
  ignores the cooldown: waiting for the next user turn risks compaction first.
- A candidate batch is applied only when the prompt is at least
  `MinPromptRatio` of the budget and the removed tokens are at least
  `MinSavingRatio` of the tokens after the first changed message. That second
  ratio is the cache check: the prefix after the first change must be written
  again. A pass above `HighWaterRatio` skips the ratio, because compaction
  costs more.
- Decisions are stored per call ID and replayed on later requests, so a
  placeholder does not flicker between pruned and full.

## Lifecycle

`runtime.buildAgent` constructs one `*Pruner` per agent. The `Enabled` closure
reads live settings, so the `/settings` toggle applies without rebuilding.
State is cleared by compaction, when the call IDs disappear, and when pruning
is turned off.

## Tests

```text
internal/runtime/contextprune/prune_test.go — strategies, protection, cache gate,
                                              stability, images, and disable path.
internal/setting/context_pruning_test.go    — default, merge, and clone.
```

## See Also

- Code: `internal/runtime/contextprune/`
- Related packages: [`packages/runtime.md`](runtime.md), [`packages/setting.md`](setting.md)
- Concepts: [`concepts/context-management.md`](../concepts/context-management.md)
- Reference: [`guides/configuration.md`](../guides/configuration.md)
