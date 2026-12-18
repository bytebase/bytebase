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
      return isSaaSMode
        ? "subscription.plan.team.title"
        : "subscription.plan.legacy-team.title";
    case PlanType.ENTERPRISE:
      return "subscription.plan.enterprise.title";
    case PlanType.CLOUD:
      return "subscription.plan.cloud.title";
  }
}

const cache = new WeakMap<
  Subscription,
  { isSaaSMode: boolean; policy: SubscriptionEntitlements }
>();

export function subscriptionEntitlements(
  subscription?: Subscription,
  isSaaSMode = false
) {
  if (!subscription) return undefined;
  let policy = subscription.entitlements;
  if (subscription.plan === PlanType.CLOUD || (policy && isSaaSMode)) {
    return policy;
  }

  const cached = cache.get(subscription);
  if (cached?.isSaaSMode === isSaaSMode) return cached.policy;
  if (!policy) {
    policy = legacyEntitlements(subscription, isSaaSMode);
  } else if (policy.requirements.some((r) => r.minimumPlan === PlanType.TEAM)) {
    // Older servers recommended Team on self-hosted deployments. Not every
    // Team feature has a replacement upgrade target.
    const targets = legacyEntitlements(subscription, false);
    policy = {
      ...policy,
      requirements: policy.requirements.map((r) =>
        r.minimumPlan === PlanType.TEAM
          ? { ...r, minimumPlan: minimumPlan(targets, r.feature) }
          : r
      ),
    };
  }
  if (policy) cache.set(subscription, { isSaaSMode, policy });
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
        r.minimumPlan !== PlanType.PLAN_TYPE_UNSPECIFIED &&
        r.minimumPlan !== PlanType.CLOUD &&
        PlanType[r.minimumPlan] !== undefined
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
