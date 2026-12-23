import { ChevronLeft } from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { WORKSPACE_ROUTE_LANDING } from "@/app/router/handles";
import { RouterLink } from "@/components/RouterLink";
import { Alert, AlertActions } from "@/components/ui/alert";
import { buttonVariants } from "@/components/ui/button";
import type { Permission } from "@/types";

export function Page403() {
  const { t } = useTranslation();

  const query = useMemo(() => {
    const route = router.currentRoute.value;
    return route.query as Record<string, string | undefined>;
  }, []);

  const permissions = useMemo<Permission[]>(() => {
    const raw = query.permissions;
    if (raw) return raw.split(",").filter(Boolean) as Permission[];
    return [];
  }, [query]);

  const resources = useMemo(() => {
    const raw = query.resources;
    if (raw) return raw.split(",").filter(Boolean);
    return [];
  }, [query]);

  const fromPath = query.from;
  const requestAPI = query.api;

  return (
    <div className="mx-6 my-2">
      <Alert
        variant="error"
        title={t("common.missing-required-permission", { permissions: "" })}
        actions={
          <AlertActions>
            <RouterLink
              to={{ name: WORKSPACE_ROUTE_LANDING }}
              className={buttonVariants({
                appearance: "outline",
                size: "sm",
                className:
                  "h-auto min-h-7 min-w-0 max-w-full justify-start gap-1.5 bg-background py-1 text-left whitespace-normal wrap-anywhere hover:bg-control-bg-hover hover:text-control-hover",
              })}
            >
              <ChevronLeft className="size-3.5" />
              {t("error-page.go-back-home")}
            </RouterLink>
          </AlertActions>
        }
      >
        <div className="mt-1 flex flex-col gap-2 empty:hidden">
          {fromPath && <div>Path: {fromPath}</div>}
          {requestAPI && <div>API: {requestAPI}</div>}
          {resources.length > 0 && (
            <div>
              {t("common.resources")}
              <ul className="list-disc pl-4">
                {resources.map((r) => (
                  <li key={r}>{r}</li>
                ))}
              </ul>
            </div>
          )}
          {permissions.length > 0 && (
            <div>
              {t("common.required-permission")}
              <ul className="list-disc pl-4">
                {permissions.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ul>
            </div>
          )}
        </div>
      </Alert>
    </div>
  );
}
