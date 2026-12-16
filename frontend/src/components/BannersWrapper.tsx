import { AlertCircle, ShoppingCart, Sparkles, Wrench, X } from "lucide-react";
import { useMemo, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  SETTING_ROUTE_WORKSPACE_GENERAL,
  SETTING_ROUTE_WORKSPACE_SUBSCRIPTION,
} from "@/app/router";
import { AnnouncementBanner } from "@/components/AnnouncementBanner";
import { resolveAnnouncementTheme } from "@/components/announcement-theme";
import { RouterLink } from "@/components/RouterLink";
import { Button, buttonVariants } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import {
  usePlanFeature,
  useServerState,
  useSubscriptionState,
  useWorkspacePermission,
  useWorkspaceProfile,
} from "@/hooks/useAppState";
import {
  EXTERNAL_URL_PRODUCT_INTRO,
  PRODUCT_INTRO_QUERY_KEY,
} from "@/lib/productIntro";
import { useAppStore } from "@/stores/app";
import { planTitleKey } from "@/types/plan";
import {
  PlanFeature,
  PlanType,
} from "@/types/proto-es/v1/subscription_service_pb";
import { isDev, urlfy } from "@/utils";

const LICENSE_EXPIRATION_THRESHOLD = 7;

function planFeatureFromKey(key: string): PlanFeature {
  const feature = PlanFeature[key as keyof typeof PlanFeature];
  return typeof feature === "number"
    ? feature
    : PlanFeature.FEATURE_UNSPECIFIED;
}

function BannerDismissButton({
  onClick,
  label,
}: {
  readonly onClick: () => void;
  readonly label: string;
}) {
  return (
    <Button
      type="button"
      appearance="secondary"
      size="sm"
      className="text-accent-text hover:bg-accent-text/10 hover:text-accent-text"
      onClick={onClick}
    >
      <span className="sr-only">{label}</span>
      <X className="size-5" />
    </Button>
  );
}

function BannerExternalUrl() {
  const { t } = useTranslation();
  const hasPermission = useWorkspacePermission(
    "bb.settings.setWorkspaceProfile"
  );
  const [show, setShow] = useState(true);

  if (!show) return null;

  return (
    <div className="bg-accent">
      <div className="mx-auto px-3 py-3">
        <div className="flex flex-wrap items-center justify-between">
          <div className="flex w-0 flex-1 items-center">
            <p className="ml-3 truncate font-medium text-accent-text">
              {t("banner.external-url")}
            </p>
          </div>
          {hasPermission ? (
            <div className="order-3 mt-2 w-full shrink-0 sm:order-2 sm:mt-0 sm:w-auto">
              <RouterLink
                to={{
                  name: SETTING_ROUTE_WORKSPACE_GENERAL,
                  hash: "#external-url",
                  query: {
                    [PRODUCT_INTRO_QUERY_KEY]: EXTERNAL_URL_PRODUCT_INTRO,
                  },
                }}
                className={buttonVariants({
                  appearance: "secondary",
                  size: "lg",
                  className:
                    "bg-background pr-2 text-base text-accent shadow-xs hover:bg-control-bg",
                })}
              >
                {t("common.configure-now")}
                <Wrench className="size-5" />
              </RouterLink>
            </div>
          ) : null}
          <div className="order-2 -mr-1 shrink-0 sm:order-3 sm:ml-3">
            <BannerDismissButton
              label={t("common.dismiss")}
              onClick={() => setShow(false)}
            />
          </div>
        </div>
      </div>
    </div>
  );
}

function BannerSubscription({ isSaaSMode }: { isSaaSMode: boolean }) {
  const { t } = useTranslation();
  const { currentPlan, daysBeforeExpire, expireAt, isExpired, isTrialing } =
    useSubscriptionState();

  const content = useMemo(() => {
    const key = planTitleKey(currentPlan, isSaaSMode);
    if (!key || currentPlan === PlanType.FREE) return "";

    const plan = t(key);
    if (isTrialing) {
      return t("banner.trial-expires", {
        days: daysBeforeExpire,
        expireAt,
        plan,
      });
    }
    if (isExpired) {
      return t("banner.license-expired", { expireAt, plan });
    }
    if (daysBeforeExpire <= LICENSE_EXPIRATION_THRESHOLD) {
      return t("banner.license-expires", {
        days: daysBeforeExpire,
        expireAt,
        plan,
      });
    }
    return "";
  }, [
    currentPlan,
    daysBeforeExpire,
    expireAt,
    isExpired,
    isTrialing,
    isSaaSMode,
    t,
  ]);

  if (!content) return null;

  return (
    <div className="bg-info">
      <div className="mx-auto px-3 py-1">
        <div className="flex flex-wrap items-center justify-center gap-x-2">
          <p className="ml-3 truncate text-base font-medium text-accent-text">
            {content}
          </p>
          <RouterLink
            to={{ name: SETTING_ROUTE_WORKSPACE_SUBSCRIPTION }}
            className="flex cursor-pointer items-center justify-center py-1 text-base font-medium text-accent-text underline hover:opacity-80"
          >
            {t(
              isTrialing
                ? "subscription.purchase.subscribe"
                : "subscription.purchase.update"
            )}
            <ShoppingCart className="ml-1 size-5 text-accent-text" />
          </RouterLink>
        </div>
      </div>
    </div>
  );
}

