"use client";

import { useSyncExternalStore } from "react";
import { formatTime } from "../lib/format";

const never = () => () => {};

/** The build does not know the reader's time zone, so a prerendered page starts with the date. */
export function LocalTime({ iso }: { iso: string }) {
  const text = useSyncExternalStore(
    never,
    () => formatTime(iso),
    () => iso.slice(0, 10),
  );
  return <time dateTime={iso}>{text}</time>;
}
