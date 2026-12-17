import { createContextValues } from "@connectrpc/connect";
import dayjs from "dayjs";
import { Check, Cloud, Copy, Download, Pencil } from "lucide-react";
import { type ChangeEvent, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { subscriptionServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { InstanceAssignmentSheet } from "@/components/InstanceAssignmentSheet";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormLabel } from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip } from "@/components/ui/tooltip";
import { WorkspacePageLayout } from "@/components/WorkspacePageLayout";
import {
  useNotify,
  useServerState,
  useSubscriptionState,
  useWorkspacePermission,
} from "@/hooks/useAppState";
import { writeTextToClipboard } from "@/lib/clipboard";
import { getResourceId, workspaceNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { ENTERPRISE_INQUIRE_LINK } from "@/types";
import { planTitleKey } from "@/types/plan";
import {
  BillingInterval,
  PlanFeature,
  PlanType,
  type PurchasePlan,
  PurchasePlanAdditional_Type,
} from "@/types/proto-es/v1/subscription_service_pb";
import { CloudSeatBilling, formatUSD } from "./CloudSeatBilling";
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

  const allowManage = useWorkspacePermission("bb.subscription.manage");
  const allowListInstances = useWorkspacePermission("bb.instances.list");
  const allowManageInstanceLicenses = allowManage && allowListInstances;

  const {
    subscription,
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

  const planLabel = t(
    planTitleKey(currentPlan, isSaaSMode) ?? "common.unknown"
  );
  const isCloud = currentPlan === PlanType.CLOUD;
  const isSelfHosted = !isSaaSMode && !isCloud;
  const statLayout = isCloud
    ? "row-span-2 grid grid-rows-subgrid items-center gap-y-1"
    : "flex flex-col";
  const statValue = isCloud
    ? "flex items-baseline gap-1.5 text-2xl font-bold tabular-nums"
    : "mt-1 text-4xl flex items-center gap-2";

  const showAssignments =
    !hasUnifiedInstanceLicense &&
    (currentPlan === PlanType.TEAM || currentPlan === PlanType.ENTERPRISE);
  const formatLimit = (limit: number) =>
    limit === Number.MAX_VALUE ? t("common.unlimited") : String(limit);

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
    <WorkspacePageLayout className={isCloud ? "@container" : undefined}>
      {/* Plan stats grid */}
      <div
        className={cn(
          "grid w-full grid-cols-2 gap-6 mb-4",
          isCloud
            ? allowManageInstanceLicenses
              ? "@3xl:grid-cols-4"
              : "@lg:grid-cols-3"
            : "lg:grid-cols-3 3xl:grid-cols-4"
        )}
      >
        {/* Current plan */}
        <div className={statLayout}>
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
          <div
            className={cn(
              "text-accent",
              isCloud ? statValue : "mt-1 text-3xl lg:text-4xl"
            )}
          >
            {planLabel}
          </div>
        </div>

        {/* Expires at */}
        {!isFreePlan && !isCloud && (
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
        {!isExpired && isTrialing && currentPlan === PlanType.ENTERPRISE && (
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
          <div className={statLayout}>
            <dt className="text-main">
              {isCloud
                ? t("common.instances")
                : showAssignments
                  ? t("subscription.instance-assignment.used-and-total-license")
                  : t(
                      "subscription.instance-assignment.used-and-total-instance"
                    )}
            </dt>
            <div className={statValue}>
              {showAssignments ? (
                <>
                  <span>
                    {activatedInstanceCount}
                    <span className="font-mono text-control-light"> / </span>
                    {formatLimit(instanceLicenseCount)}
                  </span>
                  <Button
                    appearance="secondary"
                    size="sm"
                    onClick={onManageInstanceLicenses}
                  >
                    <Pencil className="h-5 w-5" />
                  </Button>
                </>
              ) : (
                <>
                  {totalInstanceCount}
                  <span className="font-mono text-control-light">/</span>
                  {formatLimit(instanceCountLimit)}
                </>
              )}
            </div>
          </div>
        )}

        {/* User count */}
        <div className={statLayout}>
          <div className="text-main">
            {isCloud
              ? t("common.users")
              : t("subscription.instance-assignment.used-and-total-user")}
          </div>
          <div className={statValue}>
            {userCountInIam}
            <span className="font-mono text-control-light">/</span>
            {formatLimit(userCountLimit)}
          </div>
        </div>

        {/* Active VCS user count */}
        <div className={statLayout}>
          <div className="flex items-center gap-x-2 text-main">
            {t("subscription.vcs-users.active")}
            {allowManage && (
              <IconButton
                icon={Download}
                appearance="secondary"
                size={isCloud ? "xs" : "sm"}
                onClick={() => void handleDownloadVCSUsers()}
                title={t("subscription.vcs-users.download")}
                aria-label={t("subscription.vcs-users.download")}
              />
            )}
          </div>
          <div className={statValue}>
            {activeVcsUserCount}
            <span className="font-mono text-control-light">/</span>
            {formatLimit(userCountLimit)}
          </div>
        </div>
      </div>

      {isSaaSMode &&
        isCloud &&
        subscription?.entitlements &&
        workspaceResourceName && (
          <CloudPlanCard
            key={workspaceResourceName}
            allowManage={allowManage}
            instanceLimit={formatLimit(instanceCountLimit)}
            userLimit={userCountLimit}
            used={userCountInIam}
            auditDays={subscription.entitlements.auditLogRetentionDays}
            features={subscription.entitlements.features}
          />
        )}
      {!isCloud && <Separator className="my-6" />}

      {/* Workspace ID (self-hosted only) */}
      {isSelfHosted && (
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
          <Separator className="my-6" />
        </>
      )}

      {/* SaaS: Purchase UI */}
      {isSaaSMode && subscription && !isCloud && !isExpired && (
        <PurchaseSection
          key={workspaceResourceName}
          onRequireEnterprise={onRequireEnterprise}
        />
      )}

      {/* Self-hosted: Upload license */}
      {isSelfHosted && isSelfHostLicense && (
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
      {showAssignments && (
        <InstanceAssignmentSheet
          open={showInstanceAssignmentSheet}
          onOpenChange={setShowInstanceAssignmentSheet}
        />
      )}
    </WorkspacePageLayout>
  );
}

const cloudHighlights = [
  PlanFeature.FEATURE_PRE_DEPLOYMENT_SQL_REVIEW,
  PlanFeature.FEATURE_WEB_BASED_SQL_EDITOR,
  PlanFeature.FEATURE_APPROVAL_WORKFLOW,
  PlanFeature.FEATURE_DATA_MASKING,
  PlanFeature.FEATURE_RISK_ASSESSMENT,
  PlanFeature.FEATURE_CUSTOM_ROLES,
  PlanFeature.FEATURE_ONE_CLICK_DATA_ROLLBACK,
  PlanFeature.FEATURE_GOOGLE_AND_GITHUB_SSO,
  PlanFeature.FEATURE_AUDIT_LOG,
];

function CloudPlanCard({
  allowManage,
  instanceLimit,
  userLimit,
  used,
  auditDays,
  features,
}: {
  allowManage: boolean;
  instanceLimit: string;
  userLimit: number;
  used: number;
  auditDays: number;
  features: PlanFeature[];
}) {
  const { t } = useTranslation();
  const included = cloudHighlights.filter(
    (feature) =>
      features.includes(feature) &&
      (feature !== PlanFeature.FEATURE_AUDIT_LOG || auditDays !== 0)
  );
  const [offer, setOffer] = useState<PurchasePlan | "loading" | "failed">(
    "loading"
  );
  const poll = useAppStore((s) => s.pollSubscriptionUntil);

  useEffect(() => {
    if (offer !== "loading") return;
    const controller = new AbortController();
    const { signal } = controller;
    subscriptionServiceClientConnect
      .listPurchasePlans(
        {},
        {
          signal,
          contextValues: createContextValues().set(silentContextKey, true),
        }
      )
      .then(({ plans }) => {
        if (signal.aborted) return;
        const cloud = plans.find(
          (plan) =>
            plan.type === PlanType.CLOUD &&
            plan.billingMethods.some(
              (method) => method.interval === BillingInterval.MONTH
            )
        );
        setOffer(cloud ?? "failed");
      })
      .catch(() => {
        if (!signal.aborted) setOffer("failed");
      });
    return () => controller.abort();
  }, [offer]);

  const plan = typeof offer === "object" ? offer : undefined;
  const rate = plan?.additionals.find(
    (item) =>
      item.type === PurchasePlanAdditional_Type.USER &&
      item.unitPrice > 0 &&
      item.freeCount > 0
  );
  const canPurchase = plan?.selfServicePurchase && !!rate;
  useEffect(() => {
    if (
      !allowManage ||
      offer === "loading" ||
      canPurchase ||
      !new URL(window.location.href).searchParams.get("session_id")
    )
      return;
    // A legacy replacement may finish before the Cloud offer loads.
    const controller = new AbortController();
    void poll((s) => s.plan === PlanType.TEAM && !s.trialing, {
      signal: controller.signal,
    });
    return () => controller.abort();
  }, [allowManage, canPurchase, offer, poll]);
  return (
    <section className="grid gap-6 rounded-sm border border-block-border bg-background p-4 @lg:p-6 @3xl:grid-cols-5 @3xl:gap-8">
      <div className="flex flex-col gap-4 @3xl:col-span-3">
        <div className="flex flex-col gap-2">
          <h2 className="flex items-center gap-2 text-2xl font-bold text-main">
            <Cloud className="size-6 text-accent" aria-hidden="true" />
            {t("subscription.plan.cloud.title")}
          </h2>
          <p className="text-sm text-control-light">
            {t("subscription.plan.cloud.description")}
          </p>
        </div>
        {included.length > 0 && (
          <>
            <h3 className="text-base font-semibold text-main">
              {t("subscription.plan.cloud.features")}
            </h3>
            <ul className="grid gap-x-4 gap-y-3 text-sm text-main @lg:grid-cols-2">
              {included.map((feature) => (
                <li key={feature} className="flex items-start gap-1.5">
                  <Check
                    className="mt-0.5 size-4 shrink-0 text-accent"
                    aria-hidden="true"
                  />
                  {feature === PlanFeature.FEATURE_AUDIT_LOG && auditDays > 0
                    ? t("subscription.plan.cloud.audit-days", {
                        days: auditDays,
                      })
                    : t(
                        `dynamic.subscription.features.${PlanFeature[feature]}.title`
                      )}
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
      <div className="flex flex-col gap-4 @3xl:col-span-2">
        {offer === "loading" && (
          <p role="status" className="text-sm text-control-light">
            {t("common.loading")}
          </p>
        )}
        {offer !== "loading" && !rate && (
          <Alert
            variant="error"
            title={t("subscription.plan.cloud.price-unavailable")}
            actions={
              <AlertActions>
                <Button
                  size="sm"
                  appearance="outline"
                  onClick={() => setOffer("loading")}
                >
                  {t("common.retry")}
                </Button>
              </AlertActions>
            }
          />
        )}
        {plan && rate && (
          <>
            <div className="flex flex-col gap-1">
              <p className="flex flex-wrap items-baseline gap-x-2 text-sm text-control-light">
                <span className="text-2xl font-bold text-main">
                  {formatUSD(rate.unitPrice)}
                </span>{" "}
                {t("subscription.plan.cloud.price")}
              </p>
              <p className="text-sm text-main">
                {t("subscription.plan.cloud.included", {
                  users: rate.freeCount,
                  instances: instanceLimit,
                })}
              </p>
              {userLimit > rate.freeCount && (
                <p className="text-sm text-main">
                  {t("subscription.plan.cloud.purchased", {
                    seats: userLimit - rate.freeCount,
                  })}
                </p>
              )}
            </div>
            {allowManage &&
              (canPurchase ? (
                <CloudSeatBilling
                  rate={rate}
                  userLimit={userLimit}
                  used={used}
                />
              ) : (
                <p className="text-sm text-control-light">
                  {t("subscription.plan.cloud.unavailable")}
                </p>
              ))}
          </>
        )}
      </div>
    </section>
  );
}
