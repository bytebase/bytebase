import { create } from "@bufbuild/protobuf";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { useSubscriptionState } from "@/hooks/useAppState";
import {
  BillingInterval,
  PlanFeature,
  PlanType,
  PurchasePlanAdditional_Type,
  SubscriptionSchema,
} from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  exportVCSProviderUsers: vi.fn(),
  listPurchasePlans: vi.fn(),
  pollSubscriptionUntil: vi.fn(),
  workspaceResourceName: "workspaces/workspace-id",
  hasWorkspacePermissionV2: vi.fn(),
  subscriptionUnavailable: false,
  isSaaSMode: false,
  subscription: {} as Partial<ReturnType<typeof useSubscriptionState>>,
  loadSubscription: vi.fn(),
  notify: vi.fn(),
  writeTextToClipboard: vi.fn(),
}));

vi.mock("@/lib/clipboard", () => ({
  writeTextToClipboard: mocks.writeTextToClipboard,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (select: (state: unknown) => unknown) =>
    select({
      subscriptionUnavailable: () => mocks.subscriptionUnavailable,
      loadSubscription: mocks.loadSubscription,
      pollSubscriptionUntil: mocks.pollSubscriptionUntil,
    }),
}));

vi.mock("@/api", () => ({
  subscriptionServiceClientConnect: {
    exportVCSProviderUsers: mocks.exportVCSProviderUsers,
    listPurchasePlans: mocks.listPurchasePlans,
  },
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, values?: Record<string, unknown>) =>
      values ? `${key} ${Object.values(values).join(" ")}` : key,
  }),
}));

vi.mock("@/components/InstanceAssignmentSheet", () => ({
  InstanceAssignmentSheet: () => null,
}));

vi.mock("@/components/ui/badge", () => ({
  Badge: ({ children }: { children: React.ReactNode }) => (
    <span>{children}</span>
  ),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    ...props
  }: React.ButtonHTMLAttributes<HTMLButtonElement>) => (
    <button type="button" {...props}>
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/input", () => ({
  Input: (props: React.InputHTMLAttributes<HTMLInputElement>) => (
    <input {...props} />
  ),
}));

vi.mock("@/components/ui/textarea", () => ({
  Textarea: (props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) => (
    <textarea {...props} />
  ),
}));

vi.mock("@/hooks/useAppState", () => ({
  useNotify: () => mocks.notify,
  useServerState: () => ({
    activeVcsUserCount: 2,
    activatedInstanceCount: 2,
    isSaaSMode: mocks.isSaaSMode,
    totalInstanceCount: 3,
    userCountInIam: 4,
    workspaceResourceName: mocks.workspaceResourceName,
  }),
  useSubscriptionState: () => ({
    currentPlan: PlanType.ENTERPRISE,
    expireAt: "",
    hasUnifiedInstanceLicense: true,
    instanceCountLimit: 10,
    instanceLicenseCount: 10,
    isExpired: false,
    isFreePlan: false,
    isSelfHostLicense: true,
    isTrialing: false,
    showTrial: false,
    trialingDays: 14,
    uploadLicense: vi.fn(),
    userCountLimit: 20,
    ...mocks.subscription,
  }),
}));

