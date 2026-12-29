import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useServerState } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { ENTERPRISE_INQUIRE_LINK } from "@/types";
import { planTitleKey } from "@/types/plan";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { autoSubscriptionRoute, hasWorkspacePermissionV2 } from "@/utils";
import { SubscriptionLoadError } from "./SubscriptionLoadError";

// Compact notices omit the feature description when the section already names it.
export function FeatureAttention({
  feature,
  description: descriptionProp,
  compact = false,
}: {
  feature: PlanFeature;
  description?: string;
  compact?: boolean;
}) {
  const { t } = useTranslation();
  const { isSaaSMode } = useServerState();

  const subscriptionUnavailable = useAppStore((state) =>
    state.subscriptionUnavailable()
  );
  const hasFeature = useAppStore((state) => state.hasFeature(feature));
  const requiredPlan = useAppStore((state) =>
    state.getMinimumRequiredPlan(feature)
  );
  if (subscriptionUnavailable) return <SubscriptionLoadError />;

  const titleKey = planTitleKey(requiredPlan);
  if (hasFeature || !titleKey) return null;
  const requirementText = t("subscription.require-subscription", {
    requiredPlan: t(titleKey),
  });

  const featureKey = PlanFeature[feature].split(".").join("-");
  const title = t(`dynamic.subscription.features.${featureKey}.title`);
  const featureDesc =
    descriptionProp || t(`dynamic.subscription.features.${featureKey}.desc`);
  const descriptionText = `${featureDesc}\n${requirementText}`;

  const actionText = isSaaSMode
    ? t("common.learn-more")
    : t("subscription.contact-us");

  const onAction = () => {
    if (isSaaSMode) {
      void router.push(autoSubscriptionRoute());
    } else {
      window.open(ENTERPRISE_INQUIRE_LINK, "_blank");
    }
  };

  const actionButton = hasWorkspacePermissionV2("bb.settings.set") && (
    <Button
      appearance={compact ? "outline" : "solid"}
      size="sm"
      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
      onClick={onAction}
    >
      {actionText}
    </Button>
  );

  return compact ? (
    <Alert
      variant="info"
      actions={
        actionButton ? <AlertActions>{actionButton}</AlertActions> : undefined
      }
    >
      <p className="min-w-0">{requirementText}</p>
    </Alert>
  ) : (
    <Alert
      variant="warning"
      title={title}
      description={
        <span className="block max-w-prose whitespace-pre-line">
          {descriptionText}
        </span>
      }
      actions={
        actionButton ? <AlertActions>{actionButton}</AlertActions> : undefined
      }
    />
  );
}
