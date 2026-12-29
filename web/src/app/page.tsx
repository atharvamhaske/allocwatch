import type { Metadata } from "next";
import type { ReactNode } from "react";
import { Arrow, ButtonLink } from "../components/button";
import { Command } from "../components/Command";
import { MetricBars } from "../components/MetricBars";
import { OldAddress } from "../components/OldAddress";
import { TrendChart } from "../components/TrendChart";
import { Section, Shell, VerdictLabel, Wordmark } from "../components/ui";
import { formatChange, formatNumber } from "../lib/format";
import { toReport } from "../lib/report";
import { body, card, h2, kicker, link, section } from "../lib/styles";
import { cn } from "../lib/utils";
import history from "../sample-history.json";
import sampleJSON from "../sample-report.json";
import { openRunde } from "./hero-font";

export const metadata: Metadata = { title: "AllocWatch: catch Go allocation regressions before merge" };

// Both files are real output: one run of the check, and the server's answer for
// eight runs on the demo handler.
const sample = toReport(sampleJSON);
const regressed = sample.benchmarks.find((row) => row.verdict === "regressed");
const leaked = sample.leaks.find((row) => row.verdict === "leaked");
const found = sample.findings.find((row) => row.status === "new");
const trend = history.points.map((p) => ({ runId: p.runId, headSha: p.headSha, verdict: p.verdict, ...p.allocs }));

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
        <p className={cn(kicker, enter)}>A Go check for Chainguard® Checks</p>
        <h1
          className={cn(
            "mt-4 text-balance font-round text-[clamp(36px,9.4vw,60px)] font-semibold leading-[1.08] tracking-[-0.03em] text-ink [animation-delay:50ms]",
            enter,
          )}
        >
          Allocation regressions,{" "}
          <span className="bg-[linear-gradient(theme(colors.mark),theme(colors.mark))] bg-[length:100%_72%] bg-[position:left_72%] bg-no-repeat">
            caught
          </span>{" "}
          before merge.
        </h1>
        <p
          className={cn(
            "mx-auto mt-5 max-w-[540px] text-pretty text-[16px] leading-[1.8] text-muted [animation-delay:100ms]",
            enter,
          )}
        >
          AllocWatch runs your Go benchmarks on the base commit and on the pull request. If they allocate more, or a
          test leaves a goroutine running, the check fails and names the line.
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
            See a failed report
          </ButtonLink>
        </div>
      </div>
      <ResultCard className={cn("mt-12 [animation-delay:200ms]", enter)} />
    </section>
  );
}

function ResultCard({ className }: { className?: string }) {
  if (!regressed || !leaked) return null;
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
          <Result place={`${regressed.file}:${regressed.line}`}>allocates more</Result>
          <Result place={`${leaked.file}:${leaked.line}`}>
            leaves {leaked.headDelta} goroutine{leaked.headDelta === 1 ? "" : "s"} running
          </Result>
          {found ? (
            <Result place={`${found.file}:${found.line}`}>
              is new to {found.analyzer} ({found.rule})
            </Result>
          ) : null}
        </dl>
      </div>
      <figcaption className="mt-3 text-center text-[13px] leading-[1.6] text-faint">
        A real run on the demo in this repo. The pull request adds a copy, a Sprintf, and a goroutine that never ends.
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
  [
    "Find",
    "It looks for benchmarks and tests in every Go module in the repo. If there is no module, it says so and passes.",
  ],
  [
    "Run",
    "It runs them on both commits, on the same machine, and takes the median of five runs of each benchmark.",
  ],
  [
    "Decide",
    "It fails on a rise that clears both gates, or on a goroutine or a static analysis finding that base does not have.",
  ],
];

