import type { Metadata } from "next";
import type { ReactNode } from "react";
import { Arrow, ButtonLink } from "../components/button";
import { Command } from "../components/Command";
import { MetricBars } from "../components/MetricBars";
import { OldAddress } from "../components/OldAddress";
import { TrendChart } from "../components/TrendChart";
import { Section, Shell, VerdictLabel, Wordmark } from "../components/ui";
import { formatChange, formatNumber, plural } from "../lib/format";
import { toReport, type Metric } from "../lib/report";
import { body, card, h2, kicker, link, section } from "../lib/styles";
import { cn } from "../lib/utils";
import history from "../sample-history.json";
import sampleJSON from "../sample-report.json";
import { openRunde } from "./hero-font";

export const metadata: Metadata = { title: "AllocWatch: fail the Go PR that allocates more" };

// Both files are real output: one run of the check, and the server's answer for
// eight commits to the demo handler. The copy takes its numbers from them.
const sample = toReport(sampleJSON);
const regressed = need(sample.benchmarks.find((row) => row.verdict === "regressed"));
const leaked = need(sample.leaks.find((row) => row.verdict === "leaked"));
const found = need(sample.findings.find((row) => row.status === "new"));
const trend = history.points.map((p) => ({ runId: p.runId, headSha: p.headSha, verdict: p.verdict, ...p.allocs }));
const worst = trend.reduce((a, b) => (b.head - b.base > a.head - a.base ? b : a));

function need<T>(row: T | undefined): T {
  if (!row) throw new Error("The landing page needs a sample report with a regression, a leak, and a new finding.");
  return row;
}

function rise({ base, head }: Metric): number {
  return (head ?? 0) - (base ?? 0);
}

const enter = "animate-fade-up motion-reduce:animate-fade";

export default function LandingPage() {
  return (
    <Shell>
      <OldAddress />
      <Hero />
      <How />
      <Install />
      <FollowUp />
      <History />
      <Questions />
      <Footer />
    </Shell>
  );
}

function Hero() {
  return (
    <section className={cn(openRunde.variable, "px-5 pb-10 pt-12 sm:px-11 sm:pb-[60px] sm:pt-16")}>
      <div className="text-center">
        <p className={cn("flex items-center justify-center gap-3 font-mono text-[12px] text-faint", enter)}>
          presubmit / allocwatch / allocwatch
          <VerdictLabel verdict="fail" />
        </p>
        <h1
          className={cn(
            "mt-4 text-balance font-round text-[clamp(36px,9.4vw,60px)] font-semibold leading-[1.08] tracking-[-0.03em] text-ink [animation-delay:50ms]",
            enter,
          )}
        >
          Your Go PR allocates{" "}
          <span className="whitespace-nowrap bg-[linear-gradient(theme(colors.mark),theme(colors.mark))] bg-[length:100%_72%] bg-[position:left_72%] bg-no-repeat">
            {Math.round(regressed.allocs.pct ?? 0)}% more.
          </span>{" "}
          AllocWatch fails it.
        </h1>
        <p
          className={cn(
            "mx-auto mt-5 max-w-[540px] text-pretty text-[16px] leading-[1.7] text-muted [animation-delay:100ms]",
            enter,
          )}
        >
          It compares Go benchmarks on Chainguard® Checks and prints the file:line for extra allocs/op, B/op, or
          goroutine leaks.
        </p>
        <div
          className={cn(
            "mx-auto mt-7 grid max-w-[440px] gap-3 [animation-delay:150ms] sm:flex sm:justify-center",
            enter,
          )}
        >
          <ButtonLink href="#install">
            Add it to your repo
            <Arrow />
          </ButtonLink>
          <ButtonLink href="sample.html" variant="secondary">
            See the failed report
          </ButtonLink>
        </div>
      </div>
      <ResultCard className={cn("mt-12 [animation-delay:200ms]", enter)} />
    </section>
  );
}

