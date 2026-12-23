import { Loader2 } from "lucide-react";
import {
  type ComponentProps,
  type ReactElement,
  type ReactNode,
  type RefObject,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { getErrorDetail } from "@/utils/connect";
import { Alert } from "./alert";
import { Button } from "./button";
import { Popover, PopoverContent, PopoverTrigger } from "./popover";

// Return "keep-open" when the caller supplies recovery UI instead of a generic failure.
type ConfirmationResult = void | boolean | "keep-open";

type ConfirmationPopoverProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  confirmLabel: ReactNode;
  // Opt in only when the rejected operation's error message is safe to display.
  failureTitle?: string;
  onConfirm: () => ConfirmationResult | Promise<ConfirmationResult>;
  trigger?: ReactElement;
  anchor?: RefObject<HTMLElement | null> | HTMLElement | null;
  finalFocus?: ComponentProps<typeof PopoverContent>["finalFocus"];
  disabled?: boolean;
  variant?: "default" | "destructive";
  children?: ReactNode;
  layer?: "overlay" | "agent";
};

export function ConfirmationPopover({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  failureTitle,
  onConfirm,
  trigger,
  anchor,
  finalFocus,
  disabled = false,
  variant = "destructive",
  children,
  layer = "overlay",
}: ConfirmationPopoverProps) {
  const { t } = useTranslation();
  const titleId = useId();
  const descriptionId = useId();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const lastAnchorRef = useRef<HTMLElement | null>(null);
  const submittingRef = useRef(false);
  const mountedRef = useRef(true);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<
    "keep-open" | { title?: string; message: string }
  >();

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (open) {
      lastAnchorRef.current =
        anchor && "current" in anchor ? anchor.current : (anchor ?? null);
      if (!submittingRef.current) setFailure(undefined);
    }
  }, [anchor, open]);

  const changeOpen = (nextOpen: boolean) => {
    if (submittingRef.current || (nextOpen && disabled)) return;
    onOpenChange(nextOpen);
  };

  const confirm = async () => {
    if (!open || disabled || submittingRef.current) return;
    submittingRef.current = true;
    setPending(true);
    setFailure(undefined);
    try {
      const result = await onConfirm();
      if (!mountedRef.current) return;
      if (result === "keep-open") setFailure(result);
      else if (result === false) setFailure({ message: t("common.failed") });
      else onOpenChange(false);
    } catch (error) {
      if (!mountedRef.current) return;
      const detail = failureTitle && getErrorDetail(error);
      setFailure(
        detail
          ? { title: failureTitle, message: detail }
          : { message: failureTitle || t("common.failed") }
      );
    } finally {
      submittingRef.current = false;
      if (mountedRef.current) setPending(false);
    }
  };

  const returnFocus = () => {
    const target = trigger ? triggerRef.current : lastAnchorRef.current;
    return target?.isConnected ? target : false;
  };

  return (
    <Popover
      open={open}
      onOpenChange={(nextOpen, details) => {
        // Dismissing an error notification must not also cancel the retry.
        if (
          !nextOpen &&
          failure &&
          (details.reason === "outside-press" || details.reason === "focus-out")
        ) {
          const target =
            details.event instanceof FocusEvent
              ? details.event.relatedTarget
              : details.event.target;
          if (
            target instanceof Element &&
            target.closest('[data-slot="toast-close"]')
          ) {
            details.cancel();
            return;
          }
        }
        changeOpen(nextOpen);
      }}
    >
      {trigger && <PopoverTrigger ref={triggerRef} render={trigger} />}
      <PopoverContent
        anchor={anchor}
        layer={layer}
        initialFocus={cancelRef}
        finalFocus={finalFocus ?? returnFocus}
        className="w-72 max-w-[var(--available-width)] max-h-[var(--available-height)] overflow-y-auto"
        aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined}
        aria-busy={pending}
        onClick={(event) => event.stopPropagation()}
      >
        <div className="flex flex-col gap-3">
          <p id={titleId} className="font-medium wrap-anywhere">
            {title}
          </p>
          {description && (
            <div
              id={descriptionId}
              className="text-control-light wrap-anywhere"
            >
              {description}
            </div>
          )}
          {children}
          {failure && failure !== "keep-open" && (
            <Alert
              variant="error"
              title={failure.title}
              description={failure.message}
            />
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              ref={cancelRef}
              appearance="outline"
              size="sm"
              disabled={pending}
              onClick={() => changeOpen(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              size="sm"
              variant={variant}
              disabled={disabled || pending}
              onClick={() => void confirm()}
              className="h-auto min-h-7 whitespace-normal py-1"
            >
              {pending && (
                <Loader2 className="size-4 animate-spin" aria-hidden="true" />
              )}
              {confirmLabel}
            </Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
