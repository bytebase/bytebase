import { Sparkles, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { captureFeatureGateMetric } from "@/app/analytics/feature-gate";
import { router } from "@/app/router";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogTitle,
} from "@/components/ui/dialog";
import { useIsSaaSMode } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { ENTERPRISE_INQUIRE_LINK } from "@/types";
import { planTitleKey } from "@/types/plan";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { autoSubscriptionRoute, hasWorkspacePermissionV2 } from "@/utils";

type Props = {
  readonly open: boolean;
  readonly feature: PlanFeature | undefined;
  readonly onOpenChange: (open: boolean) => void;
};

export function FeatureModal({ open, feature, onOpenChange }: Props) {
  const { t } = useTranslation();
  const isSaaSMode = useIsSaaSMode();
  const hasPermission = hasWorkspacePermissionV2("bb.settings.set");
  const wasOpenRef = useRef(false);

  const resolvedFeature = feature ?? PlanFeature.FEATURE_UNSPECIFIED;
  const subscriptionUnavailable = useAppStore((state) =>
    state.subscriptionUnavailable()
  );
  const hasFeature = useAppStore((state) => state.hasFeature(resolvedFeature));
  const requiredPlan = useAppStore((state) =>
    state.getMinimumRequiredPlan(resolvedFeature)
  );
  const requiredPlanKey = planTitleKey(requiredPlan);

  useEffect(() => {
    if (open && feature && hasFeature) onOpenChange(false);
  }, [feature, hasFeature, onOpenChange, open]);

  const canShow = !!feature && !hasFeature && !!requiredPlanKey;
  useEffect(() => {
    const isOpen = open && canShow;
    if (isOpen && !wasOpenRef.current) {
      captureFeatureGateMetric("locked feature clicked", resolvedFeature);
    }
    wasOpenRef.current = isOpen;
  }, [canShow, open, resolvedFeature]);

  if (feature && subscriptionUnavailable) {
    return (
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="max-w-lg">
          <div className="flex items-center justify-between gap-2">
            <DialogTitle>{t("settings.sidebar.subscription")}</DialogTitle>
            <DialogClose
              aria-label={t("common.close")}
              render={<Button appearance="secondary" size="sm" />}
            >
              <X className="size-4" />
            </DialogClose>
          </div>
          <SubscriptionLoadError className="mt-4" />
        </DialogContent>
      </Dialog>
    );
  }
  if (!canShow) return null;

  const featureKey = PlanFeature[feature].split(".").join("-");
  const close = () => onOpenChange(false);

  const handleConfirm = () => {
    void router.push(autoSubscriptionRoute());
    close();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <div>
          <div className="flex items-center justify-between border-b pb-2 mb-4">
            <DialogTitle>{t("subscription.disabled-feature")}</DialogTitle>
            <DialogClose
              aria-label={t("common.close")}
              className="rounded-xs p-1 text-control hover:bg-control-bg focus:outline-hidden focus-visible:ring-2 focus-visible:ring-accent cursor-pointer"
            >
              <X className="size-4" />
            </DialogClose>
          </div>
          <div className="flex items-start gap-x-2">
            <div className="flex items-center">
              <Sparkles className="size-6 text-accent" />
            </div>
            <h3 className="flex self-center text-base font-semibold">
              {t(`dynamic.subscription.features.${featureKey}.title`)}
            </h3>
          </div>

          <div className="mt-4">
            <p className="whitespace-pre-wrap">
              {t(`dynamic.subscription.features.${featureKey}.desc`)}
            </p>
          </div>

          <div className="mt-3">
            <p className="whitespace-pre-wrap">
              {t("subscription.require-subscription", {
                requiredPlan: t(requiredPlanKey),
              })}
              {!hasPermission && ` ${t("subscription.contact-to-upgrade")}`}
            </p>
          </div>

          <div className="mt-7 flex justify-end gap-x-2">
            {!hasPermission ? (
              <Button variant="default" onClick={close}>
                {t("common.ok")}
              </Button>
            ) : !isSaaSMode ? (
              <Button
                variant="default"
                onClick={() => {
                  window.open(ENTERPRISE_INQUIRE_LINK, "_blank");
                  // Close so the paywall doesn't linger after the inquiry
                  // tab opens.
                  close();
                }}
              >
                {t("subscription.contact-us")}
              </Button>
            ) : (
              <Button variant="default" onClick={handleConfirm}>
                {t("common.learn-more")}
              </Button>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