function ResultCard({ className }: { className?: string }) {
  return (
    <figure className={className}>
      <div className={cn(card, "overflow-hidden")}>
        <div className="flex items-center justify-between gap-4 border-b border-line px-5 py-3 font-mono text-[12px] sm:px-6">
          <span className="min-w-0 truncate text-ink">{regressed.name}</span>
          <VerdictLabel verdict="regressed" />
        </div>
        <div className="grid gap-6 px-5 py-5 sm:grid-cols-2 sm:gap-10 sm:px-6 sm:py-6">
          <MetricBars label="allocs/op" metric={regressed.allocs} />
          <MetricBars label="B/op" metric={regressed.bytes} />
        </div>
        <dl className="border-t border-line px-5 py-3 text-[13px] sm:px-6">
          <Result place={`${regressed.file}:${regressed.line}`}>{rise(regressed.allocs)} more allocs/op</Result>
          <Result place={`${leaked.file}:${leaked.line}`}>
            {plural(leaked.headDelta ?? 0, "goroutine")} left after the tests
          </Result>
          <Result place={`${found.file}:${found.line}`}>
            new {found.analyzer} {found.rule}
          </Result>
        </dl>
      </div>
      <figcaption className="mt-3 text-pretty text-center text-[13px] leading-[1.6] text-faint">
        Real output for <code className="font-mono text-[12px]">demo/</code> on Go{" "}
        {sample.meta.goVersion.replace(/^go/, "")}, after a change that adds a byte copy, a fmt.Sprintf, and a stuck
        goroutine.
      </figcaption>
    </figure>
  );
}

function Result({ place, children }: { place: string; children: ReactNode }) {
  return (
    <div className="flex flex-col py-1.5 sm:flex-row sm:items-baseline sm:justify-between sm:gap-4">
      <dt className="font-mono text-[12.5px] text-ink">{place}</dt>
      <dd className="text-muted">{children}</dd>
    </div>
  );
}

const steps = [
  ["Find", "Scans every Go module for Benchmark functions and tests. Without a go.mod it prints Skipped and passes."],
  ["Run", "Runs each benchmark five times on base and five times on head, on one machine. The medians are compared."],
  ["Compare", "Fails on a rise past both gates below, an extra goroutine, or a finding that base does not have."],
];

// The defaults from .chainguard/ci/allocwatch.yaml, applied to a few cases.
const gate = {
  "allocs/op": { pct: 10, min: 1 },
  "B/op": { pct: 10, min: 64 },
};
const cases: { unit: keyof typeof gate; base: number; head: number; why: string }[] = [
  { unit: "allocs/op", base: 9, head: 10, why: "Past both gates" },
  { unit: "allocs/op", base: 400, head: 420, why: "Under 10%" },
  { unit: "B/op", base: 120, head: 160, why: "Under 64 bytes" },
  { unit: "allocs/op", base: 0, head: 1, why: "No percent gate from 0" },
];

function fails({ unit, base, head }: (typeof cases)[number]): boolean {
  const { pct, min } = gate[unit];
  return head - base >= min && (base === 0 || ((head - base) / base) * 100 > pct);
}

function How() {
  return (
    <Section
      id="how"
      label="How it works"
      title="allocs/op and B/op fail a PR."
      accent="ns/op never does."
      intro={`${regressed.name} also went from ${formatNumber(regressed.ns.base)} to ${formatNumber(regressed.ns.head)} ns/op in that run. The report shows it, but timing on a shared runner is too noisy to fail a PR.`}
    >
      <ol className="mt-9 grid gap-7 sm:grid-cols-3 sm:gap-8">
        {steps.map(([title, text], i) => (
          <li key={title} className="border-t border-line pt-6">
            <h3 className="text-[16px] font-medium text-ink">
              <span className="mr-2 font-mono text-[13px] text-accent">{i + 1}</span>
              {title}
            </h3>
            <p className="mt-2 text-pretty text-[14px] leading-[1.7] text-muted">{text}</p>
          </li>
        ))}
      </ol>
      <h3 className="mt-12 text-[16px] font-medium text-ink">To fail: over 10%, and at least 1 alloc or 64 bytes</h3>
      <ul className="mt-4 border-b border-line text-[13px]">
        {cases.map((c) => (
          <li
            key={`${c.unit} ${c.base}`}
            className="grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-4 gap-y-0.5 border-t border-line py-3 sm:grid-cols-[minmax(0,1fr)_88px_minmax(0,1fr)_64px]"
          >
            <span className="font-mono tabular-nums text-ink">
              {formatNumber(c.base)} → {formatNumber(c.head)} <span className="text-faint">{c.unit}</span>
            </span>
            <span className="text-right font-mono tabular-nums text-faint sm:text-left">
              {formatChange({ ...c, pct: null })}
            </span>
            <span className="text-muted">{c.why}</span>
            <VerdictLabel verdict={fails(c) ? "fail" : "pass"} className="justify-self-end sm:justify-self-start" />
          </li>
        ))}
      </ul>
      <h3 className="mt-12 text-[16px] font-medium text-ink">Old static analysis findings pass, new ones fail</h3>
      <p className="mt-2 max-w-[600px] text-pretty text-[14px] leading-[1.7] text-muted">
        go vet, staticcheck, govulncheck, go mod tidy, and go test -race run on both commits. In the demo, {found.rule}{" "}
        at {found.file}:{found.line} is not on base, so it fails.
      </p>
    </Section>
  );
}

