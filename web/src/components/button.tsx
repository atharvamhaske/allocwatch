import { cva, type VariantProps } from "class-variance-authority";
import type { ButtonHTMLAttributes, AnchorHTMLAttributes } from "react";
import { cn } from "../lib/utils";

export const buttonVariants = cva(
  [
    "group inline-flex items-center justify-center gap-2 border font-medium tracking-[-0.15px]",
    "transition-[transform,background-color,border-color] duration-150 ease-out active:scale-[0.97]",
    "shadow-[inset_0_2px_1px_#ffffff40,inset_0_-3px_1px_#00000018,0_0_0_4px_#23232308,0_2px_3px_#17213a20,0_5px_10px_#17213a12]",
    "active:shadow-[inset_0_1px_3px_#00000024,inset_0_-1px_0_#ffffff20,0_0_0_4px_#23232308,0_1px_2px_#17213a12]",
    "focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-accent",
    "motion-reduce:transition-none motion-reduce:active:scale-100",
  ],
  {
    variants: {
      variant: {
        primary: "border-accent-dark bg-accent text-paper hover:bg-[#d9520b]",
        secondary:
          "border-[#c7c7c7] bg-[#f3f3f3] text-[#484848] hover:border-[#bdbdbd] hover:bg-[#eaeaea]",
      },
      size: {
        sm: "min-h-10 rounded-lg px-3 py-2 text-[13px]",
        lg: "min-h-12 rounded-xl px-[18px] py-3 text-[14px]",
      },
    },
    defaultVariants: { variant: "primary", size: "lg" },
  },
);

export type ButtonVariantProps = VariantProps<typeof buttonVariants>;

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & ButtonVariantProps;

export function Button({ className, variant, size, ...props }: ButtonProps) {
  return (
    <button
      className={cn(buttonVariants({ variant, size }), className)}
      {...props}
    />
  );
}

type ButtonLinkProps = AnchorHTMLAttributes<HTMLAnchorElement> &
  ButtonVariantProps;

export function ButtonLink({
  className,
  variant,
  size,
  ...props
}: ButtonLinkProps) {
  return (
    <a className={cn(buttonVariants({ variant, size }), className)} {...props} />
  );
}
