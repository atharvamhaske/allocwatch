# AllocWatch

AllocWatch is a Chainguard Check for Go repositories. On every pull request it runs the repo's benchmarks on the base commit and on the pull request, then fails if `allocs/op` or `B/op` rise past a threshold, or if tests leave extra goroutines behind.

The check is named `allocwatch`. On a pull request it shows up as `presubmit / ci / allocwatch`.

This is an early prototype for the WeMakeDevs Checkmate hackathon.

## What it does

1. Builds the stdlib comparer in `allocwatch/`.
2. Looks for Go modules and `Benchmark` functions. If there are none, it prints `Skipped` and passes.
3. Checks out `CHAINGUARD_BASE_REVISION` in a git worktree.
4. Runs `go test -bench=. -benchmem -count=5` on base and head.
5. Takes the median of each benchmark and compares allocation counts.
6. Runs the package tests with a small injected `TestMain` that records leftover goroutines.
7. Prints one line per regression, a base vs head table, annotations, and a short fix hint.

Timing (`ns/op`) is shown in the report and is never a gate. Allocation counts are stable enough for a required check. Timing on a shared VM is not.

Each run writes `report.json` and a single-file `report.html` under `ALLOCWATCH_OUT` (default `/var/tmp/allocwatch-report`). The JSON schema is in `allocwatch/SCHEMA.md`. Open the HTML file directly, or open the web app and drop the JSON on the report page.

## Add it to another repo

Copy both of these into the target repository:

```bash
cp -r /path/to/allocwatch-repo/.chainguard /path/to/your-repo/
cp -r /path/to/allocwatch-repo/allocwatch /path/to/your-repo/
```

Chainguard Checks only allows config files under `.chainguard/`. The runner and comparer therefore live in `allocwatch/`, next to that folder. `chainctl checks validate .` refuses extra files under `.chainguard/`.

Then edit `.chainguard/ci.yaml` if you need to:

- Thresholds and bench settings are the `ALLOCWATCH_*` vars. You do not need to edit Go or shell code.
- `ALLOCWATCH_COUNT` is the `-count` value. The comparer uses the median.
- `ALLOCWATCH_BENCHTIME` is passed to `go test -benchtime`.
- `ALLOCWATCH_ALLOCS_PCT` and `ALLOCWATCH_ALLOCS_MIN` set the allocs/op gate. Defaults are 10 percent and 1 alloc.
- `ALLOCWATCH_BYTES_PCT` and `ALLOCWATCH_BYTES_MIN` set the B/op gate. Defaults are 10 percent and 64 bytes.
- `ALLOCWATCH_GOROUTINE_SLACK` is how many extra leftover goroutines to ignore. Default is 0.
- `ALLOCWATCH_OUT` is the directory for `report.json`, `report.html`, and any allocation profiles. Default is `/var/tmp/allocwatch-report`.
- `ALLOCWATCH_REPO_URL` is an optional `https` repository URL. When it is set, the report can link `file:line` to that revision.
- Packages are `bash`, `git`, and `go`.
- Network is limited to `proxy.golang.org` and `sum.golang.org`. A vendored module can drop those hosts if you also set the module to build with `-mod=vendor`. The runner already does that when a `vendor/` directory is present.

The check needs benchmarks in the repository. A package with tests but no benchmarks is not enough to leave the skip path, because the allocation gate has nothing to compare.

## Sample output

Failing run, after a change that adds allocations and a leaked goroutine:

```
demo/handler_test.go:21 BenchmarkEncode allocs/op 10 -> 16 (+60%)
demo/handler_test.go:21 BenchmarkEncode B/op 1032 -> 1679 (+63%)
demo/handler.go:22 allocwatch/demo leftover goroutines 0 -> 1
```

Passing run, after the handler is restored:

```
No allocation or goroutine regression.
```

If the repository has no Go benchmarks:

```
Skipped
```

## Demo pull request

The `demo/` module is a small HTTP handler with `BenchmarkEncode` and `TestEncode`. `main` keeps the passing handler.

To plant the failing change, replace `demo/handler.go` with a version that copies the JSON, uses `fmt.Sprintf`, and starts a goroutine that never returns:

```go
raw, _ := json.Marshal(p)
copied := make([]byte, len(raw))
copy(copied, raw)
text := fmt.Sprintf("%s", copied)
w.Header().Set("Content-Type", "application/json")
_, _ = w.Write([]byte(text))
go func() {
	select {}
}()
```

`TestEncode` still passes. AllocWatch fails on the allocation rise and the leftover goroutine. Restore the original `Encode` function and the next run passes.

To run the same script locally:

```bash
CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh
```

## Web report

The static app lives in `web/`. It is a landing page and a report viewer. The viewer opens a schema 1 JSON file by drag and drop or the file picker. It ships with a sample from a real demo fail run.

```bash
cd web
npm install
npm run dev
```

Then open the local URL, or open `#/report` and load the sample.

Landing page at desktop width:

![AllocWatch landing page](docs/landing_1280.png)

Report page for the demo fail:

![AllocWatch report](docs/report_1280.png)

The check itself does not need Node. It writes `report.html` with the JSON embedded. Report strings are rendered as text.

## gofunc

gofunc is optional. AllocWatch does not install it, and the check still passes or fails when `gofunc` is missing.

When a benchmark regresses, the check tries to save allocation profiles for that benchmark on base and head:

```bash
gofunc inspect /var/tmp/allocwatch-report/profiles/head-BenchmarkEncode.alloc.pprof
```

The JSON report includes that command and the matching MCP call:

```json
{"tool":"inspect","arguments":{"path":"/var/tmp/allocwatch-report/profiles/head-BenchmarkEncode.alloc.pprof"}}
```

For a goroutine leak, the report also gives a trace command:

```bash
gofunc trace -dir ./demo -- go test . -count=1
```

The MCP form is the `run` tool with `mode` set to `trace`. Open a saved profile at [gofunc.xyz/lab/profiles](https://gofunc.xyz/lab/profiles) or a trace at [gofunc.xyz/lab/timeline](https://gofunc.xyz/lab/timeline). Those pages read a local file. They do not fetch the path from the report.

If `gofunc` is on `PATH`, AllocWatch also stores a short `gofunc inspect` summary in the report. Profile capture can fail without changing the check verdict.

## Goroutine leak check

The check does not use `go.uber.org/goleak`. That library needs a dependency and a `TestMain` in every package, so it cannot run with zero config in an unseen repo.

Instead AllocWatch injects a `TestMain` through `go test -overlay`. The probe records `runtime.NumGoroutine` before and after the tests, after a short settle and GC. Head fails when it leaves more goroutines than base.

Tradeoff: this needs no repo changes, but it skips any package that already has its own `TestMain`. A leak that only shows up under that custom `TestMain` will be missed. The log says when a package was skipped.

## Limitations

- Repositories without benchmarks are skipped.
- A benchmark that exists only on head is reported as added and does not fail the check. A removed benchmark is reported and does not fail.
- Packages are matched by directory. A moved package looks like a removal plus an addition.
- The allocation line points at the `Benchmark` function, not at the helper that allocated.
- CGO packages may need a compiler package that this check does not install.
- Private modules are outside the network allowlist.
- `GOTOOLCHAIN=local` is set, so a `go.mod` that needs a newer toolchain than the VM `go` package will fail.
- The leak probe does not run in packages that already define `TestMain`.
- Timing regressions are out of scope.

## Tests

```bash
cd allocwatch && go test ./...
chainctl checks validate .
```

## License

MIT. Copyright Atharva Mhaske.
