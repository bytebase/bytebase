import { Lock, Sparkles, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { captureFeatureGateMetric } from "@/app/analytics/feature-gate";
import { router } from "@/app/router";
import { INSTANCE_ROUTE_DASHBOARD } from "@/app/router/handles";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogTitle,
} from "@/components/ui/dialog";
import { useSubscriptionState } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { ENTERPRISE_INQUIRE_LINK } from "@/types";
import { planTitleKey } from "@/types/plan";
import type {
  Instance,
  InstanceResource,
} from "@/types/proto-es/v1/instance_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { autoSubscriptionRoute, hasWorkspacePermissionV2 } from "@/utils";

type Props = {
  readonly open: boolean;
  readonly feature: PlanFeature | undefined;
  readonly instance?: Instance | InstanceResource;
  readonly onOpenChange: (open: boolean) => void;
};

export function FeatureModal({ open, feature, instance, onOpenChange }: Props) {
  const { t } = useTranslation();
  const { showTrial, trialingDays } = useSubscriptionState();
  const hasPermission = hasWorkspacePermissionV2("bb.settings.set");
  const wasOpenRef = useRef(false);

  const resolvedFeature = feature ?? PlanFeature.FEATURE_UNSPECIFIED;
  const subscriptionUnavailable = useAppStore((state) =>
    state.subscriptionUnavailable()
  );
  const hasFeature = useAppStore((state) =>
    state.hasInstanceFeature(resolvedFeature, instance)
  );
  const instanceMissingLicense = useAppStore((state) =>
    state.instanceMissingLicense(resolvedFeature, instance)
  );
  const requiredPlan = useAppStore((state) =>
    state.getMinimumRequiredPlan(resolvedFeature)
  );
  const requiredPlanKey = planTitleKey(requiredPlan);

  useEffect(() => {
    if (open && feature && hasFeature) onOpenChange(false);
  }, [feature, hasFeature, onOpenChange, open]);

  const canShow =
    !!feature && !hasFeature && (instanceMissingLicense || !!requiredPlanKey);
  useEffect(() => {
    const isOpen = open && canShow;
    if (isOpen && !wasOpenRef.current) {
      captureFeatureGateMetric(
        "locked feature clicked",
        resolvedFeature,
        instance
      );
    }
    wasOpenRef.current = isOpen;
  }, [canShow, instance, open, resolvedFeature]);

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
  const title = instanceMissingLicense
    ? t("subscription.instance-assignment.require-license")
    : t("subscription.disabled-feature");

  const close = () => onOpenChange(false);

  const confirmLabel = instanceMissingLicense
    ? t("subscription.instance-assignment.assign-license")
    : t("common.learn-more");

  const handleConfirm = () => {
    if (instanceMissingLicense) {
      void router.push({
        name: INSTANCE_ROUTE_DASHBOARD,
        query: {
          assignLicense: "1",
          instances: instance?.name,
        },
      });
    } else {
      void router.push(autoSubscriptionRoute());
    }
    close();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <div>
          <div className="flex items-center justify-between border-b pb-2 mb-4">
            <DialogTitle className="text-base font-medium">{title}</DialogTitle>
            <DialogClose
              aria-label={t("common.close")}
              className="rounded-xs p-1 text-control hover:bg-control-bg focus:outline-hidden focus-visible:ring-2 focus-visible:ring-accent cursor-pointer"
            >
              <X className="size-4" />
            </DialogClose>
          </div>
          <div className="flex items-start gap-x-2">
            <div className="flex items-center">
              {instanceMissingLicense ? (
                <Lock className="size-6 text-accent" />
              ) : (
                <Sparkles className="size-6 text-accent" />
              )}
            </div>
            <h3 className="flex self-center text-lg leading-6 font-medium">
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
              {instanceMissingLicense || !requiredPlanKey
                ? t(
                    "subscription.instance-assignment.missing-license-attention"
                  )
                : showTrial || !hasPermission
                  ? t("subscription.required-plan-with-trial", {
                      requiredPlan: t(requiredPlanKey),
                      startTrial: hasPermission
                        ? t("subscription.trial-for-days", {
                            days: trialingDays,
                          })
                        : t("subscription.contact-to-upgrade"),
                    })
                  : t("subscription.require-subscription", {
                      requiredPlan: t(requiredPlanKey),
                    })}
            </p>
          </div>

          <div className="mt-7 flex justify-end gap-x-2">
            {!hasPermission ? (
              <Button variant="default" onClick={close}>
                {t("common.ok")}
              </Button>
            ) : showTrial && !instanceMissingLicense ? (
              <Button
                variant="default"
                onClick={() => {
                  window.open(ENTERPRISE_INQUIRE_LINK, "_blank");
                  // Close so the paywall doesn't linger after the inquiry
                  // tab opens.
                  close();
                }}
              >
                {t("subscription.request-n-days-trial", {
                  days: trialingDays,
                })}
              </Button>
            ) : (
              <Button variant="default" onClick={handleConfirm}>
                {confirmLabel}
              </Button>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
