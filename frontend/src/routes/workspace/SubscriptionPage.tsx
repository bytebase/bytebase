import { createContextValues } from "@connectrpc/connect";
import dayjs from "dayjs";
import { Copy, Download, Pencil } from "lucide-react";
import { type ChangeEvent, useState } from "react";
import { useTranslation } from "react-i18next";
import { subscriptionServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { InstanceAssignmentSheet } from "@/components/InstanceAssignmentSheet";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormLabel } from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip } from "@/components/ui/tooltip";
import { WorkspacePageLayout } from "@/components/WorkspacePageLayout";
import {
  useNotify,
  useServerState,
  useSubscriptionState,
} from "@/hooks/useAppState";
import { writeTextToClipboard } from "@/lib/clipboard";
import { getResourceId, workspaceNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { ENTERPRISE_INQUIRE_LINK } from "@/types";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { PurchaseSection } from "./PurchaseSection";

interface SubscriptionPageProps {
  onRequireEnterprise?: () => void;
  onManageInstanceLicenses?: () => void;
}

export function SubscriptionPage({
  onRequireEnterprise: onRequireEnterpriseProp,
  onManageInstanceLicenses: onManageInstanceLicensesProp,
}: SubscriptionPageProps) {
  const { t } = useTranslation();
  const notify = useNotify();

  const allowManage = hasWorkspacePermissionV2("bb.subscription.manage");
  const allowManageInstanceLicenses =
    allowManage && hasWorkspacePermissionV2("bb.instances.list");

  const {
    uploadLicense,
    currentPlan,
    isFreePlan,
    isTrialing,
    isExpired,
    showTrial,
    trialingDays,
    expireAt,
    instanceCountLimit,
    instanceLicenseCount,
    hasUnifiedInstanceLicense,
    userCountLimit,
  } = useSubscriptionState();
  const {
    isSaaSMode,
    userCountInIam,
    totalInstanceCount,
    activatedInstanceCount,
    activeVcsUserCount,
    workspaceResourceName,
  } = useServerState();
  const isSelfHostLicense =
    import.meta.env.MODE.toLowerCase() !== "release-aws";
  const workspaceId = getResourceId(workspaceResourceName, workspaceNamePrefix);

  const [license, setLicense] = useState("");
  const [loading, setLoading] = useState(false);
  const [copied, setCopied] = useState(false);
  const [showInstanceAssignmentSheet, setShowInstanceAssignmentSheet] =
    useState(false);
  const subscriptionUnavailable = useAppStore((state) =>
    state.subscriptionUnavailable()
  );

  if (subscriptionUnavailable) {
    return (
      <WorkspacePageLayout>
        <SubscriptionLoadError />
      </WorkspacePageLayout>
    );
  }

  const disabled = loading || !license;
  const onRequireEnterprise =
    onRequireEnterpriseProp ??
    (() => window.open(ENTERPRISE_INQUIRE_LINK, "_blank"));
  const onManageInstanceLicenses =
    onManageInstanceLicensesProp ??
    (() => setShowInstanceAssignmentSheet(true));

  let planType: "FREE" | "TEAM" | "ENTERPRISE" = "FREE";
  let planLabel = t("subscription.plan.free.title");
  if (currentPlan === PlanType.TEAM) {
    planType = "TEAM";
    planLabel = t("subscription.plan.team.title");
  } else if (currentPlan === PlanType.ENTERPRISE) {
    planType = "ENTERPRISE";
    planLabel = t("subscription.plan.enterprise.title");
  }

  const userLimit =
    userCountLimit === Number.MAX_VALUE
      ? t("common.unlimited")
      : `${userCountLimit}`;

  const totalLicenseCount =
    instanceLicenseCount === Number.MAX_VALUE
      ? t("common.unlimited")
      : `${instanceLicenseCount}`;

  const handleUpload = async () => {
    if (disabled) return;
    setLoading(true);
    try {
      await uploadLicense(license);
      notify({
        module: "bytebase",
        style: "SUCCESS",
        title: t("subscription.update.success.title"),
        description: t("subscription.update.success.description"),
      });
      setLicense("");
    } catch {
      notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("subscription.update.failure.title"),
        description: t("subscription.update.failure.description"),
      });
    } finally {
      setLoading(false);
    }
  };

  const handleCopy = async () => {
    if (await writeTextToClipboard(workspaceId)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } else {
      // Clipboard API not available
    }
  };

  const handleDownloadVCSUsers = async () => {
    try {
      const body =
        await subscriptionServiceClientConnect.exportVCSProviderUsers(
          {},
          {
            contextValues: createContextValues().set(silentContextKey, true),
          }
        );
      const blob = new Blob([new TextDecoder().decode(body.content)], {
        type: "text/csv; charset=utf-8",
      });
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = `active-vcs-users.${dayjs().format("YYYY-MM-DDTHH-mm-ss")}.csv`;
      document.body.appendChild(anchor);
      anchor.click();
      document.body.removeChild(anchor);
      URL.revokeObjectURL(url);
    } catch {
      notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("subscription.vcs-users.download-failure.title"),
        description: t("subscription.vcs-users.download-failure.description"),
      });
    }
  };

  return (
    <WorkspacePageLayout>
      {/* Plan stats grid */}
      <div className="w-full grid grid-cols-2 gap-6 lg:grid-cols-3 3xl:grid-cols-4 mb-4">
        {/* Current plan */}
        <div className="flex flex-col text-left">
          <div className="flex items-center text-main">
            {t("subscription.current")}
            {isExpired && (
              <Badge variant="destructive" className="ml-2 h-6">
                {t("subscription.expired")}
              </Badge>
            )}
            {!isExpired && isTrialing && (
              <Badge variant="secondary" className="ml-2 h-6">
                {t("subscription.trialing")}
              </Badge>
            )}
          </div>
          <div className="text-accent mt-1 text-3xl lg:text-4xl">
            {planLabel}
          </div>
        </div>

        {/* Expires at */}
        {!isFreePlan && (
          <div className="flex flex-col text-left">
            <div className="text-main">{t("subscription.expires-at")}</div>
            <dd className="mt-1 text-3xl lg:text-4xl">{expireAt || "N/A"}</dd>
          </div>
        )}

        {/* Free trial */}
        {showTrial && allowManage && (
          <div className="flex flex-col text-left">
            <div className="text-main">{t("subscription.try-for-free")}</div>
            <div className="mt-1">
              <Button className="text-lg" onClick={onRequireEnterprise}>
                {t("subscription.enterprise-free-trial", {
                  days: trialingDays,
                })}
              </Button>
            </div>
          </div>
        )}

        {/* Inquire enterprise */}
        {isTrialing && planType === "ENTERPRISE" && (
          <div className="flex flex-col text-left">
            <div className="text-main">
              {t("subscription.inquire-enterprise-plan")}
            </div>
            <div className="mt-1">
              <Button className="text-lg" onClick={onRequireEnterprise}>
                {t("subscription.contact-us")}
              </Button>
            </div>
          </div>
        )}

        {/* Instance license stats */}
        {allowManageInstanceLicenses && (
          <InstanceLicenseStats
            planType={planType}
            instanceCountLimit={instanceCountLimit}
            totalInstanceCount={totalInstanceCount}
            hasUnifiedInstanceLicense={hasUnifiedInstanceLicense}
            activatedCount={activatedInstanceCount}
            totalLicenseCount={totalLicenseCount}
            onManageInstanceLicenses={onManageInstanceLicenses}
          />
        )}

        {/* User count */}
        <div className="flex flex-col text-left">
          <div className="text-main">
            {t("subscription.instance-assignment.used-and-total-user")}
          </div>
          <div className="mt-1 text-4xl flex items-center gap-2">
            {userCountInIam}
            <span className="font-mono text-control-light">/</span>
            {userLimit}
          </div>
        </div>

        {/* Active VCS user count */}
        <div className="flex flex-col text-left">
          <div className="flex items-center gap-x-2 text-main">
            {t("subscription.vcs-users.active")}
            {allowManage && (
              <Button
                appearance="secondary"
                size="sm"
                onClick={() => void handleDownloadVCSUsers()}
                title={t("subscription.vcs-users.download")}
                aria-label={t("subscription.vcs-users.download")}
              >
                <Download className="h-4 w-4" />
              </Button>
            )}
          </div>
          <div className="mt-1 text-4xl flex items-center gap-2">
            {activeVcsUserCount}
            <span className="font-mono text-control-light">/</span>
            {userLimit}
          </div>
        </div>
      </div>

      {/* Divider */}
      <hr className="my-6 border-t border-block-border" />

      {/* Workspace ID (self-hosted only) */}
      {!isSaaSMode && (
        <>
          <FormField
            title={t("settings.general.workspace.id")}
            description={t("settings.general.workspace.id-description")}
          >
            <div className="flex items-center gap-x-2">
              <Input
                id="subscription-workspace-id"
                readOnly
                value={workspaceId}
                onClick={(e) => (e.target as HTMLInputElement).select()}
              />
              <FormLabel
                htmlFor="subscription-workspace-id"
                className="sr-only"
              >
                {t("settings.general.workspace.id")}
              </FormLabel>
              <Tooltip
                content={t("common.copy-workspace-id")}
                render={
                  <IconButton
                    icon={Copy}
                    appearance="outline"
                    size="md"
                    onClick={handleCopy}
                    aria-label={t("common.copy-workspace-id")}
                  />
                }
              >
                {null}
              </Tooltip>
              <span
                className={cn("text-sm text-success", !copied && "invisible")}
                aria-hidden={!copied}
              >
                {t("common.copied")}
              </span>
            </div>
          </FormField>
          <hr className="my-6 border-t border-block-border" />
        </>
      )}

      {/* SaaS: Purchase UI */}
      {isSaaSMode && (
        <PurchaseSection onRequireEnterprise={onRequireEnterprise} />
      )}

      {/* Self-hosted: Upload license */}
      {!isSaaSMode && isSelfHostLicense && (
        <FormFieldGroup className="mt-4">
          <FormField
            title={t("subscription.upload-license")}
            description={
              <>
                {t("subscription.description")} {t("subscription.plan-compare")}{" "}
                <LearnMoreLink href="https://www.bytebase.com/pricing?source=console" />
                {showTrial && allowManage && (
                  <Button
                    appearance="link"
                    size="sm"
                    className="ml-1"
                    onClick={onRequireEnterprise}
                  >
                    {t("subscription.plan.try")}
                  </Button>
                )}
              </>
            }
          >
            <FormLabel htmlFor="subscription-license" className="sr-only">
              {t("subscription.upload-license")}
            </FormLabel>
            <Textarea
              id="subscription-license"
              value={license}
              onChange={(e: ChangeEvent<HTMLTextAreaElement>) =>
                setLicense(e.target.value)
              }
              disabled={!allowManage}
              placeholder={t("common.sensitive-placeholder")}
            />
            <div className="ml-auto mt-3">
              <Button
                disabled={disabled || !allowManage}
                onClick={handleUpload}
                className="capitalize"
              >
                {t("subscription.upload-license")}
              </Button>
            </div>
          </FormField>
        </FormFieldGroup>
      )}
      {!hasUnifiedInstanceLicense && (
        <InstanceAssignmentSheet
          open={showInstanceAssignmentSheet}
          onOpenChange={setShowInstanceAssignmentSheet}
        />
      )}
    </WorkspacePageLayout>
  );
}

