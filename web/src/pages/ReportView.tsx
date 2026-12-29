import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Button } from "../components/button";
import { ReportBody } from "../components/ReportBody";
import { MAX_REPORT_BYTES, parseReport, toReport, type Report } from "../lib/report";
import { body, link, pageTitle } from "../lib/styles";
import { cn } from "../lib/utils";
import sample from "../sample-report.json";

type Opened = { name: string; report: Report };

const sampleFile = "sample-report.json";

function openSample(): Opened {
  return { name: sampleFile, report: toReport(sample) };
}

function downloadSample() {
  const url = URL.createObjectURL(new Blob([JSON.stringify(sample, null, 2)], { type: "application/json" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = sampleFile;
  a.click();
  URL.revokeObjectURL(url);
}

export function ReportView({ startWithSample }: { startWithSample: boolean }) {
  const [opened, setOpened] = useState<Opened | null>(() => (startWithSample ? openSample() : null));
  const [error, setError] = useState("");
  const [dragging, setDragging] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const show = useCallback((next: Opened) => {
    setError("");
    setOpened(next);
    window.scrollTo(0, 0);
    document.getElementById("main")?.focus({ preventScroll: true });
  }, []);

  // A file that cannot be read leaves the current report on the page.
  const openFile = useCallback(
    async (file: File) => {
      if (file.size > MAX_REPORT_BYTES) {
        setError(`${file.name} is larger than 2 MiB, which is the limit for a report.`);
        return;
      }
      try {
        show({ name: file.name, report: parseReport(await file.text()) });
      } catch (err) {
        setError(err instanceof Error ? err.message : "The browser could not read that file.");
      }
    },
    [show],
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

  if (opened) {
    return (
      <>
        {picker}
        <div
          className={cn(
            "flex min-h-14 items-center justify-between gap-4 border-b px-5 py-2 transition-colors duration-150 ease-out sm:px-11",
            dragging ? "border-accent" : "border-line",
          )}
        >
          <p className="min-w-0 truncate font-mono text-[12px] text-faint">
            {dragging ? "Drop to open this report" : opened.name}
          </p>
          <Button variant="quiet" size="xs" className="-mr-2.5 shrink-0" onClick={choose}>
            Open another
          </Button>
        </div>
        {error ? <Problem className="mx-5 mt-5 sm:mx-11">{error}</Problem> : null}
        <div key={`${opened.name} ${opened.report.generatedAt}`} className="animate-fade">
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
        Every run of the check writes a <code className="font-mono text-[14px] text-ink">report.json</code>. Drop it
        here to see what changed between base and head, and which function allocates more.
      </p>
      <div
        className={cn(
          "mt-8 rounded-xl border border-dashed bg-paper px-5 py-7 transition-colors duration-150 ease-out sm:px-7",
          dragging ? "border-accent" : "border-key-line",
        )}
      >
        <p className="text-[16px] font-medium text-ink">{dragging ? "Drop to open it" : "Drop report.json"}</p>
        <p className="mt-1.5 text-[14px] leading-[1.6] text-muted">
          This browser reads the file. It is not uploaded.
        </p>
        <div className="mt-6 grid gap-3 sm:flex sm:items-center">
          <Button onClick={choose}>Choose a report</Button>
          <Button variant="secondary" onClick={() => show(openSample())}>
            Open the sample
          </Button>
          <button
            type="button"
            onClick={downloadSample}
            className={cn(link, "min-h-10 text-[13px] sm:ml-2")}
          >
            Download the sample
          </button>
        </div>
        {error ? <Problem className="mt-6">{error}</Problem> : null}
      </div>
      <p className="mt-4 text-[13px] text-faint">Accepts AllocWatch schema 1 JSON, up to 2 MiB.</p>
    </section>
  );
}

function Problem({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <p role="alert" className={cn("border-l-2 border-accent pl-3 text-[14px] leading-[1.6] text-ink", className)}>
      {children}
    </p>
  );
}
