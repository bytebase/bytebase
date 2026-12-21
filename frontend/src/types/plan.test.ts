import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  effectiveLimit,
  featureDecision,
  minimumPlan,
  planTitleKey,
} from "./plan";
import {
  PlanFeature,
  PlanType,
  SubscriptionEntitlementsSchema,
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

test("treats only the unlimited sentinel as unlimited", () => {
  expect(effectiveLimit(-1)).toBe(Number.MAX_VALUE);
  expect(effectiveLimit(undefined)).toBe(0);
  expect(effectiveLimit(0)).toBe(0);
  expect(effectiveLimit(12)).toBe(12);
});

test("an upgrade recommendation does not change feature availability", () => {
  const feature = PlanFeature.FEATURE_DATA_MASKING;
  const policy = create(SubscriptionEntitlementsSchema, {
    requirements: [{ feature, minimumPlan: PlanType.ENTERPRISE }],
  });
  expect(featureDecision(policy, feature)).toBe("UNAVAILABLE");
  expect(minimumPlan(policy, feature)).toBe(PlanType.ENTERPRISE);
});

test("a granted instance feature needs activation, not a plan upgrade", () => {
  const feature = PlanFeature.FEATURE_DATA_MASKING;
  const policy = create(SubscriptionEntitlementsSchema, {
    features: [feature],
    instanceFeatures: [feature],
    requiresInstanceActivation: true,
  });
  expect(featureDecision(policy, feature, false)).toBe("ACTIVATION_REQUIRED");
  expect(featureDecision(policy, feature, true)).toBe("AVAILABLE");
  expect(minimumPlan(policy, feature)).toBe(PlanType.PLAN_TYPE_UNSPECIFIED);
});

test("recommends Enterprise instead of retired Team when offered", () => {
  const feature = PlanFeature.FEATURE_BATCH_QUERY;
  const policy = create(SubscriptionEntitlementsSchema, {
    requirements: [
      { feature, minimumPlan: PlanType.TEAM },
      { feature, minimumPlan: PlanType.ENTERPRISE },
    ],
  });
  expect(minimumPlan(policy, feature)).toBe(PlanType.ENTERPRISE);
  expect(minimumPlan(policy, PlanFeature.FEATURE_IAM)).toBe(
    PlanType.PLAN_TYPE_UNSPECIFIED
  );
});

test.each([PlanType.TEAM, PlanType.CLOUD])(
  "displays plan %s without recommending it as an upgrade",
  (plan) => {
    expect(planTitleKey(plan)).toBe(
      plan === PlanType.TEAM
        ? "subscription.plan.legacy-team.title"
        : "subscription.plan.cloud.title"
    );
    const feature = PlanFeature.FEATURE_DIRECTORY_SYNC;
    const policy = create(SubscriptionEntitlementsSchema, {
      requirements: [{ feature, minimumPlan: plan }],
    });
    expect(minimumPlan(policy, feature)).toBe(PlanType.PLAN_TYPE_UNSPECIFIED);
    expect(featureDecision(policy, feature)).toBe("UNAVAILABLE");
  }
);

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
