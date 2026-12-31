import { useId, useMemo, useState, type ReactNode } from "react";
import { formatChange, formatNumber, plural, shortSha } from "../lib/format";
import { headline, type BenchRow, type GofuncStep, type Metric, type Report } from "../lib/report";
import { body, fieldVariants, focusRing, link, pageTitle, press } from "../lib/styles";
import { cn } from "../lib/utils";
import { Command } from "./Command";
import { Findings } from "./Findings";
import { LocalTime } from "./LocalTime";
import { MetricBars } from "./MetricBars";
import { Place } from "./Place";
import { Section, VerdictLabel } from "./ui";

// A short list is quicker to read than to filter.
const FILTER_FROM = 8;

export function ReportBody({ report }: { report: Report }) {
  const regressed = report.benchmarks.filter((row) => row.verdict === "regressed");
  const leaked = report.leaks.filter((row) => row.verdict === "leaked");
  return (
    <>
      <Summary report={report} />
      {regressed.length + leaked.length > 0 ? (
        <Section title="What got worse">
          <div className="mt-8 grid gap-10">
            {regressed.map((row) => (
              <Regression key={`${row.package} ${row.name}`} report={report} row={row} />
            ))}
            {leaked.map((row) => (
              <article key={row.package} className="min-w-0 border-t border-line pt-6">
                <ItemHead name={row.package} place={<Place report={report} file={row.file} line={row.line} />} />
                <p className={cn(body, "mt-2 text-[14px]")}>
                  The tests left {plural(row.headDelta ?? 0, "goroutine")} running. On base they left{" "}
                  {formatNumber(row.baseDelta ?? 0)}. The line started a goroutine that is still running.
                </p>
              </article>
            ))}
          </div>
        </Section>
      ) : null}
      <Findings report={report} />
      {report.benchmarks.length > 0 ? <BenchTable report={report} /> : null}
      <Unmeasured report={report} />
      {report.leaks.length > 0 ? <Goroutines report={report} /> : null}
      {report.verdict !== "pass" && report.hints.length + report.steps.length > 0 ? <NextSteps report={report} /> : null}
    </>
  );
}

