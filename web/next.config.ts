import type { NextConfig } from "next";
import { PHASE_DEVELOPMENT_SERVER } from "next/constants";

const shared: NextConfig = {
  // Both options stop `next dev` from writing an AGENTS.md into the repo.
  agentRules: false,
  experimental: { agentUpgrade: false },
};

export default function config(phase: string): NextConfig {
  if (phase === PHASE_DEVELOPMENT_SERVER) {
    return {
      ...shared,
      rewrites: async () => [
        // Links point at the exported files, such as report.html.
        { source: "/:page(report|sample|history).html", destination: "/:page" },
        { source: "/api/:path*", destination: "http://127.0.0.1:8080/api/:path*" },
      ],
    };
  }
  return {
    ...shared,
    output: "export",
    distDir: "dist",
    // Relative, so the export also works under a sub path. finish-export.mjs
    // moves the files to match.
    assetPrefix: "./assets",
  };
}
