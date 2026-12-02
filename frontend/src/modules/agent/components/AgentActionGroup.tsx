import { cva, type VariantProps } from "class-variance-authority";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

const actionGroupVariants = cva(
  "flex w-full min-w-0 max-w-full flex-wrap items-center gap-2",
  {
    variants: {
      align: { start: "justify-start", end: "justify-end" },
    },
    defaultVariants: { align: "end" },
  }
);

export function AgentActionGroup({
  align,
  className,
  ...props
}: ComponentProps<"div"> & VariantProps<typeof actionGroupVariants>) {
  return (
    <div
      {...props}
      className={cn(actionGroupVariants({ align }), className)}
      data-agent-action-group
    />
  );
}
