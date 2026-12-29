import { Suspense } from "react";
import { Shell } from "../../components/ui";
import { RunView } from "./RunView";

// The title depends on the address, so RunView sets it. Next.js would put a
// title from the page's metadata back over that one.
export default function RunPage() {
  return (
    <Shell current="history">
      <Suspense>
        <RunView />
      </Suspense>
    </Shell>
  );
}
