import type { Metadata } from "next";
import { Shell } from "../../components/ui";
import { RepoList } from "./RepoList";

export const metadata: Metadata = { title: "History · AllocWatch" };

export default function HistoryPage() {
  return (
    <Shell current="history">
      <RepoList />
    </Shell>
  );
}
