import type { Metric } from "./report";

const whole = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const tenth = new Intl.NumberFormat("en-US", { maximumFractionDigits: 1 });

export function formatNumber(value: number | null): string {
  if (value == null) return "none";
  return Math.abs(value) < 1000 ? tenth.format(value) : whole.format(value);
}

/** The change from base to head, such as "+67%". Empty when there is nothing to compare. */
export function formatChange({ base, head, pct }: Pick<Metric, "base" | "head" | "pct">): string {
  if (base == null || head == null || base === head) return "";
  if (base === 0) return "from zero";
  const value = pct ?? ((head - base) / base) * 100;
  if (Math.abs(value) < 1) return value > 0 ? "up <1%" : "down <1%";
  return `${value > 0 ? "+" : "-"}${whole.format(Math.abs(value))}%`;
}

export function plural(n: number, word: string): string {
  return `${whole.format(n)} ${word}${n === 1 ? "" : "s"}`;
}

export function shortSha(sha: string): string {
  return sha.slice(0, 7) || "none";
}

const dateTime = new Intl.DateTimeFormat("en-GB", { dateStyle: "medium", timeStyle: "short" });

export function formatTime(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? "unknown" : dateTime.format(date);
}
