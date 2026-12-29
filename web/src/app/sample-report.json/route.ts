import sample from "../../sample-report.json";

export const dynamic = "force-static";

export function GET() {
  return new Response(JSON.stringify(sample, null, 2), { headers: { "Content-Type": "application/json" } });
}
