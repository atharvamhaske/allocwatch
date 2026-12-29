import { useEffect, useRef, useState, type ReactNode } from "react";
import { body, card, h2, kicker, link, section } from "../lib/styles";
import { cn } from "../lib/utils";
import { Button, ButtonLink } from "./button";

export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn("font-display font-medium text-ink", className)}>
      Alloc<span className="text-accent">W</span>atch
    </span>
  );
}

export function Shell({ current, children }: { current: string; children: ReactNode }) {
  return (
    <div className="min-h-screen px-3 sm:px-8">
      <a
        href="#main"
        onClick={(event) => {
          // The hash is the router, so this moves focus without changing it.
          event.preventDefault();
          document.getElementById("main")?.focus();
        }}
        className="sr-only focus:not-sr-only focus:absolute focus:left-3 focus:top-3 focus:z-10 focus:rounded-lg focus:border focus:border-line focus:bg-paper focus:px-3 focus:py-2 focus:text-[13px] focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent"
      >
        Skip to content
      </a>
      <div className="mx-auto flex min-h-screen max-w-[800px] flex-col border-x border-line">
        <header className="flex h-16 shrink-0 items-center justify-between border-b border-line px-5 sm:h-[72px] sm:px-11">
          <a href="#/" aria-label="AllocWatch home" className={cn(link, "hover:no-underline")}>
            <Wordmark className="text-[15px] tracking-[-0.4px]" />
          </a>
          <nav aria-label="Main" className="flex items-center gap-4 text-[13px] sm:gap-5">
            <a href="#how" className={cn(link, "hidden sm:inline")}>
              How it works
            </a>
            <a
              href="#/history"
              aria-current={current === "history" ? "page" : undefined}
              className={cn(link, "py-2", current === "history" && "text-accent-dark")}
            >
              History
            </a>
            <ButtonLink href="#/report" size="sm" aria-current={current === "report" ? "page" : undefined}>
              Open a report
            </ButtonLink>
          </nav>
        </header>
        <main id="main" tabIndex={-1} className="flex-1 outline-none">
          {children}
        </main>
      </div>
    </div>
  );
}

export function Section({
  id,
  label,
  title,
  accent,
  intro,
  action,
  children,
}: {
  id?: string;
  label?: string;
  title: string;
  accent?: string;
  intro?: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <section id={id} className={section}>
      <div className="flex flex-col gap-5 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          {label ? <p className={cn(kicker, "mb-3")}>{label}</p> : null}
          <h2 className={h2}>
            {title}
            {accent ? <span className="block text-accent">{accent}</span> : null}
          </h2>
        </div>
        {action}
      </div>
      {intro ? <p className={cn(body, "mt-4 max-w-[600px]")}>{intro}</p> : null}
      {children}
    </section>
  );
}

export function CopyButton({ text, label, onFail }: { text: string; label: string; onFail?: () => void }) {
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

/** A centered message for a page that has no rows to show. */
export function Notice({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className={cn(card, "mt-8 px-5 py-8 sm:px-8")}>
      <p className="text-[16px] font-medium text-ink">{title}</p>
      <div className={cn(body, "mt-2 max-w-[520px] text-[14px]")}>{children}</div>
      {action ? <div className="mt-5">{action}</div> : null}
    </div>
  );
}

/** Appears only when loading takes longer than a moment, so fast answers do not flash. */
export function Loading({ what }: { what: string }) {
  return (
    <p role="status" className="mt-8 animate-fade text-[14px] text-faint [animation-delay:250ms]">
      Loading {what}
    </p>
  );
}

const verdictText: Record<string, string> = { ok: "no change" };

export function VerdictLabel({ verdict, className }: { verdict: string; className?: string }) {
  const bad = verdict === "regressed" || verdict === "leaked" || verdict === "fail";
  return (
    <span
      className={cn("inline-flex items-center gap-1.5 whitespace-nowrap", bad ? "text-accent-dark" : "text-faint", className)}
    >
      <span aria-hidden className={cn("h-1.5 w-1.5 rounded-[1px]", bad ? "bg-accent" : "bg-rest")} />
      {verdictText[verdict] ?? verdict}
    </span>
  );
}
