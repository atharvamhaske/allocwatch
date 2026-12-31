import type { ReactNode } from "react";
import { body, card, h2, kicker, link, section } from "../lib/styles";
import { cn } from "../lib/utils";
import { ButtonLink } from "./button";

export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn("font-display font-medium text-ink", className)}>
      Alloc<span className="text-accent">W</span>atch
    </span>
  );
}

export function Shell({
  current,
  wide = false,
  children,
}: {
  current?: "report" | "history";
  /** Room for two columns, which the landing page needs. */
  wide?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="min-h-screen px-3 sm:px-8">
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:absolute focus:left-3 focus:top-3 focus:z-10 focus:rounded-lg focus:border focus:border-line focus:bg-paper focus:px-3 focus:py-2 focus:text-[13px] focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent"
      >
        Skip to content
      </a>
      <div
        className={cn("mx-auto flex min-h-screen flex-col border-x border-line", wide ? "max-w-[1080px]" : "max-w-[800px]")}
      >
        <header className="flex h-16 shrink-0 items-center justify-between border-b border-line px-5 max-[359px]:pr-3 sm:h-[72px] sm:px-11">
          <a href="./" aria-label="AllocWatch home" className={cn(link, "hover:no-underline")}>
            <Wordmark className="text-[15px] tracking-[-0.4px]" />
          </a>
          <nav aria-label="Main" className="flex items-center gap-4 whitespace-nowrap text-[13px] max-[359px]:gap-3 sm:gap-5">
            <a href="./#how" className={cn(link, "hidden sm:inline")}>
              How it works
            </a>
            <a
              href="history.html"
              aria-current={current === "history" ? "page" : undefined}
              className={cn(link, "py-2", current === "history" && "text-accent")}
            >
              History
            </a>
            <ButtonLink href="report.html" variant="secondary" size="sm" className="max-[359px]:px-2.5" aria-current={current === "report" ? "page" : undefined}>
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

export function VerdictLabel({ verdict, className }: { verdict: string; className?: string }) {
  const bad = verdict === "regressed" || verdict === "leaked" || verdict === "fail";
  return (
    <span
      className={cn("inline-flex items-center gap-1.5 whitespace-nowrap", bad ? "text-accent" : "text-faint", className)}
    >
      <span aria-hidden className={cn("h-1.5 w-1.5 rounded-[1px]", bad ? "bg-accent" : "bg-rest")} />
      {verdict}
    </span>
  );
}
