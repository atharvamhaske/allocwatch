import { formatChange, formatNumber } from "../lib/format";
import type { Metric } from "../lib/report";
import { cn } from "../lib/utils";

export function MetricBars({
  label,
  metric,
  grow = false,
}: {
  label: string;
  metric: Metric;
  /** Plays the rise once, from base to head. For the landing page, not for a report someone reads. */
  grow?: boolean;
}) {
  const max = Math.max(metric.base ?? 0, metric.head ?? 0);
  return (
    <div>
      <div className="flex items-baseline justify-between gap-3">
        <p className="text-[13px] text-muted">{label}</p>
        <p className={cn("text-[13px] font-medium tabular-nums", metric.failed ? "text-accent" : "text-faint")}>
          {formatChange(metric) || "no change"}
        </p>
      </div>
      {/* Both rows share the columns, so a long number makes room for itself and the bars keep one scale. */}
      <div className="mt-2.5 grid grid-cols-[34px_minmax(0,1fr)_minmax(56px,auto)] gap-x-2 gap-y-1.5">
        <Bar label="base" value={metric.base} max={max} />
        <Bar label="head" value={metric.head} max={max} tone={metric.failed ? "failed" : "head"} from={grow ? metric.base : null} />
      </div>
    </div>
  );
}

function Bar({
  label,
  value,
  max,
  tone = "base",
  from = null,
}: {
  label: string;
  value: number | null;
  max: number;
  tone?: "base" | "head" | "failed";
  from?: number | null;
}) {
  // One percent is about two pixels, so a small value still shows next to a large one.
  const share = value == null || value === 0 || max === 0 ? 0 : Math.max(1, (value / max) * 100);
  const still = from == null || value == null || from >= value ? 0 : (from / max) * 100;
  const fill = { "fill-rest": tone === "base", "fill-ink": tone === "head", "fill-accent": tone === "failed" };
  return (
    <div className="col-span-3 grid grid-cols-subgrid items-center">
      <span className="text-[12px] text-faint">{label}</span>
      {/* The width is an SVG attribute because the content policy blocks a style attribute in the page. */}
      <svg aria-hidden className="h-2.5 w-full">
        {still > 0 ? <rect width={`${still}%`} height="100%" className={cn(fill)} /> : null}
        {/* It starts one percent early, so no seam shows where the two parts meet. */}
        <svg x={`${Math.max(0, still - 1)}%`} width={`${still > 0 ? share - still + 1 : share}%`} height="100%">
          <rect
            x={-3}
            rx={3}
            height="100%"
            className={cn("w-[calc(100%+3px)]", fill, still > 0 && "animate-extend [animation-delay:350ms] [transform-box:fill-box] motion-reduce:animate-none")}
          />
        </svg>
      </svg>
      <span className="text-right font-mono text-[12px] tabular-nums text-ink">{formatNumber(value)}</span>
    </div>
  );
}
