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

## Leak row

`baseDelta` and `headDelta` are leftover goroutine counts, or `null` when that side was not measured. `verdict` is `ok`, `leaked`, or `skipped`. A package with its own `TestMain` is skipped and logged.

## gofunc

`gofunc.steps` lists a title, a CLI command, an MCP tool call, and a lab URL. When a benchmark regresses, AllocWatch tries to save allocation profiles under the report directory. Profile capture can fail without changing the check verdict. The lab pages are `https://gofunc.xyz/lab/profiles` and `https://gofunc.xyz/lab/timeline`. Those pages open a local file. They do not fetch a path from this report.

The check does not require gofunc. If the binary is missing, the report still includes the command a coding agent can run later.
