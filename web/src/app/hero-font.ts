import localFont from "next/font/local";

// Only the landing page imports this file, so only the landing page preloads the font.
export const openRunde = localFont({
  variable: "--font-open-runde",
  display: "swap",
  src: [{ path: "../../node_modules/@fontsource/open-runde/files/open-runde-latin-600-normal.woff2", weight: "600" }],
});
