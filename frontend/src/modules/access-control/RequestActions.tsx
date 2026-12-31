import { Loader2 } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { SheetFooter } from "@/components/ui/sheet";

export function useRequestSubmission(open: boolean, project: string) {
  const [pending, setPending] = useState(false);
  const active = useRef<symbol | null>(null);

  // A late response must not dismiss a newly opened request or a different project.
  useLayoutEffect(() => {
    setPending(false);
    return () => {
      active.current = null;
    };
  }, [open, project]);

  const run = async (submit: (isCurrent: () => boolean) => Promise<void>) => {
    if (!open || active.current) return;
    const request = Symbol();
    active.current = request;
    const isCurrent = () => active.current === request;
    setPending(true);
    try {
      await submit(isCurrent);
    } catch {
      // Client middleware reports RPC errors. Keep the form mounted for retry.
    } finally {
      if (isCurrent()) {
        active.current = null;
        setPending(false);
      }
    }
  };
  return { pending, run };
}

export function RequestActions({
  pending,
  canSubmit,
  onClose,
  onSubmit,
}: {
  pending: boolean;
  canSubmit: boolean;
  onClose: () => void;
  onSubmit: () => void;
}) {
  const { t } = useTranslation();
  return (
    <SheetFooter data-slot="sticky-action-footer">
      <span role="status" className="sr-only">
        {pending ? t("common.submitting") : null}
      </span>
      <Button appearance="outline" onClick={onClose} disabled={pending}>
        {t("common.cancel")}
      </Button>
      <Button
        className="relative"
        disabled={!canSubmit || pending}
        aria-busy={pending}
        onClick={onSubmit}
        data-submit-btn
      >
        <span className={pending ? "opacity-0" : undefined}>
          {t("common.submit")}
        </span>
        {pending && (
          <Loader2 aria-hidden="true" className="absolute animate-spin" />
        )}
      </Button>
    </SheetFooter>
  );
}
