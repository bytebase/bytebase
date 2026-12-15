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

test.each([PlanType.TEAM, PlanType.ENTERPRISE])(
  "normalizes negative claims from a legacy server on plan %s",
  (plan) => {
    const policy = subscriptionEntitlements(
      create(SubscriptionSchema, { plan, seats: -2, activeInstances: -2 })
    );
    expect(effectiveLimit(policy?.maximumSeatCount)).toBe(Number.MAX_VALUE);
    expect(effectiveLimit(policy?.maximumActiveInstanceCount)).toBe(
      Number.MAX_VALUE
    );
    expect(policy?.requiresInstanceActivation).toBe(false);
  }
);

test("legacy Free seats use the plan default, but zero activation slots stay zero", () => {
  const policy = subscriptionEntitlements(
    create(SubscriptionSchema, { plan: PlanType.FREE, seats: -2 })
  );
  expect(policy?.maximumSeatCount).toBe(20);
  expect(policy?.maximumActiveInstanceCount).toBe(0);
});
