import { createContext, type ReactNode, useContext, useId } from "react";
import { cn } from "@/lib/utils";
import { FormField } from "./form";
import { Switch, type SwitchProps } from "./switch";
import { Tooltip } from "./tooltip";

const InSwitchList = createContext(false);

export function SwitchList({ children }: { children: ReactNode }) {
  return (
    <InSwitchList value={true}>
      <div data-slot="switch-list" className="divide-y divide-block-border">
        {children}
      </div>
    </InSwitchList>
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
  const inList = useContext(InSwitchList);
  const id = useId();
  const titleId = useId();
  const descriptionId = useId();
  const reasonId = useId();
  const describedBy = [description && descriptionId, lockedReason && reasonId]
    .filter(Boolean)
    .join(" ");

  const descriptionClass = compact ? "mt-1 block text-xs" : undefined;

  const control = (
    <div className={cn("flex shrink-0 items-center", compact ? "h-5" : "h-6")}>
      <Tooltip content={lockedReason}>
        <Switch
          {...props}
          readOnly={Boolean(lockedReason)}
          // The list's own padding keeps this clear of the rows around it.
          className={cn(
            inList &&
              "pointer-coarse:before:absolute pointer-coarse:before:-inset-x-1 pointer-coarse:before:-inset-y-3"
          )}
          id={id}
          aria-labelledby={titleId}
          aria-describedby={describedBy || undefined}
        />
      </Tooltip>
    </div>
  );
  const text = (
    <div className="min-w-0 flex-1 wrap-anywhere">
      <FormField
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
            <label id={descriptionId} htmlFor={id} className={descriptionClass}>
              {description}
            </label>
          ) : description ? (
            <span id={descriptionId} className={descriptionClass}>
              {description}
            </span>
          ) : undefined
        }
      />
      {/* A finger cannot open the tooltip, so there it is always shown. */}
      {lockedReason && (
        <p
          id={reasonId}
          className="sr-only text-xs text-control-light pointer-coarse:not-sr-only pointer-coarse:mt-1"
        >
          {lockedReason}
        </p>
      )}
    </div>
  );

  // Keyboard focus follows the reading order, so the order is the document's.
  return (
    <div
      data-slot="switch-field"
      className={cn("flex items-start", inList ? "gap-4 py-4" : "gap-2")}
    >
      {inList ? text : control}
      {inList ? control : text}
    </div>
  );
}