function BannerAnnouncement() {
  const workspaceProfile = useWorkspaceProfile();
  const hasAnnouncementFeature = usePlanFeature(
    PlanFeature.FEATURE_DASHBOARD_ANNOUNCEMENT
  );
  const announcement = workspaceProfile?.announcement;
  const text = announcement?.text ?? "";
  const rawLink = announcement?.link ?? "";
  const link = rawLink ? urlfy(rawLink) : "";
  const { background, text: textColor } =
    resolveAnnouncementTheme(announcement);

  if (!text || !hasAnnouncementFeature) return null;

  return (
    <AnnouncementBanner
      text={text}
      link={link}
      background={background}
      textColor={textColor}
    />
  );
}

function BannerUpgradeSubscription() {
  const { t } = useTranslation();
  const { serverInfo, isSaaSMode } = useServerState();
  const { currentPlan } = useSubscriptionState();
  const getMinimumRequiredPlan = useAppStore(
    (state) => state.getMinimumRequiredPlan
  );
  const hasFeature = useAppStore((state) => state.hasFeature);
  const [showModal, setShowModal] = useState(false);
  const unlicensedFeatures = (serverInfo?.unlicensedFeatures ?? []).flatMap(
    (name) => {
      const feature = planFeatureFromKey(name);
      const key = planTitleKey(getMinimumRequiredPlan(feature));
      return key && !hasFeature(feature) ? [{ feature, key }] : [];
    }
  );
  const neededPlan = useAppStore((state) =>
    state.getMinimumRequiredPlan(
      ...unlicensedFeatures.map(({ feature }) => feature)
    )
  );
  const currentKey = planTitleKey(currentPlan, isSaaSMode);
  const neededKey = planTitleKey(neededPlan);
  if (
    !unlicensedFeatures.length ||
    !currentKey ||
    !neededKey ||
    neededPlan === currentPlan
  ) {
    return null;
  }
  const currentPlanTitle = t(currentKey);
  const neededPlanFeatures = t("subscription.plan-features", {
    plan: t(neededKey),
  });

  const gotoSubscriptionPage = () => {
    setShowModal(false);
  };

  return (
    <>
      <div className="overflow-clip bg-control-bg-hover">
        <div className="bb-banner-scroll min-h-10 w-full">
          <div className="mx-auto flex min-h-10 w-full flex-row flex-wrap items-center justify-start gap-x-2 gap-y-1 px-3 py-2 text-sm leading-5 sm:justify-center sm:py-1">
            <div className="flex min-w-0 max-w-full flex-[0_1_auto] flex-row items-start sm:items-center">
              <AlertCircle className="mt-0.5 mr-1 h-auto w-5 shrink-0 text-main sm:mt-0" />
              <span data-label="bb-upgrade-banner-message" className="min-w-0">
                <Trans
                  t={t}
                  i18nKey="subscription.overuse-warning"
                  values={{
                    currentPlan: currentPlanTitle,
                    neededPlan: neededPlanFeatures,
                  }}
                  components={{
                    neededPlan: (
                      <Button
                        type="button"
                        appearance="link"
                        size="md"
                        className="mr-1 h-auto p-0 whitespace-nowrap text-sm text-main underline hover:opacity-60"
                        onClick={() => setShowModal(true)}
                      >
                        {neededPlanFeatures}
                      </Button>
                    ),
                  }}
                />
              </span>
            </div>
            <div className="shrink-0">
              <RouterLink
                to={{ name: SETTING_ROUTE_WORKSPACE_SUBSCRIPTION }}
                className={buttonVariants({ size: "sm" })}
                onClick={gotoSubscriptionPage}
              >
                <Sparkles className="h-auto w-4" />
                {t("subscription.upgrade")}
              </RouterLink>
            </div>
          </div>
        </div>
      </div>

      <Dialog open={showModal} onOpenChange={setShowModal}>
        <DialogContent className="max-w-lg">
          <div>
            <DialogTitle className="mb-4 text-base font-medium">
              {t("subscription.upgrade-now")}?
            </DialogTitle>
            <p>
              {t("subscription.overuse-modal.description", {
                plan: currentPlanTitle,
              })}
            </p>
            <div className="my-2 pl-4">
              <ul className="list-inside list-disc">
                {unlicensedFeatures.map(({ feature, key }) => (
                  <li key={feature}>
                    {t(
                      `dynamic.subscription.features.${PlanFeature[feature]}.title`
                    )}{" "}
                    ({t(key)})
                  </li>
                ))}
              </ul>
            </div>
            <div className="mt-3 mb-4 w-full">
              <RouterLink
                to={{ name: SETTING_ROUTE_WORKSPACE_SUBSCRIPTION }}
                className={buttonVariants({ className: "w-full" })}
                onClick={gotoSubscriptionPage}
              >
                {t("subscription.upgrade-now")}
              </RouterLink>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}

export function BannersWrapper() {
  const { needConfigureExternalUrl, isSaaSMode } = useServerState();
  const { currentPlan, daysBeforeExpire, isExpired, isTrialing } =
    useSubscriptionState();

  const shouldShowSubscriptionBanner =
    isExpired ||
    isTrialing ||
    (currentPlan !== PlanType.FREE &&
      daysBeforeExpire <= LICENSE_EXPIRATION_THRESHOLD);
  const shouldShowExternalUrlBanner = !isDev() && needConfigureExternalUrl;

  return (
    <>
      {currentPlan !== PlanType.CLOUD && (
        <>
          <BannerUpgradeSubscription />
          {shouldShowSubscriptionBanner && (
            <BannerSubscription isSaaSMode={isSaaSMode} />
          )}
        </>
      )}
      {shouldShowExternalUrlBanner ? <BannerExternalUrl /> : null}
      <BannerAnnouncement />
    </>
  );
}
