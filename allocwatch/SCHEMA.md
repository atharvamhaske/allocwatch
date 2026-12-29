# AllocWatch report schema 1

The check writes `report.json` and `report.html`. The JSON is the data boundary for the web report. Timing is included and never gates the check.

## Top level

| Field | Type | Meaning |
| --- | --- | --- |
| `schema` | number | Always `1` for this version. |
| `tool` | string | Always `allocwatch`. |
| `verdict` | string | `pass`, `fail`, or `skipped`. |
| `generatedAt` | string | UTC time, RFC 3339. |
| `meta` | object | Revisions, Go version, count, benchtime, optional repo URL and `go.work`. |
| `thresholds` | object | Percent and absolute gates, plus goroutine slack. |
| `benchmarks` | array | One row per benchmark seen on base or head. |
| `leaks` | array | Goroutine results per package. |
| `skipped` | array | Packages or the whole run that could not be checked, and why. |
| `hints` | array | Short fix notes. |
| `gofunc` | object | Optional follow-up. `available` is true only when `gofunc` was on `PATH`. |

## Benchmark row

`status` is `compared`, `added`, or `removed`. `verdict` is `ok`, `regressed`, `added`, or `removed`. Added and removed benchmarks do not fail the check.

Each of `allocs`, `bytes`, and `ns` has `base`, `head`, `delta`, `pct`, and `failed`. A missing side is `null`. `ns.failed` is always false.

`file` and `line` point at the `Benchmark` function when AllocWatch can find it.

A regressed row can also have:

- `sites`: up to eight functions that allocate more on head than on base, as `{function, allocs}` with whole allocs/op. It comes from subtracting the base profile from the head profile, and it is missing when a profile could not be taken or the benchmark is too slow to repeat 20 times.
- `reproduce`: a `go test` command that profiles the same benchmark on another machine.

## Leak row

`baseDelta` and `headDelta` are leftover goroutine counts, or `null` when that side was not measured. `verdict` is `ok`, `leaked`, or `skipped`. A package with its own `TestMain` is skipped and logged.

## gofunc

`gofunc.steps` lists a title, a CLI command, an MCP tool call, and a lab URL. A passing run has no steps.

- A regressed benchmark gets an `inspect` step for each saved profile. AllocWatch profiles at most ten benchmarks per run. `file` is a path on the machine that ran the check.
- A leaked package gets a `trace` step. Its directory is the module root, because gofunc copies that directory before it runs.

The saved profiles hold only `alloc_objects` and `alloc_space`. The lab pages are `https://gofunc.xyz/lab/profiles` and `https://gofunc.xyz/lab/timeline`. Those pages open a local file and never fetch a path from the report.

The check does not require gofunc, and a failed profile never changes the verdict.
