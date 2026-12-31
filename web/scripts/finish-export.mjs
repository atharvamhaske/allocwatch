// Runs after `next build` so the AllocWatch server can serve the export as it is.
//
// - The server's content policy blocks inline scripts, which is how Next.js
//   passes data to a page. The scripts of each page move into one file.
// - The server lets browsers keep everything under assets/ for good, so the
//   files with a hash in their name go there.
// - A host shows 404.html at any path, such as /a/b, where relative links break.
//   Its links start at the site root instead. It loses its scripts, because
//   Next.js only finds its files relative to the page, and it does not need them.
// - The font licenses ask that the license travels with the fonts, so each one
//   goes into font-licenses.txt.
import { createHash } from "node:crypto";
import { mkdir, readdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import path from "node:path";

const out = path.join(import.meta.dirname, "..", "dist");
const inlineScript = /<script(?![^>]*\ssrc=)[^>]*>([\s\S]*?)<\/script>/g;
const scripts = /<script[^>]*>[\s\S]*?<\/script>|<link[^>]*\sas="script"[^>]*>/g;
const blocked = /<style|<[^>]+\s(?:style|on[a-z]+)=/i;

await mkdir(path.join(out, "assets"));
await rename(path.join(out, "_next"), path.join(out, "assets", "_next"));

for (const file of await readdir(out)) {
  if (!file.endsWith(".html")) {
    // A copy of the start page for Next.js links. This app uses plain ones.
    if (file.endsWith(".txt")) await rm(path.join(out, file));
    continue;
  }
  const name = path.basename(file, ".html");
  await rm(path.join(out, name), { recursive: true, force: true });
  // The same page as 404.html, under the name Next.js uses for it.
  if (name === "_not-found") {
    await rm(path.join(out, file));
    continue;
  }

  const html = await readFile(path.join(out, file), "utf8");
  if (name === "404") {
    await writeFile(path.join(out, file), check(file, fromRoot(html.replace(scripts, ""))));
    continue;
  }
  const code = [...html.matchAll(inlineScript)].map(([, body]) => body).join(";\n");
  const hash = createHash("sha256").update(code).digest("hex").slice(0, 16);
  const script = `assets/${name}-${hash}.js`;
  const page = html.replace(inlineScript, "").replace("</body>", `<script src="./${script}" defer=""></script></body>`);

  check(file, page);
  await writeFile(path.join(out, script), code);
  await writeFile(path.join(out, file), page);
}

const fonts = path.join(import.meta.dirname, "..", "node_modules", "@fontsource");
const licenses = (await readdir(fonts)).map(async (font) => {
  const text = await readFile(path.join(fonts, font, "LICENSE"), "utf8");
  return `${font}\n\n${text.trim()}\n`;
});
await writeFile(path.join(out, "font-licenses.txt"), (await Promise.all(licenses)).join(`\n${"=".repeat(60)}\n\n`));

function fromRoot(html) {
  return html.replace(/(\s(?:href|src)=")(?![#/]|[a-z][a-z+.-]*:)(?:\.\/)?/gi, "$1/");
}

function check(file, page) {
  const problem = page.match(blocked);
  if (problem) throw new Error(`${file} has an inline style or handler that the content policy blocks: ${problem[0]}`);
  return page;
}
