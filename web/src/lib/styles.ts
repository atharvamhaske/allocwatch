import { cva } from "class-variance-authority";

// Class groups that repeat across pages. Colors, fonts, and easing come from
// tailwind.config.js.

export const focusRing =
  "focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-accent";

/** Goes with a transition on transform. */
export const press = "active:scale-[0.97] motion-reduce:active:scale-100";

export const link = [
  "rounded-sm text-ink underline-offset-4 transition-colors hover:text-accent hover:underline",
  focusRing,
].join(" ");

export const kicker = "text-[11px] uppercase tracking-[0.08em] text-faint";

export const h2 =
  "text-balance text-[27px] font-medium leading-[1.2] tracking-[-1.3px] text-ink sm:text-[34px]";

export const pageTitle =
  "text-balance font-display text-[clamp(30px,7.5vw,44px)] font-medium leading-[1.12] tracking-[-1.6px] text-ink outline-none";

export const body = "text-pretty text-[15px] leading-[1.8] text-muted";

export const section = "border-t border-line px-5 py-10 sm:px-11 sm:py-[60px]";

export const card = "rounded-xl border border-line bg-paper";

export const buttonVariants = cva(
  [
    "group inline-flex items-center justify-center gap-2 border font-medium tracking-[-0.15px]",
    "transition-[transform,background-color,border-color,color] duration-150 ease-out",
    press,
    focusRing,
    // A press already shows, so the phone's own tap flash and text selection only get in the way.
    "touch-manipulation select-none [-webkit-tap-highlight-color:transparent]",
    "disabled:pointer-events-none disabled:opacity-50",
  ],
  {
    variants: {
      variant: {
        primary: "border-accent-dark bg-accent text-paper hover:bg-accent-dark",
        secondary: "border-key-line bg-key text-key-text hover:border-key-line-hover hover:bg-key-hover",
        quiet: "border-transparent text-faint hover:bg-key-hover hover:text-ink",
      },
      size: {
        xs: "min-h-9 rounded-md px-2.5 text-[12px]",
        sm: "min-h-10 rounded-lg px-3 py-2 text-[13px]",
        lg: "min-h-12 rounded-xl px-[18px] py-3 text-[14px]",
      },
    },
    compoundVariants: [
      {
        variant: ["primary", "secondary"],
        className: "shadow-raised active:shadow-pressed",
      },
    ],
    defaultVariants: { variant: "primary", size: "lg" },
  },
);

export const fieldVariants = cva([
  "min-h-10 rounded-lg border border-line bg-paper px-3 text-[13px] text-ink placeholder:text-faint",
  // Safari on a phone zooms the page into a field with smaller text than this.
  "[@media(pointer:coarse)]:text-[16px]",
  "transition-colors hover:border-key-line",
  "outline-none focus-visible:border-accent focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-1 focus-visible:outline-accent",
]);
