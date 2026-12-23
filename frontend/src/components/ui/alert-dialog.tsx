import { AlertDialog as BaseAlertDialog } from "@base-ui/react/alert-dialog";
import type { ComponentProps } from "react";
import { typography } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import {
  getLayerRoot,
  LAYER_BACKDROP_CLASS,
  LAYER_SURFACE_CLASS,
  usePreserveHigherLayerAccess,
} from "./layer";

const AlertDialog = BaseAlertDialog.Root;

const AlertDialogTrigger = BaseAlertDialog.Trigger;

function AlertDialogOverlay({
  className,
  ref,
  ...props
}: ComponentProps<typeof BaseAlertDialog.Backdrop>) {
  return (
    <BaseAlertDialog.Backdrop
      ref={ref}
      className={cn(
        `fixed inset-0 ${LAYER_BACKDROP_CLASS} bg-overlay/50`,
        className
      )}
      {...props}
    />
  );
}

function AlertDialogContent({
  className,
  children,
  layer = "overlay",
  ref,
  ...props
}: ComponentProps<typeof BaseAlertDialog.Popup> & {
  layer?: "overlay" | "agent";
}) {
  usePreserveHigherLayerAccess(layer);

  return (
    <BaseAlertDialog.Portal container={getLayerRoot(layer)}>
      <AlertDialogOverlay />
      <BaseAlertDialog.Popup
        ref={ref}
        className={cn(
          `fixed left-1/2 top-1/2 ${LAYER_SURFACE_CLASS} -translate-x-1/2 -translate-y-1/2`,
          "w-[calc(100vw-2rem)] max-w-md",
          "max-h-[calc(100dvh-2rem)] overflow-y-auto",
          "rounded-lg bg-background p-6 shadow-lg",
          className
        )}
        {...props}
      >
        {children}
      </BaseAlertDialog.Popup>
    </BaseAlertDialog.Portal>
  );
}

function AlertDialogTitle({
  className,
  ref,
  ...props
}: ComponentProps<typeof BaseAlertDialog.Title>) {
  return (
    <BaseAlertDialog.Title
      ref={ref}
      className={cn(typography.overlayTitle, className)}
      {...props}
    />
  );
}

function AlertDialogDescription({
  className,
  ref,
  ...props
}: ComponentProps<typeof BaseAlertDialog.Description>) {
  return (
    <BaseAlertDialog.Description
      ref={ref}
      className={cn("mt-2 text-sm text-control-light", className)}
      {...props}
    />
  );
}

function AlertDialogFooter({ className, ...props }: ComponentProps<"div">) {
  return (
    <div
      className={cn("mt-4 flex flex-wrap justify-end gap-2", className)}
      {...props}
    />
  );
}

const AlertDialogClose = BaseAlertDialog.Close;

export {
  AlertDialog,
  AlertDialogClose,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogOverlay,
  AlertDialogTitle,
  AlertDialogTrigger,
};
