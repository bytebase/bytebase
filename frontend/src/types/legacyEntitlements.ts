import { create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import {
  PlanConfigSchema,
  type PlanFeature,
  type PlanType,
  type Subscription,
  type SubscriptionEntitlements,
  SubscriptionEntitlementsSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import planData from "./plan.yaml";

function buildLegacyCatalog() {
  const { plans, featureGroups, instanceFeatures } = fromJson(
    PlanConfigSchema,
    planData as JsonValue
  );
  const minimum = new Map<PlanFeature, PlanType>();
  for (const plan of plans) {
    plan.features.unshift(
      ...plan.groups.flatMap((name) => featureGroups[name].features)
    );
    for (const feature of plan.features) {
      if (!minimum.has(feature)) minimum.set(feature, plan.type);
    }
  }
  return {
    plans,
    instanceFeatures,
    requirements: Array.from(minimum, ([feature, minimumPlan]) => ({
      feature,
      minimumPlan,
    })),
  };
}

let catalog: ReturnType<typeof buildLegacyCatalog> | undefined;
const cache = new WeakMap<Subscription, SubscriptionEntitlements>();

// Older servers supply only license claims. Workspaces on the same plan
// share the catalog but can have different signed limits.
export function legacyEntitlements(subscription: Subscription) {
  const cached = cache.get(subscription);
  if (cached) return cached;
  catalog ??= buildLegacyCatalog();
  const plan = catalog.plans.find((p) => p.type === subscription.plan);
  if (!plan) return undefined;

  const maximumInstanceCount =
    subscription.instances > 0
      ? subscription.instances
      : plan.maximumInstanceCount;
  const active =
    subscription.activeInstances < 0 ? -1 : subscription.activeInstances;
  const policy = create(SubscriptionEntitlementsSchema, {
    features: plan.features,
    instanceFeatures: catalog.instanceFeatures,
    requirements: catalog.requirements,
    maximumInstanceCount,
    maximumSeatCount:
      subscription.seats > 0 ? subscription.seats : plan.maximumSeatCount,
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
