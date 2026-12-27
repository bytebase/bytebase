import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import type { ListFailure } from "@/hooks/usePagedData";

export function ListReadError({
  failure,
  initialMessage,
  onRetry,
}: {
  failure: ListFailure;
  initialMessage: string;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  const messages = {
    initial: initialMessage,
    refresh: t("list.refresh-failed"),
    append: t("list.append-failed"),
    denied: t("common.access-denied"),
  };
  return (
    <Alert
      variant="error"
      className="text-left"
      actions={
        failure !== "denied" && (
          <AlertActions>
            <AlertRetryButton onClick={onRetry}>
              {t("common.retry")}
            </AlertRetryButton>
          </AlertActions>
        )
      }
    >
      {messages[failure]}
    </Alert>
  );
}

export function ListEmpty({
  message,
  onClear,
}: {
  message: string;
  onClear?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex min-w-0 flex-col items-center gap-2 text-center text-control-light">
      <span role="status">{onClear ? t("list.no-matches") : message}</span>
      {onClear && (
        <Button size="sm" appearance="outline" onClick={onClear}>
          {t("common.clear-filters")}
        </Button>
      )}
    </div>
  );
}
