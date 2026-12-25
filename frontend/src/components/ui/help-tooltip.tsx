import { CircleHelp, type LucideIcon } from "lucide-react";
import { type ReactNode, useState } from "react";
import { IconButton } from "./icon-button";
import { Tooltip } from "./tooltip";

export function HelpTooltip({
  label,
  content,
  icon = CircleHelp,
}: {
  label: string;
  content: ReactNode;
  icon?: LucideIcon;
}) {
  const [open, setOpen] = useState(false);
  if (!content) return null;
  return (
    <Tooltip
      describeTrigger
      content={content}
      open={open}
      onOpenChange={setOpen}
      closeOnClick={false}
      render={
        <IconButton
          icon={icon}
          size="xs"
          type="button"
          className="shrink-0 text-control-light"
          aria-label={label}
          onClick={() => setOpen(true)}
        />
      }
    >
      {null}
    </Tooltip>
  );
}
