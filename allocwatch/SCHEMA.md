# AllocWatch report schema 2

The check writes `report.json` and `report.html`. The JSON is the data boundary for the web report. Timing is included and never gates the check.

Schema 2 adds `findings`. The server still accepts schema 1 reports, which have no `findings` array.

## Top level

| Field | Type | Meaning |
| --- | --- | --- |
| `schema` | number | `2` for reports this version writes. The server also accepts `1`. |
| `tool` | string | Always `allocwatch`. |
| `verdict` | string | `pass`, `fail`, or `skipped`. |
| `generatedAt` | string | UTC time, RFC 3339. |
| `meta` | object | Revisions, Go version, count, benchtime, optional repo URL and `go.work`. |
| `thresholds` | object | Percent and absolute gates, plus goroutine slack. |
| `benchmarks` | array | One row per benchmark seen on base or head. |
| `leaks` | array | Goroutine results per package. |
| `findings` | array | Static analysis results from head, each marked `new` or `existing`. |
| `skipped` | array | Packages or the whole run that could not be checked, and why. |
| `hints` | array | Fix notes for what failed. On a pass, what was compared and what was not. |
| `gofunc` | object | Optional follow-up. `available` is true only when `gofunc` was on `PATH`. |

## Benchmark row

`status` is `compared`, `added`, or `removed`. `verdict` is `ok`, `regressed`, `added`, or `removed`. Added and removed benchmarks do not fail the check. A noisy benchmark, one whose samples do not agree on a rise, has the verdict `ok` even when its median went up.

Each of `allocs`, `bytes`, and `ns` has `base`, `head`, `delta`, `pct`, and `failed`. A missing side is `null`. `ns.failed` is always false.

A name over 1,024 bytes is cut to that length and ends in `...` and a hash of the full name. A value below zero, above 1e18, or not a number is written as the nearest one in that range, or as 0, and `skipped` names the benchmark and the value.

`file` and `line` point at the `Benchmark` function when AllocWatch can find it.

A regressed row can also have:

- `sites`: up to eight functions that allocate more on head than on base, as `{function, allocs}` with whole allocs/op. It comes from subtracting the base profile from the head profile, and it is missing when a profile could not be taken or the benchmark is too slow to repeat 20 times.
- `reproduce`: a `go test` command that profiles the same benchmark on another machine.

## Leak row

`baseDelta` and `headDelta` are leftover goroutine counts, or `null` when that side was not measured. `verdict` is `ok`, `leaked`, or `skipped`. A package with its own `TestMain` is skipped and logged. So is a package whose tests fail, and `skipped` says why.

## Finding row

Each finding has:

| Field | Type | Meaning |
| --- | --- | --- |
| `file` | string | Path inside the repository, or empty when the tool named no file. |
| `line` | number | Line on head, for display. Matching does not use the line. |
| `analyzer` | string | `vet`, `staticcheck`, `govulncheck`, `tidy`, or `race`. |
| `rule` | string | Check id, such as `printf`, `SA4006`, or `GO-2021-0113`. |
| `message` | string | What the tool reported. |
| `url` | string | An `https` page for the rule, or empty. |
| `status` | string | `new` if base was fully analyzed and does not have the finding, otherwise `existing`. |

The stable key is the analyzer, the rule, the file, and the message with line numbers and addresses removed. A finding that only moved keeps `existing` and does not fail the check, and a finding in a renamed file is matched under its old name. Only `new` findings fail.

Every `new` finding is in the report. `existing` ones are left out once the report holds 2,000, and `skipped` says how many.

Three analyzers are matched differently:

- `race`: by the file and function of the two accesses. The race detector does not report the same pair on every run, so a race is `existing` when base has a race at either place. A second race inside a function that already races on base is therefore not reported as new.
- `govulncheck`: by the module and the vulnerability ID. When base already reaches a vulnerability, another function that reaches it stays `existing`. One that base does not reach is `new`. Each vulnerability has one row per module, and its message names the function that is vulnerable.
- `tidy`: one finding per module. A module that base left untidy stays `existing` even when the pull request changes its requirements.

## Skipped row

`package` is the import path, or empty when the row is about the whole run. `reason` says what was not measured, such as a package that does not build on base, a benchmark that failed, or a package that the time budget did not reach.

A missing or broken analyzer is listed in `skipped` with a reason that starts with `Skipped:`. That never fails the check. If an analyzer did not finish on base, head findings that base might also have are left out of `findings`, and the reason names the module and says how many: `Skipped: vet: example.com/app: 2 findings not compared, because base did not finish: some packages did not compile`.

## gofunc

`gofunc.steps` lists a title, a CLI command, an MCP tool call, and a lab URL. A passing run has no steps, and a report holds at most 200.

- A regressed benchmark gets an `inspect` step for each saved profile. AllocWatch profiles at most ten benchmarks per run. `file` is a path on the machine that ran the check.
- A leaked package gets a `trace` step. Its directory is the module root, because gofunc copies that directory before it runs.

The saved profiles hold only `alloc_objects` and `alloc_space`. The lab pages are `https://gofunc.xyz/lab/profiles` and `https://gofunc.xyz/lab/timeline`. Those pages open a local file and never fetch a path from the report.

The check does not require gofunc, and a failed profile never changes the verdict.
