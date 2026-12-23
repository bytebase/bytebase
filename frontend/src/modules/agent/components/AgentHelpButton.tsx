import { Bot } from "lucide-react";
import { useAlertActionClassName } from "@/components/ui/alert";
import { Button, type ButtonProps } from "@/components/ui/button";
import {
  agentControlIconSize,
  type ControlSize,
  controlSize,
} from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";

type AgentHelpButtonProps = Omit<
  ButtonProps,
  "variant" | "size" | "children"
> & {
  children: string;
  size?: ControlSize;
  iconOnly?: boolean;
};

const iconOnlyWidth = { xs: "w-6", sm: "w-7", md: "w-9", lg: "w-10" };

export function AgentHelpButton({
  children,
  appearance = "ghost",
  size = "md",
  iconOnly = false,
  className,
  title,
  type = "button",
  ...props
}: AgentHelpButtonProps) {
  const alertActionClassName = useAlertActionClassName();
  const compactAlertCommand = Boolean(alertActionClassName) && !iconOnly;
  const resolvedSize = compactAlertCommand ? "sm" : size;
  return (
    <Button
      {...props}
      type={type}
      appearance={appearance}
      size={resolvedSize}
      title={title ?? children}
      aria-label={props["aria-label"] ?? children}
      className={cn(
        "max-w-full min-w-0",
        alertActionClassName,
        compactAlertCommand &&
          "h-auto min-h-7 gap-1.5 py-1 whitespace-normal wrap-anywhere",
        iconOnly && [iconOnlyWidth[resolvedSize], "shrink-0 px-0"],
        className
      )}
    >
      <Bot
        size={
          !iconOnly && (resolvedSize === "xs" || resolvedSize === "sm")
            ? agentControlIconSize.compactLabel
            : controlSize[resolvedSize].iconSize
        }
        className="shrink-0"
        aria-hidden="true"
      />
      {!iconOnly && (
        <span
          className={cn(
            "min-w-0",
            compactAlertCommand ? "wrap-anywhere" : "truncate"
          )}
        >
          {children}
        </span>
      )}
    </Button>
  );
}
