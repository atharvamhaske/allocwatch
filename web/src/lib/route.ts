/** A page inside history.html, taken from the part of the address after the hash. */
export type Route =
  | { page: "history" }
  | { page: "repo"; repo: string }
  | { page: "run"; repo: string; id: number }
  | { page: "missing" };

export function parseRoute(hash: string): Route {
  if (!hash.startsWith("#/")) return { page: "history" };
  let parts: string[];
  try {
    parts = hash.slice(2).split("/").filter(Boolean).map(decodeURIComponent);
  } catch {
    return { page: "missing" };
  }
  if (parts.length === 0) return { page: "history" };
  const repo = `${parts[0]}/${parts[1]}`;
  if (parts.length === 2) return { page: "repo", repo };
  const id = Number(parts[3]);
  if (parts.length === 4 && parts[2] === "runs" && Number.isSafeInteger(id)) return { page: "run", repo, id };
  return { page: "missing" };
}

/** The current page for an address from before each page had its own file. */
export function movedTo(hash: string): string | null {
  const [path, query = ""] = hash.split("?");
  if (path === "#/report") return new URLSearchParams(query).has("sample") ? "sample.html" : "report.html";
  if (path === "#/history") return "history.html";
  if (path.startsWith("#/history/")) return `history.html#${path.slice("#/history".length)}`;
  return null;
}

function repoPath(repo: string): string {
  return repo.split("/").map(encodeURIComponent).join("/");
}

export function repoHref(repo: string): string {
  return `#/${repoPath(repo)}`;
}

export function runHref(repo: string, id: number): string {
  return `${repoHref(repo)}/runs/${id}`;
}

export function apiPath(repo: string, rest: string): string {
  return `repos/${repoPath(repo)}/${rest}`;
}
