import type { Metadata } from "next";
import type { ReactNode } from "react";
import { Arrow, ButtonLink } from "../components/button";
import { AllocBlocks } from "../components/AllocBlocks";
import { Command } from "../components/Command";
import { InView } from "../components/InView";
import { MetricBars } from "../components/MetricBars";
import { OldAddress } from "../components/OldAddress";
import { TrendChart } from "../components/TrendChart";
import { Shell, VerdictLabel, Wordmark } from "../components/ui";
import { formatChange, formatNumber, plural } from "../lib/format";
import { toReport, type Metric } from "../lib/report";
import { body, card, h2, kicker, link, section } from "../lib/styles";
import { cn } from "../lib/utils";
import history from "../sample-history.json";
import sampleJSON from "../sample-report.json";
import { openRunde } from "./hero-font";

export const metadata: Metadata = { title: "AllocWatch: catch the Go PR that allocates more" };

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

const source = "https://github.com/atharvamhaske/allocwatch";

export default function LandingPage() {
  return (
    <Shell wide>
      <OldAddress />
      <Hero />
      <How />
      <Gates />
      <FollowUp />
      <FieldTest />
      <Install />
      <History />
      <Questions />
      <Footer />
    </Shell>
  );
}

// The title leads. The rest follows it in smaller, closer steps.
function Hero() {
  return (
    <section
      className={cn(
        openRunde.variable,
        "grid gap-12 px-5 pb-12 pt-10 sm:px-11 sm:pb-20 sm:pt-16 lg:grid-cols-[minmax(0,1fr)_420px] lg:items-center lg:gap-14 xl:grid-cols-[minmax(0,1fr)_452px]",
      )}
    >
      <div>
        <p className="animate-fade text-[13px] text-faint">A Go check for Chainguard® Checks</p>
        <h1 className="mt-4 animate-rise text-balance font-round text-[clamp(36px,10vw,58px)] lg:text-[50px] xl:text-[58px] font-semibold leading-[1.06] tracking-[-0.03em] text-ink motion-reduce:animate-fade">
          Catch the Go PR that{" "}
          <span className="relative isolate whitespace-nowrap">
            <span
              aria-hidden
              className="absolute inset-x-[-0.06em] bottom-[0.06em] top-[0.2em] -z-10 animate-wipe rounded-[3px] bg-mark [animation-delay:350ms] motion-reduce:animate-none"
            />
            allocates more.
          </span>
        </h1>
        <p className="mt-5 max-w-[480px] animate-fade-up text-pretty text-[16px] leading-[1.7] text-muted [animation-delay:80ms] [animation-duration:500ms] motion-reduce:animate-fade motion-reduce:[animation-delay:0ms]">
          AllocWatch benchmarks the base commit and the pull request. If allocs/op or B/op rise too far, or a test
          leaves a goroutine running, the check fails and names the file and line.
        </p>
        <div className="mt-7 grid animate-fade-up gap-3 [animation-delay:140ms] [animation-duration:500ms] motion-reduce:animate-fade motion-reduce:[animation-delay:0ms] sm:flex">
          <ButtonLink href="#install">
            Add it to your repo
            <Arrow />
          </ButtonLink>
          <ButtonLink href="sample.html" variant="secondary">
            See a failed report
          </ButtonLink>
        </div>
      </div>
      <ResultCard />
    </section>
  );
}

