import { formatChange, formatNumber } from "../lib/format";
import type { Metric } from "../lib/report";
import { cn } from "../lib/utils";

// The gaps get shorter, so the extra blocks read as one move.
const delays = [
  "[animation-delay:350ms]",
  "[animation-delay:430ms]",
  "[animation-delay:500ms]",
  "[animation-delay:560ms]",
  "[animation-delay:610ms]",
  "[animation-delay:650ms]",
];

/** One block for each allocation. Only for counts that fit on one line. */
export function AllocBlocks({ metric }: { metric: Metric }) {
  const base = metric.base ?? 0;
  const head = metric.head ?? 0;
  return (
    <div>
      <div className="flex items-baseline justify-between gap-3">
        <p className="text-[13px] text-muted">allocs/op</p>
        <p className="text-[13px] font-medium tabular-nums text-accent">{formatChange(metric)}</p>
      </div>
      <div className="mt-2.5 grid gap-1.5">
        <Row label="base" value={base} kept={base} slots={head} />
        <Row label="head" value={head} kept={base} slots={head} />
      </div>
    </div>
  );
}

function Row({ label, value, kept, slots }: { label: string; value: number; kept: number; slots: number }) {
  return (
    <div className="grid grid-cols-[34px_minmax(0,1fr)_56px] items-center gap-2">
      <span className="text-[12px] text-faint">{label}</span>
      <span aria-hidden className="flex gap-[3px]">
        {Array.from({ length: slots }, (_, i) => (
          <span
            key={i}
            className={cn(
              "aspect-square min-w-0 flex-1 rounded-[2px]",
              i < value && (i < kept ? "bg-rest" : "animate-pop bg-accent motion-reduce:animate-none"),
              i >= kept && delays[Math.min(i - kept, delays.length - 1)],
            )}
          />
        ))}
      </span>
      <span className="text-right font-mono text-[12px] tabular-nums text-ink">{formatNumber(value)}</span>
    </div>
  );
}
