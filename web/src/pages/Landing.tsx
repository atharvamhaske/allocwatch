import { useState } from "react";
import { Button, ButtonLink } from "../components/button";
import { cn } from "../lib/utils";

const kicker = "text-[10px] uppercase tracking-[0.08em] text-kicker";
const h2 =
  "text-[27px] font-medium leading-[1.2] tracking-[-1.3px] text-ink sm:text-[34px]";
const section = "border-t border-line px-5 py-10 sm:px-11 sm:py-[60px]";
const link =
  "text-ink transition-colors duration-150 ease-out hover:text-accent hover:underline hover:underline-offset-4";

const install = `cp -r /path/to/allocwatch/.chainguard /path/to/your-repo/
cp -r /path/to/allocwatch/allocwatch /path/to/your-repo/`;

const faqs = [
  {
    q: "Does AllocWatch fail a pull request because a benchmark got slower?",
    a: "No. ns/op is shown in the report. The check fails only when allocs/op or B/op rise past the threshold, or when tests leave extra goroutines behind.",
  },
  {
    q: "What happens if the repo has no benchmarks?",
    a: "The check prints Skipped and exits 0. It still writes a skipped report.",
  },
  {
    q: "Do I need gofunc?",
    a: "No. The check passes or fails without it. When a benchmark regresses, the report includes the gofunc command and MCP call you can run to inspect the allocation profile.",
  },
  {
    q: "Where does the report open?",
    a: "The check writes report.json and a single-file report.html. Open the HTML file, or drop the JSON on the report page. Nothing is uploaded.",
  },
  {
    q: "Can I change the threshold?",
    a: "Yes. Set ALLOCWATCH_ALLOCS_PCT, ALLOCWATCH_ALLOCS_MIN, ALLOCWATCH_BYTES_PCT, ALLOCWATCH_BYTES_MIN, and ALLOCWATCH_GOROUTINE_SLACK in the check vars.",
  },
];

