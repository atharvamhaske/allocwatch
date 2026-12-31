import { body, pageTitle } from "../lib/styles";
import { cn } from "../lib/utils";
import { ButtonLink } from "./button";

const enter = "animate-fade-up motion-reduce:animate-fade";

export function Missing() {
  return (
    <section className="px-5 py-10 sm:px-11 sm:py-[60px]">
      <title>Not found · AllocWatch</title>
      <h1 className={cn(pageTitle, enter)}>There is no page here.</h1>
      <p className={cn(body, "mt-4 [animation-delay:50ms] motion-reduce:[animation-delay:0ms]", enter)}>
        The address may be cut short or out of date.
      </p>
      <div className={cn("mt-6 [animation-delay:80ms] motion-reduce:[animation-delay:0ms]", enter)}>
        <ButtonLink href="./" variant="secondary" size="sm">
          Go to the start page
        </ButtonLink>
      </div>
    </section>
  );
}
