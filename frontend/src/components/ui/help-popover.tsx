import { CircleHelp, type LucideIcon } from "lucide-react";
import { type ReactNode, useId } from "react";
import { cn } from "@/lib/utils";
import { IconButton } from "./icon-button";
import { Popover, PopoverContent, PopoverTrigger } from "./popover";

export function HelpPopover({
  label,
  content,
  icon = CircleHelp,
  className,
}: {
  label: string;
  content: ReactNode;
  icon?: LucideIcon;
  className?: string;
}) {
  const descriptionId = useId();
  if (!content) return null;
  return (
    <Popover>
      <PopoverTrigger
        openOnHover
        delay={100}
        render={
          <IconButton
            icon={icon}
            size="xs"
            type="button"
            className={cn("shrink-0 text-control-light", className)}
            aria-label={label}
          />
        }
      />
      <PopoverContent
        side="top"
        align="center"
        aria-label={label}
        aria-describedby={descriptionId}
        className="max-w-72 wrap-anywhere"
      >
        <div id={descriptionId}>{content}</div>
      </PopoverContent>
    </Popover>
  );
}
