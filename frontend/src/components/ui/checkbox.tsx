import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import { Check, Minus } from "lucide-react";
import type * as React from "react";
import { cn } from "@/lib/utils";

type CheckboxSize = "sm" | "md";

const ROOT_SIZE: Record<CheckboxSize, string> = {
  sm: "size-3.5",
  md: "size-4",
};

const ICON_SIZE: Record<CheckboxSize, string> = {
  sm: "size-2.5",
  md: "size-3",
};

interface CheckboxProps
  extends Omit<
    React.ComponentProps<typeof BaseCheckbox.Root>,
    "checked" | "onCheckedChange" | "className" | "children"
  > {
  checked: boolean | "indeterminate";
  onCheckedChange?: (checked: boolean) => void;
  size?: CheckboxSize;
  className?: string;
}

function Checkbox({
  checked,
  onCheckedChange,
  onClick,
  size = "md",
  className,
  ...rootProps
}: CheckboxProps) {
  const baseChecked = checked === "indeterminate" ? false : checked;
  const indeterminate = checked === "indeterminate";

  const root = (
    <BaseCheckbox.Root
      {...rootProps}
      checked={baseChecked}
      indeterminate={indeterminate}
      onCheckedChange={(value) => onCheckedChange?.(value)}
      className={cn(
        "inline-flex shrink-0 cursor-pointer items-center justify-center align-middle rounded-xs border-2 bg-background transition-colors",
        ROOT_SIZE[size],
        "border-control-outline not-data-disabled:not-data-[checked]:not-data-[indeterminate]:hover:border-indicator",
        "data-[checked]:bg-choice data-[checked]:border-choice",
        "data-[indeterminate]:bg-choice data-[indeterminate]:border-choice",
        "focus:outline-hidden focus-visible:ring-2 focus-visible:ring-indicator focus-visible:ring-offset-2 focus-visible:ring-offset-background",
        "data-disabled:cursor-not-allowed data-disabled:[&>span]:text-background",
        // Base UI exposes disabled state on a span, so :disabled won't match.
        "data-disabled:data-[checked]:bg-control-light data-disabled:data-[checked]:border-control-light",
        "data-disabled:data-[indeterminate]:bg-control-light data-disabled:data-[indeterminate]:border-control-light",
        "data-disabled:not-data-[checked]:not-data-[indeterminate]:opacity-50",
        !onClick && className
      )}
    >
      <BaseCheckbox.Indicator className="flex items-center justify-center text-choice-text">
        {indeterminate ? (
          <Minus className={ICON_SIZE[size]} />
        ) : (
          <Check className={ICON_SIZE[size]} />
        )}
      </BaseCheckbox.Indicator>
    </BaseCheckbox.Root>
  );

  if (!onClick) return root;

  return (
    <span
      className={cn("inline-flex align-middle", className)}
      onClick={onClick}
    >
      {root}
    </span>
  );
}

export type { CheckboxProps, CheckboxSize };

function CheckboxLabel({
  children,
  ...props
}: CheckboxProps & { children: React.ReactNode }) {
  return (
    <label className="flex min-w-0 cursor-pointer items-start gap-2 text-sm has-[[data-disabled]]:cursor-not-allowed">
      <Checkbox {...props} className={cn("mt-0.5", props.className)} />
      <span className="min-w-0 wrap-anywhere">{children}</span>
    </label>
  );
}

export { Checkbox, CheckboxLabel };
