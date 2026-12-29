import { useEffect, useRef, useState } from "react";
import { ButtonLink } from "./components/button";
import { Shell } from "./components/ui";
import { parseRoute, type Route } from "./lib/route";
import { body, pageTitle } from "./lib/styles";
import { cn } from "./lib/utils";
import { HistoryPage, RepoPage, RunDetailPage } from "./pages/History";
import { Landing } from "./pages/Landing";
import { ReportView } from "./pages/ReportView";

function titleOf(route: Route): string {
  switch (route.page) {
    case "report":
      return "Report · AllocWatch";
    case "history":
      return "History · AllocWatch";
    case "repo":
      return `${route.repo} · AllocWatch`;
    case "run":
      return `Run ${route.id} · ${route.repo} · AllocWatch`;
    case "missing":
      return "Not found · AllocWatch";
    case "landing":
      return "AllocWatch: catch Go allocation regressions before merge";
  }
}

export default function App() {
  const [hash, setHash] = useState(() => window.location.hash);
  const first = useRef(true);
  const route = parseRoute(hash);
  // A jump inside the landing page is the browser's own scroll, not a new page.
  const key = route.page === "landing" ? "landing" : hash;
  const anchor = route.page === "landing" ? route.anchor : "";

  useEffect(() => {
    const onHash = () => setHash(window.location.hash);
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  const title = titleOf(route);
  useEffect(() => {
    document.title = title;
  }, [title]);

  useEffect(() => {
    const target = anchor ? document.getElementById(anchor) : null;
    if (first.current) {
      first.current = false;
      target?.scrollIntoView();
      return;
    }
    if (target) target.scrollIntoView();
    else window.scrollTo(0, 0);
    document.getElementById("main")?.focus({ preventScroll: true });
    // The anchor belongs to the page that just opened. Later anchors scroll on their own.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  const inHistory = route.page === "history" || route.page === "repo" || route.page === "run";
  return <Shell current={inHistory ? "history" : route.page}>{pageFor(route, key)}</Shell>;
}

function pageFor(route: Route, key: string) {
  switch (route.page) {
    case "landing":
      return <Landing />;
    case "report":
      return <ReportView key={key} startWithSample={route.sample} />;
    case "history":
      return <HistoryPage />;
    case "repo":
      return <RepoPage key={key} repo={route.repo} />;
    case "run":
      return <RunDetailPage key={key} repo={route.repo} id={route.id} />;
    case "missing":
      return (
        <section className="px-5 py-10 sm:px-11 sm:py-[60px]">
          <h1 className={pageTitle}>There is no page here.</h1>
          <p className={cn(body, "mt-4")}>The address may be cut short or out of date.</p>
          <ButtonLink href="#/" variant="secondary" size="sm" className="mt-6">
            Go to the start page
          </ButtonLink>
        </section>
      );
  }
}
