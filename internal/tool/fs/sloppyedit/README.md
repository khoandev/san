# sloppyedit

This package is a verbatim port of the anchored edit engine from
[pulseaiclub/phi](https://github.com/pulseaiclub/phi).

- Upstream commit: `5559d7cb9ce58c3dadc26b268a49bef07fdabc70`
- Upstream path: `internal/tools/edittool/` (the engine files, not the tool wrapper)
- License: MIT, Copyright (c) 2026 pulseaiclub (see the upstream `LICENSE`)

Do not edit these files locally. Fixes belong upstream; re-port them here so a
future update stays a straight copy. The San-specific integration — payload
input, parallel file reads/writes, atomic batches, the read-before-modify gate,
permissions, diffs and the tool receipt — lives in `../edit.go`, outside this
package.

## Contents

| File | Purpose |
| --- | --- |
| `doc.go` | Engine contract and deliberate deviations. |
| `payload.go` | `ApplySections`: read, apply and write every section. |
| `apply.go` | Operation planning, overlap reconciliation, splicing, desired text. |
| `locate.go` | Match ladder (raw → normalized → fuzzy), ambiguity and diagnostics. |
| `match.go` | Pattern compilation, exact/fuzzy occurrences, literal fallback. |
| `search.go` | Backtracking anchor search with bounded candidates. |
| `normalize.go` | Whitespace-free, typography-folded matching space with source maps. |
| `text.go` | Local shim for phi's `util.TruncateRunes` (no phi utility dependency). |

Tests (`engine_test.go`, `normalize_test.go`, `fuzz_test.go`, `parity_test.go`
and `testdata/sloppy_apply.json`) are verbatim copies from the same commit,
`testify` included. Every upstream case, the fuzz seeds and the parity skip
list are kept; nothing is dropped or rewritten. The only edits are mechanical:
the package line, the `sloppy` import path, and `util.NormalizeLF` pointing at
the local `normalizeLF` in `phi_util_test.go` (phi's function, verbatim).

`bench_test.go` is San-authored (not upstream) and exists as a perf regression
baseline. `../edit_batch_test.go` covers the San wrapper; phi's `edit_test.go`
tested phi's own tool wrapper, which San replaced, so it has no counterpart
here. Add new tests in new files instead of changing the ported ones.

## Updating from phi

```sh
git clone https://github.com/pulseaiclub/phi /tmp/phi
git -C /tmp/phi checkout <commit>
cp /tmp/phi/internal/tools/edittool/{apply,doc,locate,match,normalize,payload,search}.go \
   internal/tool/fs/sloppyedit/
sed -i 's/^package edittool$/package sloppyedit/' internal/tool/fs/sloppyedit/*.go
sed -i 's#github.com/pulseaiclub/phi/internal/tools/edittool/sloppy#github.com/genai-io/san/internal/tool/fs/sloppy#' \
   internal/tool/fs/sloppyedit/*.go
sed -i 's/util\.TruncateRunes/truncateRunes/' internal/tool/fs/sloppyedit/*.go
```

Copy the tests and `testdata/` verbatim, apply the same three mechanical edits
(package line, `sloppy` import path, `util.NormalizeLF` → `normalizeLF`), then
run:

```sh
gofmt -w internal/tool/fs/sloppyedit
go test ./internal/tool/fs/sloppyedit
go test ./internal/tool/fs
```

Then update the commit hash here and in `../sloppy/README.md`.
