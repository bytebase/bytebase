import { Sparkles } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { captureFeatureGateMetric } from "@/app/analytics/feature-gate";
import { RouterLink } from "@/components/RouterLink";
import { useSubscriptionState } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { planTitleKey } from "@/types/plan";
import type { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { Tooltip } from "./ui/tooltip";

interface FeatureBadgeProps {
  readonly feature: PlanFeature;
  readonly clickable?: boolean;
  readonly className?: string;
  /**
   * Rendered in place of the badge when the feature IS available. Lets callers express "show this content
   * icon when granted; replace it with the paywall sparkles when gated"
   * in a single component, instead of stacking both icons in a Button.
   */
  readonly fallback?: ReactNode;
}

/**
 * FeatureBadge shows a sparkles icon with tooltip when the user's plan
 * doesn't include the required feature.
 *
 * Renders nothing if the feature is available.
 */
export function FeatureBadge({
  feature,
  clickable = true,
  className,
  fallback = null,
}: FeatureBadgeProps) {
  const { t } = useTranslation();
  useSubscriptionState();

  const hasFeature = useAppStore((state) => state.hasFeature(feature));
  const requiredPlanKey = useAppStore((state) =>
    planTitleKey(state.getMinimumRequiredPlan(feature))
  );

  if (hasFeature) {
    return <>{fallback}</>;
  }
  if (!requiredPlanKey) return null;

  const tooltip = t("subscription.require-subscription", {
    requiredPlan: t(requiredPlanKey),
  });

  if (clickable) {
    return (
      <Tooltip content={tooltip}>
        <RouterLink
          to="/setting/subscription"
          className={className ?? "text-accent inline-flex"}
          onClick={() =>
            captureFeatureGateMetric("locked feature clicked", feature)
          }
        >
          <Sparkles className="w-5 h-5" />
        </RouterLink>
      </Tooltip>
    );
  }

  return (
    <Tooltip content={tooltip}>
      <span className={className ?? "text-accent inline-flex"}>
        <Sparkles className="w-5 h-5" />
      </span>
    </Tooltip>
  );
}
