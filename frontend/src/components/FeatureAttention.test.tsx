import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import dynamicEn from "@/locales/dynamic/en-US.json";
import { ENTERPRISE_INQUIRE_LINK } from "@/types/common";
import { InstanceSchema } from "@/types/proto-es/v1/instance_service_pb";
import {
  PlanFeature,
  PlanType,
} from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({
    t: (key: string) => key,
  })),
  useSubscriptionState: vi.fn(),
  useServerState: vi.fn(),
  access: {
    subscriptionUnavailable: vi.fn(),
    loadSubscription: vi.fn(),
    hasFeature: vi.fn(),
    instanceMissingLicense: vi.fn(),
    hasUnifiedInstanceLicense: vi.fn(),
    getMinimumRequiredPlan: vi.fn(),
  },
  startTrial: vi.fn(),
  hasWorkspacePermissionV2: vi.fn(() => true),
  autoSubscriptionRoute: vi.fn(() => "/subscription"),
  routerPush: vi.fn(),
}));

let FeatureAttention: typeof import("./FeatureAttention").FeatureAttention;

const translateFromDynamicEn = (key: string) => {
  const segments = key.startsWith("dynamic.")
    ? key.slice("dynamic.".length).split(".")
    : key.split(".");
  const value = segments.reduce<unknown>((node, segment) => {
    if (!node || typeof node !== "object") {
      return undefined;
    }
    return (node as Record<string, unknown>)[segment];
  }, dynamicEn);
  return typeof value === "string" ? value : key;
};

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/hooks/useAppState", () => ({
  useSubscriptionState: mocks.useSubscriptionState,
  useServerState: mocks.useServerState,
}));

vi.mock("@/components/InstanceAssignmentSheet", () => ({
  InstanceAssignmentSheet: () => null,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    push: mocks.routerPush,
  },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (select: (state: typeof mocks.access) => unknown) =>
    select(mocks.access),
}));

vi.mock("@/types", () => ({
  ENTERPRISE_INQUIRE_LINK,
}));

