"use client";

import { Fragment, useState, type ReactNode } from "react";
import { NoServerError, NotFoundError } from "../lib/api";
import { body, pageTitle } from "../lib/styles";
import { cn } from "../lib/utils";
import { Button, ButtonLink } from "./button";
import { Command } from "./Command";
import { Notice } from "./ui";

export function HistoryPage({ back, title, intro, children }: { back?: ReactNode; title: ReactNode; intro?: ReactNode; children?: ReactNode }) {
  return (
    <section className="px-5 pb-10 pt-10 sm:px-11 sm:pb-[60px] sm:pt-[60px]">
      {back ? <p className="mb-4 text-[13px]">{back}</p> : null}
      <h1 className={cn(pageTitle, "break-words")}>{title}</h1>
      {intro ? <p className={cn(body, "mt-4 max-w-[560px]")}>{intro}</p> : null}
      {children}
    </section>
  );
}

/** Lets a long name break after a separator instead of inside a word. */
export function RepoName({ repo }: { repo: string }) {
  return repo.split(/(?<=[/._])/).map((part, i) => (
    <Fragment key={i}>
      {i > 0 ? <wbr /> : null}
      {part}
    </Fragment>
  ));
}

export function Failure({ error, retry }: { error: Error; retry: () => void }) {
  return (
    <div className="animate-fade">
      <FailureNotice error={error} retry={retry} />
    </div>
  );
}

function FailureNotice({ error, retry }: { error: Error; retry: () => void }) {
  const [retried, setRetried] = useState<Error | null>(null);
  if (error instanceof NoServerError) {
    return (
      <Notice
        title="History needs the AllocWatch server"
        action={
          <ButtonLink href="report.html" variant="secondary" size="sm">
            Open a report file instead
          </ButtonLink>
        }
      >
        <p>
          This page is running without one. Report files still open here, because that part needs no server. To keep
          every run, start the server from the repository, then open http://127.0.0.1:8080.
        </p>
        <Command className="mt-5" title="Start the server" text="docker compose up --build" />
      </Notice>
    );
  }
  if (error instanceof NotFoundError) {
    return (
      <Notice
        title="The server does not have this"
        action={
          <ButtonLink href="history.html" variant="secondary" size="sm">
            See all repositories
          </ButtonLink>
        }
      >
        <p role="alert">The address may be cut short, or it may belong to another server.</p>
      </Notice>
    );
  }
  return (
    <Notice
      title="This did not load"
      action={
        <Button
          variant="secondary"
          size="sm"
          onClick={() => {
            setRetried(error);
            retry();
          }}
        >
          Try again
        </Button>
      }
    >
      <p role="alert">{retried === error ? "Trying again." : error.message}</p>
    </Notice>
  );
}
