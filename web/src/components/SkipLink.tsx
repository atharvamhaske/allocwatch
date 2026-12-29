"use client";

export function SkipLink() {
  return (
    <a
      href="#main"
      onClick={(event) => {
        // The history page routes with the hash, so this moves focus without changing it.
        event.preventDefault();
        document.getElementById("main")?.focus();
      }}
      className="sr-only focus:not-sr-only focus:absolute focus:left-3 focus:top-3 focus:z-10 focus:rounded-lg focus:border focus:border-line focus:bg-paper focus:px-3 focus:py-2 focus:text-[13px] focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent"
    >
      Skip to content
    </a>
  );
}
