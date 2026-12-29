import type { Metadata } from "next";
import { ReportView } from "../../components/ReportView";
import { Shell } from "../../components/ui";

export const metadata: Metadata = { title: "Report · AllocWatch" };

export default function ReportPage() {
  return (
    <Shell current="report">
      <ReportView />
    </Shell>
  );
}
