"use client";

import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { formatNumber, shortSha } from "../lib/format";
import { focusRing, link } from "../lib/styles";
import { cn } from "../lib/utils";
import { VerdictLabel } from "./ui";

export type TrendPoint = {
  runId: number;
  headSha: string;
  verdict: string;
  base: number | null;
  head: number | null;
};

const HEIGHT = 200;
const PAD = { top: 12, right: 10, bottom: 26, left: 48 };
// One character of the 11px axis labels.
const LABEL_CHAR = 6.6;

/** Head value of one benchmark for each run. Arrow keys and the pointer pick a run. */
export function TrendChart({
  points,
  unit,
  hrefFor,
  startAt,
}: {
  points: TrendPoint[];
  unit: string;
  hrefFor?: (runId: number) => string;
  /** The run to show first. Without it, the chart starts on the last one. */
  startAt?: number;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [picked, setPicked] = useState<number | null>(null);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const last = points.length - 1;
  const start = points.findIndex((p) => p.runId === startAt);
  const index = Math.min(picked ?? (start < 0 ? last : start), last);
  const at = points[index];
  const top = niceMax(Math.max(...points.flatMap((p) => [p.base ?? 0, p.head ?? 0])));
  const left = Math.max(PAD.left, formatNumber(top).length * LABEL_CHAR + 12);
  const x = (i: number) => (last === 0 ? (left + width - PAD.right) / 2 : left + (i / last) * (width - left - PAD.right));
  const y = (v: number) => PAD.top + (1 - v / top) * (HEIGHT - PAD.top - PAD.bottom);

  function onPointer(event: PointerEvent) {
    const at = event.clientX - event.currentTarget.getBoundingClientRect().left;
    const share = (at - left) / Math.max(1, width - left - PAD.right);
    setPicked(Math.max(0, Math.min(last, Math.round(share * last))));
  }

  function onKey(event: KeyboardEvent) {
    const next = { ArrowLeft: index - 1, ArrowDown: index - 1, ArrowRight: index + 1, ArrowUp: index + 1, Home: 0, End: last }[
      event.key
    ];
    if (next !== undefined) {
      event.preventDefault();
      setPicked(Math.max(0, Math.min(last, next)));
    } else if (event.key === "Enter" && hrefFor) {
      window.location.assign(hrefFor(at.runId));
    }
  }

  return (
    <div>
      {/* Always two lines on a phone and one above that, so the page does not move with the picked run. */}
      <div className="grid h-10 grid-cols-[1fr_auto] items-center gap-x-5 whitespace-nowrap text-[12px] leading-5 sm:flex sm:text-[13px]">
        <span className="font-mono text-ink">
          {hrefFor ? (
            <a className={cn(link, "underline")} href={hrefFor(at.runId)}>
              Run {at.runId}
            </a>
          ) : (
            `Run ${at.runId}`
          )}{" "}
          <span className="text-faint">{shortSha(at.headSha)}</span>
        </span>
        <span className="col-span-2 row-start-2 font-mono tabular-nums text-ink">
          {formatNumber(at.head)} <span className="max-[359px]:hidden">{unit}</span> <span className="text-faint">base {formatNumber(at.base)}</span>
        </span>
        <VerdictLabel verdict={at.verdict} />
      </div>
      <div
        ref={box}
        role="slider"
        tabIndex={0}
        aria-label={`${unit} on head for each run`}
        aria-valuemin={1}
        aria-valuemax={points.length}
        aria-valuenow={index + 1}
        aria-valuetext={`Run ${at.runId}, ${formatNumber(at.head)} ${unit}, base ${formatNumber(at.base)}, ${at.verdict}`}
        onPointerMove={onPointer}
        onPointerDown={onPointer}
        onKeyDown={onKey}
        className={cn("mt-2 touch-pan-y rounded-md", focusRing)}
      >
        <svg
          aria-hidden
          width="100%"
          height={HEIGHT}
          className={cn("block overflow-visible font-mono text-[11px]", width === 0 && "invisible")}
        >
          {[0, top / 2, top].map((tick) => (
            <g key={tick}>
              <line x1={left} x2={width - PAD.right} y1={y(tick)} y2={y(tick)} className="stroke-line" />
              <text x={left - 10} y={y(tick)} dy="0.32em" textAnchor="end" className="fill-faint">
                {formatNumber(tick)}
              </text>
            </g>
          ))}
          <line x1={x(index)} x2={x(index)} y1={PAD.top} y2={HEIGHT - PAD.bottom} className="stroke-rest" />
          <path d={linePath(points, x, y)} fill="none" className="stroke-ink" strokeWidth={1.5} strokeLinejoin="round" />
          {points.map((p, i) =>
            p.head == null ? null : (
              <circle
                key={p.runId}
                cx={x(i)}
                cy={y(p.head)}
                r={(p.verdict === "regressed" ? 4 : 3) + (i === index ? 1.5 : 0)}
                strokeWidth={1.5}
                className={p.verdict === "regressed" ? "fill-accent stroke-accent" : "fill-paper stroke-ink"}
              />
            ),
          )}
          <text x={x(0)} y={HEIGHT - 6} textAnchor={last === 0 ? "middle" : "start"} className="fill-faint">
            Run {points[0].runId}
          </text>
          {last > 0 ? (
            <text x={x(last)} y={HEIGHT - 6} textAnchor="end" className="fill-faint">
              Run {points[last].runId}
            </text>
          ) : null}
        </svg>
      </div>
    </div>
  );
}

/** Starts a new segment after a run where the benchmark did not exist on head. */
function linePath(points: TrendPoint[], x: (i: number) => number, y: (v: number) => number): string {
  let path = "";
  let open = false;
  points.forEach((p, i) => {
    if (p.head == null) {
      open = false;
      return;
    }
    path += `${open ? "L" : "M"}${x(i).toFixed(1)} ${y(p.head).toFixed(1)}`;
    open = true;
  });
  return path;
}

/** The next round number above the data, so the two gridlines have short labels. */
function niceMax(value: number): number {
  if (value <= 0) return 2;
  const step = 10 ** Math.floor(Math.log10(value));
  const found = [1, 2, 4, 6, 8, 10].find((m) => m * step >= value) ?? 10;
  return Math.max(2, found * step);
}
