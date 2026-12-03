import { ArrowUpRight, Check, Eye, Loader2 } from "lucide-react";
import type { ComponentProps } from "react";
import { RouterLink, type RouterLinkProps } from "@/components/RouterLink";
import { useAlertActionClassName } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";

interface ActionPresentation {
  children: string;
  actionKind?: "open" | "apply" | "view";
  loading?: boolean;
  completed?: boolean;
}

const actionClassName =
  "h-auto min-h-7 min-w-0 max-w-full justify-start gap-1.5 py-1 text-left whitespace-normal wrap-anywhere";

function ActionContent({
  children,
  actionKind = "open",
  loading,
  completed,
}: ActionPresentation) {
  const Icon = loading
    ? Loader2
    : completed
      ? Check
      : actionKind === "apply"
        ? undefined
        : actionKind === "view"
          ? Eye
          : ArrowUpRight;
  return (
    <>
      <span className="min-w-0 wrap-anywhere">{children}</span>
      {Icon && (
        <Icon
          className={cn("size-4 shrink-0", loading && "animate-spin")}
          aria-hidden="true"
        />
      )}
    </>
  );
}

type AgentPrimaryActionProps = Omit<
  ComponentProps<typeof Button>,
  "children" | "size" | "appearance" | "variant"
> &
  ActionPresentation;

export function AgentPrimaryAction({
  children,
  actionKind,
  loading,
  completed,
  disabled,
  className,
  title,
  ...props
}: AgentPrimaryActionProps) {
  return (
    <Button
      {...props}
      appearance="soft-accent"
      size="sm"
      className={cn(actionClassName, className)}
      title={title ?? children}
      data-agent-primary-action
      aria-busy={loading || undefined}
      disabled={disabled || loading || completed}
    >
      <ActionContent
        actionKind={actionKind}
        loading={loading}
        completed={completed}
      >
        {children}
      </ActionContent>
    </Button>
  );
}

type AgentPrimaryActionLinkProps = Omit<RouterLinkProps, "children"> &
  ActionPresentation;

export function AgentPrimaryActionLink({
  children,
  actionKind,
  loading,
  completed,
  className,
  title,
  onClick,
  ...props
}: AgentPrimaryActionLinkProps) {
  const alertActionClassName = useAlertActionClassName();
  const unavailable = loading || completed;
  return (
    <RouterLink
      {...props}
      className={buttonVariants({
        appearance: "soft-accent",
        size: "sm",
        className: cn(
          actionClassName,
          "aria-disabled:cursor-not-allowed aria-disabled:opacity-50",
          alertActionClassName,
          className
        ),
      })}
      title={title ?? children}
      data-agent-primary-action
      aria-busy={loading || undefined}
      aria-disabled={unavailable || undefined}
      onClick={(event) => {
        if (unavailable) event.preventDefault();
        else onClick?.(event);
      }}
    >
      <ActionContent
        actionKind={actionKind}
        loading={loading}
        completed={completed}
      >
        {children}
      </ActionContent>
    </RouterLink>
  );
}
