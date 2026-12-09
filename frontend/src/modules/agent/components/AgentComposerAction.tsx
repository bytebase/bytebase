import type { LucideIcon } from "lucide-react";
import { Button, type ButtonProps } from "@/components/ui/button";
import { agentControlIconSize } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import { AgentTooltip } from "./ui/AgentTooltip";

type AgentComposerActionProps = Omit<ButtonProps, "children" | "size"> & {
  children: string;
  icon: LucideIcon;
};

export function AgentComposerAction({
  children,
  icon: Icon,
  className,
  ...props
}: AgentComposerActionProps) {
  return (
    <AgentTooltip content={children}>
      <Button
        {...props}
        size="sm"
        aria-label={props["aria-label"] ?? children}
        className={cn(
          "w-7 min-w-0 max-w-32 shrink-0 gap-1.5 px-0 @lg/agent-composer:w-auto @lg/agent-composer:px-2",
          className
        )}
      >
        <Icon
          size={agentControlIconSize.utility}
          className="shrink-0 @lg/agent-composer:size-3.5"
          aria-hidden="true"
        />
        <span className="hidden min-w-0 truncate @lg/agent-composer:block">
          {children}
        </span>
      </Button>
    </AgentTooltip>
  );
}
