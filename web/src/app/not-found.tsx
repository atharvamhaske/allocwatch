import type { Metadata } from "next";
import { Missing } from "../components/Missing";
import { Shell } from "../components/ui";

export const metadata: Metadata = { title: "Not found · AllocWatch" };

export default function NotFound() {
  return (
    <Shell>
      <Missing />
    </Shell>
  );
}
