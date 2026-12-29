import type { Metadata } from "next";
import type { ReactNode } from "react";
import { cn } from "../lib/utils";
import { fontVariables } from "./fonts";
import "./globals.css";

export const metadata: Metadata = {
  description:
    "A check for Chainguard Checks that fails a pull request when Go benchmarks allocate more or tests leave goroutines running.",
  icons: "./favicon.svg",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className={cn(fontVariables)}>
      <body>{children}</body>
    </html>
  );
}
