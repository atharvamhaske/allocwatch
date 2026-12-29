import { formatChange, formatNumber } from "../lib/format";
import type { Metric } from "../lib/report";
import { cn } from "../lib/utils";

export function MetricBars({ label, metric }: { label: string; metric: Metric }) {
  const max = Math.max(metric.base ?? 0, metric.head ?? 0);
  return (
    <div>
      <div className="flex items-baseline justify-between gap-3">
        <p className="text-[13px] text-muted">{label}</p>
        <p className={cn("text-[13px] font-medium tabular-nums", metric.failed ? "text-accent-dark" : "text-faint")}>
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
  const share = value == null || max === 0 ? 0 : (value / max) * 100;
  return (
    <div className="grid grid-cols-[34px_minmax(0,1fr)_56px] items-center gap-2">
      <span className="text-[12px] text-faint">{label}</span>
      <span aria-hidden className="h-2.5">
        <span
          className={cn("block h-full rounded-r-[3px]", {
            "bg-rest": tone === "base",
            "bg-ink": tone === "head",
            "bg-accent": tone === "failed",
            "min-w-[2px]": share > 0,
          })}
          style={{ width: `${share}%` }}
        />
      </span>
      <span className="text-right font-mono text-[12px] tabular-nums text-ink">{formatNumber(value)}</span>
    </div>
  );
}
