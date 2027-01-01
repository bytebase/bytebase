import { Switch as BaseSwitch } from "@base-ui/react/switch";
import { cn } from "@/lib/utils";

type SwitchSize = "xs" | "sm" | "md" | "lg";

const SWITCH_SIZES: Record<SwitchSize, { root: string; thumb: string }> = {
  xs: {
    root: "h-3 w-5",
    thumb: "h-2 w-2 translate-x-0.5 data-[checked]:translate-x-[10px]",
  },
  sm: {
    root: "h-4 w-7",
    thumb: "h-3 w-3 translate-x-0.5 data-[checked]:translate-x-[14px]",
  },
  md: {
    root: "h-5 w-9",
    thumb: "h-4 w-4 translate-x-0.5 data-[checked]:translate-x-[18px]",
  },
  lg: {
    root: "h-6 w-11",
    thumb: "h-5 w-5 translate-x-0.5 data-[checked]:translate-x-[22px]",
  },
};

interface SwitchProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  disabled?: boolean;
  /** Cannot be moved, but keeps its place in the tab order. */
  readOnly?: boolean;
  className?: string;
  size?: SwitchSize;
  /** Visible label and accessible name for a standalone setting. */
  label?: string;
  /** Name the switch explicitly when the visible title is rendered separately. */
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
  id?: string;
}

function Switch({
  checked,
  onCheckedChange,
  disabled,
  readOnly,
  className,
  size = "md",
  label,
  id,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  "aria-describedby": ariaDescribedBy,
}: SwitchProps) {
  const sizeClasses = SWITCH_SIZES[size];

  const control = (
    <BaseSwitch.Root
      checked={checked}
      onCheckedChange={onCheckedChange}
      disabled={disabled}
      readOnly={readOnly}
      id={id}
      aria-label={ariaLabel ?? label}
      aria-labelledby={ariaLabelledBy}
      aria-describedby={ariaDescribedBy}
      className={cn(
        "relative inline-flex shrink-0 cursor-pointer items-center rounded-full transition-colors",
        sizeClasses.root,
        "bg-control-border not-data-[checked]:inset-ring not-data-[checked]:inset-ring-control-outline data-[checked]:bg-choice",
        "focus:outline-hidden focus-visible:ring-2 focus-visible:ring-indicator focus-visible:ring-offset-2 focus-visible:ring-offset-background",
        // Base UI exposes disabled state on a span, not a native button.
        "data-disabled:cursor-not-allowed data-disabled:data-[checked]:bg-choice/50 data-disabled:not-data-[checked]:opacity-50 data-disabled:[&>span]:bg-control-bg",
        "data-readonly:cursor-not-allowed data-readonly:data-[checked]:bg-choice/50 data-readonly:not-data-[checked]:opacity-50",
        className
      )}
    >
      <BaseSwitch.Thumb
        className={cn(
          "block rounded-full bg-background transition-transform data-[checked]:bg-choice-text not-data-[checked]:ring not-data-[checked]:ring-control-outline",
          sizeClasses.thumb
        )}
      />
    </BaseSwitch.Root>
  );

  if (!label) return control;

  return (
    <label className="inline-flex min-w-0 max-w-full items-start gap-2">
      <span className="inline-flex h-lh shrink-0 items-center">{control}</span>
      <span className="min-w-0 wrap-anywhere">{label}</span>
    </label>
  );
}

export type { SwitchProps };
export { Switch };