function ResultCard() {
  return (
    <figure className="min-w-0">
      <div className={cn(card, "overflow-hidden")}>
        <div className="flex items-center justify-between gap-4 border-b border-line px-5 py-3 font-mono text-[12px]">
          <span title="presubmit / allocwatch / allocwatch" className="min-w-0 truncate text-faint">
            <span className="hidden min-[420px]:inline">presubmit / allocwatch / </span>allocwatch
          </span>
          <VerdictLabel verdict="fail" />
        </div>
        <div className="grid gap-5 px-5 py-5">
          <p className="font-mono text-[14px] text-ink">{regressed.name}</p>
          <AllocBlocks metric={regressed.allocs} />
          <MetricBars label="B/op" metric={regressed.bytes} grow />
        </div>
        <dl className="border-t border-line px-5 py-3 text-[13px]">
          <Result place={`${regressed.file}:${regressed.line}`}>{rise(regressed.allocs)} more allocs/op</Result>
          <Result place={`${leaked.file}:${leaked.line}`}>{plural(leaked.headDelta ?? 0, "goroutine")} left running</Result>
          <Result place={`${found.file}:${found.line}`}>
            new {found.analyzer} {found.rule}
          </Result>
        </dl>
      </div>
      <figcaption className="mt-3 text-pretty text-[13px] leading-[1.6] text-faint">
        A real run on <code className="font-mono text-[12px]">demo/</code> with Go{" "}
        {sample.meta.goVersion.replace(/^go/, "")}, after a change that copies the body, calls fmt.Sprintf, and leaves a
        goroutine stuck.
      </figcaption>
    </figure>
  );
}

function Result({ place, children }: { place: string; children: ReactNode }) {
  return (
    <div className="flex flex-col py-1.5 min-[420px]:flex-row min-[420px]:items-baseline min-[420px]:justify-between min-[420px]:gap-4">
      <dt className="font-mono text-[12.5px] text-ink">{place}</dt>
      <dd className="text-muted">{children}</dd>
    </div>
  );
}

/** A section with its heading beside the content, or above it when there is no room. */
function Band({
  id,
  label,
  title,
  accent,
  intro,
  children,
}: {
  id?: string;
  label: string;
  title: string;
  accent: string;
  intro: ReactNode;
  children: ReactNode;
}) {
  return (
    <section
      id={id}
      className={cn(section, "grid gap-9 lg:grid-cols-[320px_minmax(0,1fr)] lg:gap-14 lg:py-20")}
    >
      <div>
        <p className={cn(kicker, "mb-3")}>{label}</p>
        <h2 className={cn(h2, "lg:text-[30px]")}>
          {title} <span className="block text-accent">{accent}</span>
        </h2>
        <p className={cn(body, "mt-4 max-w-[600px]")}>{intro}</p>
      </div>
      <div className="min-w-0">{children}</div>
    </section>
  );
}

const steps = [
  ["Find", "Scans every Go module for benchmarks and tests. A repo without a go.mod is skipped and passes."],
  ["Run", "Runs each benchmark five times on base and five times on head, on the same machine."],
  ["Compare", "Compares the medians. A rise that could be noise is measured again before it counts."],
  ["Explain", "Profiles what regressed on both commits and lists the functions that allocate more."],
];

function How() {
  return (
    <Band
      id="how"
      label="How it works"
      title="Both commits, one machine,"
      accent="same benchmarks."
      intro="You keep the benchmarks you already have. AllocWatch runs them on both sides of the pull request and compares."
    >
      <ol className="border-b border-line">
        {steps.map(([title, text], i) => (
          <li key={title} className="grid grid-cols-[28px_minmax(0,1fr)] border-t border-line py-5 sm:grid-cols-[28px_112px_minmax(0,1fr)]">
            <span className="font-mono text-[13px] leading-6 text-accent">{i + 1}</span>
            <h3 className="text-[16px] font-medium leading-6 text-ink">{title}</h3>
            <p className="col-start-2 mt-1 text-pretty text-[14px] leading-[1.7] text-muted sm:col-start-3 sm:mt-0">{text}</p>
          </li>
        ))}
      </ol>
    </Band>
  );
}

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

