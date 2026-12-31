import { useTranslation } from "react-i18next";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";

export function AccountScope({ projectName }: { projectName?: string }) {
  const { t } = useTranslation();
  const workspace = useAppStore(
    (s) => s.workspace?.title || s.workspaceResourceName()
  );
  return (
    <span className="block text-control-light wrap-anywhere">
      {projectName
        ? t("account-list.project-scope", {
            name: projectName.slice(projectNamePrefix.length),
          })
        : t("account-list.workspace-scope", { name: workspace })}
    </span>
  );
}
