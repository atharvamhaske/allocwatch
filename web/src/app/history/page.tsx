import { Shell } from "../../components/ui";
import { HistoryView } from "./HistoryView";

export default function HistoryPage() {
  return (
    <Shell current="history">
      <HistoryView />
    </Shell>
  );
}