function Gates() {
  return (
    <Band
      label="What fails"
      title="allocs/op and B/op fail a PR."
      accent="ns/op never does."
      intro={`${regressed.name} also went from ${formatNumber(regressed.ns.base)} to ${formatNumber(regressed.ns.head)} ns/op. The report shows it, but timing on a shared machine is too noisy to fail a PR.`}
    >
      <h3 className="text-[16px] font-medium text-ink">Over 10%, and at least 1 alloc or 64 bytes</h3>
      <ul className="mt-4 border-b border-line text-[13px]">
        {cases.map((c) => (
          <li
            key={`${c.unit} ${c.base}`}
            className="grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-4 gap-y-0.5 border-t border-line py-3 sm:grid-cols-[minmax(0,1fr)_80px_minmax(0,1fr)_48px]"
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
      <dl className="mt-9 grid gap-7 sm:grid-cols-2 sm:gap-8">
        <div>
          <dt className="text-[16px] font-medium text-ink">A goroutine left behind</dt>
          <dd className="mt-2 text-pretty text-[14px] leading-[1.7] text-muted">
            Head fails when its tests leave more goroutines running than base. The report points at the line that started
            the extra one.
          </dd>
        </div>
        <div>
          <dt className="text-[16px] font-medium text-ink">A finding that base does not have</dt>
          <dd className="mt-2 text-pretty text-[14px] leading-[1.7] text-muted">
            go vet, staticcheck, govulncheck, go mod tidy, and go test -race run on both commits. Old findings pass.
          </dd>
        </div>
      </dl>
    </Band>
  );
}

function FollowUp() {
  const [top] = regressed.sites;
  return (
    <Band
      label="After a failure"
      title={`${rise(regressed.allocs)} new allocs/op.`}
      accent={`${top.allocs} come from ${top.function.split("/").pop()}.`}
      intro={`AllocWatch profiles ${regressed.name} on both commits and subtracts base from head. These functions are what is left.`}
    >
      <InView>
        <ul className="border-b border-line font-mono text-[13px]">
          {regressed.sites.map((site, row) => (
            <li key={site.function} className="grid grid-cols-[28px_minmax(0,1fr)_auto] items-center gap-3 border-t border-line py-3">
              <span className="tabular-nums text-accent">+{site.allocs}</span>
              <span className="min-w-0 break-words text-ink">{site.function}</span>
              <span aria-hidden className="flex gap-[3px]">
                {Array.from({ length: site.allocs }, (_, i) => (
                  <span key={i} className={cn("view-pop h-3.5 w-3.5 rounded-[2px] bg-accent", rowDelays[Math.min(row, rowDelays.length - 1)])} />
                ))}
              </span>
            </li>
          ))}
        </ul>
      </InView>
      <Command className="mt-7" title="Profile it on your machine" text={regressed.reproduce} />
      <p className={cn(body, "mt-5 text-[14px]")}>
        Open alloc.pprof with <code className="font-mono text-[13px] text-ink">go tool pprof</code> or{" "}
        <a className={cn(link, "underline")} href="https://gofunc.xyz">
          gofunc
        </a>
        . The report has the gofunc command and its MCP call. Both are optional, and the result is the same without them.
      </p>
    </Band>
  );
}

const rowDelays = ["delay-0", "delay-[80ms]", "delay-[140ms]", "delay-[180ms]"];

// From docs/field-test.md.
const results = [
  ["0", "false failures", "13 runs with the same code on both sides, 2,217 benchmarks compared."],
  ["6 of 7", "planted allocations caught", "One extra 64-byte allocation in a hot path of each repo. klauspost/compress ran out of the default time budget."],
  ["7 → 9", "allocs/op in gorilla/mux", "A real commit that AllocWatch fails. It named context.WithValue and Request.WithContext, the two calls the commit adds."],
];

function FieldTest() {
  return (
    <Band
      label="Field test"
      title="Run on seven open-source repos."
      accent="No false failures."
      intro={
        <>
          mux, chi, zap, zerolog, cbor, fastjson, and compress. mux and chi finish in under 3 minutes, and the others take
          7 to 19.{" "}
          <a className={cn(link, "underline")} href={`${source}/blob/main/docs/field-test.md`}>
            Read the full test
          </a>
        </>
      }
    >
      <dl className="border-b border-line">
        {results.map(([value, what, text]) => (
          <div key={what} className="grid gap-x-8 gap-y-2 border-t border-line py-6 sm:grid-cols-[150px_minmax(0,1fr)]">
            <dt className="font-display text-[32px] font-medium leading-none tracking-[-1.4px] text-ink sm:row-span-2">{value}</dt>
            <dd>
              <p className="text-[16px] font-medium leading-6 text-ink">{what}</p>
              <p className="mt-1 text-pretty text-[14px] leading-[1.7] text-muted">{text}</p>
            </dd>
          </div>
        ))}
      </dl>
    </Band>
  );
}

const installSteps = [
  {
    title: "Copy two folders into your repo",
    text: "If your repo already has a .chainguard/ci.yaml, copy .chainguard/ci/allocwatch.yaml to .chainguard/ instead, next to that file.",
    command: `git clone ${source}\ncd allocwatch\ncp -r .chainguard allocwatch /path/to/your-repo/`,
  },
  {
    title: "Validate the check",
    text: "Run this and the next command in your repo. The Chainguard CLI prints ok when it can read the check.",
    command: "chainctl checks validate .",
  },
  {
    title: "Try it on your last commit",
    text: "Commit first. It exits 0 when the PR would pass, 1 when it would fail, and 2 when it could not finish. It needs bash 4 or newer, and macOS ships 3.2.",
    command: "CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh",
  },
];

function Install() {
  return (
    <Band
      id="install"
      label="Install"
      title="Copy two folders."
      accent="Edit nothing."
      intro="The defaults work as they are. You can try the check on your own machine before it runs on a pull request."
    >
      <ol className="grid gap-9">
        {installSteps.map((step, i) => (
          <li key={step.title} className="min-w-0">
            <h3 className="text-[16px] font-medium text-ink">
              <span className="mr-2 font-mono text-[13px] text-accent">{i + 1}</span>
              {step.title}
            </h3>
            <p className="mt-1.5 text-pretty text-[14px] leading-[1.7] text-muted">{step.text}</p>
            <Command className="mt-4" title="Terminal" text={step.command} />
          </li>
        ))}
      </ol>
    </Band>
  );
}

function History() {
  return (
    <Band
      label="Optional server"
      title={`${history.points.length} commits of ${history.benchmark}.`}
      accent={`Run ${worst.runId} went from ${worst.base} to ${worst.head}.`}
      intro="A small Go server keeps every report in SQLite and draws allocs/op and B/op for each run. The check works without it."
    >
      <InView className={cn(card, "px-4 pb-4 pt-3 sm:px-6 sm:pb-5 sm:pt-4")}>
        <div className="view-wipe">
          <TrendChart points={trend} unit="allocs/op" startAt={worst.runId} />
        </div>
      </InView>
      <p className="mt-3 text-[13px] leading-[1.6] text-faint">
        allocs/op on each head commit of the demo. The filled points regressed against their base.
      </p>
      <Command
        className="mt-7"
        title="Start the server and add a repository"
        text={"docker compose up --build -d\ndocker compose run --rm server repo add your-name/your-repo"}
      />
      <p className={cn(body, "mt-5 text-[14px]")}>
        The check uploads only when you set ALLOCWATCH_SERVER_URL and give it a token. On Checks, that is a stored secret.{" "}
        <a className={cn(link, "underline")} href="history.html">
          Open the history page
        </a>
      </p>
    </Band>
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
    a: "proxy.golang.org, storage.googleapis.com, sum.golang.org, and vuln.go.dev, all on port 443. The report leaves the VM only if you run a server and allow its host.",
  },
];

function Questions() {
  return (
    <section className={cn(section, "lg:py-20")}>
      <h2 className={cn(h2, "lg:text-[30px]")}>Before it fails your first PR</h2>
      <dl className="mt-8 grid gap-7 sm:grid-cols-2 sm:gap-x-8 sm:gap-y-9 lg:grid-cols-3">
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
      ["GitHub", source],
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
        <Wordmark className="text-[clamp(44px,14.6vw,178px)] leading-none tracking-[-0.07em]" />
      </p>
      <p className="mt-6 border-t border-line py-5 text-[12px] text-faint">
        MIT license. Made by Atharva Mhaske. Not affiliated with or endorsed by Chainguard. Chainguard is a trademark of
        Chainguard, Inc.
      </p>
    </footer>
  );
}
