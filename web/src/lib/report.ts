export const MAX_REPORT_BYTES = 2 * 1024 * 1024;

export type Metric = {
  base: number | null;
  head: number | null;
  delta: number | null;
  pct: number | null;
  failed: boolean;
};

export type BenchRow = {
  package: string;
  name: string;
  dir: string;
  file: string;
  line: number;
  status: string;
  verdict: string;
  allocs: Metric;
  bytes: Metric;
  ns: Metric;
};

export type LeakRow = {
  package: string;
  dir: string;
  file: string;
  line: number;
  baseDelta: number | null;
  headDelta: number | null;
  baseStatus: string;
  headStatus: string;
  verdict: string;
  reason: string;
};

export type GofuncStep = {
  title: string;
  cli: string;
  mcp: { tool?: string; arguments?: Record<string, unknown> };
  file?: string;
  openUrl: string;
  summary?: string;
  note?: string;
};

export type Report = {
  schema: number;
  tool: string;
  verdict: string;
  generatedAt: string;
  meta: {
    baseSha: string;
    headSha: string;
    goVersion: string;
    count: number;
    benchtime: string;
    repoUrl: string;
    workspace: string;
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
  skipped: { package: string; reason: string }[];
  hints: string[];
  gofunc: {
    available: boolean;
    labUrl: string;
    steps: GofuncStep[];
  };
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function asNumber(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

function metric(value: unknown): Metric {
  const row = isRecord(value) ? value : {};
  return {
    base: asNumber(row.base),
    head: asNumber(row.head),
    delta: asNumber(row.delta),
    pct: asNumber(row.pct),
    failed: row.failed === true,
  };
}

export function parseReport(text: string): Report {
  if (text.length > MAX_REPORT_BYTES) {
    throw new Error("This report is larger than 2 MiB.");
  }
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch {
    throw new Error("This file is not valid JSON.");
  }
  if (!isRecord(raw) || raw.schema !== 1 || raw.tool !== "allocwatch") {
    throw new Error("This file is not an AllocWatch schema 1 report.");
  }
  if (!Array.isArray(raw.benchmarks) || !Array.isArray(raw.leaks)) {
    throw new Error("The report is missing benchmark or goroutine rows.");
  }
  const meta = isRecord(raw.meta) ? raw.meta : {};
  const thresholds = isRecord(raw.thresholds) ? raw.thresholds : {};
  const gofunc = isRecord(raw.gofunc) ? raw.gofunc : {};
  const steps = Array.isArray(gofunc.steps) ? gofunc.steps : [];

  return {
    schema: 1,
    tool: "allocwatch",
    verdict: asString(raw.verdict) || "report",
    generatedAt: asString(raw.generatedAt),
    meta: {
      baseSha: asString(meta.baseSha),
      headSha: asString(meta.headSha),
      goVersion: asString(meta.goVersion),
      count: asNumber(meta.count) ?? 0,
      benchtime: asString(meta.benchtime),
      repoUrl: asString(meta.repoUrl),
      workspace: asString(meta.workspace),
    },
    thresholds: {
      allocsPct: asNumber(thresholds.allocsPct) ?? 0,
      allocsMin: asNumber(thresholds.allocsMin) ?? 0,
      bytesPct: asNumber(thresholds.bytesPct) ?? 0,
      bytesMin: asNumber(thresholds.bytesMin) ?? 0,
      goroutineSlack: asNumber(thresholds.goroutineSlack) ?? 0,
    },
    benchmarks: raw.benchmarks.filter(isRecord).map((row) => ({
      package: asString(row.package),
      name: asString(row.name),
      dir: asString(row.dir),
      file: asString(row.file),
      line: asNumber(row.line) ?? 0,
      status: asString(row.status),
      verdict: asString(row.verdict),
      allocs: metric(row.allocs),
      bytes: metric(row.bytes),
      ns: metric(row.ns),
    })),
    leaks: raw.leaks.filter(isRecord).map((row) => ({
      package: asString(row.package),
      dir: asString(row.dir),
      file: asString(row.file),
      line: asNumber(row.line) ?? 0,
      baseDelta: asNumber(row.baseDelta),
      headDelta: asNumber(row.headDelta),
      baseStatus: asString(row.baseStatus),
      headStatus: asString(row.headStatus),
      verdict: asString(row.verdict),
      reason: asString(row.reason),
    })),
    skipped: Array.isArray(raw.skipped)
      ? raw.skipped.filter(isRecord).map((row) => ({
          package: asString(row.package),
          reason: asString(row.reason),
        }))
      : [],
    hints: Array.isArray(raw.hints)
      ? raw.hints.filter((hint): hint is string => typeof hint === "string")
      : [],
    gofunc: {
      available: gofunc.available === true,
      labUrl: safeLabUrl(asString(gofunc.labUrl)),
      steps: steps.filter(isRecord).map((step) => ({
        title: asString(step.title),
        cli: asString(step.cli),
        mcp: isRecord(step.mcp)
          ? {
              tool: asString(step.mcp.tool),
              arguments: isRecord(step.mcp.arguments)
                ? step.mcp.arguments
                : {},
            }
          : {},
        file: asString(step.file) || undefined,
        openUrl: safeLabUrl(asString(step.openUrl)),
        summary: asString(step.summary) || undefined,
        note: asString(step.note) || undefined,
      })),
    },
  };
}

export function safeLabUrl(url: string): string {
  if (url.startsWith("https://gofunc.xyz/")) return url;
  return "https://gofunc.xyz/lab";
}

export function sourceHref(report: Report, file: string, line: number): string | null {
  const base = report.meta.repoUrl;
  if (!base.startsWith("https://") || !file || file.includes("..")) return null;
  const sha = report.meta.headSha;
  if (!/^[0-9a-fA-F]{7,64}$/.test(sha)) return null;
  const path = file.replace(/^\/+/, "");
  const anchor = line > 0 ? `#L${line}` : "";
  return `${base.replace(/\/+$/, "")}/blob/${sha}/${path}${anchor}`;
}

export function formatMetric(value: number | null): string {
  if (value == null) return "-";
  return Number.isInteger(value) ? String(value) : value.toFixed(1);
}

export function formatPct(value: number | null, base: number | null, head: number | null): string {
  if (base === 0 && head != null && head > 0) return "new";
  if (value == null) return "-";
  const sign = value > 0 ? "+" : "";
  return `${sign}${value.toFixed(0)}%`;
}
