import { useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useServerState, useSubscriptionState } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { ENTERPRISE_INQUIRE_LINK } from "@/types";
import { planTitleKey } from "@/types/plan";
import type {
  Instance,
  InstanceResource,
} from "@/types/proto-es/v1/instance_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { autoSubscriptionRoute, hasWorkspacePermissionV2 } from "@/utils";
import { InstanceAssignmentSheet } from "./InstanceAssignmentSheet";
import { SubscriptionLoadError } from "./SubscriptionLoadError";

// Compact notices omit the feature description when the section already names it.
export function FeatureAttention({
  feature,
  description: descriptionProp,
  instance,
  compact = false,
}: {
  feature: PlanFeature;
  description?: string;
  instance?: Instance | InstanceResource;
  compact?: boolean;
}) {
  const { t } = useTranslation();
  const { showTrial, trialingDays } = useSubscriptionState();
  const { totalInstanceCount, activatedInstanceCount, isSaaSMode } =
    useServerState();
  const [showInstanceAssignment, setShowInstanceAssignment] = useState(false);

  const subscriptionUnavailable = useAppStore((state) =>
    state.subscriptionUnavailable()
  );
  const hasFeature = useAppStore((state) => state.hasFeature(feature));
  // Without an explicit instance, show a notice if any assignment is missing.
  const target =
    instance ??
    (totalInstanceCount > activatedInstanceCount
      ? { activation: false }
      : undefined);
  const needsAssignment = useAppStore((state) =>
    state.instanceMissingLicense(feature, target)
  );
  const hasUnifiedInstanceLicense = useAppStore((state) =>
    state.hasUnifiedInstanceLicense()
  );
  const requiredPlan = useAppStore((state) =>
    state.getMinimumRequiredPlan(feature)
  );
  if (subscriptionUnavailable) return <SubscriptionLoadError />;

  let requirementText: string;
  if (hasFeature) {
    if (!needsAssignment) return null;
    requirementText = t(
      "subscription.instance-assignment.missing-license-attention"
    );
  } else {
    const titleKey = planTitleKey(requiredPlan);
    if (!titleKey) return null;
    requirementText = showTrial
      ? t("subscription.required-plan-with-trial", {
          requiredPlan: t(titleKey),
          startTrial: t("subscription.trial-for-days", { days: trialingDays }),
        })
      : t("subscription.require-subscription", { requiredPlan: t(titleKey) });
  }

  const featureKey = PlanFeature[feature].split(".").join("-");
  const title = t(`dynamic.subscription.features.${featureKey}.title`);
  const featureDesc =
    descriptionProp || t(`dynamic.subscription.features.${featureKey}.desc`);
  const descriptionText = `${featureDesc}\n${requirementText}`;

  let actionText = "";
  if (hasWorkspacePermissionV2("bb.settings.set")) {
    if (!hasFeature) {
      actionText = !showTrial
        ? t("common.learn-more")
        : compact
          ? t("subscription.try-for-free")
          : t("subscription.request-n-days-trial", { days: trialingDays });
    } else if (
      !hasUnifiedInstanceLicense &&
      hasWorkspacePermissionV2("bb.instances.update")
    ) {
      actionText = t("subscription.instance-assignment.assign-license");
    }
  }

  const onAction = () => {
    if (hasFeature) {
      setShowInstanceAssignment(true);
    } else if (isSaaSMode) {
      void router.push(autoSubscriptionRoute());
    } else {
      window.open(ENTERPRISE_INQUIRE_LINK, "_blank");
    }
  };

  const actionButton = actionText && (
    <Button
      appearance={compact ? "outline" : "solid"}
      size="sm"
      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
      onClick={onAction}
    >
      {actionText}
    </Button>
  );

  return (
    <>
      {compact ? (
        <Alert
          variant="info"
          actions={
            actionButton ? (
              <AlertActions>{actionButton}</AlertActions>
            ) : undefined
          }
        >
          <p className="min-w-0">{requirementText}</p>
        </Alert>
      ) : (
        <Alert
          variant={hasFeature ? "info" : "warning"}
          title={title}
          description={
            <span className="block max-w-prose whitespace-pre-line">
              {descriptionText}
            </span>
          }
          actions={
            actionButton ? (
              <AlertActions>{actionButton}</AlertActions>
            ) : undefined
          }
        />
      )}
      {!hasUnifiedInstanceLicense && (
        <InstanceAssignmentSheet
          open={showInstanceAssignment}
          selectedInstanceList={instance ? [instance.name] : []}
          onOpenChange={setShowInstanceAssignment}
        />
      )}
    </>
  );
}
