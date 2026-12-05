# sloppy

This package is a verbatim port of the `sloppy` payload parser from
[pulseaiclub/phi](https://github.com/pulseaiclub/phi).

- Upstream commit: `5559d7cb9ce58c3dadc26b268a49bef07fdabc70`
- Upstream path: `internal/tools/edittool/sloppy/`
- License: MIT, Copyright (c) 2026 pulseaiclub (see the upstream `LICENSE`)

Do not edit these files locally. Fixes belong upstream; re-port them here so a
future update stays a straight copy. The San-specific integration — file IO,
atomic writes, the read-before-modify gate, permissions and diffs — lives in
`../edit.go`, outside this package.

## Contents

| File | Purpose |
| --- | --- |
| `doc.go` | Payload format, tolerance rules, diagnostics. |
| `token.go`, `lexer.go` | Header lexing and payload envelope/fence stripping. |
| `parser.go` | Token stream to `Section`/`Operation` IR. |
| `ast.go` | Pattern tokens, selections and the operation types. |
| `pattern.go` | FIND body scanning (gaps, selections, markers). |
| `diag.go` | `SM1xx`/`SM2xx` diagnostics with line/column carets. |
| `paths.go` | `TargetPaths`, the lexer-only target list used by permission checks. |

Tests (`lexer_test.go`, `parser_test.go`, `pattern_test.go`, `diag_test.go`,
`bench_test.go`) are verbatim copies from the same commit, `testify` included.
Every upstream case is kept: nothing is dropped, rewritten or skipped. That is
why `go.mod` lists `github.com/stretchr/testify` as a test-only dependency.
San's own tests for this package do not exist; add them in new files rather
than changing these.

## Updating from phi

```sh
git clone https://github.com/pulseaiclub/phi /tmp/phi
git -C /tmp/phi checkout <commit>
cp /tmp/phi/internal/tools/edittool/sloppy/{ast,diag,doc,lexer,parser,paths,pattern,token}.go \
   internal/tool/fs/sloppy/
```

No import or package edits are needed: the upstream package name is already
`sloppy` and it has no internal phi imports. Copy the tests verbatim too — they
compile as they are — then run:

```sh
gofmt -w internal/tool/fs/sloppy
go test ./internal/tool/fs/sloppy
go test -run '^$' -bench . -benchtime 1x ./internal/tool/fs/sloppy
```

Then update the commit hash in this file and in `../sloppyedit/README.md`.
