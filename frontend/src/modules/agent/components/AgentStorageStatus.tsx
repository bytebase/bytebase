import { RefreshCw, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { agentControlIconSize } from "@/components/ui/styles.stylex";
import type { AgentStorageCleanupReview } from "../store/storageCleanupReview";
import { AgentErrorDetails } from "./AgentErrorDetails";
import { AgentPrimaryAction } from "./AgentPrimaryAction";
import {
  AgentDialog,
  AgentDialogContent,
  AgentDialogDescription,
  AgentDialogTitle,
} from "./ui/AgentDialog";

interface AgentStorageStatusProps {
  pressure?: {
    reason: "budget" | "quota" | "unavailable";
    phase: "admission" | "saving";
    bytes: number;
    limitBytes: number;
    otherScopeBytes?: number;
  };
  onRetrySaving: () => Promise<boolean>;
  onFreeSpaceAndRetry?: (
    review?: AgentStorageCleanupReview
  ) => Promise<boolean>;
  onReviewCleanup?: () => AgentStorageCleanupReview | null;
  disabled?: boolean;
  error?: string | null;
}

export function AgentStorageStatus({
  pressure,
  onRetrySaving,
  onFreeSpaceAndRetry,
  onReviewCleanup,
  disabled = false,
  error,
}: AgentStorageStatusProps) {
  const { t } = useTranslation();
  const [pending, setPending] = useState(false);
  const pendingRef = useRef(false);
  const [confirmationOpen, setConfirmationOpen] = useState(false);
  const [freeFailed, setFreeFailed] = useState(false);
  const [review, setReview] = useState<AgentStorageCleanupReview | null>(null);
  const [reviewChanged, setReviewChanged] = useState(false);
  const recoveryRef = useRef<HTMLButtonElement>(null);

  const retrySaving = async () => {
    if (pendingRef.current || disabled) return;
    pendingRef.current = true;
    setPending(true);
    try {
      await onRetrySaving();
    } catch {
      // Pressure remains visible until the parent confirms a durable save.
    } finally {
      pendingRef.current = false;
      setPending(false);
    }
  };

  const freeSpaceAndRetry = async () => {
    if (pendingRef.current || disabled || !onFreeSpaceAndRetry) return;
    if (onReviewCleanup) {
      const latest = onReviewCleanup();
      if (!latest || latest.token !== review?.token) {
        setReview(latest);
        setReviewChanged(true);
        return;
      }
    }
    pendingRef.current = true;
    setPending(true);
    setFreeFailed(false);
    try {
      if (
        await (review ? onFreeSpaceAndRetry(review) : onFreeSpaceAndRetry())
      ) {
        setConfirmationOpen(false);
      } else {
        setFreeFailed(true);
      }
    } catch {
      setFreeFailed(true);
    } finally {
      pendingRef.current = false;
      setPending(false);
    }
  };

  if (!pressure) return null;
  const full = pressure.reason !== "unavailable";

  return (
    <>
      <Alert
        variant="error"
        showIcon={false}
        className="rounded-sm border-0 bg-error/10 px-3 py-2 text-sm shadow-none"
        aria-label={t("agent.storage.title")}
        data-agent-storage-status
      >
        <p className="min-w-0 break-words" data-agent-storage-header>
          {full ? t("agent.storage.full") : t("agent.storage.save-failed")}
        </p>
        <AgentErrorDetails
          error={error}
          actions={
            full ? (
              <Button
                ref={recoveryRef}
                size="sm"
                appearance="outline"
                className="h-auto min-h-7 min-w-0 max-w-full gap-1.5 py-1 whitespace-normal wrap-anywhere"
                disabled={disabled || pending || !onFreeSpaceAndRetry}
                aria-busy={pending}
                aria-haspopup="dialog"
                aria-expanded={confirmationOpen}
                onClick={() => {
                  setFreeFailed(false);
                  setReviewChanged(false);
                  setReview(onReviewCleanup?.() ?? null);
                  setConfirmationOpen(true);
                }}
              >
                <Trash2
                  size={agentControlIconSize.compactLabel}
                  className="shrink-0"
                  aria-hidden="true"
                />
                {t("agent.storage.free-and-retry")}
              </Button>
            ) : (
              <AgentPrimaryAction
                ref={recoveryRef}
                actionKind="retry"
                emphasis="secondary"
                loading={pending}
                disabled={disabled}
                onClick={() => void retrySaving()}
              >
                {t("agent.storage.retry")}
              </AgentPrimaryAction>
            )
          }
        />
      </Alert>
      <AgentDialog
        open={confirmationOpen}
        onOpenChange={(open) => {
          if (!pendingRef.current) setConfirmationOpen(open);
        }}
      >
        <AgentDialogContent
          finalFocus={recoveryRef}
          className="w-[calc(100vw-2rem)] max-w-lg p-6 2xl:max-w-lg"
          data-agent-storage-confirmation
        >
          <AgentDialogTitle>{t("agent.storage.free-title")}</AgentDialogTitle>
          <AgentDialogDescription className="mt-2 mb-4">
            {t("agent.storage.free-description")}
          </AgentDialogDescription>
          {onReviewCleanup && (
            <div className="mb-4 flex flex-col gap-2 text-sm text-control-light">
              {review ? (
                <>
                  <p>{t("agent.storage.current-chat-kept")}</p>
                  <p>
                    {t("agent.storage.other-current-chats", {
                      count: review.otherChatCount,
                    })}
                  </p>
                  <p>
                    {t("agent.storage.other-saved-histories", {
                      count: review.otherHistoryCount,
                    })}
                  </p>
                  <p>{t("agent.storage.cleanup-count-limit")}</p>
                </>
              ) : (
                <p role="status">{t("agent.storage.review-unavailable")}</p>
              )}
              {reviewChanged && review && (
                <p role="status">{t("agent.storage.review-changed")}</p>
              )}
              <Button
                appearance="outline"
                size="sm"
                className="self-start"
                disabled={pending}
                onClick={() => {
                  setReview(onReviewCleanup());
                  setReviewChanged(false);
                }}
              >
                <RefreshCw
                  size={agentControlIconSize.compactLabel}
                  className="shrink-0"
                  aria-hidden="true"
                />
                {t("common.refresh")}
              </Button>
            </div>
          )}
          {freeFailed && (
            <p role="status" className="mb-3 text-xs text-error">
              {t("agent.storage.free-failed")}
            </p>
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              appearance="outline"
              size="md"
              className="h-auto min-h-9 min-w-0 max-w-full gap-2 py-1.5 whitespace-normal wrap-anywhere"
              disabled={pending}
              onClick={() => setConfirmationOpen(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              size="md"
              className="h-auto min-h-9 min-w-0 max-w-full gap-2 py-1.5 whitespace-normal wrap-anywhere"
              disabled={
                disabled ||
                pending ||
                !onFreeSpaceAndRetry ||
                (!!onReviewCleanup && !review)
              }
              aria-busy={pending}
              onClick={() => void freeSpaceAndRetry()}
            >
              {t("agent.storage.free-and-retry")}
            </Button>
          </div>
        </AgentDialogContent>
      </AgentDialog>
    </>
  );
}
