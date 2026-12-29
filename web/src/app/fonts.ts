import localFont from "next/font/local";

// The files come from npm, so a build never has to reach a font host.

const inter = localFont({
  variable: "--font-inter",
  src: [
    { path: "../../node_modules/@fontsource/inter/files/inter-latin-400-normal.woff2", weight: "400" },
    { path: "../../node_modules/@fontsource/inter/files/inter-latin-500-normal.woff2", weight: "500" },
  ],
});

const jetbrainsMono = localFont({
  variable: "--font-jetbrains-mono",
  preload: false,
  adjustFontFallback: false,
  src: [
    { path: "../../node_modules/@fontsource/jetbrains-mono/files/jetbrains-mono-latin-400-normal.woff2", weight: "400" },
    { path: "../../node_modules/@fontsource/jetbrains-mono/files/jetbrains-mono-latin-500-normal.woff2", weight: "500" },
  ],
});

const geistMono = localFont({
  variable: "--font-geist-mono",
  adjustFontFallback: false,
  src: [{ path: "../../node_modules/@fontsource/geist-mono/files/geist-mono-latin-500-normal.woff2", weight: "500" }],
});

export const fontVariables = [inter.variable, jetbrainsMono.variable, geistMono.variable];
