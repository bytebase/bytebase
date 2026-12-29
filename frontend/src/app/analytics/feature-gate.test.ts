// @vitest-environment node
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  PlanFeature,
  PlanType,
} from "@/types/proto-es/v1/subscription_service_pb";
import { captureFeatureGateMetric } from "./feature-gate";

const mocks = vi.hoisted(() => ({
  captureMetric: vi.fn(),
  getMinimumRequiredPlan: vi.fn(),
}));

vi.mock("@/app/router", () => ({
  router: { currentRoute: { value: { name: "workspace.profile" } } },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      getMinimumRequiredPlan: mocks.getMinimumRequiredPlan,
    }),
  },
}));

vi.mock("./provider", () => ({
  behaviorAnalytics: { captureMetric: mocks.captureMetric },
}));

describe("feature gate analytics", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getMinimumRequiredPlan.mockReturnValue(PlanType.TEAM);
  });

  test("captures safe subscription gate context", () => {
    captureFeatureGateMetric(
      "locked feature clicked",
      PlanFeature.FEATURE_TWO_FA
    );

    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "locked feature clicked",
      properties: {
        route_id: "workspace.profile",
        feature: "FEATURE_TWO_FA",
        lock_reason: "subscription_plan",
        required_plan: "TEAM",
      },
    });
  });
});