// The defaults from .chainguard/ci.yaml, applied to a few cases.
const gate = {
  "allocs/op": { pct: 10, min: 1 },
  "B/op": { pct: 10, min: 64 },
};
const cases: { unit: keyof typeof gate; base: number; head: number; why: string }[] = [
  { unit: "allocs/op", base: 9, head: 10, why: "Past both gates" },
  { unit: "allocs/op", base: 400, head: 420, why: "Under 10%" },
  { unit: "B/op", base: 120, head: 160, why: "Under 64 bytes" },
  { unit: "allocs/op", base: 0, head: 1, why: "Zero is a promise" },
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
      title="Counts decide."
      accent="Time never does."
      intro="A shared runner makes ns/op jump around, so the report shows it and the check ignores it. Allocation counts barely move between runs, so a rise in them is worth stopping for."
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
      <h3 className="mt-12 text-[16px] font-medium text-ink">A rise has to clear a percentage and a minimum</h3>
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
      <h3 className="mt-12 text-[16px] font-medium text-ink">Static analysis counts only what is new</h3>
      <p className="mt-2 max-w-[600px] text-pretty text-[14px] leading-[1.7] text-muted">
        The check also runs go vet, staticcheck, govulncheck, go mod tidy, and the race detector on both commits. A
        finding that base already has stays in the report and does not fail the check.
      </p>
    </Section>
  );
}

const installSteps = [
  {
    title: "Copy two folders",
    text: "Run this from a clone of AllocWatch. If your repo already has a .chainguard/ci.yaml, add the allocwatch check to it by hand instead.",
    command: "cp -r .chainguard allocwatch /path/to/your-repo/",
  },
  {
    title: "Check the config",
    text: "The Chainguard CLI reads it and lists the check. There is nothing to fill in.",
    command: "chainctl checks validate .",
  },
  {
    title: "Try it before you push",
    text: "Compares your last commit with the one before it. Both have to be committed.",
    command: "CHAINGUARD_BASE_REVISION=$(git rev-parse HEAD^) bash allocwatch/run.sh",
  },
];

function Install() {
  return (
    <Section id="install" label="Install" title="Copy it in." accent="Keep the defaults.">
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
  if (!regressed) return null;
  return (
    <Section
      label="After a failure"
      title="It names the function,"
      accent="not only the benchmark."
      intro="The check profiles a regressed benchmark on both commits and subtracts one from the other. What is left is the new allocations, by function."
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
        Then read the profile with <code className="font-mono text-[13px] text-ink">go tool pprof</code>, or with{" "}
        <a className={cn(link, "underline")} href="https://gofunc.xyz">
          gofunc
        </a>
        . If you use gofunc, the report also has the command and the MCP call that a coding agent needs. The check
        never requires it.
      </p>
    </Section>
  );
}

function History() {
  return (
    <Section
      label="History, if you want it"
      title="One run tells you what broke."
      accent="Eight show you when."
      intro="Run the small Go server and the check sends each report to it. SQLite keeps the runs, and this same page draws them."
    >
      <div className={cn(card, "mt-8 px-4 pb-4 pt-3 sm:px-6 sm:pb-5 sm:pt-4")}>
        <TrendChart points={trend} unit="allocs/op" />
      </div>
      <p className="mt-3 text-[13px] leading-[1.6] text-faint">
        {history.benchmark} over eight commits to the demo handler. It regressed at the filled points.
      </p>
      <Command className="mt-7" title="Start the server" text="docker compose up --build" />
      <p className={cn(body, "mt-5 text-[14px]")}>
        The upload is off until you set an address and a token.{" "}
        <a className={cn(link, "underline")} href="history.html">
          Open the history page
        </a>
      </p>
    </Section>
  );
}

const questions = [
  {
    q: "Will it block a pull request that is only slower?",
    a: "No. ns/op is in the report and never changes the result.",
  },
  {
    q: "What if the repo has no benchmarks?",
    a: "There are no allocations to compare, but the goroutine check and static analysis still run. A repo without a Go module is skipped and passes.",
  },
  {
    q: "Can I loosen it?",
    a: "Yes. The percentages, the minimums, the goroutines a test may leave, and a switch for each analyzer are variables at the top of .chainguard/ci.yaml. Set advisory: true to report without blocking.",
  },
  {
    q: "Does my code go anywhere?",
    a: "No. The check may only reach the Go module proxy, the checksum database, and the Go vulnerability database. The report page reads the file in your browser. Reports leave the check only if you run a server and allow its host.",
  },
];

function Questions() {
  return (
    <section className={section}>
      <h2 className={h2}>Before you turn it on</h2>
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
            Your next pull request
            <span className="block text-accent">could be the first one checked.</span>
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
