import { useTranslation } from "react-i18next";
import { SETTING_ROUTE_WORKSPACE_GENERAL } from "@/app/router/handles";
import { RouterLink } from "@/components/RouterLink";
import {
  Alert,
  AlertActions,
  type AlertProps,
  useAlertActionClassName,
} from "@/components/ui/alert";
import { type ButtonProps, buttonVariants } from "@/components/ui/button";
import { useServerState } from "@/hooks/useAppState";
import {
  EXTERNAL_URL_PRODUCT_INTRO,
  PRODUCT_INTRO_QUERY_KEY,
} from "@/lib/productIntro";
import { cn } from "@/lib/utils";
import { hasWorkspacePermissionV2 } from "@/utils";

type ExternalUrlAlertProps = Omit<AlertProps, "title" | "description"> & {
  actionAppearance?: ButtonProps["appearance"];
  actionClassName?: string;
};

export function ExternalUrlConfigureAction({
  appearance,
  className,
}: {
  appearance?: ButtonProps["appearance"];
  className?: string;
}) {
  const { t } = useTranslation();
  const alertActionClassName = useAlertActionClassName();
  return (
    <RouterLink
      to={{
        name: SETTING_ROUTE_WORKSPACE_GENERAL,
        hash: "#external-url",
        query: {
          [PRODUCT_INTRO_QUERY_KEY]: EXTERNAL_URL_PRODUCT_INTRO,
        },
      }}
      className={buttonVariants({
        appearance: appearance ?? "outline",
        size: "sm",
        className: cn(
          "h-auto min-h-7 w-fit min-w-0 max-w-full justify-start gap-1.5 py-1 text-left whitespace-normal wrap-anywhere",
          alertActionClassName,
          className
        ),
      })}
    >
      {t("common.configure-now")}
    </RouterLink>
  );
}

export function ExternalUrlAlert({
  variant = "error",
  actionAppearance,
  actionClassName,
  actions,
  children,
  ...props
}: ExternalUrlAlertProps) {
  const { t } = useTranslation();
  const { needConfigureExternalUrl } = useServerState();
  const canConfigure = hasWorkspacePermissionV2(
    "bb.settings.setWorkspaceProfile"
  );

  if (!needConfigureExternalUrl) {
    return null;
  }

  return (
    <Alert
      variant={variant}
      title={t("banner.external-url")}
      description={t("settings.general.workspace.external-url.description")}
      {...props}
      actions={
        canConfigure || actions ? (
          <>
            {canConfigure && (
              <AlertActions>
                <ExternalUrlConfigureAction
                  appearance={actionAppearance}
                  className={actionClassName}
                />
              </AlertActions>
            )}
            {actions}
          </>
        ) : undefined
      }
    >
      {children}
    </Alert>
  );
}
