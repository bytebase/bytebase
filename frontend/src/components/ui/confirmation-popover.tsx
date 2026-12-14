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
  const [failed, setFailed] = useState(false);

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
      if (!submittingRef.current) setFailed(false);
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
    setFailed(false);
    try {
      const result = await onConfirm();
      if (!mountedRef.current || result === "keep-open") return;
      if (result === false) setFailed(true);
      else onOpenChange(false);
    } catch {
      if (mountedRef.current) setFailed(true);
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
    <Popover open={open} onOpenChange={changeOpen}>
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
          {failed && (
            <Alert variant="error" appearance="caption">
              {t("common.failed")}
            </Alert>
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
