"use client";

import { useEffect, useRef, type ReactNode } from "react";

/** Marks its content the first time it scrolls into sight. The view-* classes in globals.css play once from that. */
export function InView({ className, children }: { className?: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        const { top, bottom } = entry.boundingClientRect;
        if (entry.isIntersecting || (!el.dataset.view && top < window.innerHeight && bottom > 0)) {
          // Content that was in sight from the start stays as it is.
          if (el.dataset.view) el.dataset.view = "shown";
          observer.disconnect();
        } else {
          el.dataset.view = "waiting";
        }
      },
      { rootMargin: "0px 0px -20% 0px" },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  return (
    <div ref={box} className={className}>
      {children}
    </div>
  );
}
