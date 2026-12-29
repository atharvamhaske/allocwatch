import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const proxy = { "/api": "http://127.0.0.1:8080" };

export default defineConfig({
  base: "./",
  plugins: [react()],
  // The server's content policy allows files from its own origin only, so no
  // font may turn into a data: URL.
  build: { assetsInlineLimit: 0 },
  server: { proxy },
  preview: { proxy },
});
