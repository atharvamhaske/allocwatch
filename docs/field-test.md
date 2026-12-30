# Field test

AllocWatch on seven open-source Go repositories, measured on 2026-12-29. Every number here comes from a run of `allocwatch/run.sh`.

## Results

**A real commit against its parent.** All stages on, default settings.

| Repo | Commit | Benchmarks | Result | Time | Notes |
|---|---|---|---|---|---|
| [gorilla/mux](https://github.com/gorilla/mux/commit/1a848bfc43a58b58a30ae4692892703ebc1f2e81) | `1a848bf` | 22 | **fail** | 1m 28s | 10 benchmarks regressed, see below |
| [go-chi/chi](https://github.com/go-chi/chi/commit/7a71d40988a63728d8a700c0667325ed29fd3933) | `7a71d40` | 21 | pass | 2m 28s | |
| [uber-go/zap](https://github.com/uber-go/zap/commit/4892335e05f14bce8a98a69a577fcf3844a42623) | `4892335` | 130 | pass | 7m 20s | The analyzers were skipped in this run. They run now, see below |
| [rs/zerolog](https://github.com/rs/zerolog/commit/dd2dc84a02da50a7832b3a628655ac9df9c1b847) | `dd2dc84` | 142 | pass | 8m 00s | |
| [fxamacker/cbor](https://github.com/fxamacker/cbor/commit/25130148a4f54d78b07d9f2761ba1dea8305f98f) | `2513014` | 215 | pass | 9m 06s | |
| [valyala/fastjson](https://github.com/valyala/fastjson/commit/d652a1b1909d3520389b2c287ca3cf3aa3791451) | `d652a1b` | 176 | pass | 9m 51s | |
| [klauspost/compress](https://github.com/klauspost/compress/commit/ba49eb8291791805be9fc1f0a63f3fc9322e74f1) | `ba49eb8` | 828 | pass | 18m 37s | Too big for the default budget. The report lists what was not measured |

The mux failure is real. The commit stores the router in the context of every matched request, and `BenchmarkMux` went from 7 to 9 allocations. AllocWatch named `context.WithValue` and `net/http.(*Request).WithContext` as the source, which are the two calls the commit adds.

**The same commit plus one planted 64-byte allocation in a hot path.** Analyzers off.

| Repo | Where | Result | Time | Benchmarks flagged |
|---|---|---|---|---|
| gorilla/mux | `Router.ServeHTTP` | **caught** | 1m 26s | 9 of 10 |
| go-chi/chi | `Mux.ServeHTTP` | **caught** | 2m 11s | 9 of 9 |
| uber-go/zap | `jsonEncoder.EncodeEntry` | **caught** | 7m 25s | 37 of 42 |
| rs/zerolog | `newEvent` | **caught** | 8m 05s | 85 of 90 |
| fxamacker/cbor | `decMode.Unmarshal` | **caught** | 8m 55s | 53 of 65 |
| valyala/fastjson | `Parser.Parse` | **caught** | 10m 30s | 48 of 52 |
| klauspost/compress | zstd `Encoder.encodeAll` | **missed** | 14m 24s | 0 of 16 |

"9 of 10" means that ten benchmarks had a higher median `allocs/op` and nine of them were flagged.

- **Detected: 6 of 7 repositories.** In compress, the benchmarks that call the changed function were not reached in 18 minutes. With `ALLOCWATCH_BENCHTIME=20ms` they were, and the check failed with 19 benchmarks flagged (15m 17s).
- **Below 10 allocations per op: 230 of 233 benchmarks flagged.** The three misses are fastjson benchmarks that allocate megabytes and vary from run to run.
- **At 10 or more: 11 of 51.** One extra allocation is then 10% or less, which the default threshold allows. Set `ALLOCWATCH_ALLOCS_PCT` lower to catch it.

## False positives

The same code on both sides, so any failure is a false one.

| What ran | Runs | Benchmarks compared | False failures |
|---|---|---|---|
| The seven repositories, twice each (compress once) | 13 | 2,217 | **0** |
| Benchmarks written to be noisy (`sync.Pool`, map growth, setup cost), set 1 | 10 | 70 | **0** |
| The same idea, harder, set 2 | 10 | 50 | **0** |

The version before this test failed 3 of 10 runs on set 1 and 4 of 10 on set 2. It passed the six repositories it was run on with the same code (one run each, 706 benchmarks). On the real fastjson commit it flagged 7 benchmarks, on a machine that was busy with other work. The current version flags none there.

13 runs is a small sample. It shows that false failures are uncommon, not that they never happen.

## Edge cases

Small repositories made for this, one per case.

| Case | What happens |
|---|---|
| No Go module | Prints `Skipped` and passes, in under a second |
| A module with no benchmarks | The leak check and the analyzers still run |
| Head does not compile | Fails and names the compile error |
| Only base does not compile | That package is named and skipped. A regression in another one is still found |
| A benchmark fails on both sides | It is named, and the other benchmarks are compared |
| A benchmark fails on head only | It gets a second try. If that fails too, the check exits 2 |
| A test fails, or is flaky | No leak check for that package. The rest still counts |
| cgo with gcc | Works |
| cgo without gcc | The package is skipped, and the message says to add `build-base` |
| Several modules | Each one is checked. The regression is reported at the right file |
| `go.work`, also with modules it does not list | Works, with and without a `vendor` folder |
| `vendor` folder that does not match `go.mod` | Named and skipped when base has the same problem. Exits 2 when only head has it |
| `go.mod` asks for a newer Go | Named and skipped when base asks for it too. Exits 2 when only head does |
| A benchmark that never ends | Stopped and named. The benchmarks after it still run |
| A benchmark that takes 2 seconds per op | A planted 64-byte allocation was missed. With one iteration per run, the runtime's own allocations are about as large |

## What this test fixed

Each fix has a regression test.

- **`go.work`:** a workspace at the root made every run fail. Modules it did not list failed too.
- **Broken packages:** one package that did not build ended the whole run, even when only base was broken.
- **Failing tests:** a failing or flaky test in the leak stage failed the check without a report.
- **Noise:** a rise now has to be steady. If it is not, it is measured again with the same number of iterations on both sides, and head has to be higher in 90% of the sample pairs.
- **Too few samples:** a rise with fewer than three samples is reported as unconfirmed and does not fail.
- **Goroutines that were still exiting** counted as leaks. The check now waits, and a rise has to show up three times.
- **Benchmarks that hang** ran until the check timed out. There is now a time budget, and the check goes on after the one that hangs.
- **Benchmarks that print** lost their results, so the check passed. A line over 1 MiB crashed the comparer.
- **Names such as `size-1024` and `size-2048`** were merged into one row on a machine with one CPU.
- **A renamed module** hid regressions. Some forms of the `module` line pointed at the wrong file.
- **Build tags** were ignored, so a package or `TestMain` that go leaves out still counted.
- **Directory names** with `+` or `~` were rejected.
- **Messages:** a missing C compiler, a syntax error and the text of `b.Fatal` are now in the log.

## How it was measured

- One machine with 4 cores and 15 GB of memory, Go 1.27.5, linux/amd64. Runs went one at a time, with modules already downloaded.
- Default settings: 5 rounds, 200ms per benchmark, 10% threshold, 18 minute budget. The planted and same-code runs had the analyzers off, so their times are not comparable with the first table.
- The time budget changed during the test. Runs that had finished within it were kept, because the change only affects packages that run out of time. All compress runs are from the final version.
- One run crossed a pause of the machine and was repeated.

## Known limits

- A repository the size of klauspost/compress does not fit in the default budget. Raise `ALLOCWATCH_BUDGET` and the check timeout, or lower `ALLOCWATCH_BENCHTIME`. The log and the report name each package that was not measured.
- zap has a nested module without packages, and that used to skip the analyzers for the whole repository. A module like that now counts as clean. In a rerun of the same commit all five analyzers finished and found nothing new. The rerun took 13m 58s on a slower machine, where mux took 4m 00s, and there was time for only 3 of the 5 rounds in some packages.
- mux and chi finish in under 3 minutes. The other five take between 7 and 19.
