import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  captureFeatureGateMetric: vi.fn(),
  useSubscriptionState: vi.fn(),
  useAppStore: vi.fn(),
  subscriptionUnavailable: false,
  loadSubscription: vi.fn(),
  hasInstanceFeature: vi.fn(),
  instanceMissingLicense: false,
  requiredPlan: 2, // TEAM
  hasWorkspacePermissionV2: vi.fn().mockReturnValue(true),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useAppState", () => ({
  useSubscriptionState: mocks.useSubscriptionState,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: mocks.useAppStore,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    currentRoute: { value: { name: "workspace.profile" } },
    push: vi.fn(),
  },
}));

vi.mock("@/app/analytics/feature-gate", () => ({
  captureFeatureGateMetric: mocks.captureFeatureGateMetric,
}));

vi.mock("@/types", () => ({
  ENTERPRISE_INQUIRE_LINK: "https://enterprise",
}));

vi.mock("@/types/proto-es/v1/subscription_service_pb", () => ({
  PlanFeature: {
    FEATURE_UNSPECIFIED: 0,
    FEATURE_BATCH_QUERY: 1,
    FEATURE_DATABASE_GROUPS: 2,
    // Support reverse lookup: PlanFeature[feature] must return the name.
    0: "FEATURE_UNSPECIFIED",
    1: "FEATURE_BATCH_QUERY",
    2: "FEATURE_DATABASE_GROUPS",
  },
  PlanType: {
    PLAN_TYPE_UNSPECIFIED: 0,
    FREE: 1,
    TEAM: 2,
    ENTERPRISE: 3,
    0: "PLAN_TYPE_UNSPECIFIED",
    1: "FREE",
    2: "TEAM",
    3: "ENTERPRISE",
  },
}));

vi.mock("@/utils", () => ({
  autoSubscriptionRoute: () => ({ name: "subscription" }),
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({
    open,
    children,
  }: {
    open: boolean;
    children: React.ReactNode;
  }) => (
    <div data-testid="dialog" data-open={String(open)}>
      {open ? children : null}
    </div>
  ),
  DialogContent: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="dialog-content">{children}</div>
  ),
  DialogTitle: ({ children }: { children: React.ReactNode }) => (
    <h2 data-testid="dialog-title">{children}</h2>
  ),
  DialogClose: ({
    children,
    disabled,
    "aria-label": ariaLabel,
  }: {
    children: React.ReactNode;
    disabled?: boolean;
    "aria-label"?: string;
  }) => (
    <button
      data-testid="dialog-close-x"
      aria-label={ariaLabel}
      disabled={disabled}
      type="button"
    >
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    disabled?: boolean;
  }) => (
    <button
      data-testid="button"
      onClick={onClick}
      disabled={disabled}
      type="button"
    >
      {children}
    </button>
  ),
}));

let FeatureModal: typeof import("./feature-modal").FeatureModal;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: (nextElement = element) => {
      act(() => {
        root.render(nextElement);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.subscriptionUnavailable = false;
  mocks.hasInstanceFeature.mockReturnValue(false);
  mocks.instanceMissingLicense = false;
  mocks.requiredPlan = 2;
  mocks.useSubscriptionState.mockReturnValue({
    showTrial: false,
    trialingDays: 14,
  });
  mocks.useAppStore.mockImplementation(
    (selector: (state: Record<string, unknown>) => unknown) =>
      selector({
        subscriptionUnavailable: () => mocks.subscriptionUnavailable,
        loadSubscription: mocks.loadSubscription,
        hasInstanceFeature: mocks.hasInstanceFeature,
        instanceMissingLicense: () => mocks.instanceMissingLicense,
        getMinimumRequiredPlan: () => mocks.requiredPlan,
      })
  );
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);
  ({ FeatureModal } = await import("./feature-modal"));
});

