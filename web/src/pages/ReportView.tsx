import { useEffect, useMemo, useState, type DragEvent } from "react";
import { Button, ButtonLink } from "../components/button";
import {
  formatMetric,
  formatPct,
  parseReport,
  sourceHref,
  type BenchRow,
  type Metric,
  type Report,
} from "../lib/report";
import { cn } from "../lib/utils";

const kicker = "text-[10px] uppercase tracking-[0.08em] text-kicker";
const link =
  "text-ink transition-colors duration-150 ease-out hover:text-accent hover:underline hover:underline-offset-4";

type SortKey = "name" | "allocs" | "bytes" | "verdict";

export function ReportView() {
  const [report, setReport] = useState<Report | null>(null);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [onlyFail, setOnlyFail] = useState(false);
  const [sort, setSort] = useState<SortKey>("name");
  const [dir, setDir] = useState<1 | -1>(1);

  useEffect(() => {
    if (window.location.hash.includes("sample")) {
      void loadSample();
    }
  }, []);

  async function loadSample() {
    setError("");
    try {
      const res = await fetch("./sample-report.json");
      if (!res.ok) throw new Error("The sample report is missing.");
      const text = await res.text();
      setReport(parseReport(text));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not open the sample.");
    }
  }

  async function readFile(file: File) {
    setError("");
    if (file.size > 2 * 1024 * 1024) {
      setError("This report is larger than 2 MiB.");
      return;
    }
    try {
      const text = await file.text();
      setReport(parseReport(text));
    } catch (err) {
      setReport(null);
      setError(err instanceof Error ? err.message : "Could not read that file.");
    }
  }

  function onDrop(event: DragEvent<HTMLLabelElement>) {
    event.preventDefault();
    const file = event.dataTransfer.files[0];
    if (file) void readFile(file);
  }

  const rows = useMemo(() => {
    if (!report) return [];
    const filtered = report.benchmarks.filter((row) => {
      const hay = `${row.name} ${row.package} ${row.file}`.toLowerCase();
      if (query && !hay.includes(query.toLowerCase())) return false;
      if (onlyFail && row.verdict !== "regressed") return false;
      return true;
    });
    return filtered.sort((a, b) => compareRows(a, b, sort) * dir);
  }, [report, query, onlyFail, sort, dir]);

  function toggleSort(key: SortKey) {
    if (sort === key) setDir((value) => (value === 1 ? -1 : 1));
    else {
      setSort(key);
      setDir(1);
    }
  }

  return (
    <div className="min-h-screen bg-canvas px-3 sm:px-8">
      <div className="mx-auto min-h-screen max-w-[800px] border-x border-line">
        <header className="flex h-16 items-center justify-between border-b border-line px-5 sm:h-[72px] sm:px-11">
          <a href="#/" className="font-display text-[15px] tracking-[-0.4px] text-ink">
            AllocWatch
          </a>
          <ButtonLink href="#/" size="sm" variant="secondary">
            Home
          </ButtonLink>
        </header>

        <section className="px-5 py-10 sm:px-11">
          <p className={kicker}>Report</p>
          <h1 className="mt-3 font-display text-[clamp(32px,8vw,48px)] font-medium leading-[1.1] tracking-[-1.6px]">
            Open a check result.
          </h1>
          <p className="mt-3 max-w-[540px] text-[15px] leading-[1.8] text-muted">
            Drop report.json here, or choose the file. The page reads it in this
            browser and does not upload it.
          </p>

          <label
            onDragOver={(event) => event.preventDefault()}
            onDrop={onDrop}
            className="mt-6 flex cursor-pointer flex-col items-start border border-dashed border-line bg-paper px-4 py-6"
          >
            <span className="text-[14px] text-ink">Drop report.json</span>
            <span className="mt-1 text-[13px] text-faint">or choose a file</span>
            <input
              className="sr-only"
              type="file"
              accept="application/json,.json"
              onChange={(event) => {
                const file = event.target.files?.[0];
                if (file) void readFile(file);
              }}
            />
          </label>

          <div className="mt-3">
            <Button type="button" size="sm" variant="secondary" onClick={() => void loadSample()}>
              Load the sample fail
            </Button>
          </div>

          {error ? <p className="mt-4 text-[14px] text-accent">{error}</p> : null}
        </section>

        {report ? <ReportBody report={report} rows={rows} query={query} setQuery={setQuery} onlyFail={onlyFail} setOnlyFail={setOnlyFail} sort={sort} toggleSort={toggleSort} /> : null}
      </div>
    </div>
  );
}

