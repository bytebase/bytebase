import { LoaderCircle } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";

export function ExportGrantLookupStatus({
  loading,
  failed,
  onRetry,
  batch = false,
}: {
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
  batch?: boolean;
}) {
  const { t } = useTranslation();
  if (loading)
    return (
      <Button size="sm" appearance="secondary" disabled>
        <LoaderCircle className="animate-spin" />
        {t("sql-editor.export-grant-lookup-loading")}
      </Button>
    );
  if (!failed) return null;
  return (
    <Alert
      variant="error"
      actions={
        <AlertActions>
          <AlertRetryButton onClick={onRetry}>
            {t("sql-editor.export-grant-lookup-retry")}
          </AlertRetryButton>
        </AlertActions>
      }
    >
      {batch
        ? t("sql-editor.batch-export.lookup-failed")
        : t("sql-editor.export-grant-lookup-failed")}
    </Alert>
  );
}
