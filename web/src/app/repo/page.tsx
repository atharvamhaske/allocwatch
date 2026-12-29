import { Suspense } from "react";
import { Shell } from "../../components/ui";
import { RepoView } from "./RepoView";

// The title depends on the address, so RepoView sets it. Next.js would put a
// title from the page's metadata back over that one.
export default function RepoPage() {
  return (
    <Shell current="history">
      <Suspense>
        <RepoView />
      </Suspense>
    </Shell>
  );
}
