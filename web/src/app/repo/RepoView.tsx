"use client";

import { useSearchParams } from "next/navigation";
import { useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Button } from "../../components/button";
import { Command } from "../../components/Command";
import { Failure, HistoryPage, RepoName } from "../../components/HistoryPage";
import { Missing } from "../../components/Missing";
import { TrendChart } from "../../components/TrendChart";
import { Loading, Notice, Section, VerdictLabel } from "../../components/ui";
import { getJSON, useRemote, type Benchmark, type Point, type Run, type RunPage } from "../../lib/api";
import { formatNumber, formatTime, plural, shortSha } from "../../lib/format";
import { apiPath, isRepo, runHref } from "../../lib/route";
import { fieldVariants, focusRing, link } from "../../lib/styles";
import { cn } from "../../lib/utils";

export function RepoView() {
  const repo = useSearchParams().get("name") ?? "";
  if (!isRepo(repo)) return <Missing />;
  return (
    <>
      <title>{`${repo} · AllocWatch`}</title>
      <RepoPage repo={repo} />
    </>
  );
}

function RepoPage({ repo }: { repo: string }) {
  const runs = useRemote<RunPage>(apiPath(repo, "runs?limit=20"));
  const benches = useRemote<{ benchmarks: Benchmark[] }>(apiPath(repo, "benchmarks"));
  const error = runs.error ?? benches.error;
  const back = (
    <a className={cn(link, "-my-2 inline-block py-2")} href="history.html">
      <span aria-hidden>← </span>
      All repositories
    </a>
  );
  if (error) {
    return (
      <HistoryPage back={back} title={<RepoName repo={repo} />}>
        <Failure
          error={error}
          retry={() => {
            runs.retry();
            benches.retry();
          }}
        />
      </HistoryPage>
    );
  }
  if (!runs.data || !benches.data) {
    return (
      <HistoryPage back={back} title={<RepoName repo={repo} />}>
        <Loading what="runs" />
      </HistoryPage>
    );
  }
  if (runs.data.runs.length === 0) {
    return (
      <HistoryPage back={back} title={<RepoName repo={repo} />}>
        <div className="animate-fade-up motion-reduce:animate-fade">
          <Notice title="Waiting for the first run">
            <p>
              Send one from your machine to see it here. On Chainguard Checks the token belongs in a stored secret, and
              the README shows how.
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
        </div>
      </HistoryPage>
    );
  }
  return (
    <>
      <HistoryPage back={back} title={<RepoName repo={repo} />} />
      <div className="animate-fade">
        {benches.data.benchmarks.length > 0 ? <Trend repo={repo} benchmarks={benches.data.benchmarks} /> : null}
        <Runs repo={repo} first={runs.data} />
      </div>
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
  const { data, error, stale, retry } = useRemote<{ package: string; benchmark: string; points: Point[] }>(
    apiPath(repo, `history?${query}`),
  );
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
      <div className="mt-5">
        {/* As tall as the chart, so the runs below do not jump when it arrives. */}
        <div
          className={cn(
            "flow-root min-h-[251px] transition-opacity sm:min-h-[248px]",
            stale && data && "opacity-50 delay-150",
          )}
        >
          {error && !stale ? (
            <Failure error={error} retry={retry} />
          ) : !data ? (
            <Loading what="the trend" />
          ) : (
            <div key={`${data.package} ${data.benchmark}`} className="animate-fade">
              <TrendChart
                points={points}
                unit={unit === "allocs" ? "allocs/op" : "B/op"}
                hrefFor={(id) => runHref(repo, id)}
              />
            </div>
          )}
        </div>
        <p className={cn("mt-4 text-[13px] leading-[1.6] text-faint", error && !stale && "invisible")}>
          Each point is the head commit of one run, in the order the server received them. A filled point is a run
          where this benchmark regressed.
        </p>
      </div>
    </Section>
  );
}

function Runs({ repo, first }: { repo: string; first: RunPage }) {
  const [more, setMore] = useState<{ runs: Run[]; next: number | null } | null>(null);
  const [state, setState] = useState<"idle" | "loading" | "failed">("idle");
  const runs = [...first.runs, ...(more?.runs ?? [])];
  const next = more ? more.next : first.next;
  const list = useRef<HTMLUListElement>(null);

  async function loadMore(button: HTMLButtonElement) {
    if (state === "loading") return;
    setState("loading");
    try {
      const page = await getJSON<RunPage>(apiPath(repo, `runs?limit=20&before=${next}`));
      const focused = document.activeElement === button;
      flushSync(() => {
        setMore((now) => ({ runs: [...(now?.runs ?? []), ...page.runs], next: page.next }));
        setState("idle");
      });
      // The button leaves with the last page, so its focus goes to the first run that arrived.
      if (focused && page.next == null) list.current?.children[runs.length]?.querySelector("a")?.focus();
    } catch {
      setState("failed");
    }
  }

  return (
    <Section title="Runs">
      <ul ref={list} className="mt-7 border-b border-line">
        {runs.map((run, i) => (
          <li
            key={run.id}
            className={cn(
              "border-t border-line",
              i >= first.runs.length && "animate-fade-up motion-reduce:animate-fade",
            )}
          >
            <a
              href={runHref(repo, run.id)}
              className={cn(
                "group grid grid-cols-[1fr_auto] gap-x-4 gap-y-1 rounded-sm py-3.5 text-[13px] tabular-nums sm:grid-cols-[92px_68px_1fr_auto_76px] sm:items-baseline",
                focusRing,
              )}
            >
              <span className="font-mono text-ink underline-offset-4 transition-colors group-hover:text-accent group-hover:underline group-active:text-accent">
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
      <div className={cn("flex items-center gap-4", next != null && "mt-6")}>
        {next != null ? (
          <Button
            variant="secondary"
            size="sm"
            aria-disabled={state === "loading"}
            className="shrink-0"
            onClick={(event) => void loadMore(event.currentTarget)}
          >
            Load older runs
          </Button>
        ) : null}
        <span role="status" className="text-[13px] text-muted">
          {state === "loading" ? (
            <span className="block animate-fade [animation-delay:250ms]">Loading</span>
          ) : state === "failed" ? (
            <span className="block animate-fade">The older runs did not load. Try again.</span>
          ) : more ? (
            <span className="sr-only">Showing {plural(runs.length, "run")}</span>
          ) : null}
        </span>
      </div>
    </Section>
  );
}

function runNote(run: Run): string {
  if (run.verdict === "skipped") return "nothing to compare";
  const bad = [];
  if (run.regressed > 0) bad.push(`${formatNumber(run.regressed)} of ${plural(run.benchmarks, "benchmark")} regressed`);
  if (run.leaked > 0) bad.push(`${plural(run.leaked, "package")} ${run.leaked === 1 ? "leaks" : "leak"}`);
  if (run.findings > 0) bad.push(plural(run.findings, "new finding"));
  return bad.join(", ") || (run.benchmarks > 0 ? plural(run.benchmarks, "benchmark") : "no benchmarks");
}
