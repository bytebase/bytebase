import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import sharePointIcon from "@/assets/export/sharepoint.svg";
import { FeatureAttention } from "@/components/FeatureAttention";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { ListResults } from "@/components/ListFeedback";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { usePlanFeature } from "@/hooks/useAppState";
import {
  Setting_SettingName,
  SharePointSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { useIntegrationSetting } from "../useIntegrationSetting";
import { SharePointSheet } from "./SharePointSheet";

const emptySharePoint = create(SharePointSettingSchema);

export function ExportDestinationsPage() {
  const { t } = useTranslation();
  const { payload, loading, missing, retry } = useIntegrationSetting(
    Setting_SettingName.EXPORT
  );
  const config = payload?.case === "export" ? payload.value : undefined;
  const sharePoint = config?.sharepoint ?? emptySharePoint;
  const hasFeature = usePlanFeature(PlanFeature.FEATURE_SHAREPOINT_EXPORT);
  const allowEdit = hasWorkspacePermissionV2("bb.settings.set") && hasFeature;
  const [sharePointOpen, setSharePointOpen] = useState(false);
  const [sessionKey, setSessionKey] = useState(0);

  const openSharePoint = () => {
    setSessionKey((key) => key + 1);
    setSharePointOpen(true);
  };

  return (
    <WorkspacePageLayout>
      <WorkspacePageInfo
        description={
          <>
            {t("settings.export-destinations.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/security/database-permission/export/sharepoint?source=console" />
          </>
        }
      />
      <FeatureAttention feature={PlanFeature.FEATURE_SHAREPOINT_EXPORT} />
      {loading ? (
        <div role="status">{t("common.loading")}</div>
      ) : (
        <ListResults
          resource={{ label: t("settings.sidebar.export-destinations") }}
          failure={config || missing ? undefined : "initial"}
          onRetry={retry}
        >
          <div className="overflow-hidden rounded-sm border border-block-border">
            <Table>
              <TableHeader>
                <TableRow className="bg-control-bg">
                  <TableHead>
                    {t("settings.export-destinations.provider")}
                  </TableHead>
                  <TableHead className="hidden sm:table-cell">
                    {t("common.status")}
                  </TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                <DestinationRow
                  icon={sharePointIcon}
                  title={t("export-data.destination.sharepoint")}
                  caption={t("settings.sharepoint.caption")}
                  configured={sharePoint.tenantId !== ""}
                  allowEdit={allowEdit}
                  onOpen={openSharePoint}
                />
              </TableBody>
            </Table>
          </div>
        </ListResults>
      )}
      <SharePointSheet
        open={sharePointOpen}
        sessionKey={sessionKey}
        stored={sharePoint}
        allowEdit={allowEdit}
        onClose={() => setSharePointOpen(false)}
      />
    </WorkspacePageLayout>
  );
}

function DestinationRow({
  icon,
  title,
  caption,
  configured,
  allowEdit,
  onOpen,
}: {
  icon: string;
  title: string;
  caption: string;
  configured: boolean;
  allowEdit: boolean;
  onOpen: () => void;
}) {
  const { t } = useTranslation();
  const action = !configured
    ? t("common.configure")
    : allowEdit
      ? t("common.edit")
      : t("common.view");
  const statusBadge = configured ? (
    <Badge variant="success" className="whitespace-nowrap">
      {t("settings.export-destinations.configured")}
    </Badge>
  ) : (
    <Badge className="whitespace-nowrap">
      {t("settings.export-destinations.not-configured")}
    </Badge>
  );
  return (
    <TableRow>
      <TableCell>
        <div className="flex items-center gap-x-3">
          <img src={icon} alt="" className="size-6 shrink-0" />
          <div className="flex min-w-0 flex-col items-start gap-y-1">
            <span className="font-medium text-main">{title}</span>
            <span className="text-xs text-control-light">{caption}</span>
            <span className="sm:hidden">{statusBadge}</span>
          </div>
        </div>
      </TableCell>
      <TableCell className="hidden sm:table-cell">{statusBadge}</TableCell>
      <TableCell className="text-right">
        <Button
          appearance="outline"
          size="sm"
          aria-label={`${action} ${title}`}
          disabled={!configured && !allowEdit}
          onClick={onOpen}
        >
          {action}
        </Button>
      </TableCell>
    </TableRow>
  );
}
