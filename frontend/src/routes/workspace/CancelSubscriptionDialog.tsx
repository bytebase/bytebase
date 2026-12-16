import { Loader2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";

// Stripe cancellation_details.feedback enum values.
// See https://stripe.com/docs/api/subscriptions/cancel
const CANCEL_REASONS = [
  { value: "too_expensive", labelKey: "too-expensive" },
  { value: "missing_features", labelKey: "missing-features" },
  { value: "unused", labelKey: "unused" },
  { value: "switched_service", labelKey: "switched-service" },
  { value: "too_complex", labelKey: "too-complex" },
  { value: "low_quality", labelKey: "low-quality" },
  { value: "customer_service", labelKey: "customer-service" },
  { value: "other", labelKey: "other" },
] as const;

const COMMENT_MAX_LENGTH = 500;

interface CancelSubscriptionDialogProps {
  readonly open: boolean;
  readonly description?: string;
  readonly onOpenChange: (open: boolean) => void;
  readonly onConfirm: (feedback: string, comment: string) => Promise<void>;
}

export function CancelSubscriptionDialog({
  open,
  description,
  onOpenChange,
  onConfirm,
}: CancelSubscriptionDialogProps) {
  const { t } = useTranslation();
  const [feedback, setFeedback] = useState<string>("");
  const [comment, setComment] = useState<string>("");
  const [submitting, setSubmitting] = useState(false);
  const submittingRef = useRef(false);
  const [failed, setFailed] = useState(false);

  // Reset state every time the dialog opens.
  useEffect(() => {
    if (open) {
      setFeedback("");
      setComment("");
      setSubmitting(false);
      setFailed(false);
    }
  }, [open]);

  const handleConfirm = async () => {
    if (!feedback || submittingRef.current) return;
    submittingRef.current = true;
    setSubmitting(true);
    setFailed(false);
    try {
      await onConfirm(feedback, comment.trim());
      onOpenChange(false);
    } catch {
      setFailed(true);
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (submittingRef.current) return;
        onOpenChange(next);
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogTitle>
          {t("subscription.purchase.cancel-dialog.title")}
        </DialogTitle>
        <DialogDescription>
          {description ?? t("subscription.purchase.cancel-dialog.description")}
        </DialogDescription>

        <div className="mt-4 flex flex-col gap-y-4">
          <div className="flex flex-col gap-y-2">
            <div className="text-sm font-medium text-main">
              {t("subscription.purchase.cancel-dialog.reason-label")}
            </div>
            <RadioGroup
              disabled={submitting}
              value={feedback}
              onValueChange={(value) =>
                setFeedback(typeof value === "string" ? value : "")
              }
              className="flex flex-col items-start gap-y-2"
            >
              {CANCEL_REASONS.map((reason) => (
                <RadioGroupItem key={reason.value} value={reason.value}>
                  {t(
                    `subscription.purchase.cancel-dialog.reason.${reason.labelKey}`
                  )}
                </RadioGroupItem>
              ))}
            </RadioGroup>
          </div>

          <div className="flex flex-col gap-y-2">
            <div className="text-sm font-medium text-main">
              {t("subscription.purchase.cancel-dialog.comment-label")}
            </div>
            <Textarea
              disabled={submitting}
              value={comment}
              maxLength={COMMENT_MAX_LENGTH}
              rows={3}
              placeholder={t(
                "subscription.purchase.cancel-dialog.comment-placeholder"
              )}
              onChange={(e) => setComment(e.target.value)}
            />
            <div className="text-xs text-control-placeholder text-right">
              {comment.length}/{COMMENT_MAX_LENGTH}
            </div>
          </div>
          {failed && <Alert variant="error">{t("common.failed")}</Alert>}
        </div>

        <div
          className={cn("flex justify-end gap-x-2", failed ? "mt-4" : "mt-6")}
        >
          <Button
            appearance="outline"
            disabled={submitting}
            onClick={() => onOpenChange(false)}
          >
            {t("subscription.purchase.cancel-dialog.keep")}
          </Button>
          <Button
            variant="destructive"
            disabled={!feedback || submitting}
            onClick={handleConfirm}
          >
            {submitting && <Loader2 className="mr-2 size-4 animate-spin" />}
            {t("subscription.purchase.cancel-dialog.confirm")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
