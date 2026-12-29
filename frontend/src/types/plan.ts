import {
  PlanFeature,
  PlanType,
  type SubscriptionEntitlements,
} from "@/types/proto-es/v1/subscription_service_pb";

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

export function planHasFeature(
  policy: SubscriptionEntitlements | undefined,
  feature: PlanFeature
) {
  return (
    !!policy?.features.includes(feature) &&
    (feature !== PlanFeature.FEATURE_AUDIT_LOG ||
      policy.auditLogRetentionDays !== 0)
  );
}

export function effectiveLimit(count: number | undefined) {
  return count === -1 ? Number.MAX_VALUE : (count ?? 0);
}
