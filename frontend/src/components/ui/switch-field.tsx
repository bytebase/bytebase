import { type ReactNode, useId } from "react";
import { FormField } from "./form";
import { Switch, type SwitchProps } from "./switch";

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
}

export function SwitchField({
  label,
  description,
  extra,
  ...props
}: SwitchFieldProps) {
  const id = useId();
  const titleId = useId();
  const descriptionId = useId();

  return (
    <div
      data-slot="switch-field"
      className="flex items-start gap-2 group-data-[slot=switch-list]:flex-row-reverse group-data-[slot=switch-list]:gap-4 group-data-[slot=switch-list]:py-4"
    >
      <div className="flex h-6 shrink-0 items-center">
        <Switch
          {...props}
          id={id}
          aria-labelledby={titleId}
          aria-describedby={description ? descriptionId : undefined}
        />
      </div>
      <FormField
        className="min-w-0 flex-1 wrap-anywhere"
        title={
          <span className="flex items-start gap-2">
            <label id={titleId} htmlFor={id}>
              {label}
            </label>
            {extra}
          </span>
        }
        description={
          typeof description === "string" ? (
            <label id={descriptionId} htmlFor={id}>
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
