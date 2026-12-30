import { plural } from "./format";

export const MAX_REPORT_BYTES = 2 * 1024 * 1024;

export type Verdict = "pass" | "fail" | "skipped";

export type Metric = {
  base: number | null;
  head: number | null;
  pct: number | null;
  failed: boolean;
};

export type Site = { function: string; allocs: number };

export type BenchRow = {
  package: string;
  name: string;
  file: string;
  line: number;
  verdict: string;
  allocs: Metric;
  bytes: Metric;
  ns: Metric;
  sites: Site[];
  reproduce: string;
};

export type LeakRow = {
  package: string;
  file: string;
  line: number;
  baseDelta: number | null;
  headDelta: number | null;
  verdict: string;
  reason: string;
};

export type Finding = {
  file: string;
  line: number;
  analyzer: string;
  rule: string;
  message: string;
  url: string;
  status: "new" | "existing";
};

export type GofuncStep = {
  title: string;
  cli: string;
  mcp: { tool: string; arguments: Record<string, unknown> };
  openUrl: string;
  note: string;
};

export type Report = {
  verdict: Verdict;
  generatedAt: string;
  meta: {
    baseSha: string;
    headSha: string;
    goVersion: string;
    count: number;
    benchtime: string;
    repoUrl: string;
  };
  thresholds: {
    allocsPct: number;
    allocsMin: number;
    bytesPct: number;
    bytesMin: number;
    goroutineSlack: number;
  };
  benchmarks: BenchRow[];
  leaks: LeakRow[];
  /** Always empty in a schema 1 report. */
  findings: Finding[];
  skipped: { package: string; reason: string }[];
  hints: string[];
  steps: GofuncStep[];
};

type Fields = Record<string, unknown>;

