# AllocWatch

AllocWatch is a check for Go repositories, built to run on Chainguard® Checks. On every pull request it runs the repo's benchmarks on the base commit and on the pull request. It fails if `allocs/op` or `B/op` rise past a threshold, or if tests leave extra goroutines behind. It also runs static analysis on both commits and fails only on findings the pull request introduces. Allocations stay the headline.

The check is named `allocwatch`. On a pull request it shows up as `presubmit / allocwatch / allocwatch`.

This is an early prototype for the WeMakeDevs Checkmate hackathon.

## Live

- Site: https://allocwatch.atharva-9a8.workers.dev
- History server: https://allocwatch-api.onrender.com

The server runs on Render's free plan, so it sleeps when idle, the first request can take about a minute, and its stored history resets when it restarts.

![A failed report: one benchmark went from 10 to 16 allocs/op](docs/report_1280.png)

## What it does

1. Builds the comparer in `allocwatch/`. It uses only the standard library.
2. Looks for Go modules. If there are none, it prints `Skipped` and passes.
3. Checks out `CHAINGUARD_BASE_REVISION` in a git worktree.
4. Builds each benchmark package once per side, runs head and base in turn, five times each, and compares the medians. A rise that could be noise is measured again with the same number of iterations on both sides.
5. Runs the package tests with a small injected `TestMain` that counts leftover goroutines.
6. Profiles up to ten regressed benchmarks on both commits and lists the functions that allocate more.
7. Runs `go vet`, staticcheck, govulncheck, a `go mod tidy` diff, and `go test -race` on base and head. A finding fails only when base finished the same analyzer and does not have it.
8. Prints one line per regression, a base and head table, annotations, and what to do next.

Timing (`ns/op`) is in the report and never decides the result. Allocation counts are stable enough for a required check. Timing on a shared VM is not. [docs/field-test.md](docs/field-test.md) has the results on seven open-source repositories, with the noise and the run times.

## Add it to another repo

Run this from a clone of AllocWatch:

```bash
cp -r .chainguard allocwatch /path/to/your-repo/
```

Checks does not accept a `.chainguard/ci/` folder with checks in it next to a `.chainguard/ci.yaml`. If your repo already has that file, leave it alone and put the check beside it:

```bash
cp .chainguard/ci/allocwatch.yaml /path/to/your-repo/.chainguard/allocwatch.yaml
cp -r allocwatch /path/to/your-repo/
```

The check has the same name both ways. The runner lives outside `.chainguard/` because Checks refuses files it does not know in there.

Then check the config, and try it on your last commit. The script needs bash 4 or newer, and macOS ships 3.2, so run `brew install bash` there first.

```bash
chainctl checks validate .
CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh
```

On a pull request, the check runs the copy of `allocwatch/` from the base commit. A pull request that changes `allocwatch/` is therefore measured with base's tool, and the change counts from the next pull request on. The one exception is the pull request that adds AllocWatch, because base has no copy yet.

A pull request can still edit the check file and change what the check runs. Ask for a code owner review on `.chainguard/` and `allocwatch/`.

No check can fully stop a pull request that sets out to fool it, because its tests run as the same user as the check. AllocWatch keeps a SHA-256 of its own binary and of the results it has collected, checks them before every use, and exits 2 if one changed. That catches the simple tricks. Read the tests of a pull request from someone you do not know, as you would for any other required check.

The defaults need no edits. These are the variables in `.chainguard/ci/allocwatch.yaml` if you want to change something:

| Variable | Default | What it sets |
| --- | --- | --- |
| `ALLOCWATCH_COUNT` | `5` | Runs of each benchmark. The median is compared. |
| `ALLOCWATCH_BENCHTIME` | `200ms` | `go test -benchtime`. |
| `ALLOCWATCH_ALLOCS_PCT`, `ALLOCWATCH_ALLOCS_MIN` | `10`, `1` | `allocs/op` gate. A rise fails when it is over the percentage and at least the minimum. |
| `ALLOCWATCH_BYTES_PCT`, `ALLOCWATCH_BYTES_MIN` | `10`, `64` | `B/op` gate, with the same rule. |
| `ALLOCWATCH_GOROUTINE_SLACK` | `0` | Extra leftover goroutines to allow. |
| `ALLOCWATCH_BUDGET` | `18m` | Time for benchmarks and leak checks. Builds get up to a third of it. When it runs out, the check reports what it has and names what is missing. Together with `ALLOCWATCH_STATIC_BUDGET`, keep it below the check's `timeout`. |
| `ALLOCWATCH_VET` | `1` | Run `go vet`. Set `0` to skip. |
| `ALLOCWATCH_STATICCHECK` | `1` | Run staticcheck 2026.2.2 (`v0.8.2`). Set `0` to skip. |
| `ALLOCWATCH_GOVULNCHECK` | `1` | Run govulncheck `v1.11.0` and keep reachable vulnerabilities only. One that base already reaches does not fail, even from a new function. Set `0` to skip. |
| `ALLOCWATCH_TIDY` | `1` | Fail when `go mod tidy` would change `go.mod` or `go.sum` and base was tidy. Set `0` to skip. |
| `ALLOCWATCH_RACE` | `1` | Run `go test -race`. Needs a C compiler. A race that only head shows is looked for on base up to three times. Set `0` to skip. |
| `ALLOCWATCH_STATIC_BUDGET` | `8m` | Time allowed for the static analysis stage. |
| `ALLOCWATCH_OUT` | `/var/tmp/allocwatch-report` | Where the report files go. |
| `ALLOCWATCH_REPO_URL` | unset | An `https` repository URL, so the report can link to lines. |

