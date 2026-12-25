import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { SETTING_ROUTE_WORKSPACE_SUBSCRIPTION } from "@/app/router";
import { RouterLink } from "@/components/RouterLink";
import {
  useServerInfo,
  useSubscription,
  useWorkspacePermission,
} from "@/hooks/useAppState";
import { planTitleKey } from "@/types/plan";

export function VersionMenuItem({ onCloseMenu }: { onCloseMenu: () => void }) {
  const { t } = useTranslation();
  const serverInfo = useServerInfo();
  const { subscription, isSaaSMode } = useSubscription();
  const canManageSettings = useWorkspacePermission("bb.settings.set");

  const version = serverInfo?.version ?? "";
  const gitCommitBE = serverInfo?.gitCommit || "unknown";
  const gitCommitFE = import.meta.env.GIT_COMMIT || "unknown";
  const planLabel = t(
    planTitleKey(subscription?.plan, isSaaSMode) ??
      "settings.sidebar.subscription"
  );

  const formattedVersion = useMemo(() => {
    if (version && version.split(".").length === 3) {
      return `v${version}`;
    }
    return version || "unknown";
  }, [version]);

  return (
    <>
      <div className="px-3 py-2">
        <div className="mb-2 flex items-center gap-x-2">
          {canManageSettings ? (
            <RouterLink
              to={{ name: SETTING_ROUTE_WORKSPACE_SUBSCRIPTION }}
              className="cursor-pointer text-sm text-accent hover:underline max-md:flex max-md:min-h-11 max-md:min-w-11 max-md:items-center"
              onClick={onCloseMenu}
            >
              {planLabel}
            </RouterLink>
          ) : (
            <span className="text-sm text-control-light">{planLabel}</span>
          )}
        </div>

        {!serverInfo?.saas ? (
          <>
            <div className="flex w-full items-center justify-between gap-x-2 rounded-xs px-0 py-1 text-left text-sm text-control">
              <span className="flex items-center gap-x-2">
                {formattedVersion}
              </span>
            </div>

            <div className="mt-1 text-xs text-control-light">
              <div>BE Git hash: {gitCommitBE.slice(0, 7)}</div>
              <div>FE Git hash: {gitCommitFE.slice(0, 7)}</div>
            </div>
          </>
        ) : null}
      </div>
    </>
  );
}
