// The site is static. Paths under /api/ go to the AllocWatch server named by
// BACKEND_ORIGIN, so the browser sees one origin and needs no CORS. With
// BACKEND_ORIGIN unset, they get the static 404 page, which the app shows as
// "no server".
const worker = {
  async fetch(request, env) {
    const url = new URL(request.url);
    const origin = backend(env.BACKEND_ORIGIN);
    if (!origin || !url.pathname.startsWith("/api/")) return env.ASSETS.fetch(request);

    const target = new URL(url.pathname + url.search, origin);
    const headers = new Headers(request.headers);
    headers.delete("Host");
    headers.delete("Cookie");
    try {
      return await fetch(target, {
        method: request.method,
        headers,
        body: request.method === "GET" || request.method === "HEAD" ? undefined : request.body,
        redirect: "manual",
      });
    } catch {
      return Response.json({ error: "the AllocWatch server did not answer" }, { status: 502 });
    }
  },
};

export default worker;

// Only a bare https origin is used, so a bad value cannot send requests elsewhere.
function backend(value) {
  if (!value) return null;
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.pathname !== "/" || url.search || url.username) return null;
    return url.origin;
  } catch {
    return null;
  }
}
