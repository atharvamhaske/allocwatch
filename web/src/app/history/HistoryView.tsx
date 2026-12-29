"use client";

import { Fragment, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { Button, ButtonLink } from "../../components/button";
import { Command } from "../../components/Command";
import { Missing } from "../../components/Missing";
import { ReportBody } from "../../components/ReportBody";
import { TrendChart } from "../../components/TrendChart";
import { Loading, Notice, Section, VerdictLabel } from "../../components/ui";
import { getJSON, NoServerError, useRemote, type Benchmark, type Point, type Repo, type Run, type RunPage } from "../../lib/api";
import { formatTime, plural, shortSha } from "../../lib/format";
import { toReport, type Report } from "../../lib/report";
import { apiPath, parseRoute, repoHref, runHref, type Route } from "../../lib/route";
import { body, fieldVariants, focusRing, link, pageTitle } from "../../lib/styles";
import { cn } from "../../lib/utils";

function subscribe(onChange: () => void) {
  window.addEventListener("hashchange", onChange);
  return () => window.removeEventListener("hashchange", onChange);
}

/** Routes with the hash, because a static file cannot know the names of the repositories. */
export function HistoryView() {
  const hash = useSyncExternalStore(
    subscribe,
    () => window.location.hash,
    () => null,
  );
  const first = useRef(true);
  const route = hash === null ? null : parseRoute(hash);

  useEffect(() => {
    if (hash === null) return;
    if (first.current) {
      first.current = false;
      return;
    }
    window.scrollTo(0, 0);
    document.getElementById("main")?.focus({ preventScroll: true });
  }, [hash]);

  return (
    <>
      {/* Not in the page's metadata, because Next.js would put that title back over this one. */}
      <title>{titleOf(route)}</title>
      {route ? <Fragment key={hash}>{pageFor(route)}</Fragment> : null}
    </>
  );
}

function pageFor(route: Route) {
  switch (route.page) {
    case "history":
      return <RepoList />;
    case "repo":
      return <RepoPage repo={route.repo} />;
    case "run":
      return <RunView repo={route.repo} id={route.id} />;
    case "missing":
      return <Missing />;
  }
}

function titleOf(route: Route | null): string {
  switch (route?.page) {
    case "repo":
      return `${route.repo} · AllocWatch`;
    case "run":
      return `Run ${route.id} · ${route.repo} · AllocWatch`;
    case "missing":
      return "Not found · AllocWatch";
    default:
      return "History · AllocWatch";
  }
}

function Page({ back, title, intro, children }: { back?: ReactNode; title: ReactNode; intro?: ReactNode; children?: ReactNode }) {
  return (
    <section className="px-5 pb-10 pt-10 sm:px-11 sm:pb-[60px] sm:pt-[60px]">
      {back ? <p className="mb-4 text-[13px]">{back}</p> : null}
      <h1 className={cn(pageTitle, "break-words")}>{title}</h1>
      {intro ? <p className={cn(body, "mt-4 max-w-[560px]")}>{intro}</p> : null}
      {children}
    </section>
  );
}

function Failure({ error, retry }: { error: Error; retry: () => void }) {
  if (error instanceof NoServerError) {
    return (
      <Notice
        title="History needs the AllocWatch server"
        action={
          <ButtonLink href="report.html" variant="secondary" size="sm">
            Open a report file instead
          </ButtonLink>
        }
      >
        <p>
          This page is running without one. Report files still open here, because that part needs no server. To keep
          every run, start the server from the repository, then open http://127.0.0.1:8080.
        </p>
        <Command className="mt-5" title="Start the server" text="docker compose up --build" />
      </Notice>
    );
  }
  return (
    <Notice
      title="This did not load"
      action={
        <Button variant="secondary" size="sm" onClick={retry}>
          Try again
        </Button>
      }
    >
      <p role="alert">{error.message}</p>
    </Notice>
  );
}

function RepoList() {
  const { data, error, retry } = useRemote<{ repos: Repo[] }>("repos");
  return (
    <Page title="Run history." intro="Every report the check uploaded, for each repository on this server.">
      {error ? (
        <Failure error={error} retry={retry} />
      ) : !data ? (
        <Loading what="repositories" />
      ) : data.repos.length === 0 ? (
        <Notice title="No repositories yet">
          <p>Add one to get its upload token. The check sends a report as soon as it has the token.</p>
          <Command
            className="mt-5"
            title="Add a repository"
            text="docker compose run --rm server repo add owner/name"
          />
        </Notice>
      ) : (
        <ul className="mt-8 border-b border-line">
          {data.repos.map((repo) => (
            <li key={repo.name} className="border-t border-line">
              <a
                href={repoHref(repo.name)}
                className={cn(
                  "group flex flex-col gap-1 rounded-sm py-4 sm:flex-row sm:items-baseline sm:justify-between sm:gap-6",
                  focusRing,
                )}
              >
                <span className="min-w-0 break-words font-mono text-[14px] text-ink underline-offset-4 transition-colors duration-150 ease-out group-hover:text-accent group-hover:underline">
                  {repo.name}
                </span>
                <span className="flex shrink-0 items-baseline gap-5 text-[13px] text-faint">
                  {repo.lastRun ? (
                    <>
                      <span>{plural(repo.runs, "run")}</span>
                      <span>{formatTime(repo.lastRun.receivedAt)}</span>
                      <VerdictLabel verdict={repo.lastRun.verdict} />
                    </>
                  ) : (
                    "waiting for the first run"
                  )}
                </span>
              </a>
            </li>
          ))}
        </ul>
      )}
    </Page>
  );
}

/** Lets a long name break after the owner instead of inside a word. */
function RepoName({ repo }: { repo: string }) {
  const [owner, name] = repo.split("/");
  return (
    <>
      {owner}/<wbr />
      {name}
    </>
  );
}

function RepoPage({ repo }: { repo: string }) {
  const runs = useRemote<RunPage>(apiPath(repo, "runs?limit=20"));
  const benches = useRemote<{ benchmarks: Benchmark[] }>(apiPath(repo, "benchmarks"));
  const error = runs.error ?? benches.error;
  const back = (
    <a className={link} href="#/">
      All repositories
    </a>
  );
  if (error) {
    return (
      <Page back={back} title={<RepoName repo={repo} />}>
        <Failure
          error={error}
          retry={() => {
            runs.retry();
            benches.retry();
          }}
        />
      </Page>
    );
  }
  if (!runs.data || !benches.data) {
    return (
      <Page back={back} title={<RepoName repo={repo} />}>
        <Loading what="runs" />
      </Page>
    );
  }
  if (runs.data.runs.length === 0) {
    return (
      <Page back={back} title={<RepoName repo={repo} />}>
        <Notice title="Waiting for the first run">
          <p>
            Send one from your machine to see it here. On Chainguard Checks the token belongs in a stored secret, and the
            README shows how.
          </p>
          <Command
            className="mt-5"
            title="In the repository you want to check"
            text={[
              `export ALLOCWATCH_SERVER_URL=${window.location.origin}`,
              "export ALLOCWATCH_TOKEN=awt_...",
              "CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh",
            ].join("\n")}
          />
        </Notice>
      </Page>
    );
  }
  return (
    <>
      <Page back={back} title={<RepoName repo={repo} />} />
      {benches.data.benchmarks.length > 0 ? <Trend repo={repo} benchmarks={benches.data.benchmarks} /> : null}
      <Runs repo={repo} first={runs.data} />
    </>
  );
}

type Unit = "allocs" | "bytes";
const units: [Unit, string][] = [
  ["allocs", "allocs/op"],
  ["bytes", "B/op"],
];

function benchKey(b: { package: string; name: string }): string {
  return `${b.package} ${b.name}`;
}

function Trend({ repo, benchmarks }: { repo: string; benchmarks: Benchmark[] }) {
  const [chosen, setChosen] = useState(() => benchKey(benchmarks.find((b) => b.verdict === "regressed") ?? benchmarks[0]));
  const [unit, setUnit] = useState<Unit>("allocs");
  const bench = benchmarks.find((b) => benchKey(b) === chosen) ?? benchmarks[0];
  const query = new URLSearchParams({ package: bench.package, benchmark: bench.name, limit: "100" });
  const { data, error, stale, retry } = useRemote<{ points: Point[] }>(apiPath(repo, `history?${query}`));
  const points = useMemo(
    () => data?.points.map((p) => ({ runId: p.runId, headSha: p.headSha, verdict: p.verdict, ...p[unit] })) ?? [],
    [data, unit],
  );

  return (
    <Section title="One benchmark over time">
      <div className="mt-6 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <select
          value={benchKey(bench)}
          onChange={(event) => setChosen(event.target.value)}
          aria-label="Benchmark"
          className={cn(fieldVariants(), "min-w-0 cursor-pointer font-mono text-[12.5px] sm:max-w-[420px]")}
        >
          {benchmarks.map((b) => (
            <option key={benchKey(b)} value={benchKey(b)}>
              {b.name} ({b.package})
            </option>
          ))}
        </select>
        <div role="group" aria-label="Metric" className="flex gap-1">
          {units.map(([value, label]) => (
            <Button
              key={value}
              variant="quiet"
              size="xs"
              aria-pressed={unit === value}
              className={cn(unit === value && "border-line bg-paper text-ink hover:bg-paper")}
              onClick={() => setUnit(value)}
            >
              {label}
            </Button>
          ))}
        </div>
      </div>
      {error ? (
        <Failure error={error} retry={retry} />
      ) : points.length === 0 ? (
        <Loading what="the trend" />
      ) : (
        <div className={cn("mt-5 transition-opacity duration-150 ease-out", stale && "opacity-50")}>
          <TrendChart
            key={chosen}
            points={points}
            unit={unit === "allocs" ? "allocs/op" : "B/op"}
            hrefFor={(id) => runHref(repo, id)}
          />
          <p className="mt-4 text-[13px] leading-[1.6] text-faint">
            Each point is the head commit of one run, in the order the server received them. The filled points
            failed the check.
          </p>
        </div>
      )}
    </Section>
  );
}

function Runs({ repo, first }: { repo: string; first: RunPage }) {
  const [more, setMore] = useState<{ runs: Run[]; next: number | null } | null>(null);
  const [state, setState] = useState<"idle" | "loading" | "failed">("idle");
  const runs = [...first.runs, ...(more?.runs ?? [])];
  const next = more ? more.next : first.next;

  async function loadMore() {
    setState("loading");
    try {
      const page = await getJSON<RunPage>(apiPath(repo, `runs?limit=20&before=${next}`));
      setMore((now) => ({ runs: [...(now?.runs ?? []), ...page.runs], next: page.next }));
      setState("idle");
    } catch {
      setState("failed");
    }
  }

  return (
    <Section title="Runs">
      <ul className="mt-7 border-b border-line">
        {runs.map((run) => (
          <li key={run.id} className="border-t border-line">
            <a
              href={runHref(repo, run.id)}
              className={cn(
                "group grid grid-cols-[1fr_auto] gap-x-4 gap-y-1 rounded-sm py-3.5 text-[13px] sm:grid-cols-[72px_88px_1fr_auto_88px] sm:items-baseline",
                focusRing,
              )}
            >
              <span className="font-mono text-ink underline-offset-4 transition-colors duration-150 ease-out group-hover:text-accent group-hover:underline">
                Run {run.id}
              </span>
              <VerdictLabel verdict={run.verdict} className="justify-self-end sm:order-last" />
              <span className="font-mono text-faint">{shortSha(run.headSha)}</span>
              <span className="col-span-2 row-start-3 text-muted sm:col-span-1 sm:row-start-auto">{runNote(run)}</span>
              <span className="justify-self-end text-faint">{formatTime(run.receivedAt)}</span>
            </a>
          </li>
        ))}
      </ul>
      {next != null ? (
        <div className="mt-6 flex items-center gap-4">
          <Button variant="secondary" size="sm" disabled={state === "loading"} onClick={() => void loadMore()}>
            Load older runs
          </Button>
          <span role="status" className="text-[13px] text-muted">
            {state === "failed" ? "The older runs did not load. Try again." : ""}
          </span>
        </div>
      ) : null}
    </Section>
  );
}

function runNote(run: Run): string {
  if (run.verdict === "skipped") return "no benchmarks";
  const bad = [];
  if (run.regressed > 0) bad.push(`${run.regressed} of ${plural(run.benchmarks, "benchmark")} regressed`);
  if (run.leaked > 0) bad.push(`${plural(run.leaked, "package")} ${run.leaked === 1 ? "leaks" : "leak"}`);
  return bad.join(", ") || plural(run.benchmarks, "benchmark");
}

function RunView({ repo, id }: { repo: string; id: number }) {
  const { data, error, retry } = useRemote<Run & { report: unknown }>(apiPath(repo, `runs/${id}`));
  const opened = useMemo((): { report?: Report; problem?: Error } => {
    if (!data) return {};
    try {
      return { report: toReport(data.report) };
    } catch (err) {
      return { problem: err as Error };
    }
  }, [data]);

  const back = (
    <a className={link} href={repoHref(repo)}>
      {repo}
    </a>
  );
  const failed = error ?? opened.problem;
  if (failed) {
    return (
      <Page back={back} title={`Run ${id}`}>
        <Failure error={failed} retry={retry} />
      </Page>
    );
  }
  if (!opened.report) {
    return (
      <Page back={back} title={`Run ${id}`}>
        <Loading what="the report" />
      </Page>
    );
  }
  return (
    <>
      <div className="flex min-h-14 items-center gap-2 border-b border-line px-5 py-2 font-mono text-[12px] text-faint sm:px-11">
        <span className="min-w-0 truncate">{back}</span>
        <span aria-hidden>/</span>
        <span className="shrink-0">run {id}</span>
      </div>
      <ReportBody report={opened.report} />
    </>
  );
}
