import { body, pageTitle } from "../lib/styles";
import { cn } from "../lib/utils";
import { ButtonLink } from "./button";

export function Missing() {
  return (
    <section className="px-5 py-10 sm:px-11 sm:py-[60px]">
      <title>Not found · AllocWatch</title>
      <h1 className={pageTitle}>There is no page here.</h1>
      <p className={cn(body, "mt-4")}>The address may be cut short or out of date.</p>
      <ButtonLink href="./" variant="secondary" size="sm" className="mt-6">
        Go to the start page
      </ButtonLink>
    </section>
  );
}