If an analyzer is missing or cannot run, the log prints a `Skipped:` line and the check does not fail for that reason. The same goes for base: if an analyzer runs out of time there, or base does not compile, its findings on head are counted as not compared and do not fail. Raise `ALLOCWATCH_STATIC_BUDGET` if you see that often.

AllocWatch uses your own `GOPROXY` and `GOFLAGS` if you set them under `vars`. For benchmarks behind a build tag, set `GOFLAGS: -tags=integration`. The tags apply to every stage.

The check may reach four hosts, on port 443 only: `proxy.golang.org`, `storage.googleapis.com`, `sum.golang.org`, and `vuln.go.dev`. The first three fetch and verify modules and the pinned analyzers. Keep `storage.googleapis.com` when you copy the check: the module proxy redirects some downloads there, and without it a module that needs one of them is not measured or analyzed. `vuln.go.dev` is the Go vulnerability database that govulncheck reads. A module with a `vendor/` directory builds from it. A fully vendored repo still needs `vuln.go.dev` unless govulncheck is turned off.

### Caches

The check names the `gobuild` and `gomod` caches, which save most of the build time on a second run. Checks leaves them empty until your default branch defines a [cache pool](https://www.chainguard.dev/docs/chainguard/checks/variations-services-caches#set-up-cache-pools) in `.chainguard/ci/identities.yaml`. Without one, the check works the same and builds from scratch.

## Sample output

After a change that adds allocations and leaks a goroutine, on Go 1.27:

```
demo/handler_test.go:21 BenchmarkEncode allocs/op 10 -> 16 (+60%)
demo/handler_test.go:21 BenchmarkEncode B/op 1032 -> 1697 (+64%)
demo/handler.go:22 allocwatch/demo leftover goroutines 0 -> 1

New static analysis findings
demo/handler.go:19 staticcheck S1025: the argument's underlying type is a slice of bytes, should use a simple conversion instead of fmt.Sprintf

New allocations per op in BenchmarkEncode:
  +3  allocwatch/demo.Encode
  +1  runtime.mallocgc
  +1  bytes.Clone
  +1  fmt.Sprintf
```

After the handler is restored:

```
No allocation or goroutine regression.
```

## Read the report

Each run writes `report.json` and `report.html`. The HTML file has no scripts and opens without a network. [allocwatch/SCHEMA.md](allocwatch/SCHEMA.md) describes the JSON.

The check file declares no `outputs`, so nothing but the log is left of a run on Checks. The log has everything you need to follow up. To keep the reports themselves, run the server below.

The web app in `web/` opens a `report.json` you drop on it, from schema 1 or 2. It reads the file in the browser and needs no server.

```bash
cd web
npm install
npm run dev
```

It is a Next.js app that builds to plain files. `npm run build` writes them to `web/dist`. You can host that folder anywhere that serves files, including under a sub path. Only `404.html` needs the site at the root of its host, because it is shown at any address.

## Keep the history

The Go server in `server/` stores reports in SQLite, draws each benchmark over time, and serves the web app.

```bash
docker compose up --build -d
docker compose run --rm server repo add your-name/your-repo
```

The second command prints the upload token once. The server keeps only its hash. Open http://127.0.0.1:8080/history.html.

To send a report from your machine:

```bash
export ALLOCWATCH_SERVER_URL=http://127.0.0.1:8080
export ALLOCWATCH_TOKEN=awt_...
CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh
```

If either variable is missing, the check does not upload and says nothing about it. A failed upload is a warning in the log and never changes the result.

### Host it for free

`render.yaml` runs the server on Render's free plan. Koyeb's free plan works the same way: build the `Dockerfile`, expose port 8080, and check `/healthz`. These hosts give no shell, so set `ALLOCWATCH_REPO` and `ALLOCWATCH_REPO_TOKEN` instead of running `repo add`. Make a token with `echo "awt_$(openssl rand -hex 8)_$(openssl rand -hex 32)"`. The server adds that repository at start.

Free plans have no disk. Each restart or deploy starts with an empty history, and Render stops the server after 15 minutes without requests. The next request waits about a minute for it to start.

`web/wrangler.jsonc` puts the web app on Cloudflare Workers. Paths under `/api/` go to the server set in `BACKEND_ORIGIN`, so the browser needs no CORS:

```bash
cd web && npm install && npm run build
npx wrangler deploy --var BACKEND_ORIGIN:https://your-server.onrender.com
```

![Allocations of one benchmark over eight runs](docs/history_1280.png)

### Upload from Chainguard Checks

The default config allows only the four hosts that Go needs, so uploads stay off until you do all of this:

1. Serve AllocWatch over HTTPS on port 443, behind a proxy that ends TLS. The server itself speaks plain HTTP.
2. Set `ALLOCWATCH_SERVER_URL` in `.chainguard/ci/allocwatch.yaml`.
3. Add your server's host to `network.egress` in the same file.
4. Give the check the token as a [stored secret](https://www.chainguard.dev/docs/chainguard/checks/stored-secrets) with `approval: required`. The check refuses to run with `ALLOCWATCH_TOKEN` set.

Do not write the token in the check file. With a stored secret it stays in your cloud's secret manager, and Checks adds it to the request outside the VM. `ALLOCWATCH_STORED_SECRET: "1"` tells AllocWatch to upload without a token of its own.

Put this in `.chainguard/ci/identities.yaml` and merge it first. The example uses Google Secret Manager. AWS and Azure work too.

```yaml
version: 1
secrets:
  allocwatch-upload:
    gsm:
      provider: projects/123456789012/locations/global/workloadIdentityPools/checks/providers/checks
      audience: https://iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/checks/providers/checks
      secret: projects/example-project/secrets/allocwatch-upload/versions/latest
    inject:
      http:
        host: allocwatch.example.com
        path: /api/v1/reports
identities:
  allocwatch-upload:
    description: Send AllocWatch reports to the history server.
    checks:
      - allocwatch.checks.allocwatch
    audiences:
      - https://iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/checks/providers/checks
    secrets: [allocwatch-upload]
    approval: required
    allow:
      - run: presubmit
        target_ref: refs/heads/main
```

Then change these parts of `.chainguard/ci/allocwatch.yaml`:

```yaml
environment:
  vars:
    ALLOCWATCH_SERVER_URL: https://allocwatch.example.com
    ALLOCWATCH_STORED_SECRET: "1"
checks:
  allocwatch:
    identity: allocwatch-upload
    network:
      egress:
        - proxy.golang.org:443
        - storage.googleapis.com:443
        - sum.golang.org:443
        - vuln.go.dev:443
        - allocwatch.example.com:443
      policy: deny
```

`approval: required` holds the check until someone approves the commit. Keep it. Without it, any pull request can use the secret to send reports, including one from a fork.

### API

| Request | Answer |
| --- | --- |
| `POST /api/v1/reports` | Stores a report for the repo that owns the token. `201` for a new run, `200` if it already has it. |
| `GET /api/v1/repos` | Every repo, with its run count and last run. |
| `GET /api/v1/repos/{owner}/{name}/runs?limit=&before=` | Runs, newest first. Pass `next` as `before` to get older ones. |
| `GET /api/v1/repos/{owner}/{name}/runs/{id}` | One run with its full report. |
| `GET /api/v1/repos/{owner}/{name}/benchmarks` | Every benchmark the server has seen, with its latest values. |
| `GET /api/v1/repos/{owner}/{name}/history?package=&benchmark=&limit=` | `allocs/op` and `B/op` of one benchmark for each run, oldest first. |
| `GET /healthz` | `200` when the database answers. |

An upload needs `Authorization: Bearer <token>` and `Content-Type: application/json`. Errors are `401` for the token, `408` when the report takes too long to arrive, `413` over 2 MiB, `415` for another content type, and `422` when the report does not match schema 1 or schema 2.

### Run it without Docker

The server needs Go 1.26 or newer. Flags go before the repo name.

```bash
(cd web && npm install && npm run build)
cd server
go run . repo add your-name/your-repo
go run . serve -static ../web/dist
```

`serve` takes `-addr`, `-db`, and `-static`, or `ALLOCWATCH_ADDR`, `ALLOCWATCH_DB`, and `ALLOCWATCH_STATIC`. For work on the web app, `npm run dev` sends `/api` to `127.0.0.1:8080`.

`server repo rotate owner/name` replaces a token, and the old one stops working at once. To back up, stop the server and copy the `data` volume.

Storage sits behind the `Store` interface in `server/internal/store`. A Postgres version needs that interface and its own migrations.

### Before you put it on the internet

- **Reading has no login.** Anyone who can reach the server can read every report, including package and function names. It listens on `127.0.0.1` by default. Put it behind your own login or a private network.
- **A token can only add reports, and only for its own repo.** It cannot read or delete.
- **`ALLOCWATCH_TOKEN` is readable by the code under test.** The script removes the variable before it runs your benchmarks, but a test can still read the environment the script started with. Use it only on your own machine, with code you trust. Inside Chainguard Checks the run stops with exit 2 if the variable is set. A stored secret with `approval: required` is the only way to upload from there.
- **There is no rate limit and no cleanup.** Someone with a token can fill the disk. Rotate the token if that happens.

## gofunc

[gofunc](https://gofunc.xyz) is optional. AllocWatch does not install it, and the result is the same without it.

For a regressed benchmark, the report has the command that opens its profile and the matching MCP call for a coding agent:

```bash
gofunc inspect /var/tmp/allocwatch-report/profiles/demo-BenchmarkEncode.head.alloc.pprof
```

For a goroutine leak, it has the trace command:

```bash
gofunc trace -dir ./demo -- go test .
```

These use files on the machine that ran the check. For a run on Checks, copy the `go test` command from the log and profile the benchmark on your own machine.

## Goroutine leak check

The check does not use `go.uber.org/goleak`. That library needs a dependency and a `TestMain` in every package, so it cannot run in a repo it has never seen.

AllocWatch injects a `TestMain` through `go test -overlay` instead. It reads the stacks of all goroutines before and after the tests, after a short wait and a GC. Head fails when it leaves more behind than base, and the report points at the line that started the extra one. If a library started it, the line is your call into that library. The goroutine that `os/signal` keeps for the whole process does not count.

The cost is that it skips any package with its own `TestMain`. The log names each one it skipped.

## Try the failure

`demo/` is a small HTTP handler with one benchmark and one test. To plant a regression, replace everything after the `p := ...` line of `Encode` in `demo/handler.go` with this, add `"fmt"` to the imports, and commit it:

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

The test still passes. AllocWatch fails on the allocations, on the goroutine, and on the `fmt.Sprintf` that staticcheck reports as S1025.

To plant a static analysis failure, add this to `Encode` instead, with the same import, and leave the allocations alone:

```go
fmt.Printf("%d", p.Name)
```

Or add a reachable vulnerable dependency:

```bash
cd demo
go get golang.org/x/text@v0.3.5
```

and call `language.Parse` from `Encode`. govulncheck reports `GO-2021-0113`. Restore `demo/` before you commit, or the check on this repository will fail.

## Limitations

- Repositories without Go modules are skipped. A module with no benchmarks still gets static analysis.
- A benchmark on only one side is reported and does not fail the check.
- Packages are matched by directory. A moved package looks like a removal and an addition.
- With the default 10%, one extra allocation on a benchmark that already makes ten or more does not fail. Lower `ALLOCWATCH_ALLOCS_PCT` if that matters to you.
- A benchmark whose allocations change from run to run is marked `noisy` when the samples do not agree, and it does not fail. A small regression can hide there.
- If benchmarks work on base and break on head, the check exits 2 and names the package and the benchmark. A benchmark that fails gets a second try first. It writes no report unless there is something else to fail on, such as a compile error that `go vet` reports.
- A package whose tests fail gets no leak check. The log says so.
- History mixes runs from pull requests and from `main`, because the report has no branch.
- cgo packages use the C compiler from `build-base` in the check file. Without it they are skipped and named in the log.
- Private modules are outside the network allowlist. Add your proxy's host to `network.egress` and set `GOPROXY` in the check file.
- `GOTOOLCHAIN=local` is set, so a module that needs a newer Go than the VM has is not measured. The log names it. The check fails only if base still builds with that Go.

## Tests

```bash
(cd allocwatch && go test ./...)
(cd allocwatch && go test -race ./...)
(cd server && go test ./...)
(cd web && npm install && npm run lint && npm run build)
chainctl checks validate .
```

## License

MIT. Copyright Atharva Mhaske.

AllocWatch is not affiliated with or endorsed by Chainguard. Chainguard is a trademark of Chainguard, Inc.
