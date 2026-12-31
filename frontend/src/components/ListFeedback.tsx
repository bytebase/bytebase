import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import type { ListFailure } from "@/hooks/usePagedData";

export function ListResults({
  failure,
  resource,
  onRetry,
  children,
  fallback,
}: {
  failure?: ListFailure;
  resource: "issues" | "projects" | "instances" | { label: string };
  onRetry: () => void;
  children: ReactNode;
  fallback?: ReactNode;
}) {
  const { t } = useTranslation();
  const message = () => {
    if (failure === "denied") return t("common.access-denied");
    const refresh = failure === "refresh";
    if (typeof resource === "object") {
      return refresh
        ? t("list.refresh-failed", { resource: resource.label })
        : t("list.load-failed", { resource: resource.label });
    }
    switch (resource) {
      case "projects":
        return refresh
          ? t("list.projects-refresh-failed")
          : t("list.projects-failed");
      case "instances":
        return refresh
          ? t("list.instances-refresh-failed")
          : t("instance.load-failed");
      case "issues":
        return refresh
          ? t("list.issues-refresh-failed")
          : t("list.issues-failed");
    }
  };
  return (
    <>
      {failure && failure !== "append" && (
        <Alert
          variant="error"
          appearance="compact"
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
          {message()}
        </Alert>
      )}
      {failure === "initial" || failure === "denied" ? fallback : children}
    </>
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
