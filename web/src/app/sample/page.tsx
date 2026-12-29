import type { Metadata } from "next";
import { ReportView } from "../../components/ReportView";
import { Shell } from "../../components/ui";
import { toReport } from "../../lib/report";
import sample from "../../sample-report.json";

export const metadata: Metadata = { title: "Sample report · AllocWatch" };

export default function SamplePage() {
  return (
    <Shell current="report">
      <ReportView initial={{ name: "sample-report.json", report: toReport(sample) }} />
    </Shell>
  );
}
