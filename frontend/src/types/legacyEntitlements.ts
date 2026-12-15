import { create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import {
  type PlanConfig,
  PlanConfigSchema,
  type PlanFeature,
  type PlanLimitConfig,
  type PlanType,
  type Subscription,
  type SubscriptionEntitlements,
  SubscriptionEntitlementsSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import planData from "./plan.yaml";

let legacyCatalog: PlanConfig | undefined;
const cache = new WeakMap<Subscription, SubscriptionEntitlements>();

// Only servers that predate Subscription.entitlements need the old catalog order
// and license overrides. A present policy, even an empty one, always wins.
export function legacyEntitlements(subscription: Subscription) {
  const cached = cache.get(subscription);
  if (cached) return cached;
  const catalog = (legacyCatalog ??= fromJson(
    PlanConfigSchema,
    planData as JsonValue
  ));
  const features = (plan: PlanLimitConfig) => [
    ...plan.groups.flatMap((name) => catalog.featureGroups[name].features),
    ...plan.features,
  ];
  const plan = catalog.plans.find((p) => p.type === subscription.plan);
  if (!plan) return undefined;

  const requirements = new Map<PlanFeature, PlanType>();
  for (const candidate of catalog.plans) {
    for (const feature of features(candidate)) {
      if (!requirements.has(feature)) {
        requirements.set(feature, candidate.type);
      }
    }
  }

  const maximumInstanceCount =
    subscription.instances > 0
      ? subscription.instances
      : plan.maximumInstanceCount;
  const active = subscription.activeInstances;
  const policy = create(SubscriptionEntitlementsSchema, {
    features: features(plan),
    instanceFeatures: catalog.instanceFeatures,
    requirements: Array.from(requirements, ([feature, minimumPlan]) => ({
      feature,
      minimumPlan,
    })),
    maximumInstanceCount,
    maximumSeatCount: subscription.seats || plan.maximumSeatCount,
    maximumActiveInstanceCount: active,
    auditLogRetentionDays: plan.auditLogRetentionDays,
    requiresInstanceActivation:
      plan.requiresInstanceActivation &&
      active >= 0 &&
      (maximumInstanceCount < 0 || active < maximumInstanceCount),
  });
  cache.set(subscription, policy);
  return policy;
}