function Summary({ report }: { report: Report }) {
  const { meta, thresholds: t } = report;
  const facts: [string, ReactNode][] = [
    ["Base", <Commit key="base" repoUrl={meta.repoUrl} sha={meta.baseSha} />],
    ["Head", <Commit key="head" repoUrl={meta.repoUrl} sha={meta.headSha} />],
    ["Go", meta.goVersion.replace(/^go/, "") || "unknown"],
    ["Samples", report.benchmarks.length === 0 ? "none" : `${meta.count} of ${meta.benchtime}`],
    ["allocs/op gate", `+${t.allocsPct}% and +${t.allocsMin}`],
    ["B/op gate", `+${t.bytesPct}% and +${t.bytesMin}`],
    ["Extra goroutines", `${t.goroutineSlack} allowed`],
    ["Checked", <LocalTime key="time" iso={report.generatedAt} />],
  ];
  return (
    <section className="px-5 pb-10 pt-8 sm:px-11 sm:pb-[60px] sm:pt-10">
      <VerdictLabel verdict={report.verdict} className="font-mono text-[12px]" />
      <h1 className={cn(pageTitle, "mt-3")}>
        {headline(report).map((sentence) => (
          <span key={sentence} className="block">
            {sentence}
          </span>
        ))}
      </h1>
      {report.verdict === "skipped" ? <p className={cn(body, "mt-4 break-words")}>{report.skipped[0]?.reason}</p> : null}
      <dl className="mt-8 grid grid-cols-2 gap-x-6 gap-y-5 border-t border-line pt-6 sm:grid-cols-4">
        {facts.map(([label, value]) => (
          <div key={label} className="min-w-0">
            <dt className="text-[12px] text-faint">{label}</dt>
            <dd className="mt-1 break-words font-mono text-[12.5px] leading-[1.5] text-ink">{value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

function Commit({ repoUrl, sha }: { repoUrl: string; sha: string }) {
  if (!repoUrl.startsWith("https://") || !/^[0-9a-f]{40,64}$/.test(sha)) return <span title={sha}>{shortSha(sha)}</span>;
  return (
    <a className={link} href={`${repoUrl.replace(/\/+$/, "")}/commit/${sha}`} title={sha}>
      {shortSha(sha)}
    </a>
  );
}

/** The place moves under the name when they do not fit side by side, so a long path cannot squeeze the name. */
function ItemHead({ name, place }: { name: string; place: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 sm:flex-row sm:flex-wrap sm:items-baseline sm:justify-between sm:gap-x-4">
      <h3 className="min-w-0 break-words font-mono text-[15px] font-medium text-ink">{name}</h3>
      <span className="min-w-0 break-words font-mono text-[12px] text-faint">{place}</span>
    </div>
  );
}

function Regression({ report, row }: { report: Report; row: BenchRow }) {
  return (
    <article className="min-w-0 border-t border-line pt-6">
      <ItemHead name={row.name} place={<Place report={report} file={row.file} line={row.line} />} />
      <div className="mt-5 grid gap-6 sm:grid-cols-2 sm:gap-10">
        <MetricBars label="allocs/op" metric={row.allocs} />
        <MetricBars label="B/op" metric={row.bytes} />
      </div>
      {row.ns.head != null ? (
        <p className="mt-4 text-[13px] text-faint">
          Time went from {formatNumber(row.ns.base)} to {formatNumber(row.ns.head)} ns/op. It never decides the result.
        </p>
      ) : null}
      {row.sites.length > 0 ? (
        <div className="mt-7">
          <h4 className="text-[13px] font-medium text-ink">New allocations per op, by function</h4>
          <ul className="mt-2.5 grid grid-cols-[minmax(34px,max-content)_minmax(0,1fr)] gap-x-2">
            {row.sites.map((site) => (
              <li
                key={site.function}
                className="col-span-2 grid grid-cols-subgrid border-t border-line py-2 font-mono text-[12.5px]"
              >
                <span className="tabular-nums text-accent">+{formatNumber(site.allocs)}</span>
                <span className="break-words text-ink">{site.function}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {row.reproduce ? <Command className="mt-6" title="Profile it on your machine" text={row.reproduce} /> : null}
    </article>
  );
}

type SortKey = "name" | "allocs" | "bytes" | "verdict";
type Sort = { key: SortKey; dir: 1 | -1 };

function BenchTable({ report }: { report: Report }) {
  const [query, setQuery] = useState("");
  const [onlyRegressed, setOnlyRegressed] = useState(false);
  const [sort, setSort] = useState<Sort>({ key: "verdict", dir: 1 });

  const rows = useMemo(() => {
    const text = query.trim().toLowerCase();
    return report.benchmarks
      .filter((row) => !onlyRegressed || row.verdict === "regressed")
      .filter((row) => `${row.name} ${row.package} ${row.file}`.toLowerCase().includes(text))
      .sort((a, b) => compare(a, b, sort.key) * sort.dir || a.name.localeCompare(b.name));
  }, [report, query, onlyRegressed, sort]);

  // Names read best from A, and changes read best from the largest.
  function sortBy(key: SortKey) {
    setSort((now) => (now.key === key ? { key, dir: now.dir === 1 ? -1 : 1 } : { key, dir: key === "name" || key === "verdict" ? 1 : -1 }));
  }

  const filters =
    report.benchmarks.length >= FILTER_FROM ? (
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <input
          type="search"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder="Filter by name"
          aria-label="Filter benchmarks by name"
          className={cn(fieldVariants(), "w-full text-[16px] sm:w-[180px] sm:text-[13px]")}
        />
        <label className="flex min-h-10 cursor-pointer items-center gap-2 text-[13px] text-muted">
          <input
            type="checkbox"
            checked={onlyRegressed}
            onChange={(event) => setOnlyRegressed(event.target.checked)}
            className={cn("h-4 w-4 accent-accent", focusRing)}
          />
          Regressed only
        </label>
      </div>
    ) : null;

  return (
    <Section title="Every benchmark" action={filters}>
      <table className="mt-7 hidden w-full table-fixed text-[13px] sm:table">
        <colgroup>
          <col />
          <col className="w-[132px]" />
          <col className="w-[156px]" />
          <col className="w-[104px]" />
        </colgroup>
        <thead>
          <tr className="border-b border-line">
            <SortHead label="Benchmark" name="name" sort={sort} onSort={sortBy} />
            <SortHead label="allocs/op" name="allocs" sort={sort} onSort={sortBy} right />
            <SortHead label="B/op" name="bytes" sort={sort} onSort={sortBy} right />
            <SortHead label="Result" name="verdict" sort={sort} onSort={sortBy} right />
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={`${row.package} ${row.name}`} className="border-b border-line align-top">
              <th scope="row" className="break-words py-3 pr-4 text-left font-normal">
                <span className="font-mono text-ink">{row.name}</span>
                <span className="mt-0.5 block font-mono text-[12px] text-faint">
                  <Place report={report} file={row.file} line={row.line} />
                </span>
              </th>
              <td className="py-3 text-right">
                <Change metric={row.allocs} />
              </td>
              <td className="py-3 text-right">
                <Change metric={row.bytes} />
              </td>
              <td className="py-3 text-right">
                <VerdictLabel verdict={row.verdict} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <ul className="mt-6 sm:hidden">
        {rows.map((row) => (
          <li key={`${row.package} ${row.name}`} className="border-t border-line py-4 text-[13px]">
            <p className="break-words font-mono text-ink">{row.name}</p>
            <p className="mt-0.5 break-words font-mono text-[12px] text-faint">
              <Place report={report} file={row.file} line={row.line} />
            </p>
            <dl className="mt-3 grid grid-cols-[72px_minmax(0,1fr)] gap-y-1.5">
              <dt className="text-faint">allocs/op</dt>
              <dd>
                <Change metric={row.allocs} />
              </dd>
              <dt className="text-faint">B/op</dt>
              <dd>
                <Change metric={row.bytes} />
              </dd>
              <dt className="text-faint">Result</dt>
              <dd>
                <VerdictLabel verdict={row.verdict} />
              </dd>
            </dl>
          </li>
        ))}
      </ul>
      {rows.length === 0 ? (
        <p role="status" className="py-6 text-[14px] text-muted">
          No benchmark matches. Clear the filter to see all {report.benchmarks.length}.
        </p>
      ) : null}
    </Section>
  );
}

function Change({ metric }: { metric: Metric }) {
  const change = formatChange(metric);
  return (
    <span className="font-mono tabular-nums text-ink">
      {change ? (
        <>
          <span className="whitespace-nowrap">{formatNumber(metric.base)} →</span>{" "}
          <span className="whitespace-nowrap">{formatNumber(metric.head)}</span>{" "}
          <span
            className={cn("whitespace-nowrap sm:block sm:text-[12px]", metric.failed ? "text-accent" : "text-faint")}
          >
            {change}
          </span>
        </>
      ) : (
        formatNumber(metric.head ?? metric.base)
      )}
    </span>
  );
}

function SortHead({
  label,
  name,
  sort,
  onSort,
  right,
}: {
  label: string;
  name: SortKey;
  sort: Sort;
  onSort: (key: SortKey) => void;
  right?: boolean;
}) {
  const active = sort.key === name;
  return (
    <th
      scope="col"
      aria-sort={active ? (sort.dir === 1 ? "ascending" : "descending") : "none"}
      className={cn("pb-2 font-normal", right ? "text-right" : "text-left")}
    >
      <button
        type="button"
        onClick={() => onSort(name)}
        className={cn(
          "inline-flex min-h-8 items-center gap-1 rounded-sm transition-[transform,color] duration-150 ease-out hover:text-ink",
          press,
          focusRing,
          // The arrow goes on the inside, so the label lines up with the numbers under it.
          right && "flex-row-reverse",
          active ? "text-ink" : "text-faint",
        )}
      >
        {label}
        <span aria-hidden className={cn("text-[10px]", !active && "opacity-0")}>
          {sort.dir === 1 ? "↑" : "↓"}
        </span>
      </button>
    </th>
  );
}

const verdictOrder = ["regressed", "added", "removed", "ok"];

function growth({ base, head }: Metric): number {
  if (base == null || head == null) return -Infinity;
  if (base === 0) return head === 0 ? 0 : Infinity;
  return (head - base) / base;
}

function compare(a: BenchRow, b: BenchRow, key: SortKey): number {
  if (key === "name") return a.name.localeCompare(b.name);
  if (key === "verdict") return verdictOrder.indexOf(a.verdict) - verdictOrder.indexOf(b.verdict);
  const x = growth(a[key]);
  const y = growth(b[key]);
  return x === y ? 0 : x - y;
}

/** Packages with benchmarks that could not be compared. What the leak check skipped is in the goroutine list. */
function Unmeasured({ report }: { report: Report }) {
  const inLeaks = new Set(report.leaks.map((row) => JSON.stringify([row.package, row.reason])));
  const rows = report.skipped.filter((row) => row.package && !inLeaks.has(JSON.stringify([row.package, row.reason])));
  if (rows.length === 0) return null;
  return (
    <Section title="Not fully measured" intro="A change in these packages can go unnoticed.">
      <ul className="mt-7">
        {rows.map((row) => (
          <li
            key={`${row.package} ${row.reason}`}
            className="grid gap-1 border-t border-line py-3 text-[13px] sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] sm:gap-6"
          >
            <span className="min-w-0 break-words font-mono text-ink">{row.package}</span>
            <span className="min-w-0 break-words leading-[1.6] text-muted">{row.reason}</span>
          </li>
        ))}
      </ul>
    </Section>
  );
}

function Goroutines({ report }: { report: Report }) {
  return (
    <Section title="Goroutines left after the tests">
      <ul className="mt-7">
        {report.leaks.map((row) => (
          <li
            key={row.package}
            className="flex flex-col gap-1 border-t border-line py-3 text-[13px] sm:flex-row sm:items-baseline sm:justify-between sm:gap-6"
          >
            <span className="min-w-0 break-words font-mono text-ink sm:flex-1">{row.package}</span>
            <span className="flex min-w-0 items-baseline gap-5 sm:max-w-[60%]">
              {row.verdict === "skipped" ? (
                <span className="min-w-0 break-words leading-[1.6] text-faint">{row.reason}</span>
              ) : (
                <span className="whitespace-nowrap font-mono tabular-nums text-ink">
                  {formatNumber(row.baseDelta)} → {formatNumber(row.headDelta)}
                </span>
              )}
              <VerdictLabel verdict={row.verdict} />
            </span>
          </li>
        ))}
      </ul>
    </Section>
  );
}

function NextSteps({ report }: { report: Report }) {
  return (
    <Section title="What to do next">
      <ul className="mt-6 grid gap-2.5">
        {report.hints.map((hint) => (
          <li key={hint} className={cn(body, "grid grid-cols-[14px_minmax(0,1fr)] break-words text-[14px] leading-[1.7]")}>
            <span aria-hidden className="mt-[9px] h-1.5 w-1.5 rounded-[1px] bg-rest" />
            {hint}
          </li>
        ))}
      </ul>
      {report.steps.length > 0 ? (
        <>
          <p className={cn(body, "mt-9 text-[14px]")}>
            If you have{" "}
            <a className={cn(link, "underline")} href="https://gofunc.xyz">
              gofunc
            </a>
            , these run on the machine that wrote the report. A coding agent can make the same call through its MCP
            server.
          </p>
          <div className="mt-5 grid gap-7">
            {report.steps.map((step) => (
              <Step key={step.title} step={step} />
            ))}
          </div>
        </>
      ) : null}
    </Section>
  );
}

/** The call opens under both controls, so the one that was clicked stays under the pointer. */
function Step({ step }: { step: GofuncStep }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div className="min-w-0">
      <Command title={step.title} text={step.cli} />
      {step.note ? <p className="mt-2.5 text-[13px] leading-[1.6] text-faint">{step.note}</p> : null}
      <div className="mt-2.5 flex flex-wrap items-start gap-x-5 gap-y-2 text-[13px]">
        <a className={link} href={step.openUrl}>
          Open the viewer
        </a>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={open ? id : undefined}
          onClick={() => setOpen(!open)}
          className={link}
        >
          {open ? "Hide MCP call" : "Show MCP call"}
        </button>
      </div>
      {open ? (
        <div
          id={id}
          className="mt-3 translate-y-0 transition-[transform,opacity] duration-200 ease-out [@starting-style]:opacity-0 motion-safe:[@starting-style]:-translate-y-1"
        >
          <Command title={`${step.mcp.tool} arguments`} text={JSON.stringify(step.mcp.arguments, null, 2)} />
        </div>
      ) : null}
    </div>
  );
}
