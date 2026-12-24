import { type ReactNode, useId } from "react";
import { useTranslation } from "react-i18next";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";

interface SwitchRowProps {
  title: string;
  description?: ReactNode;
  // Facts below the description, such as what the setting covers.
  details?: ReactNode;
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  disabled?: boolean;
  // Shows the state as text instead of a switch, for a setting made elsewhere.
  readOnly?: boolean;
  className?: string;
}

// A setting whose text takes the row and whose control trails it.
export function SwitchRow({
  title,
  description,
  details,
  checked,
  onCheckedChange,
  disabled = false,
  readOnly = false,
  className,
}: SwitchRowProps) {
  const { t } = useTranslation();
  const id = useId();
  const titleId = useId();
  const helpId = useId();
  return (
    <div className={cn("flex items-start justify-between gap-x-4", className)}>
      <div className="flex min-w-0 flex-col">
        <div
          id={titleId}
          className="text-sm font-medium text-main wrap-anywhere"
        >
          {readOnly ? title : <label htmlFor={id}>{title}</label>}
        </div>
        {description !== undefined && (
          <div id={helpId} className="text-sm text-control-light">
            {description}
          </div>
        )}
        {details}
      </div>
      {readOnly ? (
        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-x-1.5 text-xs",
            checked ? "text-main" : "text-control-light"
          )}
        >
          <span
            className={cn(
              "size-1.5 rounded-full",
              checked ? "bg-accent" : "bg-control-placeholder"
            )}
          />
          {checked
            ? t("sql-review.standard-rules.on")
            : t("sql-review.standard-rules.off")}
        </span>
      ) : (
        <Switch
          className="shrink-0"
          checked={checked}
          onCheckedChange={onCheckedChange}
          disabled={disabled}
          id={id}
          aria-labelledby={titleId}
          aria-describedby={description !== undefined ? helpId : undefined}
        />
      )}
    </div>
  );
}
