export type Route =
  | { page: "landing"; anchor: string }
  | { page: "report"; sample: boolean }
  | { page: "history" }
  | { page: "repo"; repo: string }
  | { page: "run"; repo: string; id: number }
  | { page: "missing" };

export function parseRoute(hash: string): Route {
  if (!hash.startsWith("#/")) return { page: "landing", anchor: hash.slice(1) };
  const [path, query = ""] = hash.slice(2).split("?");
  let parts: string[];
  try {
    parts = path.split("/").filter(Boolean).map(decodeURIComponent);
  } catch {
    return { page: "missing" };
  }
  if (parts.length === 0) return { page: "landing", anchor: "" };
  if (parts[0] === "report" && parts.length === 1) {
    return { page: "report", sample: new URLSearchParams(query).has("sample") };
  }
  if (parts[0] === "history") {
    if (parts.length === 1) return { page: "history" };
    const repo = `${parts[1]}/${parts[2]}`;
    if (parts.length === 3) return { page: "repo", repo };
    const id = Number(parts[4]);
    if (parts.length === 5 && parts[3] === "runs" && Number.isSafeInteger(id)) return { page: "run", repo, id };
  }
  return { page: "missing" };
}

function repoPath(repo: string): string {
  return repo.split("/").map(encodeURIComponent).join("/");
}

export function repoHref(repo: string): string {
  return `#/history/${repoPath(repo)}`;
}

export function runHref(repo: string, id: number): string {
  return `${repoHref(repo)}/runs/${id}`;
}

export function apiPath(repo: string, rest: string): string {
  return `repos/${repoPath(repo)}/${rest}`;
}
