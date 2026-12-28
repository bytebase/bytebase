import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";

export function DetailLoadError({
  resource,
  onRetry,
}: {
  resource: "issue" | "plan";
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="p-4 md:p-6">
      <Alert
        variant="error"
        actions={
          <AlertActions>
            <AlertRetryButton onClick={onRetry}>
              {t("common.retry")}
            </AlertRetryButton>
          </AlertActions>
        }
      >
        {resource === "issue"
          ? t("list.issue-detail-failed")
          : t("list.plan-detail-failed")}
      </Alert>
    </div>
  );
}
