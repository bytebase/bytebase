import { cva, type VariantProps } from "class-variance-authority";
import {
  AlertCircle,
  AlertTriangle,
  Info,
  type LucideIcon,
  RefreshCw,
  X,
} from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type ReactNode,
  useContext,
} from "react";
import { cn } from "@/lib/utils";
import { Button, type ButtonProps, buttonVariants } from "./button";

const alertVariants = cva(
  "relative flex w-full items-start gap-x-3 rounded-xs border px-4 py-3 text-sm leading-5 shadow-xs",
  {
    variants: {
      variant: {
        info: "border-info/40 bg-info/10 text-info",
        warning: "border-warning/40 bg-warning/10 text-main",
        error: "border-error/40 bg-error/10 text-error",
      },
      appearance: {
        default: "",
        caption:
          "gap-x-1 rounded-none border-0 bg-transparent p-0 text-xs leading-4 shadow-none",
      },
    },
    defaultVariants: {
      variant: "info",
      appearance: "default",
    },
  }
);

const alertIconVariants = cva("shrink-0", {
  variants: {
    variant: {
      info: "text-info",
      warning: "text-warning-hover",
      error: "text-error",
    },
    appearance: {
      default: "mt-0.5 size-5",
      caption: "size-3.5",
    },
  },
  defaultVariants: {
    variant: "info",
    appearance: "default",
  },
});

const iconMap: Record<string, LucideIcon> = {
  info: Info,
  warning: AlertTriangle,
  error: AlertCircle,
};

const AlertActionsContext = createContext(false);
const alertActionVariants = cva(
  "border border-control-border bg-background text-control hover:bg-control-bg-hover hover:text-control-hover"
);

function useAlertActionClassName() {
  return useContext(AlertActionsContext) ? alertActionVariants() : undefined;
}

function alertActionLinkClassName() {
  return buttonVariants({
    appearance: "outline",
    size: "sm",
    className: [
      alertActionVariants(),
      "h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere",
    ],
  });
}

type AlertProps = Omit<ComponentProps<"div">, "title"> &
  VariantProps<typeof alertVariants> & {
    title?: ReactNode;
    description?: ReactNode;
    actions?: ReactNode;
    scrollable?: boolean;
    showIcon?: boolean;
    onDismiss?: () => void;
  };

function Alert({
  appearance = "default",
  className,
  variant = "info",
  showIcon = true,
  title,
  description,
  actions,
  scrollable = false,
  onDismiss,
  children,
  ...props
}: AlertProps) {
  const Icon = iconMap[variant ?? "info"];
  const content = (
    <>
      {title !== undefined && <h5 className="font-semibold">{title}</h5>}
      {description !== undefined && (
        <div className={title !== undefined ? "mt-1" : undefined}>
          {description}
        </div>
      )}
      {children}
    </>
  );

  return (
    <div
      role="alert"
      className={cn(alertVariants({ appearance, variant }), className)}
      {...props}
    >
      {showIcon && (
        <Icon className={alertIconVariants({ appearance, variant })} />
      )}
      <div
        className={cn(
          "min-w-0 flex-1 wrap-anywhere",
          scrollable && "flex flex-col self-stretch"
        )}
      >
        {scrollable ? (
          <div className="min-h-0 overflow-y-auto">{content}</div>
        ) : (
          content
        )}
        {actions ? (
          <div className="w-full min-w-0 shrink-0" data-slot="alert-footer">
            {actions}
          </div>
        ) : null}
      </div>
      {onDismiss && (
        <button
          type="button"
          aria-label="Dismiss"
          className="shrink-0 rounded-xs p-0.5 text-control-light hover:bg-overlay/5 hover:text-control"
          onClick={onDismiss}
        >
          <X className="size-4" />
        </button>
      )}
    </div>
  );
}

export type { AlertProps };

function AlertActions({ className, ...props }: ComponentProps<"div">) {
  return (
    <AlertActionsContext.Provider value={true}>
      <div
        {...props}
        data-slot="alert-actions"
        className={cn(
          "mt-3 flex w-full min-w-0 max-w-full flex-wrap items-center justify-start gap-2 empty:hidden",
          className
        )}
      />
    </AlertActionsContext.Provider>
  );
}

function AlertRetryButton({
  children,
  ...props
}: Pick<ButtonProps, "children" | "disabled" | "onClick">) {
  return (
    <Button
      {...props}
      type="button"
      appearance="outline"
      size="sm"
      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
    >
      {children}
      <RefreshCw className="size-3.5 shrink-0" />
    </Button>
  );
}

export {
  Alert,
  AlertActions,
  AlertRetryButton,
  alertActionLinkClassName,
  alertVariants,
  useAlertActionClassName,
};
