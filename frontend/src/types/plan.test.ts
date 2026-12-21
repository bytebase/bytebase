import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  effectiveLimit,
  featureDecision,
  minimumPlan,
  planTitleKey,
  subscriptionEntitlements,
} from "./plan";
import {
  PlanFeature,
  PlanType,
  SubscriptionEntitlementsSchema,
  SubscriptionSchema,
} from "./proto-es/v1/subscription_service_pb";

test("names Free consistently on self-hosted without renaming legacy Cloud", () => {
  expect(planTitleKey(PlanType.FREE, false)).toBe(
    "subscription.plan.free.name"
  );
  expect(planTitleKey(PlanType.FREE, true)).toBe(
    "subscription.plan.free.title"
  );
  expect(planTitleKey(PlanType.FREE)).toBe("subscription.plan.free.title");
});

test.each([PlanType.PLAN_TYPE_UNSPECIFIED, 99 as PlanType])(
  "does not suggest an upgrade for unrecognized plan %s",
  (plan) => {
    const feature = PlanFeature.FEATURE_DATA_MASKING;
    const policy = create(SubscriptionEntitlementsSchema, {
      requirements: [{ feature, minimumPlan: plan }],
    });
    expect(planTitleKey(plan)).toBeUndefined();
    expect(minimumPlan(policy, feature)).toBe(PlanType.PLAN_TYPE_UNSPECIFIED);
    expect(featureDecision(policy, feature)).toBe("UNAVAILABLE");
    policy.features.push(feature);
    expect(featureDecision(policy, feature)).toBe("AVAILABLE");
  }
);

test("normalizes negative Enterprise claims from a legacy server", () => {
  const policy = subscriptionEntitlements(
    create(SubscriptionSchema, {
      plan: PlanType.ENTERPRISE,
      seats: -2,
      activeInstances: -2,
    })
  );
  expect(effectiveLimit(policy?.maximumSeatCount)).toBe(Number.MAX_VALUE);
  expect(effectiveLimit(policy?.maximumActiveInstanceCount)).toBe(
    Number.MAX_VALUE
  );
  expect(policy?.requiresInstanceActivation).toBe(false);
});

test("legacy Free seats use the plan default, but zero activation slots stay zero", () => {
  const policy = subscriptionEntitlements(
    create(SubscriptionSchema, { plan: PlanType.FREE, seats: -2 })
  );
  expect(policy?.maximumSeatCount).toBe(20);
  expect(policy?.maximumActiveInstanceCount).toBe(0);
});

test("only the server supplies Team license entitlements", () => {
  const license = create(SubscriptionSchema, {
    plan: PlanType.TEAM,
    seats: 12,
  });
  expect(subscriptionEntitlements(license)).toBeUndefined();
  license.entitlements = create(SubscriptionEntitlementsSchema, {
    maximumSeatCount: 12,
    maximumActiveInstanceCount: 3,
    requiresInstanceActivation: true,
    features: [PlanFeature.FEATURE_BATCH_QUERY],
  });
  expect(subscriptionEntitlements(license)).toBe(license.entitlements);
});

test("Free never recommends a Team purchase", () => {
  const policy = subscriptionEntitlements(
    create(SubscriptionSchema, { plan: PlanType.FREE })
  );
  expect(minimumPlan(policy, PlanFeature.FEATURE_BATCH_QUERY)).toBe(
    PlanType.ENTERPRISE
  );
  expect(minimumPlan(policy, PlanFeature.FEATURE_IAM)).toBe(
    PlanType.PLAN_TYPE_UNSPECIFIED
  );
});

test("old Team-only targets without a replacement stay unavailable", () => {
  const feature = PlanFeature.FEATURE_EMAIL_SUPPORT;
  const subscription = create(SubscriptionSchema, {
    plan: PlanType.FREE,
    entitlements: {
      requirements: [{ feature, minimumPlan: PlanType.TEAM }],
    },
  });
  const policy = subscriptionEntitlements(subscription);
  expect(minimumPlan(policy, feature)).toBe(PlanType.PLAN_TYPE_UNSPECIFIED);
  expect(featureDecision(policy, feature)).toBe("UNAVAILABLE");
  expect(minimumPlan(subscription.entitlements, feature)).toBe(
    PlanType.PLAN_TYPE_UNSPECIFIED
  );
});

test("Cloud is a subscription label, never a legacy fallback or upgrade target", () => {
  expect(planTitleKey(PlanType.CLOUD)).toBe("subscription.plan.cloud.title");
  const subscription = create(SubscriptionSchema, { plan: PlanType.CLOUD });
  expect(subscriptionEntitlements(subscription)).toBeUndefined();
  const feature = PlanFeature.FEATURE_DIRECTORY_SYNC;
  const policy = create(SubscriptionEntitlementsSchema, {
    requirements: [{ feature, minimumPlan: PlanType.CLOUD }],
  });
  expect(featureDecision(policy, feature)).toBe("UNAVAILABLE");
});

test.each([
  [0, "UNAVAILABLE"],
  [7, "AVAILABLE"],
  [-1, "AVAILABLE"],
])(
  "requires an audit visibility window when retention is %s",
  (days, decision) => {
    const feature = PlanFeature.FEATURE_AUDIT_LOG;
    const policy = create(SubscriptionEntitlementsSchema, {
      features: [feature],
      auditLogRetentionDays: days,
    });
    expect(featureDecision(policy, feature)).toBe(decision);
  }
);
