import { cva, type VariantProps } from "class-variance-authority";
import type { ComponentProps } from "react";
import { typography } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";

const badgeVariants = cva(
  [
    "inline-flex max-w-full items-center gap-x-1 wrap-anywhere tabular-nums rounded-xs border border-transparent",
    typography.groupLabel,
  ],
  {
    variants: {
      size: {
        xs: "px-1.5 py-0.5",
        sm: "h-7 px-2",
      },
      variant: {
        default: "bg-control-bg-hover text-control",
        outline: "border-control-border text-control normal-nums",
        secondary: "bg-accent/10 text-accent",
        destructive: "bg-error/10 text-error",
        warning: "bg-warning/10 text-warning",
        success: "bg-success/10 text-success",
        // A state someone must act on, kept readable on any surface.
        attention: "border-warning bg-background text-warning-hover",
      },
    },
    defaultVariants: {
      size: "xs",
      variant: "default",
    },
  }
);

type BadgeProps = ComponentProps<"span"> & VariantProps<typeof badgeVariants>;

function Badge({ className, size, variant, ...props }: BadgeProps) {
  return (
    <span
      className={cn(badgeVariants({ size, variant, className }))}
      {...props}
    />
  );
}

export type { BadgeProps };
export { Badge, badgeVariants };
