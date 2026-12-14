import { LoaderCircle } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";

export function ExportGrantLookupStatus({
  loading,
  failed,
  onRetry,
}: {
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  if (loading)
    return (
      <Button size="sm" appearance="secondary" disabled>
        <LoaderCircle className="size-3.5 shrink-0 animate-spin" />
        {t("sql-editor.export-grant-lookup-loading")}
      </Button>
    );
  if (!failed) return null;
  return (
    <Alert
      variant="error"
      appearance="caption"
      role="alert"
      actions={
        <AlertActions>
          <AlertRetryButton onClick={onRetry}>
            {t("sql-editor.export-grant-lookup-retry")}
          </AlertRetryButton>
        </AlertActions>
      }
    >
      {t("sql-editor.export-grant-lookup-failed")}
    </Alert>
  );
}
