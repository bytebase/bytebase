import {
  type PlanFeature,
  PlanType,
  type Subscription,
  type SubscriptionEntitlements,
} from "@/types/proto-es/v1/subscription_service_pb";
import { legacyEntitlements } from "./legacyEntitlements";

export function planTitleKey(plan?: PlanType) {
  switch (plan) {
    case PlanType.FREE:
      return "subscription.plan.free.title";
    case PlanType.TEAM:
      return "subscription.plan.team.title";
    case PlanType.ENTERPRISE:
      return "subscription.plan.enterprise.title";
  }
}

export const requiredPlanTitleKey = (plan: PlanType) =>
  planTitleKey(plan) ?? "subscription.plan.enterprise.title";

export function subscriptionEntitlements(subscription?: Subscription) {
  if (!subscription) return undefined;
  return subscription.entitlements ?? legacyEntitlements(subscription);
}

// Requirements are grouped in catalog order, independent of enum numbers.
export const minimumPlan = (
  policy: SubscriptionEntitlements | undefined,
  ...features: PlanFeature[]
) =>
  policy?.requirements.findLast((r) => features.includes(r.feature))
    ?.minimumPlan ?? PlanType.PLAN_TYPE_UNSPECIFIED;

export function featureDecision(
  policy: SubscriptionEntitlements | undefined,
  feature: PlanFeature,
  activated = true
) {
  if (!policy?.features.includes(feature)) {
    return minimumPlan(policy, feature) ? "UPGRADE_REQUIRED" : "UNAVAILABLE";
  }
  if (
    !activated &&
    policy.requiresInstanceActivation &&
    policy.instanceFeatures.includes(feature)
  ) {
    return "ACTIVATION_REQUIRED";
  }
  return "AVAILABLE";
}

export function effectiveLimit(count: number | undefined) {
  return count === -1 ? Number.MAX_VALUE : (count ?? 0);
}
