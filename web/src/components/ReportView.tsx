"use client";

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Button, ButtonLink } from "./button";
import { ReportBody } from "./ReportBody";
import { MAX_REPORT_BYTES, parseReport, type Report } from "../lib/report";
import { body, link, pageTitle } from "../lib/styles";
import { cn } from "../lib/utils";

type Opened = { name: string; report: Report };

/** Each rejected file is a new object, so the same message twice in a row still shows and is read out again. */
type Rejected = { text: string; id: number };

export function ReportView({ initial = null }: { initial?: Opened | null }) {
  const [opened, setOpened] = useState(initial);
  const [error, setError] = useState<Rejected | null>(null);
  const [dragging, setDragging] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const show = useCallback((next: Opened) => {
    setError(null);
    setOpened(next);
    window.scrollTo(0, 0);
    document.getElementById("main")?.focus({ preventScroll: true });
  }, []);

  const reject = useCallback((text: string) => setError((last) => ({ text, id: (last?.id ?? 0) + 1 })), []);

  // A file that cannot be read leaves the current report on the page.
  const openFile = useCallback(
    async (file: File) => {
      if (file.size > MAX_REPORT_BYTES) {
        reject(`${file.name} is larger than 2 MiB, which is the limit for a report.`);
        return;
      }
      let text: string;
      try {
        text = await file.text();
      } catch {
        reject(`The browser could not read ${file.name}. Choose the report.json that the check wrote.`);
        return;
      }
      try {
        show({ name: file.name, report: parseReport(text) });
      } catch (err) {
        reject((err as Error).message);
      }
    },
    [show, reject],
  );

  // The whole window takes the drop. Without this, a near miss makes the
  // browser leave the page and show the raw JSON.
  useEffect(() => {
    const hasFile = (event: DragEvent) => event.dataTransfer?.types.includes("Files") ?? false;
    const over = (event: DragEvent) => {
      if (!hasFile(event)) return;
      event.preventDefault();
      setDragging(true);
    };
    const leave = (event: DragEvent) => {
      if (event.relatedTarget === null) setDragging(false);
    };
    const drop = (event: DragEvent) => {
      if (!hasFile(event)) return;
      event.preventDefault();
      setDragging(false);
      const file = event.dataTransfer?.files[0];
      if (file) void openFile(file);
    };
    window.addEventListener("dragover", over);
    window.addEventListener("dragleave", leave);
    window.addEventListener("drop", drop);
    return () => {
      window.removeEventListener("dragover", over);
      window.removeEventListener("dragleave", leave);
      window.removeEventListener("drop", drop);
    };
  }, [openFile]);

  const picker = (
    <input
      ref={input}
      type="file"
      accept="application/json,.json"
      aria-label="Report file"
      tabIndex={-1}
      className="hidden"
      onChange={(event) => {
        const file = event.target.files?.[0];
        // Cleared so the same file can be picked again after a new run.
        event.target.value = "";
        if (file) void openFile(file);
      }}
    />
  );
  const choose = () => input.current?.click();
  // The button goes away with the message, so the focus needs a place to go.
  const dismiss = () => {
    setError(null);
    document.getElementById("main")?.focus({ preventScroll: true });
  };

  if (opened) {
    return (
      <>
        {picker}
        <div
          className={cn(
            "border-b bg-canvas px-5 transition-colors sm:px-11",
            dragging ? "border-accent" : "border-line",
            // The drop and its error can happen far down a long report.
            (dragging || error) && "sticky top-0 z-10",
          )}
        >
          <div className="flex min-h-14 items-center justify-between gap-4 py-2">
            <p
              title={dragging ? undefined : opened.name}
              className={cn("min-w-0 truncate font-mono text-[12px]", dragging ? "text-accent" : "text-faint")}
            >
              {dragging ? "Drop to open this report" : opened.name}
            </p>
            <Button variant="quiet" size="xs" className="-mr-2.5 shrink-0" onClick={choose}>
              Open another
            </Button>
          </div>
          {error ? (
            <div className="flex items-start justify-between gap-4 pb-4">
              <Problem key={error.id} className="min-w-0">
                {error.text}
              </Problem>
              <Button variant="quiet" size="xs" className="-mr-2.5 -mt-1.5 shrink-0" onClick={dismiss}>
                Dismiss
              </Button>
            </div>
          ) : null}
        </div>
        <div key={`${opened.name} ${opened.report.generatedAt}`} className={cn(opened !== initial && "animate-fade-up motion-reduce:animate-fade")}>
          <ReportBody report={opened.report} />
        </div>
      </>
    );
  }

  return (
    <section className="px-5 pb-16 pt-10 sm:px-11 sm:pt-[60px]">
      {picker}
      <h1 className={pageTitle}>Open a check result.</h1>
      <p className={cn(body, "mt-4 max-w-[560px]")}>
        Drop the <code className="font-mono text-[14px] text-ink">report.json</code> from a run to see allocs/op and B/op
        on base and head, and the function that allocates more.
      </p>
      <div
        className={cn(
          "mt-8 rounded-xl border border-dashed bg-paper px-5 py-7 transition-[transform,border-color] duration-150 ease-out sm:px-7",
          dragging ? "scale-[1.01] border-accent motion-reduce:scale-100" : "border-key-line",
        )}
      >
        <p className="text-[16px] font-medium text-ink">{dragging ? "Drop to open it" : "Drop report.json"}</p>
        <p className="mt-1.5 text-[14px] leading-[1.6] text-muted">
          This browser reads the file. It is not uploaded.
        </p>
        <div className="mt-6 grid gap-3 sm:flex sm:items-center">
          <Button onClick={choose}>Choose a report</Button>
          <ButtonLink variant="secondary" href="sample.html">
            Open the sample
          </ButtonLink>
          <a href="sample-report.json" download className={cn(link, "py-2.5 text-center text-[13px] sm:ml-2")}>
            Download the sample
          </a>
        </div>
        {error ? (
          <Problem key={error.id} className="mt-6">
            {error.text}
          </Problem>
        ) : null}
      </div>
      <p className="mt-4 text-[13px] text-faint">Accepts AllocWatch schema 1 and 2 JSON, up to 2 MiB.</p>
    </section>
  );
}

function Problem({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <p role="alert" className={cn("animate-fade break-words border-l-2 border-accent pl-3 text-[14px] leading-[1.6] text-ink", className)}>
      {children}
    </p>
  );
}