vi.mock("@/utils", () => ({
  autoSubscriptionRoute: mocks.autoSubscriptionRoute,
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);

  return {
    container,
    render: (nextElement = element) => {
      act(() => {
        root.render(nextElement);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

beforeEach(async () => {
  mocks.startTrial.mockReset();
  mocks.startTrial.mockResolvedValue(undefined);
  mocks.useTranslation.mockReset();
  mocks.useTranslation.mockReturnValue({
    t: (key: string) => key,
  });
  mocks.useSubscriptionState.mockReset();
  mocks.useSubscriptionState.mockReturnValue({
    canStartTrial: false,
    isTrialing: false,
    startTrial: mocks.startTrial,
    trialingDays: 14,
  });
  mocks.useServerState.mockReset();
  mocks.useServerState.mockReturnValue({
    totalInstanceCount: 0,
    activatedInstanceCount: 0,
  });
  mocks.access.subscriptionUnavailable.mockReturnValue(false);
  mocks.access.loadSubscription.mockReset();
  mocks.access.hasFeature.mockReturnValue(false);
  mocks.access.instanceMissingLicense.mockReturnValue(false);
  mocks.access.hasUnifiedInstanceLicense.mockReturnValue(false);
  mocks.access.getMinimumRequiredPlan.mockReturnValue(PlanType.TEAM);
  mocks.hasWorkspacePermissionV2.mockReset();
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);
  mocks.autoSubscriptionRoute.mockReset();
  mocks.autoSubscriptionRoute.mockReturnValue("/subscription");
  mocks.routerPush.mockReset();
  ({ FeatureAttention } = await import("./FeatureAttention"));
});

describe("FeatureAttention", () => {
  test("offers retry instead of an upgrade until approval access is verified", () => {
    mocks.access.subscriptionUnavailable.mockReturnValue(true);
    mocks.access.getMinimumRequiredPlan.mockReturnValue(
      PlanType.PLAN_TYPE_UNSPECIFIED
    );
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_APPROVAL_WORKFLOW} />
    );
    render();
    expect(container.textContent).toContain("subscription.load-failed");
    const retry = container.querySelector("button");
    expect(retry?.textContent).toBe("common.retry");
    act(() => retry?.click());
    expect(mocks.access.loadSubscription).toHaveBeenCalledOnce();
    expect(mocks.startTrial).not.toHaveBeenCalled();

    mocks.access.subscriptionUnavailable.mockReturnValue(false);
    mocks.access.hasFeature.mockReturnValue(true);
    mocks.access.getMinimumRequiredPlan.mockReturnValue(PlanType.ENTERPRISE);
    render(<FeatureAttention feature={PlanFeature.FEATURE_APPROVAL_WORKFLOW} />);
    expect(container.childElementCount).toBe(0);
    unmount();
  });

  test.each([PlanType.PLAN_TYPE_UNSPECIFIED, 999])(
    "does not offer a trial for an unknown upgrade target (%s)",
    (target) => {
      mocks.access.getMinimumRequiredPlan.mockReturnValue(target);
      const { container, render, unmount } = renderIntoContainer(
        <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
      );
      render();
      expect(container.childElementCount).toBe(0);
      unmount();
    }
  );

  test("renders the JIT feature title and description from dynamic i18n", () => {
    mocks.useTranslation.mockReturnValue({
      t: (key: string) => translateFromDynamicEn(key),
    });
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_JIT} />
    );

    render();

    expect(container.textContent).toContain("Access grants");
    expect(container.textContent).toContain(
      "Allow users to request time-boxed access grants with approval."
    );
    expect(container.textContent).not.toContain(
      "dynamic.subscription.features.FEATURE_JIT"
    );

    unmount();
  });

  test("renders warning state as an alert and opens the inquiry link", () => {
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_AUDIT_LOG} />
    );

    render();

    const alert = container.querySelector('[role="alert"]');
    expect(alert).toBeTruthy();
    expect(alert?.classList.contains("bg-warning/10")).toBe(true);
    expect(alert?.querySelector("svg.lucide-triangle-alert")).toBeTruthy();
    expect(alert?.querySelectorAll("svg")).toHaveLength(1);

    const actionButton = [...container.querySelectorAll("button")].find(
      (button) =>
        button.textContent?.includes("subscription.request-n-days-trial")
    );
    expect(actionButton).toBeTruthy();
    expect(actionButton?.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(actionButton?.closest('[data-slot="alert-actions"]')).not.toBeNull();

    act(() => {
      actionButton?.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
    });

    expect(openSpy).toHaveBeenCalledWith(ENTERPRISE_INQUIRE_LINK, "_blank");

    openSpy.mockRestore();
    unmount();
  });

  test("bounds full explanatory copy without narrowing the alert", () => {
    const description =
      "A long feature explanation that remains readable on wide settings pages.";
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention
        feature={PlanFeature.FEATURE_AUDIT_LOG}
        description={description}
      />
    );

    render();

    const alert = container.querySelector('[role="alert"]');
    const copy = alert?.querySelector(".whitespace-pre-line");
    expect(copy?.textContent).toBe(
      `${description}\nsubscription.required-plan-with-trial`
    );
    expect(copy?.classList.contains("block")).toBe(true);
    expect(copy?.classList.contains("max-w-prose")).toBe(true);
    expect(alert?.classList.contains("w-full")).toBe(true);
    expect(alert?.className).not.toContain("max-w-");

    unmount();
  });

  test("places the full action immediately below the copy at its left edge", () => {
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_AUDIT_LOG} />
    );

    render();

    const copy = container.querySelector(".whitespace-pre-line");
    const button = container.querySelector("button");
    const actions = button?.parentElement;
    expect(actions?.parentElement).toBe(copy?.parentElement?.nextElementSibling);
    expect(actions?.parentElement).toHaveAttribute("data-slot", "alert-footer");
    expect(actions?.classList.contains("mt-3")).toBe(true);
    expect(actions?.classList.contains("flex")).toBe(true);
    expect(actions?.classList.contains("justify-start")).toBe(true);
    expect(actions?.classList.contains("justify-end")).toBe(false);

    unmount();
  });

  test("allows long full-mode action labels to wrap within the notice", () => {
    const label =
      "Request a 14-day trial without providing any credit card details";
    mocks.useTranslation.mockReturnValue({
      t: (key: string) =>
        key === "subscription.request-n-days-trial" ? label : key,
    });
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_AUDIT_LOG} />
    );

    render();

    const button = container.querySelector("button");
    expect(button?.textContent).toBe(label);
    expect(button?.classList.contains("max-w-full")).toBe(true);
    expect(button?.classList.contains("whitespace-normal")).toBe(true);
    expect(button?.classList.contains("h-auto")).toBe(true);
    expect(button?.classList.contains("whitespace-nowrap")).toBe(false);

    unmount();
  });

  test("keeps a missing instance license informational with its assignment action", () => {
    mocks.access.hasFeature.mockReturnValue(true);
    mocks.access.instanceMissingLicense.mockReturnValue(true);
    mocks.access.getMinimumRequiredPlan.mockReturnValue(
      PlanType.PLAN_TYPE_UNSPECIFIED
    );
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
    );

    render();

    const alert = container.querySelector('[role="alert"]');
    expect(alert?.classList.contains("bg-info/10")).toBe(true);
    expect(alert?.querySelector("svg.lucide-info")).toBeTruthy();
    expect(container.textContent).toContain(
      "subscription.instance-assignment.missing-license-attention"
    );
    expect(container.querySelector("button")?.textContent).toBe(
      "subscription.instance-assignment.assign-license"
    );

    unmount();
  });

  test.each([
    { activation: undefined, show: true },
    { activation: true, show: false },
    { activation: false, show: true },
  ])("scopes the assignment notice to activation=$activation", ({
    activation,
    show,
  }) => {
    mocks.useServerState.mockReturnValue({
      totalInstanceCount: 2,
      activatedInstanceCount: 1,
    });
    mocks.access.hasFeature.mockReturnValue(true);
    mocks.access.instanceMissingLicense.mockImplementation(
      (_feature, instance) => instance?.activation === false
    );
    const instance = activation === undefined
      ? undefined
      : create(InstanceSchema, { activation });
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention
        feature={PlanFeature.FEATURE_DATA_MASKING}
        instance={instance}
      />
    );
    render();
    expect(container.querySelector("button")?.textContent).toBe(
      show ? "subscription.instance-assignment.assign-license" : undefined
    );
    unmount();
  });

  test("compact names only what the plan requires, with a short action", () => {
    mocks.useTranslation.mockReturnValue({
      t: (key: string) => translateFromDynamicEn(key),
    });
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_AUDIT_LOG} compact />
    );

    render();

    const alert = container.querySelector('[role="alert"]');
    expect(alert).toBeTruthy();
    expect(alert?.classList.contains("bg-info/10")).toBe(true);
    expect(alert?.querySelector("svg.lucide-info")).toBeTruthy();
    expect(alert?.querySelector("h5")).toBeNull();
    expect(alert?.querySelector(".max-w-prose")).toBeNull();
    expect(container.textContent).toContain(
      "subscription.required-plan-with-trial"
    );
    expect(container.textContent).not.toContain(
      translateFromDynamicEn("dynamic.subscription.features.FEATURE_AUDIT_LOG.desc")
    );
    const actionButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "subscription.try-for-free"
    );
    expect(actionButton).toBeTruthy();
    const copy = alert?.querySelector("p");
    expect(actionButton).toHaveClass(
      "h-auto", "min-h-7", "max-w-full", "whitespace-normal", "wrap-anywhere"
    );
    expect(actionButton).not.toHaveClass("whitespace-nowrap");
    const row = actionButton?.closest('[data-slot="alert-actions"]');
    expect(row).toBeTruthy();
    expect(row?.classList.contains("mt-3")).toBe(true);
    expect(row?.classList.contains("justify-start")).toBe(true);
    expect(copy?.parentElement?.contains(row ?? null)).toBe(true);
    act(() => {
      actionButton?.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
    });
    expect(openSpy).toHaveBeenCalledWith(ENTERPRISE_INQUIRE_LINK, "_blank");

    openSpy.mockRestore();
    unmount();
  });

  test.each([false, true])(
    "keeps actions hidden without management permission (compact: %s)",
    (compact) => {
      mocks.hasWorkspacePermissionV2.mockReturnValue(false);
      const { container, render, unmount } = renderIntoContainer(
        <FeatureAttention
          feature={PlanFeature.FEATURE_AUDIT_LOG}
          compact={compact}
        />
      );

      render();

      expect(container.querySelector('[role="alert"]')).toBeTruthy();
      expect(container.querySelector("button")).toBeNull();

      unmount();
    }
  );

  test("starts an eligible SaaS trial from the feature attention", async () => {
    mocks.useSubscriptionState.mockReturnValue({
      canStartTrial: true,
      isTrialing: false,
      startTrial: mocks.startTrial,
      trialingDays: 14,
    });
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_AUDIT_LOG} />
    );

    render();

    const actionButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent?.includes("subscription.plan.try")
    );
    expect(actionButton).toBeDefined();
    await act(async () => {
      actionButton?.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
      await Promise.resolve();
    });

    expect(mocks.startTrial).toHaveBeenCalledOnce();
    unmount();
  });

  test.each([
    new ConnectError("temporarily unavailable", Code.Unavailable),
    new ConnectError("server failure", Code.Internal),
    new Error("network failure"),
  ])("keeps trial activation retryable after %s", async (error) => {
    mocks.startTrial.mockRejectedValueOnce(error);
    mocks.useSubscriptionState.mockReturnValue({
      canStartTrial: true,
      isTrialing: false,
      startTrial: mocks.startTrial,
      trialingDays: 14,
    });
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
    );
    render();
    const button = container.querySelector("button");
    expect(button).not.toBeNull();
    await act(async () => {
      button?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(button?.textContent).toBe("subscription.plan.try");
    expect(button?.disabled).toBe(false);
    await act(async () => {
      button?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(mocks.startTrial).toHaveBeenCalledTimes(2);
    expect(mocks.routerPush).not.toHaveBeenCalled();
    unmount();
  });

  test("opens plan details after a definitive trial rejection", async () => {
    mocks.startTrial.mockRejectedValueOnce(
      new ConnectError("not eligible", Code.FailedPrecondition)
    );
    mocks.useSubscriptionState.mockReturnValue({
      canStartTrial: true,
      isTrialing: false,
      startTrial: mocks.startTrial,
      trialingDays: 14,
    });
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
    );
    render();
    const button = container.querySelector("button");
    await act(async () => {
      button?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(button?.textContent).toBe("common.learn-more");
    act(() => {
      button?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(mocks.startTrial).toHaveBeenCalledOnce();
    expect(mocks.routerPush).toHaveBeenCalledWith("/subscription");
    unmount();
  });

  test("does not show assignment attention in unified instance license mode", () => {
    mocks.useServerState.mockReturnValue({
      totalInstanceCount: 2,
      activatedInstanceCount: 1,
    });
    mocks.access.hasFeature.mockReturnValue(true);
    mocks.access.hasUnifiedInstanceLicense.mockReturnValue(true);
    const { container, render, unmount } = renderIntoContainer(
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
    );

    render();

    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(
      [...container.querySelectorAll("button")].some((button) =>
        button.textContent?.includes(
          "subscription.instance-assignment.assign-license"
        )
      )
    ).toBe(false);

    unmount();
  });
});