function InstanceLicenseStats({
  planType,
  instanceCountLimit,
  totalInstanceCount,
  hasUnifiedInstanceLicense,
  activatedCount,
  totalLicenseCount,
  onManageInstanceLicenses,
}: {
  planType: string;
  instanceCountLimit: number;
  totalInstanceCount: number;
  hasUnifiedInstanceLicense: boolean;
  activatedCount: number;
  totalLicenseCount: string;
  onManageInstanceLicenses: () => void;
}) {
  const { t } = useTranslation();
  const instanceLimit =
    instanceCountLimit === Number.MAX_VALUE
      ? t("common.unlimited")
      : `${instanceCountLimit}`;

  if (planType === "FREE" || hasUnifiedInstanceLicense) {
    return (
      <div className="flex flex-col text-left">
        <dt className="text-main">
          {t("subscription.instance-assignment.used-and-total-instance")}
        </dt>
        <div className="mt-1 text-4xl flex items-center gap-2">
          {totalInstanceCount}
          <span className="font-mono text-control-light">/</span>
          {instanceLimit}
        </div>
      </div>
    );
  }

  return (
    <>
      <div className="flex flex-col text-left">
        <dt className="text-main">
          {t("subscription.instance-assignment.used-and-total-license")}
        </dt>
        <div className="mt-1 text-4xl flex items-center gap-2">
          <span>
            {activatedCount}
            <span className="font-mono text-control-light"> / </span>
            {totalLicenseCount}
          </span>
          <Button
            appearance="secondary"
            size="sm"
            onClick={onManageInstanceLicenses}
          >
            <Pencil className="h-5 w-5" />
          </Button>
        </div>
      </div>
    </>
  );
}
