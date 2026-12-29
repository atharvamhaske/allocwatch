// Every page is a file, so a link names the file and works on any static host.

function repoPath(repo: string): string {
  return repo.split("/").map(encodeURIComponent).join("/");
}

/** The names the server accepts. A name such as "a/.." would reach another API path. */
export function isRepo(name: string): boolean {
  return /^[A-Za-z0-9][A-Za-z0-9-]{0,38}\/[A-Za-z0-9_-][A-Za-z0-9_.-]{0,99}$/.test(name);
}

export function repoHref(repo: string): string {
  return `repo.html?name=${repoPath(repo)}`;
}

export function runHref(repo: string, id: number): string {
  return `run.html?repo=${repoPath(repo)}&id=${id}`;
}

export function apiPath(repo: string, rest: string): string {
  return `repos/${repoPath(repo)}/${rest}`;
}

/** The current page for an address from when the whole app was one file. */
export function movedTo(hash: string): string | null {
  const [path, query = ""] = hash.split("?");
  if (path === "#/report") return new URLSearchParams(query).has("sample") ? "sample.html" : "report.html";
  if (path === "#/history") return "history.html";
  const [, repo, id] = path.match(/^#\/history\/([^/]+\/[^/]+)(?:\/runs\/(\d+))?$/) ?? [];
  if (!repo) return null;
  return id ? `run.html?repo=${repo}&id=${id}` : `repo.html?name=${repo}`;
}