function isFields(value: unknown): value is Fields {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function fields(value: unknown): Fields {
  return isFields(value) ? value : {};
}

function list(value: unknown): Fields[] {
  return Array.isArray(value) ? value.filter(isFields) : [];
}

function str(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function num(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

function metric(value: unknown): Metric {
  const m = fields(value);
  return { base: num(m.base), head: num(m.head), pct: num(m.pct), failed: m.failed === true };
}

export function parseReport(text: string): Report {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch {
    throw new Error("This file is not valid JSON. Choose the report.json that the check wrote.");
  }
  return toReport(raw);
}

export function toReport(raw: unknown): Report {
  if (!isFields(raw) || raw.tool !== "allocwatch") {
    throw new Error("This JSON is not an AllocWatch report. Choose the report.json that the check wrote.");
  }
  if (raw.schema !== 1 && raw.schema !== 2) {
    throw new Error("This report uses a newer schema than this page can read. Update the web app and try again.");
  }
  const verdict = raw.verdict;
  if (
    (verdict !== "pass" && verdict !== "fail" && verdict !== "skipped") ||
    !Array.isArray(raw.benchmarks) ||
    !Array.isArray(raw.leaks) ||
    (raw.schema === 2 && !Array.isArray(raw.findings))
  ) {
    throw new Error("This report is missing its verdict or its rows. It may have been cut short.");
  }
  const meta = fields(raw.meta);
  const thresholds = fields(raw.thresholds);
  return {
    verdict,
    generatedAt: str(raw.generatedAt),
    meta: {
      baseSha: str(meta.baseSha),
      headSha: str(meta.headSha),
      goVersion: str(meta.goVersion),
      count: num(meta.count) ?? 0,
      benchtime: str(meta.benchtime),
      repoUrl: str(meta.repoUrl),
    },
    thresholds: {
      allocsPct: num(thresholds.allocsPct) ?? 0,
      allocsMin: num(thresholds.allocsMin) ?? 0,
      bytesPct: num(thresholds.bytesPct) ?? 0,
      bytesMin: num(thresholds.bytesMin) ?? 0,
      goroutineSlack: num(thresholds.goroutineSlack) ?? 0,
    },
    benchmarks: list(raw.benchmarks).map((row) => ({
      package: str(row.package),
      name: str(row.name),
      file: str(row.file),
      line: num(row.line) ?? 0,
      verdict: str(row.verdict),
      allocs: metric(row.allocs),
      bytes: metric(row.bytes),
      ns: metric(row.ns),
      sites: list(row.sites).map((s) => ({ function: str(s.function), allocs: num(s.allocs) ?? 0 })),
      reproduce: str(row.reproduce),
    })),
    leaks: list(raw.leaks).map((row) => ({
      package: str(row.package),
      file: str(row.file),
      line: num(row.line) ?? 0,
      baseDelta: num(row.baseDelta),
      headDelta: num(row.headDelta),
      verdict: str(row.verdict),
      reason: str(row.reason),
    })),
    findings: list(raw.schema === 2 ? raw.findings : []).map((row) => ({
      file: str(row.file),
      line: num(row.line) ?? 0,
      analyzer: str(row.analyzer),
      rule: str(row.rule),
      message: str(row.message),
      url: str(row.url).startsWith("https://") ? str(row.url) : "",
      status: row.status === "new" ? "new" : "existing",
    })),
    skipped: list(raw.skipped).map((row) => ({ package: str(row.package), reason: str(row.reason) })),
    hints: Array.isArray(raw.hints) ? raw.hints.filter((h): h is string => typeof h === "string") : [],
    steps: list(fields(raw.gofunc).steps).map((step) => ({
      title: str(step.title),
      cli: str(step.cli),
      mcp: { tool: str(fields(step.mcp).tool), arguments: fields(fields(step.mcp).arguments) },
      openUrl: safeLabUrl(str(step.openUrl)),
      note: str(step.note),
    })),
  };
}

function safeLabUrl(url: string): string {
  return url.startsWith("https://gofunc.xyz/") ? url : "https://gofunc.xyz/lab";
}

/** Links a file to the head commit. Null when the report has no safe repository URL. */
export function sourceHref(report: Report, file: string, line: number): string | null {
  const { repoUrl, headSha } = report.meta;
  if (!repoUrl.startsWith("https://") || !file || file.split("/").includes("..")) return null;
  if (!/^[0-9a-f]{40,64}$/.test(headSha)) return null;
  const path = file.split("/").map(encodeURIComponent).join("/");
  return `${repoUrl.replace(/\/+$/, "")}/blob/${headSha}/${path}${line > 0 ? `#L${line}` : ""}`;
}

const findingHosts = ["go.dev", "pkg.go.dev", "staticcheck.dev"];

/**
 * The link for a finding, or null when the page should show the URL as text. A report can come from anyone, so
 * only the sites of the analyzers and the report's own GitHub repository are linked.
 */
export function findingHref(report: Report, url: string): string | null {
  if (!url.startsWith("https://") || !URL.canParse(url)) return null;
  const { host, username, href } = new URL(url);
  if (username) return null;
  if (findingHosts.includes(host)) return href;
  const repo = `${report.meta.repoUrl.replace(/\/+$/, "")}/`;
  return /^https:\/\/github\.com\/[^/]+\/[^/]+\/$/.test(repo) && href.startsWith(repo) ? href : null;
}

/** One sentence for each thing that went wrong, or one that says nothing did. */
export function headline(report: Report): string[] {
  if (report.verdict === "skipped") return ["Nothing to compare."];
  if (report.verdict === "pass") {
    const compared = report.benchmarks.some((row) => row.verdict === "ok");
    return [compared ? "No allocation regression." : "Passed, with no benchmark to compare."];
  }
  const regressed = report.benchmarks.filter((row) => row.verdict === "regressed").length;
  const leaked = report.leaks.filter((row) => row.verdict === "leaked").length;
  const found = report.findings.filter((row) => row.status === "new").length;
  const parts: string[] = [];
  if (regressed > 0) parts.push(`${plural(regressed, "benchmark")} regressed.`);
  if (leaked > 0) parts.push(`${plural(leaked, "package")} ${leaked === 1 ? "leaks" : "leak"}.`);
  if (found > 0) parts.push(`${plural(found, "new static analysis finding")}.`);
  return parts;
}
