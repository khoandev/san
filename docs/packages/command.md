---
package: github.com/genai-io/san/internal/command
layer: feature
---

# command

Registry for slash commands: built-in handlers (`/help`, `/models`, …),
dynamic provider-supplied entries, and user-defined markdown commands
under `commands/` directories. Resolves names, fuzzy prefixes, and
plugin-scoped command paths.

## Purpose

Slash commands are the user-input side of the TUI's command palette. This
package owns the unified lookup surface: `Get("help")`, `List()`,
fuzzy matching for top-level commands, one-level-at-a-time matching for
built-in subcommands, and the registry of custom commands loaded from disk.

## Contract

Slash command registry. Combines built-in handlers, dynamic providers (skill/agent surfaces), and custom markdown commands. The package exposes `*Registry` directly — no Service interface.

```go
package command

// Registry is the opaque handle. Type exported; fields unexported.
type Registry struct { /* internal fields */ }

func (s *Registry) Get(name string) (Info, bool)
func (s *Registry) List() []Info
func (s *Registry) ListCustom() []CustomCommand
func (s *Registry) Matching(prefix string) []Info
func (s *Registry) LookupPromptCommand(cmd string) (*CustomCommand, bool)
func (s *Registry) BuiltinNames() map[string]Info
func (s *Registry) CustomCommands() []Info
func (s *Registry) DynamicCommands() []Info

// Quoted arguments shared by execution, completion, and generated commands.
func ScanArguments(args string) ([]Argument, error)
func SplitArguments(args string) ([]string, error)
func QuoteArgument(value string) string

// Package-level access
func Initialize(opts Options)
func Default() *Registry
func SetDefaultRegistry(s *Registry)  // test-only
func ResetDefaultRegistry()          // test-only
```


## Internals

- `default_registry.go` — constructs a registry with its providers and installs the package default.
- `registry.go` — combines three sources at query time:
  - **Built-ins** registered from `builtin/` subpackage at init.
  - **Dynamic** — `DynamicProviders` callbacks returning `Info` slices
    (used by skill/agent slash-command surfaces). The skill provider returns
    nothing while `skillCommands` is off, its default.
  - **Custom** — markdown files under `~/.config/san/commands/` and
    `<project>/.san/commands/`, plus plugin-scoped paths returned by
    `PluginCommandPaths`.
- `Info` carries name and description; built-ins also carry their `/help`
  heading (`Group`, ordered by `HelpGroups`) and `AliasOf` for aliases, which
  `/help` lists beside their target.
- `Matching` ranks results: exact, prefix, prefix of a later word (`:` `-`
  `_` boundaries), substring, then in-order subsequence; ties sort by name.
- `subcommands.go` — static command paths and descriptions for the slash
  palette. The app adds suggestions that require live state, such as saved
  names after `/flow show` or `/flow run`. Each handler still owns execution
  and argument validation.
- `arguments.go` — quote-aware argument parsing with source ranges for
  completion. Scanning preserves unfinished quoted fields; execution rejects
  unfinished quotes. Generated arguments use the same quoting rules.

## Lifecycle

- Construction: `Initialize(Options{CWD, DynamicProviders, PluginCommandPaths})`
  at app startup, after `skill` and `subagent` are initialized so their
  dynamic providers are wired in.
- Reload on plugin reload: callers re-call `Initialize` with refreshed
  provider closures.

## Tests

```
internal/command/registry_test.go    — name lookup, fuzzy matching,
                                        custom + built-in precedence.
internal/command/arguments_test.go   — quoted values, unfinished fields,
                                        Unicode byte ranges, generated argument round trips.
```

## See Also

- Code: `internal/command/`
- Related: [`packages/skill.md`](skill.md), [`packages/subagent.md`](subagent.md) (dynamic providers), [`packages/plugin.md`](plugin.md)
- Reference: [`guides/slash-commands.md`](../guides/slash-commands.md)
- Layer: `feature`
