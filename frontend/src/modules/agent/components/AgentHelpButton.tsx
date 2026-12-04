import { Bot } from "lucide-react";
import { useAlertActionClassName } from "@/components/ui/alert";
import { Button, type ButtonProps } from "@/components/ui/button";
import { type ControlSize, controlSize } from "@/components/ui/styles.stylex";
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
  const regularAlertCommand = Boolean(alertActionClassName) && !iconOnly;
  const resolvedSize = regularAlertCommand ? "md" : size;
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
        regularAlertCommand &&
          "h-auto min-h-9 gap-2 py-1.5 whitespace-normal wrap-anywhere",
        iconOnly && [iconOnlyWidth[resolvedSize], "shrink-0 px-0"],
        className
      )}
    >
      <Bot
        size={controlSize[resolvedSize].iconSize}
        className="shrink-0"
        aria-hidden="true"
      />
      {!iconOnly && (
        <span
          className={cn(
            "min-w-0",
            regularAlertCommand ? "wrap-anywhere" : "truncate"
          )}
        >
          {children}
        </span>
      )}
    </Button>
  );
}
