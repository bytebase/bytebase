import {
  PlanFeature,
  PlanType,
  type Subscription,
  type SubscriptionEntitlements,
} from "@/types/proto-es/v1/subscription_service_pb";
import { legacyEntitlements } from "./legacyEntitlements";

export function planTitleKey(plan?: PlanType, isSaaSMode = true) {
  switch (plan) {
    case PlanType.FREE:
      return isSaaSMode
        ? "subscription.plan.free.title"
        : "subscription.plan.free.name";
    case PlanType.TEAM:
      return "subscription.plan.legacy-team.title";
    case PlanType.ENTERPRISE:
      return "subscription.plan.enterprise.title";
    case PlanType.CLOUD:
      return "subscription.plan.cloud.title";
  }
}

const cache = new WeakMap<Subscription, SubscriptionEntitlements>();

export function subscriptionEntitlements(subscription?: Subscription) {
  if (!subscription) return undefined;
  if (subscription.entitlements || subscription.plan === PlanType.CLOUD) {
    return subscription.entitlements;
  }
  const cached = cache.get(subscription);
  if (cached) return cached;
  const policy = legacyEntitlements(subscription);
  if (policy) cache.set(subscription, policy);
  return policy;
}

// The server groups recommendations by upgrade preference, not enum value.
export function minimumPlan(
  policy: SubscriptionEntitlements | undefined,
  ...features: PlanFeature[]
) {
  return (
    policy?.requirements.findLast(
      (r) =>
        features.includes(r.feature) &&
        (r.minimumPlan === PlanType.FREE ||
          r.minimumPlan === PlanType.ENTERPRISE)
    )?.minimumPlan ?? PlanType.PLAN_TYPE_UNSPECIFIED
  );
}

export function featureDecision(
  policy: SubscriptionEntitlements | undefined,
  feature: PlanFeature,
  activated = true
) {
  if (!policy?.features.includes(feature)) {
    return minimumPlan(policy, feature) ? "UPGRADE_REQUIRED" : "UNAVAILABLE";
  }
  if (
    feature === PlanFeature.FEATURE_AUDIT_LOG &&
    policy.auditLogRetentionDays === 0
  ) {
    return "UNAVAILABLE";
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
