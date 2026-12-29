"use client";

import { useSearchParams } from "next/navigation";
import { useMemo } from "react";
import { Failure, HistoryPage } from "../../components/HistoryPage";
import { Missing } from "../../components/Missing";
import { ReportBody } from "../../components/ReportBody";
import { Loading } from "../../components/ui";
import { useRemote, type Run } from "../../lib/api";
import { toReport, type Report } from "../../lib/report";
import { apiPath, isRepo, repoHref } from "../../lib/route";
import { link } from "../../lib/styles";

export function RunView() {
  const query = useSearchParams();
  const repo = query.get("repo") ?? "";
  const id = Number(query.get("id"));
  if (!isRepo(repo) || !Number.isSafeInteger(id) || id < 1) return <Missing />;
  return (
    <>
      <title>{`Run ${id} · ${repo} · AllocWatch`}</title>
      <RunPage repo={repo} id={id} />
    </>
  );
}

function RunPage({ repo, id }: { repo: string; id: number }) {
  const { data, error, retry } = useRemote<Run & { report: unknown }>(apiPath(repo, `runs/${id}`));
  const opened = useMemo((): { report?: Report; problem?: Error } => {
    if (!data) return {};
    try {
      return { report: toReport(data.report) };
    } catch (err) {
      return { problem: err as Error };
    }
  }, [data]);

  const back = (
    <a className={link} href={repoHref(repo)}>
      {repo}
    </a>
  );
  const failed = error ?? opened.problem;
  if (failed) {
    return (
      <HistoryPage back={back} title={`Run ${id}`}>
        <Failure error={failed} retry={retry} />
      </HistoryPage>
    );
  }
  if (!opened.report) {
    return (
      <HistoryPage back={back} title={`Run ${id}`}>
        <Loading what="the report" />
      </HistoryPage>
    );
  }
  return (
    <>
      <div className="flex min-h-14 items-center gap-2 border-b border-line px-5 py-2 font-mono text-[12px] text-faint sm:px-11">
        <span className="min-w-0 truncate">{back}</span>
        <span aria-hidden>/</span>
        <span className="shrink-0">run {id}</span>
      </div>
      <ReportBody report={opened.report} />
    </>
  );
}
