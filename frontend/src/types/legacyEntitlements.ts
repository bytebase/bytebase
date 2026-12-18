import { create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import {
  PlanConfigSchema,
  type PlanFeature,
  type PlanType,
  type Subscription,
  SubscriptionEntitlementsSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import planData from "./plan.yaml";

function buildLegacyCatalog() {
  const { plans, featureGroups, instanceFeatures } = fromJson(
    PlanConfigSchema,
    planData as JsonValue
  );
  for (const plan of plans) {
    plan.features.unshift(
      ...plan.groups.flatMap((name) => featureGroups[name].features)
    );
  }
  return { plans, instanceFeatures };
}

let catalog: ReturnType<typeof buildLegacyCatalog> | undefined;

function getCatalog() {
  catalog ??= buildLegacyCatalog();
  return catalog;
}

export function planDefaultLimits(type: PlanType) {
  const plan = getCatalog().plans.find((p) => p.type === type);
  if (!plan) return undefined;
  return {
    seats: plan.maximumSeatCount,
    instances: plan.maximumInstanceCount,
  };
}

export function legacyEntitlements(
  subscription: Subscription,
  isSaaSMode: boolean
) {
  const { plans, instanceFeatures } = getCatalog();
  const plan = plans.find((p) => p.type === subscription.plan);
  if (!plan) return undefined;

  const targets = isSaaSMode
    ? plan.legacyCloudUpgradeTargets
    : plan.upgradeTargets;
  const minimum = new Map<PlanFeature, PlanType>();
  for (const type of targets) {
    const target = plans.find((p) => p.type === type);
    for (const feature of target?.features ?? []) {
      if (!plan.features.includes(feature) && !minimum.has(feature)) {
        minimum.set(feature, type);
      }
    }
  }

  const maximumInstanceCount =
    subscription.instances > 0
      ? subscription.instances
      : plan.maximumInstanceCount;
  const active =
    subscription.activeInstances < 0 ? -1 : subscription.activeInstances;
  return create(SubscriptionEntitlementsSchema, {
    features: plan.features,
    instanceFeatures,
    requirements: Array.from(minimum, ([feature, minimumPlan]) => ({
      feature,
      minimumPlan,
    })),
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
}
