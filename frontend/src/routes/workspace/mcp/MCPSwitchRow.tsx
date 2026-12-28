import { type ReactNode, useId } from "react";
import { Switch } from "@/components/ui/switch";
import { Tooltip } from "@/components/ui/tooltip";

interface Props {
  readonly label: string;
  /** What follows the label on its line, such as a mark or a help icon. */
  readonly extra?: ReactNode;
  readonly note?: string;
  /** Why the switch cannot be moved. It stays focusable, to be asked why. */
  readonly lockedReason?: string;
  readonly checked: boolean;
  readonly disabled?: boolean;
  readonly onCheckedChange: (checked: boolean) => void;
}

/** One setting of the access policy, its switch in the column at the right. */
export function MCPSwitchRow({
  label,
  extra,
  note,
  lockedReason,
  checked,
  disabled,
  onCheckedChange,
}: Props) {
  const id = useId();
  const labelId = useId();
  const noteId = useId();
  const reasonId = useId();
  const describedBy = [note && noteId, lockedReason && reasonId]
    .filter(Boolean)
    .join(" ");
  return (
    <div className="flex items-start justify-between gap-x-4 p-4">
      <div className="flex min-w-0 flex-col gap-y-1">
        <div className="text-sm text-main wrap-anywhere">
          <label id={labelId} htmlFor={id}>
            {label}
          </label>
          {extra}
        </div>
        {note && (
          <p id={noteId} className="text-xs text-control-light">
            {note}
          </p>
        )}
      </div>
      <Tooltip content={lockedReason}>
        <Switch
          id={id}
          // Clears the page's sticky footer when focus scrolls to it.
          className="scroll-mb-48"
          checked={checked}
          disabled={disabled}
          readOnly={lockedReason !== undefined}
          aria-labelledby={labelId}
          aria-describedby={describedBy || undefined}
          onCheckedChange={onCheckedChange}
        />
      </Tooltip>
      {lockedReason && (
        <span id={reasonId} className="sr-only">
          {lockedReason}
        </span>
      )}
    </div>
  );
}
