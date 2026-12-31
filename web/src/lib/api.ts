import { useCallback, useEffect, useState } from "react";
import type { Verdict } from "./report";

export type Run = {
  id: number;
  verdict: Verdict;
  baseSha: string;
  headSha: string;
  goVersion: string;
  generatedAt: string;
  receivedAt: string;
  benchmarks: number;
  regressed: number;
  leaked: number;
  /** Static analysis findings that are not on base. */
  findings: number;
};

export type Repo = { name: string; createdAt: string; runs: number; lastRun: Run | null };

export type RunPage = { runs: Run[]; next: number | null };

export type Benchmark = {
  package: string;
  name: string;
  runs: number;
  verdict: string;
  allocs: number | null;
  bytes: number | null;
};

type Pair = { base: number | null; head: number | null };

export type Point = { runId: number; headSha: string; verdict: string; allocs: Pair; bytes: Pair };

/** The page is open without an AllocWatch server behind it. */
export class NoServerError extends Error {
  constructor() {
    super("There is no AllocWatch server at this address.");
  }
}

/** The server answered, but it has nothing at this address. */
export class NotFoundError extends Error {
  constructor() {
    super("The server has nothing at this address.");
  }
}

export async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`./api/v1/${path}`, { signal, headers: { Accept: "application/json" } });
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") throw err;
    throw new Error("The server did not answer.");
  }
  // A proxy in front of a server that is restarting answers with its own HTML page.
  if (res.status >= 500) throw new Error(`The server answered ${res.status}.`);
  // A static host answers with its own HTML page.
  if (!res.headers.get("Content-Type")?.startsWith("application/json")) throw new NoServerError();
  const data: unknown = await res.json();
  if (res.status === 404) throw new NotFoundError();
  if (!res.ok) throw new Error(`The server answered ${res.status}.`);
  return data as T;
}

export type Remote<T> = { data: T | null; error: Error | null; stale: boolean; retry: () => void };

/**
 * Loads one API path. While a new path loads, data keeps the last answer and stale is true.
 * During a retry the last error stays, and a second failure is a new Error object.
 */
export function useRemote<T>(path: string | null): Remote<T> {
  const [state, setState] = useState<{ path: string | null; data: T | null; error: Error | null }>({
    path: null,
    data: null,
    error: null,
  });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (path == null) return;
    const abort = new AbortController();
    getJSON<T>(path, abort.signal).then(
      (data) => setState({ path, data, error: null }),
      (error: Error) => {
        if (!abort.signal.aborted) setState({ path, data: null, error });
      },
    );
    return () => abort.abort();
  }, [path, attempt]);

  const retry = useCallback(() => setAttempt((n) => n + 1), []);
  return { data: state.data, error: state.error, stale: state.path !== path, retry };
}