function ReportBody({
  report,
  rows,
  query,
  setQuery,
  onlyFail,
  setOnlyFail,
  sort,
  toggleSort,
}: {
  report: Report;
  rows: BenchRow[];
  query: string;
  setQuery: (value: string) => void;
  onlyFail: boolean;
  setOnlyFail: (value: boolean) => void;
  sort: SortKey;
  toggleSort: (key: SortKey) => void;
}) {
  return (
    <>
      <section className="border-t border-line px-5 py-10 sm:px-11">
        <p className={kicker}>Verdict</p>
        <h2
          className={cn(
            "mt-3 font-display text-[34px] font-medium tracking-[-1.3px]",
            report.verdict === "fail" ? "text-accent" : "text-ink",
          )}
        >
          {report.verdict}
        </h2>
        <dl className="mt-5 grid gap-3 text-[13px] sm:grid-cols-2">
          <Meta label="Base" value={shortSha(report.meta.baseSha)} />
          <Meta label="Head" value={shortSha(report.meta.headSha)} />
          <Meta label="Go" value={report.meta.goVersion || "-"} />
          <Meta
            label="Allocs gate"
            value={`${report.thresholds.allocsPct}% and +${report.thresholds.allocsMin}`}
          />
          <Meta
            label="B/op gate"
            value={`${report.thresholds.bytesPct}% and +${report.thresholds.bytesMin}`}
          />
        </dl>
      </section>

      <section className="border-t border-line px-5 py-10 sm:px-11">
        <p className={kicker}>Allocations</p>
        <h2 className="mt-3 text-[27px] font-medium tracking-[-1.3px]">Base and head</h2>
        <div className="mt-6 grid gap-6">
          {report.benchmarks.map((row) => (
            <div key={`${row.package}-${row.name}`} className="border-t border-line pt-4">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <p className="font-mono text-[13px] text-ink">{row.name}</p>
                <p className={cn("text-[12px]", row.verdict === "regressed" ? "text-accent" : "text-faint")}>
                  {row.verdict}
                </p>
              </div>
              <MetricBars label="allocs/op" metric={row.allocs} />
              <MetricBars label="B/op" metric={row.bytes} />
            </div>
          ))}
        </div>
      </section>

      <section className="border-t border-line px-5 py-10 sm:px-11">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
          <div>
            <p className={kicker}>Diff</p>
            <h2 className="mt-3 text-[27px] font-medium tracking-[-1.3px]">Every benchmark</h2>
          </div>
          <div className="flex flex-col gap-2 sm:flex-row">
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="Filter"
              className="min-h-10 border border-line bg-paper px-3 text-[13px] text-ink outline-none focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            />
            <label className="flex min-h-10 items-center gap-2 text-[13px] text-muted">
              <input
                type="checkbox"
                checked={onlyFail}
                onChange={(event) => setOnlyFail(event.target.checked)}
              />
              Regressions only
            </label>
          </div>
        </div>
        <div className="mt-6 hidden overflow-x-auto sm:block">
          <table className="w-full text-left text-[13px]">
            <thead>
              <tr className="border-b border-line text-faint">
                <SortHead label="Benchmark" active={sort === "name"} onClick={() => toggleSort("name")} />
                <SortHead label="allocs/op" active={sort === "allocs"} onClick={() => toggleSort("allocs")} />
                <SortHead label="B/op" active={sort === "bytes"} onClick={() => toggleSort("bytes")} />
                <th className="px-2 py-2 font-medium">ns/op</th>
                <SortHead label="Verdict" active={sort === "verdict"} onClick={() => toggleSort("verdict")} />
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const href = sourceHref(report, row.file, row.line);
                return (
                  <tr key={`${row.package}-${row.name}`} className="border-b border-line">
                    <td className="px-2 py-3">
                      <div className="font-mono text-ink">{row.name}</div>
                      <div className="text-[12px] text-faint">
                        {href ? (
                          <a className={link} href={href}>
                            {row.file}:{row.line}
                          </a>
                        ) : (
                          <span>
                            {row.file || row.package}
                            {row.line ? `:${row.line}` : ""}
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="px-2 py-3">
                      {formatMetric(row.allocs.base)} → {formatMetric(row.allocs.head)}{" "}
                      <span className="text-faint">{formatPct(row.allocs.pct, row.allocs.base, row.allocs.head)}</span>
                    </td>
                    <td className="px-2 py-3">
                      {formatMetric(row.bytes.base)} → {formatMetric(row.bytes.head)}{" "}
                      <span className="text-faint">{formatPct(row.bytes.pct, row.bytes.base, row.bytes.head)}</span>
                    </td>
                    <td className="px-2 py-3 text-muted">
                      {formatMetric(row.ns.base)} → {formatMetric(row.ns.head)}
                    </td>
                    <td className={cn("px-2 py-3", row.verdict === "regressed" ? "text-accent" : "text-ink")}>
                      {row.verdict}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <div className="mt-6 sm:hidden">
          {rows.map((row) => (
            <div key={`${row.package}-${row.name}`} className="border-t border-line py-4">
              <p className="font-mono text-[13px] text-ink">{row.name}</p>
              <p className="mt-1 text-[12px] text-faint">
                {row.file}
                {row.line ? `:${row.line}` : ""}
              </p>
              <p className="mt-2 text-[13px] text-muted">
                allocs {formatMetric(row.allocs.base)} → {formatMetric(row.allocs.head)}
              </p>
              <p className="text-[13px] text-muted">
                B/op {formatMetric(row.bytes.base)} → {formatMetric(row.bytes.head)}
              </p>
              <p className="text-[13px] text-muted">
                ns/op {formatMetric(row.ns.base)} → {formatMetric(row.ns.head)}
              </p>
              <p className={cn("mt-1 text-[13px]", row.verdict === "regressed" ? "text-accent" : "text-ink")}>
                {row.verdict}
              </p>
            </div>
          ))}
        </div>
      </section>

      <section className="border-t border-line px-5 py-10 sm:px-11">
        <p className={kicker}>Goroutines</p>
        <h2 className="mt-3 text-[27px] font-medium tracking-[-1.3px]">Leftover counts</h2>
        <div className="mt-6">
          {report.leaks.length === 0 ? (
            <p className="text-[14px] text-muted">No package was measured.</p>
          ) : (
            report.leaks.map((row) => {
              const href = sourceHref(report, row.file, row.line);
              return (
                <div key={row.package} className="border-t border-line py-4">
                  <p className="font-mono text-[13px] text-ink">{row.package}</p>
                  <p className="mt-1 text-[14px] text-muted">
                    {formatMetric(row.baseDelta)} → {formatMetric(row.headDelta)} · {row.verdict}
                    {row.reason ? ` · ${row.reason}` : ""}
                  </p>
                  {row.file ? (
                    <p className="mt-1 text-[12px] text-faint">
                      {href ? (
                        <a className={link} href={href}>
                          {row.file}:{row.line}
                        </a>
                      ) : (
                        `${row.file}${row.line ? `:${row.line}` : ""}`
                      )}
                    </p>
                  ) : null}
                </div>
              );
            })
          )}
          {report.skipped.map((row) => (
            <p key={`${row.package}-${row.reason}`} className="border-t border-line py-3 text-[13px] text-muted">
              {row.package || "repository"}: {row.reason}
            </p>
          ))}
        </div>
      </section>

      <section className="border-t border-line px-5 py-10 sm:px-11">
        <p className={kicker}>Hints</p>
        <ul className="mt-4 list-disc space-y-2 pl-5 text-[14px] leading-[1.7] text-muted">
          {report.hints.map((hint) => (
            <li key={hint}>{hint}</li>
          ))}
        </ul>
      </section>

      <section className="border-t border-line px-5 py-10 sm:px-11 sm:pb-16">
        <p className={kicker}>gofunc</p>
        <h2 className="mt-3 text-[27px] font-medium tracking-[-1.3px]">Inspect the regression</h2>
        <p className="mt-3 text-[14px] leading-[1.7] text-muted">
          {report.gofunc.available
            ? "gofunc was on PATH when this report was written."
            : "gofunc was not required. These commands are for the next step."}
        </p>
        <div className="mt-6 grid gap-6">
          {report.gofunc.steps.map((step) => (
            <div key={step.title} className="border-t border-line pt-4">
              <p className="text-[15px] font-medium text-ink">{step.title}</p>
              <pre className="mt-3 overflow-x-auto bg-paper px-3 py-3 font-mono text-[12px] leading-[1.6] text-ink">
                {step.cli}
              </pre>
              <pre className="mt-2 overflow-x-auto bg-paper px-3 py-3 font-mono text-[12px] leading-[1.6] text-muted">
                {JSON.stringify({ tool: step.mcp.tool, arguments: step.mcp.arguments }, null, 2)}
              </pre>
              {step.note ? <p className="mt-2 text-[13px] text-muted">{step.note}</p> : null}
              {step.summary ? (
                <pre className="mt-2 overflow-x-auto whitespace-pre-wrap font-mono text-[12px] text-muted">
                  {step.summary}
                </pre>
              ) : null}
              <a className={cn(link, "mt-2 inline-block text-[13px]")} href={step.openUrl}>
                Open the gofunc viewer
              </a>
            </div>
          ))}
        </div>
      </section>
    </>
  );
}

function Meta({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-faint">{label}</dt>
      <dd className="font-mono text-ink">{value}</dd>
    </div>
  );
}

function MetricBars({ label, metric }: { label: string; metric: Metric }) {
  const max = Math.max(metric.base ?? 0, metric.head ?? 0, 1);
  return (
    <div className="mt-3">
      <p className="text-[12px] text-faint">{label}</p>
      <Bar label="base" value={metric.base} max={max} tone="base" />
      <Bar label="head" value={metric.head} max={max} tone={metric.failed ? "fail" : "head"} />
    </div>
  );
}

function Bar({
  label,
  value,
  max,
  tone,
}: {
  label: string;
  value: number | null;
  max: number;
  tone: "base" | "head" | "fail";
}) {
  const width = value == null ? 0 : Math.max(2, Math.round((value / max) * 100));
  return (
    <div className="mt-1 grid grid-cols-[42px_1fr_64px] items-center gap-2">
      <span className="text-[12px] text-faint">{label}</span>
      <div className="h-2 bg-line">
        <div
          className={cn("h-2", tone === "fail" ? "bg-accent" : tone === "head" ? "bg-ink" : "bg-faint")}
          style={{ width: `${width}%` }}
        />
      </div>
      <span className="text-right font-mono text-[12px] text-ink">{formatMetric(value)}</span>
    </div>
  );
}

function SortHead({
  label,
  active,
  onClick,
}: {
  label: string;
  active: boolean;
  onClick: () => void;
}) {
  return (
    <th className="px-2 py-2 font-medium">
      <button
        type="button"
        onClick={onClick}
        className={cn(
          "text-left transition-colors duration-150 ease-out hover:text-ink",
          active ? "text-ink" : "text-faint",
        )}
      >
        {label}
      </button>
    </th>
  );
}

function compareRows(a: BenchRow, b: BenchRow, key: SortKey): number {
  if (key === "allocs") return (a.allocs.head ?? -1) - (b.allocs.head ?? -1);
  if (key === "bytes") return (a.bytes.head ?? -1) - (b.bytes.head ?? -1);
  if (key === "verdict") return a.verdict.localeCompare(b.verdict);
  return a.name.localeCompare(b.name);
}

function shortSha(sha: string): string {
  if (!sha) return "-";
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}
