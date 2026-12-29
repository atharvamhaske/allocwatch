"use client";

import { useEffect, useRef, useState } from "react";
import { card } from "../lib/styles";
import { cn } from "../lib/utils";
import { Button } from "./button";

function CopyButton({ text, label, onFail }: { text: string; label: string; onFail?: () => void }) {
  const [copied, setCopied] = useState(false);
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      onFail?.();
      return;
    }
    setCopied(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(false), 1600);
  }

  return (
    <Button variant="quiet" size="xs" onClick={() => void copy()} aria-label={copied ? "Copied" : `Copy ${label}`}>
      <span aria-live="polite" className="min-w-[44px]">
        {copied ? "Copied" : "Copy"}
      </span>
    </Button>
  );
}

/** A shell command with a copy button. It wraps between flags, so nothing hides past the edge. */
export function Command({ title, text, className }: { title: string; text: string; className?: string }) {
  const code = useRef<HTMLElement>(null);

  // The clipboard is blocked on plain http, so select the text for a manual copy.
  function select() {
    if (code.current) window.getSelection()?.selectAllChildren(code.current);
  }

  return (
    <figure className={cn(card, "min-w-0 overflow-hidden", className)}>
      <figcaption className="flex items-center justify-between gap-3 border-b border-line py-1 pl-4 pr-1.5 text-[12px] text-faint">
        <span className="min-w-0 truncate">{title}</span>
        <CopyButton text={text} label={title} onFail={select} />
      </figcaption>
      <pre className="whitespace-pre-wrap px-4 py-3.5 font-mono text-[12.5px] leading-[1.75] text-ink [overflow-wrap:anywhere]">
        <code ref={code}>
          {text.split(/(\s+)/).map((word, i) =>
            i % 2 === 1 ? (
              word
            ) : (
              <span key={i} className="inline-block max-w-full">
                {word}
              </span>
            ),
          )}
        </code>
      </pre>
    </figure>
  );
}
