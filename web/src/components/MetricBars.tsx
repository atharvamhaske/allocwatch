import { formatChange, formatNumber } from "../lib/format";
import type { Metric } from "../lib/report";
import { cn } from "../lib/utils";

export function MetricBars({ label, metric }: { label: string; metric: Metric }) {
  const max = Math.max(metric.base ?? 0, metric.head ?? 0);
  return (
    <div>
      <div className="flex items-baseline justify-between gap-3">
        <p className="text-[13px] text-muted">{label}</p>
        <p className={cn("text-[13px] font-medium tabular-nums", metric.failed ? "text-accent" : "text-faint")}>
          {formatChange(metric) || "no change"}
        </p>
      </div>
      <div className="mt-2.5 grid gap-1.5">
        <Bar label="base" value={metric.base} max={max} />
        <Bar label="head" value={metric.head} max={max} tone={metric.failed ? "failed" : "head"} />
      </div>
    </div>
  );
}

function Bar({
  label,
  value,
  max,
  tone = "base",
}: {
  label: string;
  value: number | null;
  max: number;
  tone?: "base" | "head" | "failed";
}) {
  // One percent is about two pixels, so a small value still shows next to a large one.
  const share = value == null || value === 0 || max === 0 ? 0 : Math.max(1, (value / max) * 100);
  return (
    <div className="grid grid-cols-[34px_minmax(0,1fr)_56px] items-center gap-2">
      <span className="text-[12px] text-faint">{label}</span>
      {/* The width is an SVG attribute because the content policy blocks a style attribute in the page. */}
      <svg aria-hidden className="h-2.5 w-full">
        <svg width={`${share}%`} height="100%">
          <rect
            x={-3}
            rx={3}
            height="100%"
            className={cn("w-[calc(100%+3px)]", {
              "fill-rest": tone === "base",
              "fill-ink": tone === "head",
              "fill-accent": tone === "failed",
            })}
          />
        </svg>
      </svg>
      <span className="text-right font-mono text-[12px] tabular-nums text-ink">{formatNumber(value)}</span>
    </div>
  );
}
