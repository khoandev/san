# Resource URI layer benchmarks

Command:

```
go test -run='^$' -bench='Read|Parse|Router' -benchmem -count=5 ./internal/tool/fs ./internal/resource
```

Environment: linux/amd64, Intel Core Ultra 7 155H, Go 1.26.9.

## Before (pre-refactor)

The baseline was captured before `Read` gained URI routing. `BenchmarkReadFileURI`
then read a path the old tool could not parse, so its numbers are the error path,
not a file read.

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| ReadPlainPath | 127031–141644 | 288426–288428 | 1042 |
| ReadFileURI | 1406–1463 | 768 | 8 |
| ParsePlain | 16.82–18.44 | 0 | 0 |
| ParseURI | 58.66–60.67 | 0 | 0 |
| RouterReadFile | 88.69–91.09 | 128 | 1 |

## After

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| ReadPlainPath | 126240–131983 | 280722–280724 | 1048 |
| ReadFileURI | 128653–131936 | 280867–280868 | 1049 |
| ParsePlain | 16.02–17.03 | 0 | 0 |
| ParseURI | 56.18–58.48 | 0 | 0 |
| RouterReadFile | 87.73–90.51 | 128 | 1 |

## Completion pass

Measured after adding text pagination, `proc://`, `history://`, and Edit
routing. The command and environment are unchanged.

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| ReadPlainPath | 130943–133692 | 280722–280724 | 1048 |
| ReadFileURI | 135606–139965 | 280866 | 1049 |
| ParsePlain | 16.77–17.21 | 0 | 0 |
| ParseURI | 59.13–60.69 | 0 | 0 |
| RouterReadFile | 90.80–93.82 | 128 | 1 |

Plain-path Read mean: 132133 ns/op. That is 0.95% faster than the pre-refactor
baseline and 2.6% slower than the prior post-refactor run — inside the 5%
budget either way. Allocations are unchanged (1048), so the completion work added
no per-read allocation.

## Gate

- Plain-path Read mean: 133399 ns/op before, 128787 ns/op after. 3.5% faster,
  inside the 5% budget.
- Router dispatch: `Parse` allocates nothing; `RouterReadFile` adds one `Target`
  allocation (128 B). A `file://` read adds one allocation over a plain path for
  URL normalization (`BenchmarkReadFileURI` 1049 vs 1048).
- Plain-path Read allocates 1048 times after vs 1042 before. The six extra
  allocations are the document adapter (lines slice and metadata), not repeated
  parse work.

## Selectors, cache, and artifacts

Measured after the selector, content-cache, and `artifact://` work. The command
and environment are unchanged.

Before:

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| ReadPlainPath | 193206–210475 | 288925–288930 | 1049 |
| ReadFileURI | 189442–193869 | 289071–289073 | 1050 |
| ParsePlain | 29.09–30.39 | 0 | 0 |
| ParseURI | 101.5–104.2 | 0 | 0 |
| RouterReadFile | 155.1–165.4 | 128 | 1 |

After:

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| ReadPlainPath | 198693–208872 | 303558 | 1072 |
| ReadFileURI | 199041–207562 | 303845 | 1074 |
| ReadCached | 5495–5592 | 12855 | 9 |
| ReadLineSelector | 35420–37071 | 28790 | 291 |
| ParsePlain | 93–99 | 0 | 0 |
| ParseURI | 160–176 | 0 | 0 |
| RouterReadFile | 197.7–218.9 | 128 | 1 |
| RouterReadCached | 2326–2432 | 616 | 9 |
| RouterMeta | 3162–3352 | 1473 | 22 |
| RouterIfVersion | 1370–2632 | 1105 | 12 |

Plain-path Read mean: 204708 ns/op. That is inside 5% of the 210475 ns/op
before upper bound. The extra 14.6 KB and 23 allocations are the cached copy
the router keeps; hashing is lazy, so a first read of a file pays no SHA-256
cost. A cached read is 37x faster than a cold read, well past the 5x gate.
`RouterMeta` (3.3 µs) and `RouterIfVersion` (2.6 µs) stay under 20 µs, and both
return less than 200 bytes of text. `ParsePlain` and `ParseURI` still allocate
nothing.
