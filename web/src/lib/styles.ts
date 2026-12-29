import { cva } from "class-variance-authority";

// Class groups that repeat across pages. Colors, fonts, and easing come from
// tailwind.config.js.

export const focusRing =
  "focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-accent";

export const link = [
  "rounded-sm text-ink underline-offset-4 transition-colors duration-150 ease-out hover:text-accent-dark hover:underline",
  focusRing,
].join(" ");

export const kicker = "text-[10px] uppercase tracking-[0.08em] text-kicker";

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
    "transition-[transform,background-color,border-color,color] duration-150 ease-out active:scale-[0.97]",
    focusRing,
    "disabled:pointer-events-none disabled:opacity-50",
    "motion-reduce:active:scale-100",
  ],
  {
    variants: {
      variant: {
        primary: "border-accent-dark bg-accent text-paper hover:bg-accent-hover",
        secondary: "border-key-line bg-key text-key-text hover:border-key-line-hover hover:bg-key-hover",
        quiet: "border-transparent text-faint hover:bg-key hover:text-ink",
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
        className: [
          "shadow-[inset_0_2px_1px_#ffffff40,inset_0_-3px_1px_#00000018,0_0_0_4px_#23232308,0_2px_3px_#17213a20,0_5px_10px_#17213a12]",
          "active:shadow-[inset_0_1px_3px_#00000024,inset_0_-1px_0_#ffffff20,0_0_0_4px_#23232308,0_1px_2px_#17213a12]",
        ],
      },
    ],
    defaultVariants: { variant: "primary", size: "lg" },
  },
);

export const fieldVariants = cva([
  "min-h-10 rounded-lg border border-line bg-paper px-3 text-[13px] text-ink placeholder:text-faint",
  "transition-colors duration-150 ease-out hover:border-key-line",
  "outline-none focus-visible:border-accent focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-mark",
]);
