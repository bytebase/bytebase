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
import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";
import { Button, type ButtonProps, buttonVariants } from "./button";
import { IconButton } from "./icon-button";

const alertVariants = cva(
  "relative flex w-full items-start gap-x-3 rounded-sm border px-4 py-3 text-sm leading-5 text-main",
  {
    variants: {
      variant: {
        info: "border-info/40 bg-info/10",
        warning: "border-warning/40 bg-warning/10",
        error: "border-error/40 bg-error/10",
      },
      appearance: {
        default: "",
        compact: "items-center px-3 py-2.5",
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
      compact: "size-5",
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
    showIcon?: boolean;
    onDismiss?: () => void;
  };

function AlertDismissButton({ onDismiss }: { onDismiss: () => void }) {
  const { t } = useTranslation();
  return (
    <IconButton
      type="button"
      icon={X}
      size="xs"
      className="shrink-0"
      aria-label={t("common.dismiss")}
      tooltip
      onClick={onDismiss}
    />
  );
}

function Alert({
  appearance = "default",
  className,
  variant = "info",
  role = variant === "warning" || variant === "error" ? "alert" : "note",
  showIcon = true,
  title,
  description,
  actions,
  onDismiss,
  children,
  ...props
}: AlertProps) {
  const Icon = iconMap[variant ?? "info"];
  const compact = appearance === "compact";
  const message = (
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
      role={role}
      className={cn(alertVariants({ appearance, variant }), className)}
      {...props}
    >
      {showIcon && (
        <Icon
          aria-hidden="true"
          className={alertIconVariants({ appearance, variant })}
        />
      )}
      <div
        className={cn(
          "min-w-0 flex-1 wrap-anywhere",
          compact && "flex flex-wrap items-center gap-2"
        )}
      >
        {compact ? (
          <div className="min-w-0 grow basis-48">{message}</div>
        ) : (
          message
        )}
        {actions ? (
          <div
            className={
              compact
                ? "min-w-0 max-w-full [&>[data-slot=alert-actions]]:mt-0"
                : "w-full min-w-0"
            }
            data-slot="alert-footer"
          >
            {actions}
          </div>
        ) : null}
      </div>
      {onDismiss && <AlertDismissButton onDismiss={onDismiss} />}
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
}: Pick<
  ButtonProps,
  "children" | "disabled" | "onClick" | "aria-label" | "aria-busy"
>) {
  return (
    <Button
      {...props}
      type="button"
      appearance="outline"
      size="sm"
      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
    >
      {children}
      <RefreshCw
        className={cn(
          "size-3.5 shrink-0",
          (props["aria-busy"] === true || props["aria-busy"] === "true") &&
            "motion-safe:animate-spin"
        )}
      />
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