describe("FeatureModal", () => {
  test("retries a failed subscription read and dismisses a recovered grant without replaying the action", () => {
    mocks.subscriptionUnavailable = true;
    mocks.requiredPlan = 0;
    const props = {
      open: true,
      feature: 1,
      instance: { name: "instances/test" } as never,
      onOpenChange: vi.fn(),
    };
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal {...props} />
    );
    render();
    expect(container.textContent).toContain("subscription.load-failed");
    const retry = container.querySelector<HTMLButtonElement>(
      "[data-testid='button']"
    );
    expect(retry?.textContent).toBe("common.retry");
    act(() => retry?.click());
    expect(mocks.loadSubscription).toHaveBeenCalledOnce();
    expect(props.onOpenChange).not.toHaveBeenCalled();

    mocks.subscriptionUnavailable = false;
    mocks.requiredPlan = 2;
    mocks.hasInstanceFeature.mockReturnValue(true);
    render(<FeatureModal {...props} />);
    expect(mocks.hasInstanceFeature).toHaveBeenCalledWith(1, props.instance);
    expect(container.querySelector("[data-testid='dialog']")).toBeNull();
    expect(props.onOpenChange).toHaveBeenCalledWith(false);
    expect(mocks.captureFeatureGateMetric).not.toHaveBeenCalled();
    unmount();
  });

  test.each([false, true])(
    "shows the actual gate after recovery (missing license: %s)",
    (missingLicense) => {
      mocks.subscriptionUnavailable = true;
      mocks.requiredPlan = 0;
      const props = {
        open: true,
        feature: 1,
        instance: { name: "instances/test" } as never,
        onOpenChange: vi.fn(),
      };
      const { container, render, unmount } = renderIntoContainer(
        <FeatureModal {...props} />
      );
      render();
      expect(mocks.captureFeatureGateMetric).not.toHaveBeenCalled();

      mocks.subscriptionUnavailable = false;
      mocks.instanceMissingLicense = missingLicense;
      mocks.requiredPlan = missingLicense ? 0 : 2;
      render(<FeatureModal {...props} />);
      expect(container.textContent).not.toContain("subscription.load-failed");
      expect(container.textContent).toContain(
        missingLicense
          ? "subscription.instance-assignment.assign-license"
          : "common.learn-more"
      );
      expect(mocks.captureFeatureGateMetric).toHaveBeenCalledOnce();
      expect(props.onOpenChange).not.toHaveBeenCalled();
      unmount();
    }
  );

  test.each([0, 99])("does not offer retry or upgrade for an unknown target %s", (plan) => {
    mocks.requiredPlan = plan;
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={() => {}} />
    );
    render();
    expect(container.querySelector("[data-testid='dialog']")).toBeNull();
    expect(mocks.captureFeatureGateMetric).not.toHaveBeenCalled();
    unmount();
  });

  test("renders nothing when feature is undefined", () => {
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={undefined} onOpenChange={() => {}} />
    );
    render();
    const title = container.querySelector("[data-testid='dialog-title']");
    expect(title).toBeNull();
    unmount();
  });

  test("renders the feature title from the dynamic namespace when open", () => {
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={() => {}} />
    );
    render();
    const dialogTitle = container.querySelector("[data-testid='dialog-title']");
    // Dialog header shows the static "Disabled Feature" label.
    expect(dialogTitle?.textContent).toBe("subscription.disabled-feature");
    // Body heading shows the dynamic feature title.
    const heading = container.querySelector("h3");
    expect(heading?.textContent).toBe(
      "dynamic.subscription.features.FEATURE_BATCH_QUERY.title"
    );
    unmount();
  });

  test("captures one click metric for each locked feature modal opening", () => {
    const onOpenChange = vi.fn();
    const { render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={onOpenChange} />
    );

    render();
    render(<FeatureModal open feature={1} onOpenChange={onOpenChange} />);

    expect(mocks.captureFeatureGateMetric).toHaveBeenCalledOnce();
    expect(mocks.captureFeatureGateMetric).toHaveBeenLastCalledWith(
      "locked feature clicked",
      1,
      undefined
    );

    render(<FeatureModal open={false} feature={1} onOpenChange={onOpenChange} />);
    render(<FeatureModal open feature={1} onOpenChange={onOpenChange} />);

    expect(mocks.captureFeatureGateMetric).toHaveBeenCalledTimes(2);
    unmount();
  });

  test("includes instance context in the modal opening metric", () => {
    mocks.instanceMissingLicense = true;
    const instance = { name: "instances/test" } as never;
    const { render, unmount } = renderIntoContainer(
      <FeatureModal
        open
        feature={1}
        instance={instance}
        onOpenChange={() => {}}
      />
    );

    render();

    expect(mocks.captureFeatureGateMetric).toHaveBeenLastCalledWith(
      "locked feature clicked",
      1,
      instance
    );
    unmount();
  });

  test("renders OK-only button when the user lacks settings permission", () => {
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
    const onOpenChange = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={onOpenChange} />
    );
    render();
    const buttons = container.querySelectorAll("[data-testid='button']");
    expect(buttons).toHaveLength(1);
    expect(buttons[0].textContent).toBe("common.ok");
    act(() => {
      (buttons[0] as HTMLButtonElement).dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
    });
    expect(onOpenChange).toHaveBeenCalledWith(false);
    unmount();
  });

  test("renders 'assign license' CTA when the instance is missing a license", () => {
    mocks.instanceMissingLicense = true;
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={() => {}} />
    );
    render();
    const buttons = container.querySelectorAll("[data-testid='button']");
    expect(buttons[0].textContent).toBe(
      "subscription.instance-assignment.assign-license"
    );
    unmount();
  });

  test("does not advertise a trial when only plan details are available", () => {
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={() => {}} />
    );
    render();
    expect(container.textContent).toContain("subscription.require-subscription");
    expect(container.querySelector("[data-testid='button']")?.textContent).toBe(
      "common.learn-more"
    );
    unmount();
  });

  test("requests a self-hosted trial through the inquiry page", () => {
    mocks.useSubscriptionState.mockReturnValue({ showTrial: true, trialingDays: 14 });
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    const onOpenChange = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <FeatureModal open feature={1} onOpenChange={onOpenChange} />
    );
    render();
    const button = container.querySelector<HTMLButtonElement>("[data-testid='button']");
    expect(button?.textContent).toBe("subscription.request-n-days-trial");
    act(() => button?.click());
    expect(open).toHaveBeenCalledWith("https://enterprise", "_blank");
    expect(onOpenChange).toHaveBeenCalledWith(false);
    open.mockRestore();
    unmount();
  });
});