const installSteps = [
  {
    title: "Copy .chainguard and allocwatch",
    text: "Run it from a clone of AllocWatch. If your repo already has a .chainguard/ci.yaml, copy allocwatch.yaml to .chainguard/ instead, next to that file.",
    command: "cp -r .chainguard allocwatch /path/to/your-repo/",
  },
  {
    title: "Validate the check",
    text: "The Chainguard CLI prints ok when it can read the check.",
    command: "chainctl checks validate .",
  },
  {
    title: "Run it on your last commit",
    text: "Commit first. It compares HEAD with HEAD^ and exits 0 when the PR would pass, 1 when it would fail, and 2 when it could not finish.",
    command: "CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh",
  },
];

function Install() {
  return (
    <Section id="install" label="Install" title="Copy two folders." accent="Edit nothing.">
      <ol className="mt-9 grid gap-9">
        {installSteps.map((step, i) => (
          <li key={step.title} className="grid min-w-0 gap-4 border-t border-line pt-6 sm:grid-cols-[220px_minmax(0,1fr)] sm:gap-8">
            <div>
              <h3 className="text-[16px] font-medium text-ink">
                <span className="mr-2 font-mono text-[13px] text-accent">{i + 1}</span>
                {step.title}
              </h3>
              <p className="mt-2 text-pretty text-[14px] leading-[1.7] text-muted">{step.text}</p>
            </div>
            <Command className="self-start" title="Terminal" text={step.command} />
          </li>
        ))}
      </ol>
    </Section>
  );
}

function FollowUp() {
  const [top] = regressed.sites;
  return (
    <Section
      label="After a failure"
      title={`${rise(regressed.allocs)} new allocs/op.`}
      accent={`${top.allocs} come from ${top.function.split("/").pop()}.`}
      intro={`AllocWatch profiles ${regressed.name} on both commits and subtracts base from head. These functions are what is left.`}
    >
      <ul className="mt-8 border-b border-line font-mono text-[12.5px]">
        {regressed.sites.map((site) => (
          <li key={site.function} className="grid grid-cols-[34px_minmax(0,1fr)] gap-2 border-t border-line py-2.5">
            <span className="tabular-nums text-accent">+{site.allocs}</span>
            <span className="break-words text-ink">{site.function}</span>
          </li>
        ))}
      </ul>
      <Command className="mt-7" title="Profile it on your machine" text={regressed.reproduce} />
      <p className={cn(body, "mt-5 text-[14px]")}>
        Open alloc.pprof with <code className="font-mono text-[13px] text-ink">go tool pprof</code> or{" "}
        <a className={cn(link, "underline")} href="https://gofunc.xyz">
          gofunc
        </a>
        . The report has the gofunc command and its MCP call, and the check passes or fails the same without them.
      </p>
    </Section>
  );
}

