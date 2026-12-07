# Resources

One router resolves every address the agent reads or writes: a plain file path,
`file://`, `http(s)://`, and the internal `skill`, `plan`, `memory`, `agent`,
`proc`, `history`, `local`, `help`, and `conflict` namespaces.
`internal/resource` owns the scheme registry; each capability owns its handler.

## Schemes

| Scheme | Capability | Read | Write |
|---|---|---|---|
| plain path, `file://` | Filesystem | yes | yes |
| `http://`, `https://` | Web page as markdown | yes | no |
| `skill://` | Enabled skill instructions and reference files | yes, prompts | no |
| `plan://<slug>` | Session plan files | yes | yes |
| `memory://` | Auto Memory notes | yes | no |
| `agent://` | Predefined-agent discovery metadata | yes | no |
| `proc://` | Background task list, status, output, and result | yes | no |
| `history://<id>` | Persisted project session transcripts | yes, prompts | no |
| `local://<path>` | Session scratch space | yes | yes |
| `help://` | Tool reference | yes | no |
| `conflict://` | Merge-conflict blocks seen by a read | yes | no |

A string without `://` is a file path, so existing tool calls keep their old
spelling. `Read` and `Write` share one model-facing parameter: `file_path`
accepts a plain path, `file://`, or a resource URI. `Edit` keeps its payload
syntax and resolves each `*** SM:EDIT` target the same way.

`proc://` reads the caller's task pool from the tool context: bare `proc://`
lists tasks by ID with type, lifetime, status, and description;
`proc://<id>` adds the command, timestamps, error, output, and final result.

`history://` opens the project store from the call's working directory and
closes it after the read. Bare `history://` lists recent live sessions with ID
and title; `history://<id>` renders the persisted transcript. A transcript can
carry sensitive data from other sessions, so reads require confirmation unless
a session grant or allow rule covers them.

`local://` is the session scratch space. Bare `local://` lists the tree; a
directory path lists it; a file path reads or writes it. Writes create parent
directories, replace the file atomically, and refuse paths that escape the
scratch directory. A host without a session reports that `local://` requires
one.

`help://` is the model-facing tool reference built from the offered tool
schemas. Bare `help://` lists every tool with the first line of its
description; `help://<tool>` prints that tool's full description.

`conflict://` exposes merge-conflict blocks a `Read` observed, so the model can
inspect both sides without re-reading the file. Bare `conflict://` lists blocks
as `#<id> <path>:<start>-<end>`; `conflict://<id>` prints the `ours`, `theirs`,
and `base` sections with file line numbers; `conflict://<id>/ours` (or
`/theirs`, `/base`) prints one side. It is read-only: write the change back
through `Edit` on the backing file. A read whose file has conflict markers
appends `conflicts: N block(s) — conflict://<id>` to its output.

## Paging

`offset` and `limit` paginate every handler that returns text, not just files.
A page holds at most 2000 lines, caps a line at 2000 characters, and stops at
256 KiB; a truncated page ends with the line number to continue from. A short
text document is returned unchanged.

## Editing

`Edit` accepts a plain path, `file://`, and any scheme with a writable backing
file (today `plan://<slug>` and `local://<path>`). A scheme target must resolve
through its handler's locator, and the handler must implement writing and allow
the scheme's write policy; a read-only scheme is refused. Duplicate detection
and atomic batch behavior key on the resolved backing file, so `plan://ship`
and its file cannot be edited twice in one payload. Plain path behavior is
unchanged.

## Capability and policy

A handler declares its schemes and a description. It implements only the
operations it supports:

- `Reader` produces a `Document`.
- `Writer` replaces one.
- `Locator` names the backing file so Write can stat and diff before it writes.

A missing capability is the first refusal: Write to `http://`, `skill://`,
`memory://`, `agent://`, `proc://`, `history://`, `help://`, or `conflict://`
reports `not writable`, and Edit to a scheme without a locator or writer reports
`not editable`. A handler
may also declare a read and write `Access` policy. `AccessDeny` refuses the
operation; `AccessPrompt` requires confirmation unless a session grant or allow
rule covers the call.

Handlers are stateless. They read on demand from the context the tool supplies
(working directory, plans directory, scratch directory, tool catalogue, memory
store, agent registry, conflict registry), so the router never caches content.

## Permissions

The permission pipeline resolves the scheme before the mode default:

1. Deny rules.
2. Scheme deny: a handler's `AccessDeny` rejects the call.
3. Confirmation checks, ask rules, session grants, and allow rules.
4. Scheme prompt: a handler's `AccessPrompt` asks unless a grant or allow rule
   already decided.
5. Mode default.

A `Read` of an `http(s)` URL keeps the retired `WebFetch` rules: stored
`WebFetch(domain:host)` deny, ask, and allow entries still match the same URL.
Rules and path cleaning leave URL and scheme targets untouched; only plain file
paths are cleaned and resolved.

In read-only mode, `plan://<slug>` resolves to the session plan directory and is
permitted there, the same as its `<plans dir>/<slug>-plan.md` spelling.

## Deliberately omitted schemes

- `artifact://`: sessions address tool-result blobs by file path and expose no
  stable model-facing artifact namespace.
- `rule://`: San has no rulebook of addressable rule documents; permission
  rules are configuration.
- `cfg://`: settings files carry provider secrets and environment values, and
  no redaction design exists for a model-facing reader.
- `mcp://`: deferred; MCP tools are addressed as tools, not documents.

## Cache stability

`Describe` output is deduplicated and sorted by scheme, and handlers keep no
state between calls. The rendered catalogue is part of the Read schema at the
prompt prefix, so deterministic output keeps the prefix byte-identical between
turns and preserves prompt-cache reuse.
