import { useTranslation } from "react-i18next";
import { ExternalUrlAlert } from "@/components/ExternalUrlAlert";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { MCPAccessPolicySection } from "./mcp/MCPAccessPolicySection";
import { MCPConnectSection } from "./mcp/MCPConnectSection";

export function MCPPage() {
  const { t } = useTranslation();

  return (
    <WorkspacePageLayout>
      <WorkspacePageInfo description={t("settings.mcp.description")} />

      <ExternalUrlAlert actionAppearance="outline" />

      <div className="divide-y divide-block-border">
        <MCPAccessPolicySection />
        <MCPConnectSection />
      </div>
    </WorkspacePageLayout>
  );
}
