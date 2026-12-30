import { renderHook } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { useAccessGrantsAvailable } from "./useAccessGrantsAvailable";

const mocks = vi.hoisted(() => ({
  loadSubscription: vi.fn(),
  subscription: undefined as object | undefined,
  features: [] as number[],
  allowJustInTimeAccess: true,
}));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: (name: string) => ({
    name,
    allowJustInTimeAccess: mocks.allowJustInTimeAccess,
  }),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: unknown) => unknown) =>
    selector({
      loadSubscription: mocks.loadSubscription,
      subscription: mocks.subscription,
      hasFeature: (feature: number) => mocks.features.includes(feature),
    }),
}));

beforeEach(() => {
  mocks.loadSubscription.mockClear();
  mocks.subscription = {};
  mocks.features = [PlanFeature.FEATURE_JIT];
  mocks.allowJustInTimeAccess = true;
});

const available = () =>
  renderHook(() => useAccessGrantsAvailable("projects/prod")).result.current;

test("needs both the project setting and the plan", () => {
  expect(available()).toBe(true);
  mocks.allowJustInTimeAccess = false;
  expect(available()).toBe(false);
  mocks.allowJustInTimeAccess = true;
  mocks.features = [];
  expect(available()).toBe(false);
});

test("is unknown until the subscription loads", () => {
  mocks.subscription = undefined;
  mocks.features = [];
  expect(available()).toBeUndefined();
  expect(mocks.loadSubscription).toHaveBeenCalled();
});