vi.mock("@/types", () => ({
  ENTERPRISE_INQUIRE_LINK: "https://example.com",
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("./PurchaseSection", () => ({
  PurchaseSection: () => <div>purchase offers</div>,
}));

let SubscriptionPage: typeof import("./SubscriptionPage").SubscriptionPage;

function cloudOffer(unitPrice: number, freeCount: number) {
  return {
    plans: [
      {
        type: PlanType.CLOUD,
        billingMethods: [{ interval: BillingInterval.MONTH }],
        additionals: [
          { type: PurchasePlanAdditional_Type.USER, unitPrice, freeCount },
        ],
      },
    ],
  };
}

describe("SubscriptionPage", () => {
  let container: HTMLDivElement;
  let root: Root;
  class TestBlob {
    readonly parts: BlobPart[];
    readonly type: string;

    constructor(parts: BlobPart[] = [], options: BlobPropertyBag = {}) {
      this.parts = parts;
      this.type = options.type ?? "";
    }
  }

  beforeEach(async () => {
    vi.clearAllMocks();
    mocks.subscriptionUnavailable = false;
    mocks.isSaaSMode = false;
    mocks.workspaceResourceName = "workspaces/workspace-id";
    mocks.listPurchasePlans.mockResolvedValue({ plans: [] });
    mocks.pollSubscriptionUntil.mockResolvedValue(undefined);
    mocks.subscription = {};
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 4, 28, 17, 10, 11));
    mocks.hasWorkspacePermissionV2.mockReturnValue(true);
    mocks.writeTextToClipboard.mockResolvedValue(true);
    mocks.exportVCSProviderUsers.mockResolvedValue({
      content: new TextEncoder().encode(
        "vcs_type,user_id,user_name,display_name,last_seen_at\ngithub,123,alice,Alice,2026-05-28T09:00:00Z\n"
      ),
    });
    vi.stubGlobal("Blob", TestBlob);
    URL.createObjectURL = vi.fn(() => "blob:vcs-users");
    URL.revokeObjectURL = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    ({ SubscriptionPage } = await import("./SubscriptionPage"));
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  test("displays unified instance usage as current count over limit", () => {
    act(() => {
      root.render(<SubscriptionPage />);
    });

    expect(
      container.textContent?.includes(
        "subscription.instance-assignment.used-and-total-instance"
      )
    ).toBe(true);
    expect(container.textContent?.includes("3/10")).toBe(true);

    act(() => root.unmount());
    container.remove();
  });

  test.each([
    { currentPlan: PlanType.FREE, assignments: false },
    { currentPlan: PlanType.PLAN_TYPE_UNSPECIFIED, assignments: false },
    { currentPlan: PlanType.TEAM, assignments: true },
    { currentPlan: PlanType.ENTERPRISE, assignments: true },
  ])("shows usage and actions for plan $currentPlan", ({
    currentPlan,
    assignments,
  }) => {
    mocks.subscription = {
      currentPlan,
      hasUnifiedInstanceLicense: false,
      instanceLicenseCount: 5,
    };
    const manage = vi.fn();
    act(() => {
      root.render(<SubscriptionPage onManageInstanceLicenses={manage} />);
    });
    const stats = container.querySelector("dt")?.parentElement;
    expect(stats).toHaveTextContent(assignments ? "2 / 5" : "3/10");
    const edit = stats?.querySelector("button");
    if (assignments) {
      act(() => edit!.click());
      expect(manage).toHaveBeenCalledOnce();
    } else {
      expect(edit).toBeNull();
    }
    act(() => root.unmount());
    container.remove();
  });

  test("keeps a legacy Team license identifiable and replaceable on self-hosted", () => {
    mocks.subscription = { currentPlan: PlanType.TEAM, expireAt: "2030-01-01" };
    act(() => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("subscription.plan.legacy-team.title");
    expect(container).toHaveTextContent("2030-01-01");
    expect(container).toHaveTextContent("subscription.upload-license");
    expect(container).not.toHaveTextContent("purchase offers");
    expect(mocks.listPurchasePlans).not.toHaveBeenCalled();
    act(() => root.unmount());
    container.remove();
  });

  test("only mounts purchase offers for a confirmed legacy SaaS subscription", async () => {
    mocks.isSaaSMode = true;
    act(() => root.render(<SubscriptionPage />));
    expect(container).not.toHaveTextContent("purchase offers");
    expect(mocks.listPurchasePlans).not.toHaveBeenCalled();

    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, { plan: PlanType.CLOUD, entitlements: {} }),
    };
    await act(async () => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("subscription.plan.cloud.title");
    expect(container).not.toHaveTextContent("subscription.plan.cloud.price");
    expect(mocks.pollSubscriptionUntil).not.toHaveBeenCalled();
    expect(container).toHaveTextContent("3/10");
    expect(container).not.toHaveTextContent("subscription.expires-at");
    expect(container).not.toHaveTextContent("subscription.upload-license");
    expect(container).not.toHaveTextContent("subscription.try-for-free");
    expect(container).not.toHaveTextContent("purchase offers");
    expect(container.querySelector("dt")?.parentElement?.querySelector("button")).toBeNull();

    mocks.subscription = {
      currentPlan: PlanType.TEAM,
      subscription: create(SubscriptionSchema, { plan: PlanType.TEAM }),
    };
    act(() => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("subscription.plan.team.title");
    expect(container).toHaveTextContent("purchase offers");
    act(() => root.unmount());
    container.remove();
  });

  test("shows the monthly Cloud rate and included seats independently of paid capacity for non-managers", async () => {
    mocks.isSaaSMode = true;
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {
          features: [
            PlanFeature.FEATURE_DATA_MASKING,
            PlanFeature.FEATURE_APPROVAL_WORKFLOW,
            PlanFeature.FEATURE_AUDIT_LOG,
          ],
        },
      }),
      userCountLimit: 18,
    };
    const team = { ...cloudOffer(2000, 0).plans[0], type: PlanType.TEAM };
    mocks.listPurchasePlans.mockResolvedValueOnce({
      plans: [team, ...cloudOffer(5000, 10).plans],
    });
    await act(async () => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("$50 subscription.plan.cloud.price");
    expect(container).toHaveTextContent(
      "subscription.plan.cloud.included 10 10"
    );
    expect(container).toHaveTextContent("subscription.plan.cloud.description");
    expect(container).toHaveTextContent("subscription.plan.cloud.features");
    expect(
      Array.from(container.querySelectorAll("li"), (node) => node.textContent)
    ).toEqual([
      "dynamic.subscription.features.FEATURE_APPROVAL_WORKFLOW.title",
      "dynamic.subscription.features.FEATURE_DATA_MASKING.title",
    ]);
    expect(container).toHaveTextContent("4/18");
    expect(container).not.toHaveTextContent("purchase offers");
    expect(container.querySelector("button")).toBeNull();
    act(() => root.unmount());
    container.remove();
  });

  test("a checkout return on Cloud waits for Team without mounting purchase controls", async () => {
    mocks.isSaaSMode = true;
    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {},
      }),
    };
    mocks.listPurchasePlans.mockResolvedValue(cloudOffer(5000, 10));
    const url = window.location.href;
    window.history.replaceState({}, "", "?session_id=cs_team");
    try {
      mocks.hasWorkspacePermissionV2.mockReturnValue(false);
      await act(async () => root.render(<SubscriptionPage />));
      expect(mocks.pollSubscriptionUntil).not.toHaveBeenCalled();
      mocks.hasWorkspacePermissionV2.mockReturnValue(true);
      await act(async () => root.render(<SubscriptionPage />));
      expect(container).toHaveTextContent("$50");
      expect(container).not.toHaveTextContent("purchase offers");
      expect(mocks.pollSubscriptionUntil).toHaveBeenCalledOnce();
      const [settled, { signal }] = mocks.pollSubscriptionUntil.mock.calls[0];
      expect(settled({ plan: PlanType.CLOUD, seats: 10 })).toBe(false);
      expect(settled({ plan: PlanType.FREE })).toBe(false);
      expect(settled({ plan: PlanType.TEAM, trialing: true })).toBe(false);
      expect(settled({ plan: PlanType.TEAM })).toBe(true);
      expect(signal.aborted).toBe(false);
      mocks.subscription = {
        currentPlan: PlanType.TEAM,
        subscription: create(SubscriptionSchema, { plan: PlanType.TEAM }),
      };
      await act(async () => root.render(<SubscriptionPage />));
      expect(signal.aborted).toBe(true);
      expect(window.location.search).toBe("?session_id=cs_team");
      expect(container).toHaveTextContent("purchase offers");
    } finally {
      window.history.replaceState({}, "", url);
      act(() => root.unmount());
      container.remove();
    }
  });

  test("accepts confirmed Cloud seats on checkout return without waiting for Team", async () => {
    mocks.isSaaSMode = true;
    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {},
      }),
    };
    mocks.listPurchasePlans.mockResolvedValue(cloudOffer(5000, 10));
    mocks.pollSubscriptionUntil.mockResolvedValue({ plan: PlanType.CLOUD, seats: 11 });
    const url = window.location.href;
    window.history.replaceState({}, "", "?session_id=cs_cloud&tab=billing");
    try {
      await act(async () => root.render(<SubscriptionPage />));
      const [settled] = mocks.pollSubscriptionUntil.mock.calls[0];
      expect(settled({ plan: PlanType.CLOUD, seats: 10 })).toBe(false);
      expect(settled({ plan: PlanType.CLOUD, seats: 11 })).toBe(true);
      expect(window.location.search).toBe("?tab=billing");
    } finally {
      window.history.replaceState({}, "", url);
      act(() => root.unmount());
      container.remove();
    }
  });

  test("retries Cloud pricing without accepting a stale workspace response", async () => {
    mocks.isSaaSMode = true;
    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {},
      }),
    };
    const first = Promise.withResolvers<ReturnType<typeof cloudOffer>>();
    mocks.listPurchasePlans
      .mockReturnValueOnce(first.promise)
      .mockRejectedValueOnce(new Error("unavailable"))
      .mockResolvedValueOnce(cloudOffer(6250, 12));
    await act(async () => root.render(<SubscriptionPage />));
    mocks.workspaceResourceName = "workspaces/other";
    await act(async () => root.render(<SubscriptionPage />));
    expect(mocks.listPurchasePlans.mock.calls[0][1].signal.aborted).toBe(true);
    expect(container).toHaveTextContent(
      "subscription.plan.cloud.price-unavailable"
    );
    const retry = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent === "common.retry"
    );
    await act(async () => retry!.click());
    await act(async () => first.resolve(cloudOffer(5000, 10)));
    expect(container).toHaveTextContent("$62.50 subscription.plan.cloud.price");
    expect(container).toHaveTextContent(
      "subscription.plan.cloud.included 12 10"
    );
    expect(container).not.toHaveTextContent("$50");
    act(() => root.unmount());
    container.remove();
  });

  test("waits for an expired trial to resolve before showing Cloud or tiered offers", async () => {
    mocks.isSaaSMode = true;
    mocks.subscription = {
      currentPlan: PlanType.ENTERPRISE,
      isTrialing: true,
      isExpired: true,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.ENTERPRISE,
        trialing: true,
      }),
    };
    act(() => root.render(<SubscriptionPage />));
    expect(container).not.toHaveTextContent(
      "subscription.inquire-enterprise-plan"
    );
    expect(container).not.toHaveTextContent("purchase offers");
    expect(mocks.listPurchasePlans).not.toHaveBeenCalled();
    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {},
      }),
    };
    mocks.listPurchasePlans.mockResolvedValueOnce(cloudOffer(5000, 10));
    await act(async () => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("$50");
    expect(container).not.toHaveTextContent("purchase offers");
    act(() => root.unmount());
    container.remove();
  });

  test("copies the workspace ID and keeps its feedback footprint reserved", async () => {
    act(() => {
      root.render(<SubscriptionPage />);
    });
    const button = container.querySelector<HTMLButtonElement>(
      'button[aria-label="common.copy-workspace-id"]'
    );
    expect(button).not.toBeNull();
    const feedback = button!.nextElementSibling;
    expect(feedback).toHaveTextContent("common.copied");
    expect(feedback).toHaveClass("invisible");
    expect(feedback).toHaveAttribute("aria-hidden", "true");

    await act(async () => button!.click());
    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith("workspace-id");
    expect(button!.nextElementSibling).toBe(feedback);
    expect(feedback).not.toHaveClass("invisible");
    expect(feedback).toHaveAttribute("aria-hidden", "false");
    expect(mocks.notify).not.toHaveBeenCalled();

    act(() => vi.advanceTimersByTime(2000));
    expect(button!.nextElementSibling).toBe(feedback);
    expect(feedback).toHaveClass("invisible");
    expect(feedback).toHaveAttribute("aria-hidden", "true");
    act(() => root.unmount());
    container.remove();
  });

  test("keeps workspace copy failure silent without showing success", async () => {
    mocks.writeTextToClipboard.mockResolvedValue(false);
    act(() => {
      root.render(<SubscriptionPage />);
    });
    const button = container.querySelector<HTMLButtonElement>(
      'button[aria-label="common.copy-workspace-id"]'
    );

    await act(async () => button!.click());
    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith("workspace-id");
    expect(button!.nextElementSibling).toHaveClass("invisible");
    expect(mocks.notify).not.toHaveBeenCalled();
    act(() => root.unmount());
    container.remove();
  });

  test("names workspace copy in a tooltip on keyboard focus", async () => {
    act(() => {
      root.render(<SubscriptionPage />);
    });
    const button = container.querySelector<HTMLButtonElement>(
      'button[aria-label="common.copy-workspace-id"]'
    );
    await act(async () => {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", bubbles: true }));
      button!.focus();
      vi.advanceTimersByTime(100);
    });
    expect(button).toHaveFocus();
    expect(button).toHaveAttribute("data-base-ui-tooltip-trigger");
    expect(document.getElementById("bb-react-layer-overlay")?.textContent).toContain(
      "common.copy-workspace-id"
    );

    act(() => root.unmount());
    container.remove();
  });

  test("offers a retry rather than displaying a plan or limits after an initial read failure", () => {
    mocks.subscriptionUnavailable = true;
    act(() => root.render(<SubscriptionPage />));
    expect(container.textContent).toContain("subscription.load-failed");
    expect(container.textContent).not.toContain("subscription.current");
    expect(container.textContent).not.toContain("subscription.instance-assignment");
    const retry = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent === "common.retry"
    );
    act(() => retry?.click());
    expect(mocks.loadSubscription).toHaveBeenCalledOnce();
    act(() => root.unmount());
    container.remove();
  });

  test("displays active VCS user usage separately from IAM user usage", () => {
    act(() => {
      root.render(<SubscriptionPage />);
    });

    expect(
      container.textContent?.includes("subscription.vcs-users.active")
    ).toBe(true);
    expect(container.textContent?.includes("2/20")).toBe(true);
    expect(container.textContent?.includes("4/20")).toBe(true);

    act(() => root.unmount());
    container.remove();
  });

  test("downloads active VCS users csv", async () => {
    await act(async () => {
      root.render(<SubscriptionPage />);
    });

    const button = container.querySelector(
      'button[aria-label="subscription.vcs-users.download"]'
    );
    expect(button).not.toBeNull();

    await act(async () => {
      button?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(mocks.exportVCSProviderUsers).toHaveBeenCalledWith(
      {},
      expect.any(Object)
    );
    const createObjectURL = vi.mocked(URL.createObjectURL);
    expect(createObjectURL).toHaveBeenCalledTimes(1);
    const blob = createObjectURL.mock.calls[0][0] as unknown as TestBlob;
    expect(blob.parts).toEqual([
      "vcs_type,user_id,user_name,display_name,last_seen_at\ngithub,123,alice,Alice,2026-05-28T09:00:00Z\n",
    ]);
    expect(blob.type).toBe("text/csv; charset=utf-8");

    const click = vi.mocked(HTMLAnchorElement.prototype.click);
    expect(click).toHaveBeenCalledTimes(1);
    const anchor = click.mock.instances[0] as HTMLAnchorElement;
    expect(anchor.href).toBe("blob:vcs-users");
    expect(anchor.download).toBe("active-vcs-users.2026-05-28T17-10-11.csv");
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:vcs-users");

    act(() => root.unmount());
    container.remove();
  });

  test("hides active VCS users download without subscription permission", () => {
    mocks.hasWorkspacePermissionV2.mockImplementation(
      (permission) => permission !== "bb.subscription.manage"
    );

    act(() => {
      root.render(<SubscriptionPage />);
    });

    expect(
      container.querySelector(
        'button[aria-label="subscription.vcs-users.download"]'
      )
    ).toBeNull();
    expect(mocks.exportVCSProviderUsers).not.toHaveBeenCalled();

    act(() => root.unmount());
    container.remove();
  });

  test("notifies when active VCS users csv download fails", async () => {
    mocks.exportVCSProviderUsers.mockRejectedValue(new Error("boom"));

    await act(async () => {
      root.render(<SubscriptionPage />);
    });

    const button = container.querySelector(
      'button[aria-label="subscription.vcs-users.download"]'
    );
    await act(async () => {
      button?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    expect(mocks.notify).toHaveBeenCalledWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "subscription.vcs-users.download-failure.title",
      description: "subscription.vcs-users.download-failure.description",
    });
    expect(URL.createObjectURL).not.toHaveBeenCalled();

    act(() => root.unmount());
    container.remove();
  });
});
