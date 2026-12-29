"use client";

import { Command } from "../../components/Command";
import { Failure, HistoryPage } from "../../components/HistoryPage";
import { Loading, Notice, VerdictLabel } from "../../components/ui";
import { useRemote, type Repo } from "../../lib/api";
import { formatTime, plural } from "../../lib/format";
import { repoHref } from "../../lib/route";
import { focusRing } from "../../lib/styles";
import { cn } from "../../lib/utils";

export function RepoList() {
  const { data, error, retry } = useRemote<{ repos: Repo[] }>("repos");
  return (
    <HistoryPage title="Run history." intro="Every report the check uploaded, for each repository on this server.">
      {error ? (
        <Failure error={error} retry={retry} />
      ) : !data ? (
        <Loading what="repositories" />
      ) : data.repos.length === 0 ? (
        <Notice title="No repositories yet">
          <p>Add one to get its upload token. The check sends a report as soon as it has the token.</p>
          <Command
            className="mt-5"
            title="Add a repository"
            text="docker compose run --rm server repo add owner/name"
          />
        </Notice>
      ) : (
        <ul className="mt-8 border-b border-line">
          {data.repos.map((repo) => (
            <li key={repo.name} className="border-t border-line">
              <a
                href={repoHref(repo.name)}
                className={cn(
                  "group flex flex-col gap-1 rounded-sm py-4 sm:flex-row sm:items-baseline sm:justify-between sm:gap-6",
                  focusRing,
                )}
              >
                <span className="min-w-0 break-words font-mono text-[14px] text-ink underline-offset-4 transition-colors group-hover:text-accent group-hover:underline">
                  {repo.name}
                </span>
                <span className="flex shrink-0 items-baseline gap-5 text-[13px] text-faint">
                  {repo.lastRun ? (
                    <>
                      <span>{plural(repo.runs, "run")}</span>
                      <span>{formatTime(repo.lastRun.receivedAt)}</span>
                      <VerdictLabel verdict={repo.lastRun.verdict} />
                    </>
                  ) : (
                    "waiting for the first run"
                  )}
                </span>
              </a>
            </li>
          ))}
        </ul>
      )}
    </HistoryPage>
  );
}
