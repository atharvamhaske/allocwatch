import { readFile } from "node:fs/promises";
import path from "node:path";

export const dynamic = "force-static";

// Reads the file, because an import goes through the bundler and rounds some numbers.
export async function GET() {
  const file = await readFile(path.join(process.cwd(), "src", "sample-report.json"));
  return new Response(file, { headers: { "Content-Type": "application/json" } });
}
