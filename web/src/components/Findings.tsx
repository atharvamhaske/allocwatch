import { plural } from "../lib/format";
import { findingHref, type Finding, type Report } from "../lib/report";
import { focusRing, link } from "../lib/styles";
import { cn } from "../lib/utils";
import { Place } from "./Place";
import { Section } from "./ui";

// Old findings start folded from this many, so they do not push the benchmarks away.
const FOLD_FROM = 6;

// The rows settle in from the summary. A browser without ::details-content opens them at once.
const reveal = [
  "[&::details-content]:opacity-0 open:[&::details-content]:opacity-100",
  "motion-safe:[&::details-content]:-translate-y-1 motion-safe:open:[&::details-content]:translate-y-0",
  "[&::details-content]:transition-[transform,opacity] [&::details-content]:duration-200 [&::details-content]:ease-out",
];

const analyzers = [
  ["vet", "go vet"],
  ["staticcheck", "staticcheck"],
  ["govulncheck", "govulncheck"],
  ["tidy", "go mod tidy"],
  ["race", "go test -race"],
];
const labels = new Map(analyzers.map(([id, label]) => [id, label]));

export function Findings({ report }: { report: Report }) {
  const added = report.findings.filter((row) => row.status === "new");
  const old = report.findings.filter((row) => row.status === "existing");
  const notes = report.verdict === "skipped" ? [] : skipNotes(report);
  if (added.length + old.length + notes.length === 0) return null;
  return (
    <Section title="Static analysis" intro={intro(added.length, old.length)}>
      {added.length > 0 ? (
        <div className="mt-8">
          <div className="flex items-baseline justify-between gap-4 pb-3">
            <h3 className="text-[16px] font-medium text-ink">New in this pull request</h3>
            <span className="shrink-0 text-[13px] text-accent">{plural(added.length, "finding")}</span>
          </div>
          <Groups report={report} findings={added} />
        </div>
      ) : null}
      {old.length > 0 ? (
        <details className={cn("group mt-10", reveal)} open={old.length < FOLD_FROM}>
          <summary
            className={cn(
              "flex cursor-pointer list-none items-baseline gap-4 rounded-sm pb-3 [&::-webkit-details-marker]:hidden",
              focusRing,
            )}
          >
            <h3 className="text-[16px] font-medium text-ink">Already on base</h3>
            <span className="ml-auto shrink-0 text-[13px] text-faint">{plural(old.length, "finding")}</span>
            <span className="w-9 shrink-0 text-right text-[13px] text-ink underline-offset-4 group-hover:underline">
              <span className="group-open:hidden">Show</span>
              <span className="hidden group-open:inline">Hide</span>
            </span>
          </summary>
          <Groups report={report} findings={old} />
        </details>
      ) : null}
      {notes.length > 0 ? (
        <div className="mt-10">
          <h3 className="pb-3 text-[16px] font-medium text-ink">Did not finish</h3>
          <ul className="border-b border-line">
            {notes.map(([name, reason]) => (
              <li
                key={`${name} ${reason}`}
                className="grid gap-1 border-t border-line py-3 text-[13px] sm:grid-cols-[140px_minmax(0,1fr)] sm:gap-4"
              >
                <span className="font-mono text-ink">{labels.get(name) ?? name}</span>
                <span className="min-w-0 break-words leading-[1.6] text-muted">{reason}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </Section>
  );
}

function intro(added: number, old: number): string {
  if (added > 0) return "Only findings that base does not have fail the check.";
  if (old > 0) return "Nothing new. Base already has these, so they do not fail the check.";
  return "No findings from the analyzers that ran.";
}

function Groups({ report, findings }: { report: Report; findings: Finding[] }) {
  return (
    <div className="border-b border-line">
      {byAnalyzer(findings).map(([analyzer, rows]) => (
        <div key={analyzer} className="border-t border-line pt-3 sm:grid sm:grid-cols-[140px_minmax(0,1fr)] sm:gap-4">
          <h4 className="break-words font-mono text-[13px] font-medium leading-[1.6] text-ink">{labels.get(analyzer) ?? analyzer}</h4>
          <ul className="min-w-0">
            {rows.map(({ finding, times }, i) => (
              <li key={i} className={cn("py-3 text-[13px] sm:pt-0", i > 0 && "border-t border-line sm:pt-3")}>
                <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 font-mono text-[12.5px] leading-[1.6]">
                  <span className="min-w-0 break-words text-ink">
                    {finding.file ? (
                      <Place report={report} file={finding.file} line={finding.line} className="text-ink" />
                    ) : (
                      <span className="text-faint">no file given</span>
                    )}
                  </span>
                  <Rule report={report} finding={finding} />
                </div>
                <p className="mt-1 whitespace-pre-line break-words leading-[1.6] text-muted">
                  {message(finding)}
                  {times > 1 ? <span className="text-faint"> Listed {times} times.</span> : null}
                </p>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

function Rule({ report, finding }: { report: Report; finding: Finding }) {
  const href = findingHref(report, finding.url);
  if (!href) {
    const text = [finding.rule, finding.url].filter(Boolean).join(" ");
    return text ? <span className="min-w-0 break-words text-faint">{text}</span> : null;
  }
  return (
    <a className={cn(link, "min-w-0 break-words text-faint underline")} href={href}>
      {finding.rule || "docs"}
    </a>
  );
}

/** govulncheck starts its message with the rule, which the row already shows. */
function message({ rule, message }: Finding): string {
  return rule && message.startsWith(`${rule}: `) ? message.slice(rule.length + 2) : message;
}

type Row = { finding: Finding; times: number };

/** One group for each analyzer, in the order the check runs them. An identical finding becomes one row. */
function byAnalyzer(findings: Finding[]): [string, Row[]][] {
  const groups = new Map<string, Map<string, Row>>(analyzers.map(([id]) => [id, new Map()]));
  for (const finding of findings) {
    const rows = groups.get(finding.analyzer) ?? new Map<string, Row>();
    groups.set(finding.analyzer, rows);
    const key = JSON.stringify(finding);
    const row = rows.get(key);
    if (row) row.times++;
    else rows.set(key, { finding, times: 1 });
  }
  return [...groups].filter(([, rows]) => rows.size > 0).map(([analyzer, rows]) => [analyzer, [...rows.values()]]);
}

/** An analyzer that could not run leaves "Skipped: name: reason" and no package. */
function skipNotes(report: Report): [string, string][] {
  return report.skipped.flatMap((row) => {
    const [, name, reason] = (!row.package && row.reason.match(/^Skipped: ([^:]+): ([\s\S]+)$/)) || [];
    return name ? [[name, reason] as [string, string]] : [];
  });
}
