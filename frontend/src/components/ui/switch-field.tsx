import { type ReactNode, useId } from "react";
import { cn } from "@/lib/utils";
import { FormField } from "./form";
import { Switch, type SwitchProps } from "./switch";
import { Tooltip } from "./tooltip";

export function SwitchList({ children }: { children: ReactNode }) {
  return (
    <div data-slot="switch-list" className="group divide-y divide-block-border">
      {children}
    </div>
  );
}

interface SwitchFieldProps
  extends Pick<SwitchProps, "checked" | "disabled" | "onCheckedChange"> {
  label: string;
  description?: ReactNode;
  extra?: ReactNode;
  /** Why the switch cannot be moved. It stays focusable, to be asked why. */
  lockedReason?: string;
  /** Smaller text, for fields that have a heading of their own above them. */
  compact?: boolean;
}

export function SwitchField({
  label,
  description,
  extra,
  lockedReason,
  compact,
  ...props
}: SwitchFieldProps) {
  const id = useId();
  const titleId = useId();
  const descriptionId = useId();
  const reasonId = useId();
  const describedBy = [description && descriptionId, lockedReason && reasonId]
    .filter(Boolean)
    .join(" ");

  return (
    <div
      data-slot="switch-field"
      className="flex items-start gap-2 group-data-[slot=switch-list]:flex-row-reverse group-data-[slot=switch-list]:gap-4 group-data-[slot=switch-list]:py-4"
    >
      <div
        className={cn("flex shrink-0 items-center", compact ? "h-5" : "h-6")}
      >
        <Tooltip content={lockedReason}>
          <Switch
            {...props}
            readOnly={lockedReason !== undefined}
            id={id}
            aria-labelledby={titleId}
            aria-describedby={describedBy || undefined}
          />
        </Tooltip>
        {lockedReason && (
          <span id={reasonId} className="sr-only">
            {lockedReason}
          </span>
        )}
      </div>
      <FormField
        className="min-w-0 flex-1 wrap-anywhere"
        title={
          <span
            className={
              compact ? "block text-sm font-medium" : "flex items-start gap-2"
            }
          >
            <label
              id={titleId}
              htmlFor={id}
              className={compact ? "mr-2" : undefined}
            >
              {label}
            </label>
            {compact && extra ? (
              <span className="inline-flex h-5 items-center gap-2 align-top">
                {extra}
              </span>
            ) : (
              extra
            )}
          </span>
        }
        description={
          typeof description === "string" ? (
            <label
              id={descriptionId}
              htmlFor={id}
              className={compact ? "mt-1 block text-xs" : undefined}
            >
              {description}
            </label>
          ) : description ? (
            <span id={descriptionId}>{description}</span>
          ) : undefined
        }
      />
    </div>
  );
}