export function Landing() {
  const [copied, setCopied] = useState(false);

  async function copyInstall() {
    try {
      await navigator.clipboard.writeText(install);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  }

  return (
    <div className="min-h-screen bg-canvas px-3 sm:px-8">
      <div className="mx-auto min-h-screen max-w-[800px] border-x border-line">
        <header className="flex h-16 items-center justify-between border-b border-line px-5 sm:h-[72px] sm:px-11">
          <a href="#/" className="font-display text-[15px] tracking-[-0.4px] text-ink">
            AllocWatch
          </a>
          <nav className="flex items-center gap-4 text-[13px]">
            <a href="#how" className={cn(link, "hidden sm:inline")}>
              How it works
            </a>
            <ButtonLink href="#/report" size="sm">
              Open a report
            </ButtonLink>
          </nav>
        </header>

        <section className="px-5 pb-10 pt-12 text-center sm:px-11 sm:pt-16">
          <p className={cn(kicker, "animate-fade-up motion-reduce:animate-none")}>
            Chainguard Check for Go
          </p>
          <h1 className="mt-4 animate-fade-up font-display text-[clamp(36px,9vw,58px)] font-medium leading-[1.1] tracking-[-2px] text-ink [animation-delay:60ms] motion-reduce:animate-none">
            Allocation regressions,{" "}
            <span className="bg-[linear-gradient(theme(colors.mark),theme(colors.mark))] bg-[length:100%_72%] bg-[position:left_72%] bg-no-repeat">
              caught
            </span>{" "}
            before merge.
          </h1>
          <p className="mx-auto mt-5 max-w-[540px] animate-fade-up text-[16px] leading-[1.8] text-muted [animation-delay:120ms] motion-reduce:animate-none">
            You run the benchmarks already in the repo on the base commit and on
            the pull request. AllocWatch fails the check when allocs/op or B/op
            rise past your threshold, or when tests leave goroutines behind.
          </p>
          <div className="mx-auto mt-7 grid max-w-[440px] animate-fade-up gap-2.5 [animation-delay:180ms] motion-reduce:animate-none sm:flex sm:justify-center">
            <ButtonLink href="#/report">
              Open the sample report
              <span className="transition-transform duration-150 ease-out group-hover:translate-x-[3px] motion-reduce:transition-none">
                →
              </span>
            </ButtonLink>
            <ButtonLink href="#install" variant="secondary">
              Copy the install
            </ButtonLink>
          </div>
        </section>

        <section className={section}>
          <p className={kicker}>Sample fail</p>
          <h2 className={cn(h2, "mt-3")}>One benchmark. One leftover goroutine.</h2>
          <p className="mt-3 text-[15px] leading-[1.8] text-muted">
            The demo handler gained an extra allocation and a goroutine that
            never returns. The report names the file, the line, and the change.
          </p>
          <div className="mt-6 border border-line bg-paper">
            <div className="flex items-center justify-between border-b border-line px-4 py-3">
              <span className="font-mono text-[12px] text-faint">report.json</span>
              <span className="text-[12px] text-accent">fail</span>
            </div>
            <div className="hidden overflow-x-auto sm:block">
              <table className="w-full text-left text-[13px]">
                <thead>
                  <tr className="border-b border-line text-faint">
                    <th className="px-4 py-2 font-medium">Benchmark</th>
                    <th className="px-4 py-2 font-medium">allocs/op</th>
                    <th className="px-4 py-2 font-medium">B/op</th>
                    <th className="px-4 py-2 font-medium">Verdict</th>
                  </tr>
                </thead>
                <tbody>
                  <tr className="text-ink">
                    <td className="px-4 py-3 font-mono">BenchmarkEncode</td>
                    <td className="px-4 py-3">10 → 16</td>
                    <td className="px-4 py-3">1032 → 1679</td>
                    <td className="px-4 py-3 text-accent">regressed</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div className="px-4 py-3 text-[13px] sm:hidden">
              <p className="font-mono text-ink">BenchmarkEncode</p>
              <p className="mt-1 text-muted">allocs/op 10 → 16</p>
              <p className="text-muted">B/op 1032 → 1679</p>
              <p className="text-accent">regressed</p>
            </div>
            <p className="border-t border-line px-4 py-3 font-mono text-[12px] text-muted">
              demo/handler.go:22 leftover goroutines 0 → 1
            </p>
          </div>
        </section>

        <section id="how" className={section}>
          <p className={kicker}>How it works</p>
          <h2 className={cn(h2, "mt-3")}>Base, head, then a verdict.</h2>
          <div className="mt-8 grid gap-8 sm:grid-cols-3">
            {[
              [
                "01",
                "Find the benchmarks",
                "AllocWatch scans every Go module. If there are none, it skips and passes.",
              ],
              [
                "02",
                "Run both revisions",
                "It checks out the base commit, runs go test -benchmem, and takes the median.",
              ],
              [
                "03",
                "Fail on the rise",
                "A rise must clear both the percent gate and the absolute gate. Timing is shown and ignored.",
              ],
            ].map(([n, title, body]) => (
              <div key={n} className="border-t border-line pt-6">
                <p className="font-mono text-[12px] text-accent">{n}</p>
                <h3 className="mt-2 text-[16px] font-medium text-ink">{title}</h3>
                <p className="mt-2 text-[14px] leading-[1.7] text-muted">{body}</p>
              </div>
            ))}
          </div>
        </section>

        <section id="install" className={section}>
          <p className={kicker}>Install</p>
          <h2 className={cn(h2, "mt-3")}>Copy two folders. Keep the defaults.</h2>
          <p className="mt-3 text-[15px] leading-[1.8] text-muted">
            Chainguard Checks only allows config under .chainguard. The runner
            lives beside that folder.
          </p>
          <div className="mt-6 border border-line bg-paper">
            <div className="flex items-center justify-between border-b border-line px-4 py-2">
              <span className="font-mono text-[12px] text-faint">shell</span>
              <Button type="button" size="sm" variant="secondary" onClick={copyInstall}>
                {copied ? "Copied" : "Copy"}
              </Button>
            </div>
            <pre className="overflow-x-auto px-4 py-4 font-mono text-[13px] leading-[1.7] text-ink">
              {install}
            </pre>
          </div>
        </section>

        <section className={section}>
          <p className={kicker}>gofunc</p>
          <h2 className={cn(h2, "mt-3")}>When the check fails, inspect the profile.</h2>
          <p className="mt-3 text-[15px] leading-[1.8] text-muted">
            AllocWatch saves an allocation profile for a regressed benchmark when
            it can. The report then gives you the exact command. gofunc is
            optional. The check does not need it to pass or fail.
          </p>
          <pre className="mt-6 overflow-x-auto border border-line bg-paper px-4 py-4 font-mono text-[13px] leading-[1.7] text-ink">
            gofunc inspect head-BenchmarkEncode.alloc.pprof
          </pre>
          <p className="mt-4 text-[14px] leading-[1.7] text-muted">
            A coding agent with the gofunc MCP server can call inspect on that
            file, or run a trace of the package tests. Open the profile in the{" "}
            <a className={link} href="https://gofunc.xyz/lab/profiles">
              gofunc profile viewer
            </a>
            .
          </p>
        </section>

        <section className={section}>
          <p className={kicker}>Questions</p>
          <h2 className={cn(h2, "mt-3")}>Before you turn it on.</h2>
          <div className="mt-8">
            {faqs.map((item) => (
              <div key={item.q} className="border-t border-line py-5">
                <h3 className="text-[16px] font-medium text-ink">{item.q}</h3>
                <p className="mt-2 text-[14px] leading-[1.7] text-muted">{item.a}</p>
              </div>
            ))}
          </div>
        </section>

        <footer className="border-t border-line px-5 py-10 sm:px-11 sm:py-[60px]">
          <p className="text-[16px] leading-[1.8] text-muted">
            Drop a report on the next page, or copy the check into the repo you
            want to guard.
          </p>
          <div className="mt-8 grid gap-8 sm:grid-cols-3">
            <div>
              <p className={kicker}>Product</p>
              <div className="mt-3 flex flex-col gap-2 text-[14px]">
                <a className={link} href="#/report">
                  Report
                </a>
                <a className={link} href="#install">
                  Install
                </a>
              </div>
            </div>
            <div>
              <p className={kicker}>Follow up</p>
              <div className="mt-3 flex flex-col gap-2 text-[14px]">
                <a className={link} href="https://gofunc.xyz/lab/profiles">
                  gofunc profiles
                </a>
                <a className={link} href="https://gofunc.xyz/mcp">
                  gofunc MCP
                </a>
              </div>
            </div>
            <div>
              <p className={kicker}>Check</p>
              <p className="mt-3 text-[14px] leading-[1.7] text-muted">
                allocs/op, B/op, and leftover goroutines. ns/op stays on the page.
              </p>
            </div>
          </div>
          <p className="mt-12 font-display text-[clamp(42px,12vw,84px)] leading-none tracking-[-3px] text-ink">
            Alloc<span className="text-accent">W</span>atch
          </p>
        </footer>
      </div>
    </div>
  );
}
