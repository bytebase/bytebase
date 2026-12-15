import { Code, ConnectError } from "@connectrpc/connect";
import { LoaderCircle } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useServerState, useSubscriptionState } from "@/hooks/useAppState";
import { cn } from "@/lib/utils";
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

// `compact` is one row for a section that already names and describes the
// feature: what the plan requires, and a short action.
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
  const { canStartTrial, isTrialing, startTrial, trialingDays } =
    useSubscriptionState();
  const { totalInstanceCount, activatedInstanceCount } = useServerState();
  const [showInstanceAssignment, setShowInstanceAssignment] = useState(false);
  const [startingTrial, setStartingTrial] = useState(false);
  const [trialRejected, setTrialRejected] = useState(false);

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
    requirementText = t("subscription.required-plan-with-trial", {
      requiredPlan: t(titleKey),
      startTrial: isTrialing
        ? ""
        : t("subscription.trial-for-days", { days: trialingDays }),
    });
  }

  const featureKey = PlanFeature[feature].split(".").join("-");
  const title = t(`dynamic.subscription.features.${featureKey}.title`);
  const featureDesc =
    descriptionProp || t(`dynamic.subscription.features.${featureKey}.desc`);
  const descriptionText = `${featureDesc}\n${requirementText}`;

  const canManageSettings = hasWorkspacePermissionV2("bb.settings.set");
  const canManageSubscription = hasWorkspacePermissionV2(
    "bb.subscription.manage"
  );
  const canOfferTrial = canStartTrial && !trialRejected;
  const hasPermission = canOfferTrial
    ? canManageSubscription
    : canManageSettings || (trialRejected && canManageSubscription);

  let actionText = "";
  if (hasPermission) {
    if (!hasFeature) {
      actionText = canOfferTrial
        ? t("subscription.plan.try")
        : trialRejected
          ? t("common.learn-more")
          : compact
            ? t("subscription.try-for-free")
            : t("subscription.request-n-days-trial", {
                days: trialingDays,
              });
    } else if (
      !hasUnifiedInstanceLicense &&
      hasWorkspacePermissionV2("bb.instances.update")
    ) {
      actionText = t("subscription.instance-assignment.assign-license");
    }
  }

  const onAction = async () => {
    if (hasFeature) {
      setShowInstanceAssignment(true);
    } else if (canOfferTrial) {
      setStartingTrial(true);
      try {
        await startTrial();
      } catch (error) {
        if (ConnectError.from(error).code === Code.FailedPrecondition) {
          setTrialRejected(true);
        }
      } finally {
        setStartingTrial(false);
      }
    } else if (trialRejected) {
      void router.push(autoSubscriptionRoute());
    } else {
      window.open(ENTERPRISE_INQUIRE_LINK, "_blank");
    }
  };

  const actionButton = actionText && (
    <Button
      appearance={compact ? "outline" : "solid"}
      size="sm"
      className={cn(
        "shrink-0",
        compact
          ? "whitespace-nowrap"
          : "h-auto max-w-full whitespace-normal py-1.5"
      )}
      disabled={startingTrial}
      onClick={() => void onAction()}
    >
      {startingTrial && (
        <LoaderCircle className="size-4 shrink-0 animate-spin" />
      )}
      {actionText}
    </Button>
  );

  return (
    <>
      {compact ? (
        // An upsell is not a warning: the info tone, with the body in the
        // normal text color so the sentence reads first.
        <Alert
          variant="info"
          className="rounded-sm shadow-none"
          actions={
            actionButton ? (
              <AlertActions>{actionButton}</AlertActions>
            ) : undefined
          }
        >
          <p className="min-w-0 text-control">{requirementText}</p>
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
        >
          {actionButton && (
            <div className="mt-3 flex justify-start">{actionButton}</div>
          )}
        </Alert>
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
