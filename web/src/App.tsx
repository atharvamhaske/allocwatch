import { useEffect, useState } from "react";
import { Landing } from "./pages/Landing";
import { ReportView } from "./pages/ReportView";

function routeFromHash(): "landing" | "report" {
  return window.location.hash.startsWith("#/report") ? "report" : "landing";
}

export default function App() {
  const [route, setRoute] = useState(routeFromHash);

  useEffect(() => {
    const onHash = () => setRoute(routeFromHash());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  return route === "report" ? <ReportView /> : <Landing />;
}