function History() {
  return (
    <Section
      label="Optional server"
      title={`${history.benchmark} over ${history.points.length} commits.`}
      accent={`Run ${worst.runId} went from ${worst.base} to ${worst.head} allocs/op.`}
      intro="A Go server keeps every report in SQLite and draws allocs/op and B/op for each run."
    >
      <div className={cn(card, "mt-8 px-4 pb-4 pt-3 sm:px-6 sm:pb-5 sm:pt-4")}>
        <TrendChart points={trend} unit="allocs/op" />
      </div>
      <p className="mt-3 text-[13px] leading-[1.6] text-faint">
        allocs/op on each head commit of the demo. The filled points regressed against their base.
      </p>
      <Command className="mt-7" title="Start the server" text="docker compose up --build" />
      <p className={cn(body, "mt-5 text-[14px]")}>
        The check uploads only when you set ALLOCWATCH_SERVER_URL and give it a token. On Checks, that is a stored secret.{" "}
        <a className={cn(link, "underline")} href="history.html">
          Open the history page
        </a>
      </p>
    </Section>
  );
}

const questions = [
  {
    q: "What happens to a new benchmark?",
    a: "It is in the report as added, and it passes. Base has no number to compare it with.",
  },
  {
    q: "What if my repo has no benchmarks?",
    a: "The goroutine check and static analysis still run. Without a go.mod, AllocWatch prints Skipped and passes.",
  },
  {
    q: "What counts as a goroutine leak?",
    a: "More goroutines left after a package's tests on head than on base. A package with its own TestMain is skipped, and the log names it.",
  },
  {
    q: "Does moving code make an old finding new?",
    a: "No. go vet and staticcheck findings match on the rule, file, and message, never the line. A vulnerability matches on its ID.",
  },
  {
    q: "Can I change the 10% gates?",
    a: "Yes. ALLOCWATCH_ALLOCS_PCT and the other settings are in .chainguard/ci/allocwatch.yaml, with a switch for each analyzer. advisory: true reports without blocking.",
  },
  {
    q: "Which hosts can the check reach?",
    a: "proxy.golang.org, sum.golang.org, and vuln.go.dev. The report leaves the VM only if you run a server and allow its host.",
  },
];

function Questions() {
  return (
    <section className={section}>
      <h2 className={h2}>Before it fails your first PR</h2>
      <dl className="mt-8 grid gap-7 sm:grid-cols-2 sm:gap-x-8 sm:gap-y-9">
        {questions.map((item) => (
          <div key={item.q} className="border-t border-line pt-6">
            <dt className="text-[16px] font-medium leading-[1.4] text-ink">{item.q}</dt>
            <dd className="mt-2 text-pretty text-[14px] leading-[1.7] text-muted">{item.a}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

const footerLinks = [
  {
    title: "AllocWatch",
    links: [
      ["How it works", "#how"],
      ["Install", "#install"],
      ["Report", "report.html"],
      ["History", "history.html"],
    ],
  },
  {
    title: "Elsewhere",
    links: [
      ["gofunc", "https://gofunc.xyz"],
      ["Chainguard Checks", "https://www.chainguard.dev/docs/chainguard/checks"],
    ],
  },
];

function Footer() {
  return (
    <footer className="overflow-hidden border-t border-line px-5 pt-10 sm:px-11 sm:pt-[60px]">
      <div className="grid gap-10 sm:grid-cols-[minmax(0,1fr)_auto] sm:gap-16">
        <div>
          <p className={h2}>
            Try it on your last commit.
            <span className="block text-accent">Then let it fail a PR.</span>
          </p>
          <ButtonLink href="#install" variant="secondary" size="sm" className="mt-6">
            Add it to your repo
          </ButtonLink>
        </div>
        <div className="flex gap-12">
          {footerLinks.map((group) => (
            <div key={group.title}>
              <p className={kicker}>{group.title}</p>
              <ul className="mt-3 grid text-[14px]">
                {group.links.map(([label, href]) => (
                  <li key={href}>
                    <a className={cn(link, "inline-block py-1.5")} href={href}>
                      {label}
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </div>
      <p aria-hidden className="mt-14 text-center">
        <Wordmark className="text-[clamp(44px,15.4vw,124px)] leading-none tracking-[-0.07em]" />
      </p>
      <p className="mt-6 border-t border-line py-5 text-[12px] text-faint">
        MIT license. Made by Atharva Mhaske. Not affiliated with or endorsed by Chainguard. Chainguard is a trademark of
        Chainguard, Inc.
      </p>
    </footer>
  );
}
