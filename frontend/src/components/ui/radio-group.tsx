import { Radio } from "@base-ui/react/radio";
import { RadioGroup as BaseRadioGroup } from "@base-ui/react/radio-group";
import { useId } from "react";
import { cn } from "@/lib/utils";

function RadioGroup({
  className,
  ...props
}: React.ComponentProps<typeof BaseRadioGroup>) {
  return (
    <BaseRadioGroup
      className={cn("flex flex-wrap items-start gap-x-6 gap-y-2", className)}
      {...props}
    />
  );
}

function RadioGroupItem({
  children,
  className,
  contentClassName,
  card = false,
  description,
  "aria-describedby": describedBy,
  disabled,
  radioClassName,
  value,
  ...props
}: React.ComponentProps<typeof Radio.Root> & {
  children?: React.ReactNode;
  contentClassName?: string;
  description?: React.ReactNode;
  card?: boolean;
  radioClassName?: string;
}) {
  const titleId = useId();
  const descriptionId = useId();
  return (
    <label
      className={cn(
        "flex min-w-0 items-start gap-x-2 cursor-pointer has-[>[data-disabled]]:cursor-not-allowed",
        card && [
          "rounded-sm border border-control-border p-3 select-none",
          "has-[>[data-checked]]:border-indicator has-[>[data-checked]]:bg-selected",
          "has-[>[data-disabled]]:opacity-60 has-[>[role=radio]:not([data-disabled]):not([data-checked])]:hover:bg-control-bg",
          "has-[>[role=radio]:focus-visible]:outline-2 has-[>[role=radio]:focus-visible]:outline-offset-2 has-[>[role=radio]:focus-visible]:outline-indicator",
        ],
        className
      )}
    >
      <Radio.Root
        value={value}
        disabled={disabled}
        // Base UI otherwise assigns the roving tab stop to a checked,
        // disabled item before considering the first enabled option.
        {...(disabled ? { "data-composite-item-active": undefined } : {})}
        aria-labelledby={
          description && !props["aria-label"] ? titleId : undefined
        }
        aria-describedby={
          description
            ? [describedBy, descriptionId].filter(Boolean).join(" ")
            : describedBy
        }
        className={cn(
          "mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full border border-control-outline",
          "data-[checked]:border-indicator data-[checked]:border-[5px]",
          "focus:outline-hidden",
          !card &&
            "focus-visible:ring-2 focus-visible:ring-indicator focus-visible:ring-offset-2 focus-visible:ring-offset-background",
          // Root renders a span, which `:disabled` cannot match. `data-disabled:`
          // is the convention this directory already uses (see checkbox.tsx).
          "data-disabled:cursor-not-allowed data-disabled:opacity-50",
          radioClassName
        )}
        {...props}
      />
      {children && (
        <div className={cn("min-w-0 text-sm wrap-anywhere", contentClassName)}>
          {description ? (
            <>
              <div id={titleId} className="font-medium text-main">
                {children}
              </div>
              <div
                id={descriptionId}
                className="mt-1 text-xs text-control-light"
              >
                {description}
              </div>
            </>
          ) : (
            children
          )}
        </div>
      )}
    </label>
  );
}

export { RadioGroup, RadioGroupItem };
