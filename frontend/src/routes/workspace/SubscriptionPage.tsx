import { fromJson, type JsonValue } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import dayjs from "dayjs";
import {
  ArrowUpRight,
  Building2,
  Check,
  Cloud,
  Copy,
  Download,
  GitBranch,
  Layers,
  type LucideIcon,
  Server,
  SlidersHorizontal,
  Upload,
  Users,
} from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { subscriptionServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { HumanizeTs } from "@/components/HumanizeTs";
import { InstanceAssignmentSheet } from "@/components/InstanceAssignmentSheet";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { FormField, FormLabel } from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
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
import { effectiveLimit, planTitleKey } from "@/types/plan";
import planData from "@/types/plan.yaml";
import {
  BillingInterval,
  PlanConfigSchema,
  PlanFeature,
  PlanType,
  type PurchasePlan,
  PurchasePlanAdditional_Type,
} from "@/types/proto-es/v1/subscription_service_pb";
import { getTimeForPbTimestampProtoEs } from "@/types/timestamp";
import {
  CloudSeatBilling,
  CloudSeatPricing,
  formatUSD,
} from "./CloudSeatBilling";

// Catalog defaults are for comparing plans, not the current workspace's limits.
const freePlan = fromJson(PlanConfigSchema, planData as JsonValue).plans.find(
  (plan) => plan.type === PlanType.FREE
);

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
    isExpired,
    instanceCountLimit,
    instanceLicenseCount,
    hasSplitInstanceLicense: showAssignments,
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

  const [editingLicense, setEditingLicense] = useState(false);
  const [copiedWorkspaceId, setCopiedWorkspaceId] = useState<string>();
  const copied = copiedWorkspaceId === workspaceId;
  useEffect(() => {
    if (!copiedWorkspaceId) return;
    const timer = setTimeout(() => setCopiedWorkspaceId(undefined), 2000);
    return () => clearTimeout(timer);
  }, [copiedWorkspaceId]);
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
  const showSelfHostedPlans = !isSaaSMode && !isCloud && isSelfHostLicense;
  const activeCard =
    showSelfHostedPlans &&
    !isExpired &&
    (currentPlan === PlanType.FREE || currentPlan === PlanType.ENTERPRISE)
      ? currentPlan
      : undefined;
  const licenseAction = isFreePlan
    ? t("subscription.upload-license")
    : t("subscription.replace-license");

  const canManageAssignments = allowManageInstanceLicenses && showAssignments;
  const canUploadLicense =
    showSelfHostedPlans && allowManage && !editingLicense;
  const formatLimit = (limit: number) =>
    effectiveLimit(limit) === Number.MAX_VALUE
      ? t("common.unlimited")
      : String(limit);
  const freeLimits =
    subscription && activeCard === PlanType.FREE
      ? {
          maximumSeatCount: userCountLimit,
          maximumInstanceCount: instanceCountLimit,
        }
      : freePlan;

  const handleCopy = async () => {
    if (await writeTextToClipboard(workspaceId)) {
      setCopiedWorkspaceId(workspaceId);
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
    <WorkspacePageLayout className="@container">
      <h1 className="sr-only">{t("settings.sidebar.subscription")}</h1>
      {(workspaceId || canManageAssignments || canUploadLicense) && (
        <header className="flex flex-wrap items-center gap-3">
          {workspaceId && (
            <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
              <span className="font-medium text-control-light">
                {t("settings.general.workspace.id")}
              </span>
              <div className="flex min-w-0 items-center gap-1 rounded-sm bg-control-bg py-1 pr-1 pl-2">
                <code className="select-all break-all text-main">
                  {workspaceId}
                </code>
                <Tooltip
                  content={
                    copied ? t("common.copied") : t("common.copy-workspace-id")
                  }
                  render={
                    <IconButton
                      icon={copied ? Check : Copy}
                      iconClassName={copied ? "text-success" : undefined}
                      appearance="secondary"
                      size="xs"
                      className="shrink-0 hover:bg-control-bg-hover"
                      onClick={handleCopy}
                      aria-label={t("common.copy-workspace-id")}
                    />
                  }
                >
                  {null}
                </Tooltip>
              </div>
              <span className="sr-only" role="status">
                {copied && t("common.copied")}
              </span>
            </div>
          )}
          {(canManageAssignments || canUploadLicense) && (
            <div className="ml-auto flex flex-wrap items-center gap-2">
              {canManageAssignments && (
                <Button appearance="outline" onClick={onManageInstanceLicenses}>
                  <SlidersHorizontal className="size-4" aria-hidden="true" />
                  {t("subscription.manage-assignments")}
                </Button>
              )}
              {canUploadLicense && (
                <Button onClick={() => setEditingLicense(true)}>
                  <Upload className="size-4" aria-hidden="true" />
                  {licenseAction}
                </Button>
              )}
            </div>
          )}
        </header>
      )}

      {showSelfHostedPlans && allowManage && editingLicense && (
        <LicenseForm
          key={workspaceResourceName}
          uploadLicense={uploadLicense}
          action={licenseAction}
          onClose={() => setEditingLicense(false)}
        />
      )}
      <dl
        className={cn(
          "grid gap-x-6 gap-y-2 py-2",
          allowManageInstanceLicenses ? "@2xl:grid-cols-4" : "@2xl:grid-cols-3"
        )}
      >
        <SummaryItem
          icon={Layers}
          label={t("subscription.current")}
          value={planLabel}
          detail={
            !isCloud &&
            !isFreePlan &&
            subscription?.expiresTime && (
              <>
                {!isExpired && `${t("subscription.expires-at")}: `}
                <HumanizeTs
                  mode="operational"
                  tsMs={getTimeForPbTimestampProtoEs(subscription.expiresTime)}
                />
              </>
            )
          }
        >
          {isExpired && (
            <Badge variant="destructive">{t("subscription.expired")}</Badge>
          )}
        </SummaryItem>
        <SummaryItem
          icon={Users}
          label={t("subscription.seats-used")}
          value={userCountInIam}
          limit={userCountLimit}
        />
        {allowManageInstanceLicenses && (
          <SummaryItem
            icon={Server}
            label={
              showAssignments
                ? t("subscription.activated-instances")
                : t("common.instances")
            }
            value={
              showAssignments ? activatedInstanceCount : totalInstanceCount
            }
            limit={showAssignments ? instanceLicenseCount : instanceCountLimit}
          />
        )}
        <SummaryItem
          icon={GitBranch}
          label={t("subscription.vcs-users.active")}
          value={activeVcsUserCount}
          limit={userCountLimit}
        >
          {allowManage && (
            <IconButton
              icon={Download}
              appearance="secondary"
              size="xs"
              onClick={() => void handleDownloadVCSUsers()}
              title={t("subscription.vcs-users.download")}
              aria-label={t("subscription.vcs-users.download")}
            />
          )}
        </SummaryItem>
      </dl>

      {isSaaSMode &&
        isCloud &&
        subscription?.entitlements &&
        workspaceResourceName && (
          <CloudPlanCard
            licenseExpiry={getTimeForPbTimestampProtoEs(
              subscription.expiresTime
            )}
            key={workspaceResourceName}
            allowManage={allowManage}
            instanceLimit={formatLimit(instanceCountLimit)}
            userLimit={userCountLimit}
            used={userCountInIam}
            auditDays={subscription.entitlements.auditLogRetentionDays}
            features={subscription.entitlements.features}
          />
        )}
      {showSelfHostedPlans && (
        <SelfHostedPlans
          currentPlan={activeCard}
          limits={
            freeLimits
              ? t("subscription.plan.free.limits", {
                  seats: formatLimit(freeLimits.maximumSeatCount),
                  instances: formatLimit(freeLimits.maximumInstanceCount),
                })
              : undefined
          }
          onContact={
            allowManage &&
            (activeCard !== PlanType.ENTERPRISE || subscription?.trialing)
              ? onRequireEnterprise
              : undefined
          }
        />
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

function SummaryItem({
  icon: Icon,
  label,
  value,
  limit,
  detail,
  children,
}: {
  icon: LucideIcon;
  label: string;
  children?: ReactNode;
} & (
  | { value: string; limit?: never; detail?: ReactNode }
  | { value: number; limit: number; detail?: never }
)) {
  const { t } = useTranslation();
  const unlimited = limit === Number.MAX_VALUE;
  return (
    <div className="grid grid-cols-[1fr_auto] items-center gap-2 @2xl:row-span-3 @2xl:grid-cols-1 @2xl:grid-rows-subgrid">
      <dt className="flex min-h-6 items-center gap-1.5 text-sm font-medium text-control-light">
        <Icon className="size-4 shrink-0" aria-hidden="true" />
        {label}
        {children}
      </dt>
      <dd
        className={cn(
          "flex flex-wrap items-baseline gap-1.5 text-2xl font-semibold tabular-nums",
          limit === undefined ? "text-accent" : "text-main"
        )}
      >
        {value}
        {limit !== undefined && (
          <span className="inline-flex gap-1 text-sm font-normal text-control-light">
            <span>/</span>
            {unlimited ? t("common.unlimited") : limit}
          </span>
        )}
      </dd>
      {detail && (
        <dd className="col-span-full text-pretty text-right text-xs text-control-light @2xl:text-left">
          {detail}
        </dd>
      )}
      {typeof value === "number" &&
        limit !== undefined &&
        !unlimited &&
        limit > 0 && (
          <dd
            aria-hidden="true"
            className="col-span-full h-1.5 overflow-hidden rounded-xs bg-block-border"
          >
            <div
              className="h-full bg-accent"
              style={{ width: Math.min(100, (value / limit) * 100) + "%" }}
            />
          </dd>
        )}
    </div>
  );
}

function LicenseForm({
  uploadLicense,
  action,
  onClose,
}: {
  uploadLicense: ReturnType<typeof useSubscriptionState>["uploadLicense"];
  action: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const notify = useNotify();
  const [license, setLicense] = useState("");
  const [loading, setLoading] = useState(false);
  const disabled = loading || !license;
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
      onClose();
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

  return (
    <div className="flex flex-col gap-3 border-b border-block-border pb-4">
      <FormField>
        <FormLabel htmlFor="subscription-license">
          {t("subscription.license-key")}
        </FormLabel>
        <Textarea
          id="subscription-license"
          value={license}
          onChange={(e) => setLicense(e.target.value)}
          spellCheck={false}
          autoComplete="off"
          disabled={loading}
          placeholder={t("common.sensitive-placeholder")}
        />
      </FormField>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-xs text-control-light">
          {t("subscription.description")}{" "}
          <a
            className="underline hover:text-main"
            href="https://www.bytebase.com/pricing?source=console"
            target="_blank"
            rel="noopener noreferrer"
          >
            {t("subscription.plan-compare")}
          </a>
        </p>
        <div className="ml-auto flex flex-wrap justify-end gap-2">
          <Button appearance="outline" disabled={loading} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button disabled={disabled} onClick={handleUpload}>
            {action}
          </Button>
        </div>
      </div>
    </div>
  );
}

function PlanHeading({
  icon: Icon,
  title,
  current,
}: {
  icon: LucideIcon;
  title: string;
  current: boolean;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <h2 className="flex items-center gap-2 text-lg font-semibold text-main">
        <Icon className="size-4 text-accent" aria-hidden="true" />
        {title}
      </h2>
      {current && (
        <Badge variant="success">
          <Check className="size-3" aria-hidden="true" />
          {t("subscription.current")}
        </Badge>
      )}
    </div>
  );
}

function PlanPrice({
  price,
  description,
}: {
  price: string;
  description: string;
}) {
  return (
    <p className="flex flex-wrap content-start items-baseline gap-x-2 text-sm text-control-light">
      <span className="text-2xl font-semibold tabular-nums text-main">
        {price}
      </span>
      {description}
    </p>
  );
}

function Highlights({ items }: { items: string[] }) {
  return (
    <ul className="flex flex-col gap-3 border-t border-block-border pt-4 text-sm text-main">
      {items.map((item) => (
        <li key={item} className="flex items-start gap-2">
          <Check
            className="mt-0.5 size-4 shrink-0 text-accent"
            aria-hidden="true"
          />
          {item}
        </li>
      ))}
    </ul>
  );
}

function SelfHostedPlans({
  currentPlan,
  limits,
  onContact,
}: {
  currentPlan?: PlanType;
  limits?: string;
  onContact?: () => void;
}) {
  const { t } = useTranslation();
  const cards = [
    {
      plan: PlanType.FREE,
      icon: Server,
      title: t("subscription.plan.free.name"),
      price: formatUSD(0),
      description: t("subscription.plan.free.per-month"),
      items: [
        ...(limits ? [limits] : []),
        t("dynamic.subscription.purchase.features.free.dcm"),
        t("dynamic.subscription.purchase.features.free.git"),
        t("subscription.plan.free.sql"),
        t("dynamic.subscription.purchase.features.free.backup"),
        t("dynamic.subscription.purchase.features.free.support"),
      ],
      action: (
        <a
          className={buttonVariants({ appearance: "outline" })}
          href="https://docs.bytebase.com/"
          target="_blank"
          rel="noopener noreferrer"
        >
          {t("subscription.plan.free.docs")}{" "}
          <ArrowUpRight className="size-4" aria-hidden="true" />
        </a>
      ),
    },
    {
      plan: PlanType.ENTERPRISE,
      icon: Building2,
      title: t("subscription.plan.enterprise.title"),
      price: t("subscription.purchase.custom"),
      description: t("subscription.plan.enterprise.limits"),
      items: [
        t("subscription.plan.enterprise.everything"),
        t("dynamic.subscription.purchase.features.enterprise.approval"),
        t("subscription.plan.enterprise.masking"),
        t("subscription.plan.enterprise.sso"),
        t("dynamic.subscription.purchase.features.enterprise.audit-log"),
        t("dynamic.subscription.purchase.features.enterprise.support"),
      ],
      action: onContact ? (
        <Button appearance="outline" onClick={onContact}>
          {t("subscription.contact-sales")}{" "}
          <ArrowUpRight className="size-4" aria-hidden="true" />
        </Button>
      ) : (
        <a
          className={buttonVariants({ appearance: "outline" })}
          href="https://www.bytebase.com/pricing?source=console"
          target="_blank"
          rel="noopener noreferrer"
        >
          {t("subscription.plan-compare")}{" "}
          <ArrowUpRight className="size-4" aria-hidden="true" />
        </a>
      ),
    },
  ];
  return (
    <div className="grid grid-cols-1 gap-4 @2xl:grid-cols-2">
      {cards.map((card) => (
        <section
          key={card.plan}
          className={cn(
            "flex min-w-0 flex-col gap-4 rounded-sm border p-4 @2xl:row-span-4 @2xl:grid @2xl:grid-rows-subgrid @3xl:p-6",
            card.plan === currentPlan ? "border-accent" : "border-block-border"
          )}
        >
          <PlanHeading
            icon={card.icon}
            title={card.title}
            current={card.plan === currentPlan}
          />
          <PlanPrice price={card.price} description={card.description} />
          <Highlights items={card.items} />
          <div className="mt-auto grid grid-cols-1">{card.action}</div>
        </section>
      ))}
    </div>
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
  licenseExpiry,
  allowManage,
  instanceLimit,
  userLimit,
  used,
  auditDays,
  features,
}: {
  licenseExpiry?: number;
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

  useEffect(() => {
    if (licenseExpiry !== undefined || offer !== "loading") return;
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
  }, [offer, licenseExpiry]);

  const plan =
    licenseExpiry === undefined && typeof offer === "object"
      ? offer
      : undefined;
  const rate = plan?.additionals.find(
    (item) =>
      item.type === PurchasePlanAdditional_Type.USER &&
      item.unitPrice > 0 &&
      item.freeCount > 0
  );
  const canPurchase = plan?.selfServicePurchase && !!rate;
  return (
    <section className="grid rounded-sm border border-block-border @2xl:grid-cols-2">
      <div className="flex min-w-0 flex-col gap-4 p-4 @3xl:p-6">
        <PlanHeading
          icon={Cloud}
          title={t("subscription.plan.cloud.title")}
          current
        />
        {rate ? (
          <div className="flex flex-col gap-1">
            <PlanPrice
              price={formatUSD(0)}
              description={t("subscription.plan.cloud.included", {
                users: rate.freeCount,
              })}
            />
            <p className="text-sm text-control-light">
              {t("subscription.plan.cloud.instances", {
                instances: instanceLimit,
              })}
            </p>
          </div>
        ) : (
          <p className="text-sm text-control-light">
            {t("subscription.plan.cloud.description")}
          </p>
        )}
        {included.length > 0 && (
          <>
            <h3 className="sr-only">{t("subscription.plan.cloud.features")}</h3>
            <Highlights
              items={included.map((feature) =>
                feature === PlanFeature.FEATURE_GOOGLE_AND_GITHUB_SSO
                  ? t("subscription.plan.cloud.sign-in")
                  : t(
                      `dynamic.subscription.features.${PlanFeature[feature]}.title`
                    )
              )}
            />
          </>
        )}
      </div>
      <div className="flex min-w-0 flex-col gap-4 border-t border-block-border bg-control-bg/30 p-4 @2xl:border-t-0 @2xl:border-l @3xl:p-6">
        {licenseExpiry !== undefined ? (
          <>
            <h3 className="font-semibold">
              {t("subscription.plan.cloud.included-seats", {
                seats: userLimit,
              })}
            </h3>
            <p className="text-sm text-control-light">
              {t("subscription.expires-at")}:{" "}
              <HumanizeTs mode="operational" tsMs={licenseExpiry} />
            </p>
          </>
        ) : offer === "loading" ? (
          <p role="status" className="text-sm text-control-light">
            {t("common.loading")}
          </p>
        ) : (
          !rate && (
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
          )
        )}
        {rate &&
          (allowManage && canPurchase ? (
            <CloudSeatBilling rate={rate} userLimit={userLimit} used={used} />
          ) : (
            <>
              <CloudSeatPricing rate={rate} userLimit={userLimit} />
              {allowManage && (
                <p className="text-sm text-control-light">
                  {t("subscription.plan.cloud.unavailable")}
                </p>
              )}
            </>
          ))}
      </div>
    </section>
  );
}
