import { ErrorInfoSchema } from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, within } from "@testing-library/react";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { useSubscriptionState } from "@/hooks/useAppState";
import {
  BillingInterval,
  PaymentInfo_Status as Status,
  PaymentInfoSchema,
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
  getPaymentInfo: vi.fn(),
  verifyCheckoutSession: vi.fn(),
  createPurchase: vi.fn(),
  updatePurchase: vi.fn(),
  cancelPurchase: vi.fn(),
  refreshSubscription: vi.fn(),
  refreshServerInfo: vi.fn(),
  userCountInIam: 4,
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

vi.mock("@/lib/i18n", () => ({ default: { language: "en-US" } }));

vi.mock("@/stores/app", () => ({
  useAppStore: (select: (state: unknown) => unknown) =>
    select({
      subscriptionUnavailable: () => mocks.subscriptionUnavailable,
      loadSubscription: mocks.loadSubscription,
      pollSubscriptionUntil: mocks.pollSubscriptionUntil,
      refreshSubscription: mocks.refreshSubscription,
      refreshServerInfo: mocks.refreshServerInfo,
    }),
}));

vi.mock("@/api", () => ({
  subscriptionServiceClientConnect: {
    exportVCSProviderUsers: mocks.exportVCSProviderUsers,
    listPurchasePlans: mocks.listPurchasePlans,
    getPaymentInfo: mocks.getPaymentInfo,
    verifyCheckoutSession: mocks.verifyCheckoutSession,
    createPurchase: mocks.createPurchase,
    updatePurchase: mocks.updatePurchase,
    cancelPurchase: mocks.cancelPurchase,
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
  buttonVariants: () => "",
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
  useWorkspacePermission: mocks.hasWorkspacePermissionV2,
  useNotify: () => mocks.notify,
  useServerState: () => ({
    activeVcsUserCount: 2,
    activatedInstanceCount: 2,
    isSaaSMode: mocks.isSaaSMode,
    totalInstanceCount: 3,
    userCountInIam: mocks.userCountInIam,
    workspaceResourceName: mocks.workspaceResourceName,
  }),
  useSubscriptionState: () => ({
    currentPlan: PlanType.ENTERPRISE,
    hasUnifiedInstanceLicense: true,
    instanceCountLimit: 10,
    instanceLicenseCount: 10,
    isExpired: false,
    isFreePlan: false,
    isSelfHostLicense: true,
    isTrialing: false,
    uploadLicense: vi.fn(),
    userCountLimit: 20,
    ...mocks.subscription,
  }),
}));

vi.mock("@/types", () => ({
  ENTERPRISE_INQUIRE_LINK: "https://example.com",
}));

vi.mock("./CancelSubscriptionDialog", () => ({
  CancelSubscriptionDialog: ({
    open,
    onConfirm,
  }: {
    open: boolean;
    onConfirm: (feedback: string, comment: string) => Promise<void>;
  }) =>
    open && (
      <button type="button" onClick={() => onConfirm("unused", "")}>
        Confirm
      </button>
    ),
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
        selfServicePurchase: true,
        billingMethods: [{ interval: BillingInterval.MONTH }],
        additionals: [
          {
            type: PurchasePlanAdditional_Type.USER,
            unitPrice,
            freeCount,
            minimumCount: freeCount + 1,
            maximumCount: -1,
          },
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
    mocks.userCountInIam = 4;
    mocks.refreshServerInfo.mockResolvedValue({ userCountInIam: 4 });
    mocks.listPurchasePlans.mockResolvedValue({ plans: [] });
    mocks.getPaymentInfo.mockRejectedValue(
      new ConnectError("No checkout", Code.FailedPrecondition)
    );
    mocks.refreshSubscription.mockResolvedValue({
      plan: PlanType.CLOUD,
      seats: 10,
    });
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

    expect(container).toHaveTextContent("common.instances");
    expect(container.textContent?.includes("3/10")).toBe(true);

    act(() => root.unmount());
    container.remove();
  });

  test.each([
    { currentPlan: PlanType.FREE, assignments: false },
    { currentPlan: PlanType.PLAN_TYPE_UNSPECIFIED, assignments: false },
    { currentPlan: PlanType.TEAM, assignments: true },
    { currentPlan: PlanType.ENTERPRISE, assignments: true },
  ])(
    "shows usage and actions for plan $currentPlan",
    ({ currentPlan, assignments }) => {
      mocks.subscription = {
        currentPlan,
        hasUnifiedInstanceLicense: false,
        instanceLicenseCount: 5,
      };
      const manage = vi.fn();
      act(() => {
        root.render(<SubscriptionPage onManageInstanceLicenses={manage} />);
      });
      const page = within(container);
      const stats = page.getByText(
        assignments ? "subscription.activated-instances" : "common.instances"
      ).parentElement;
      expect(stats).toHaveTextContent(assignments ? "2/5" : "3/10");
      const edit = page.queryByRole("button", {
        name: "subscription.manage-assignments",
      });
      if (assignments) {
        act(() => edit!.click());
        expect(manage).toHaveBeenCalledOnce();
      } else {
        expect(edit).toBeNull();
      }
      act(() => root.unmount());
      container.remove();
    }
  );

  test("shows effective limits on Free and catalog defaults on paid plans", () => {
    mocks.subscription = {
      subscription: create(SubscriptionSchema, {
        plan: PlanType.FREE,
        expiresTime: timestampFromDate(new Date(2025, 0, 1)),
      }),
      currentPlan: PlanType.FREE,
      isFreePlan: true,
      userCountLimit: 27,
      instanceCountLimit: 14,
    };
    act(() => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("subscription.plan.free.limits 27 14");
    expect(container).not.toHaveTextContent(/subscription.expires-at|2025/);
    mocks.subscription = {
      subscription: create(SubscriptionSchema, { plan: PlanType.ENTERPRISE }),
      currentPlan: PlanType.ENTERPRISE,
      userCountLimit: 80,
      instanceCountLimit: 45,
    };
    act(() => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("4/80");
    expect(container).toHaveTextContent("3/45");
    expect(container).toHaveTextContent("subscription.plan.free.limits 20 10");
    expect(container).not.toHaveTextContent(/subscription.expires-at|N\/A/);
    act(() => root.unmount());
    container.remove();
  });

  test("offers Enterprise contact instead of a trial on self-hosted Free", () => {
    mocks.subscription = { currentPlan: PlanType.FREE, isFreePlan: true };
    const contact = vi.fn();
    act(() => root.render(<SubscriptionPage onRequireEnterprise={contact} />));
    fireEvent.click(
      within(container).getByRole("button", {
        name: "subscription.contact-sales",
      })
    );
    expect(contact).toHaveBeenCalledOnce();
    expect(container).not.toHaveTextContent(/trial|try-for-free/i);
    expect(container).toHaveTextContent("subscription.upload-license");
    act(() => root.unmount());
    container.remove();
  });

  test("keeps usage and both plans visible while uploading, canceling and retrying a license", async () => {
    const uploadLicense = vi
      .fn()
      .mockRejectedValueOnce(new Error())
      .mockResolvedValueOnce(create(SubscriptionSchema));
    mocks.subscription = {
      currentPlan: PlanType.FREE,
      isFreePlan: true,
      uploadLicense,
    };
    act(() => root.render(<SubscriptionPage />));
    const page = within(container);
    const upload = () =>
      page.getByRole("button", { name: "subscription.upload-license" });
    const free = page
      .getByRole("heading", { name: "subscription.plan.free.name" })
      .closest("section");
    const enterprise = page.getByText("subscription.plan.enterprise.title");
    expect(free).toHaveTextContent("subscription.current");
    expect(
      page.getByRole("link", { name: "subscription.plan.free.docs" })
    ).toHaveAttribute("href", "https://www.bytebase.com/docs/");
    fireEvent.click(upload());
    expect(upload()).toBeDisabled();
    expect(enterprise).toBeInTheDocument();
    expect(free).toBeInTheDocument();
    expect(container).toHaveTextContent("4/20");
    const key = () => page.getByLabelText("subscription.license-key");
    fireEvent.change(key(), { target: { value: "discard" } });
    fireEvent.click(page.getByText("common.cancel"));
    expect(uploadLicense).not.toHaveBeenCalled();
    fireEvent.click(upload());
    expect(key()).toHaveValue("");
    fireEvent.change(key(), { target: { value: "example-key" } });
    await act(async () => upload().click());
    expect(key()).toHaveValue("example-key");
    expect(mocks.notify).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL" })
    );
    await act(async () => upload().click());
    expect(uploadLicense).toHaveBeenLastCalledWith("example-key");
    expect(container.querySelector("textarea")).toBeNull();
    expect(mocks.notify).toHaveBeenCalledWith(
      expect.objectContaining({ style: "SUCCESS" })
    );
    expect(enterprise).toBeInTheDocument();
    expect(free).toBeInTheDocument();
    act(() => root.unmount());
    container.remove();
  });

  test("shows read-only Enterprise usage without license or assignment actions", () => {
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
    mocks.subscription = {
      hasUnifiedInstanceLicense: false,
      userCountLimit: Number.MAX_VALUE,
    };
    act(() => root.render(<SubscriptionPage />));
    const page = within(container);
    expect(
      page
        .getByRole("heading", { name: "subscription.plan.enterprise.title" })
        .closest("section")
    ).toHaveTextContent("subscription.current");
    expect(container).not.toHaveTextContent(
      /replace-license|manage-assignments|contact-sales|activated-instances/
    );
    expect(container).toHaveTextContent("4/common.unlimited");
    expect(container.querySelector('dd[aria-hidden="true"]')).toBeNull();
    act(() => root.unmount());
    container.remove();
  });

  test("caps usage bars without hiding overages and skips zero limits", () => {
    mocks.userCountInIam = 22;
    mocks.subscription = { instanceCountLimit: 0 };
    act(() => root.render(<SubscriptionPage />));
    const usage = container.querySelector("dl");
    expect(usage).toHaveTextContent("22/20");
    expect(usage).toHaveTextContent("3/0");
    const bars = usage?.querySelectorAll('dd[aria-hidden="true"] > div');
    expect(bars).toHaveLength(2);
    expect(bars?.[0]).toHaveStyle({ width: "100%" });
    expect(bars?.[1]).toHaveStyle({ width: "10%" });
    act(() => root.unmount());
    container.remove();
  });

  test("keeps a legacy Team license identifiable and replaceable on self-hosted", () => {
    mocks.subscription = {
      currentPlan: PlanType.TEAM,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.TEAM,
        expiresTime: timestampFromDate(new Date(2030, 0, 1, 8, 15, 42)),
      }),
    };
    act(() => root.render(<SubscriptionPage />));
    const plan = container.querySelector("dl > div");
    expect(plan).toHaveTextContent("subscription.expires-at");
    expect(plan).toHaveTextContent("Jan 1, 2030, 8:15 AM");
    expect(plan).not.toHaveTextContent("8:15:42");
    expect(container.querySelector("header")).not.toHaveTextContent("2030");
    expect(container).toHaveTextContent("subscription.replace-license");
    expect(container.querySelector("dl dd")).toHaveTextContent(
      "subscription.plan.legacy-team.title"
    );
    for (const card of container.querySelectorAll("section")) {
      expect(card).not.toHaveTextContent("subscription.current");
    }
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
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        expiresTime: timestampFromDate(new Date(2030, 0, 1)),
        entitlements: {},
      }),
    };
    await act(async () => root.render(<SubscriptionPage />));
    const summary = container.querySelector("dl")!;
    expect(container.querySelector("header code")).toHaveTextContent("workspace-id");
    expect(within(container).getByRole("heading", { level: 1 })).toHaveTextContent(
      "settings.sidebar.subscription"
    );
    expect(summary.querySelector("dt")).toHaveTextContent(
      "subscription.current"
    );
    expect(summary.querySelector("dd")).toHaveTextContent(
      "subscription.plan.cloud.title"
    );
    expect(summary.querySelectorAll("dt")).toHaveLength(4);
    expect(summary.querySelectorAll('dd[aria-hidden="true"]')).toHaveLength(3);
    expect(container).toHaveTextContent(
      "subscription.plan.cloud.price-unavailable"
    );
    expect(mocks.pollSubscriptionUntil).not.toHaveBeenCalled();
    expect(container).toHaveTextContent("3/10");
    expect(container).not.toHaveTextContent("subscription.expires-at");
    expect(container).not.toHaveTextContent("subscription.upload-license");
    expect(container).not.toHaveTextContent("subscription.replace-license");
    expect(container).not.toHaveTextContent("subscription.try-for-free");
    expect(container).not.toHaveTextContent("purchase offers");
    expect(container).not.toHaveTextContent("subscription.manage-assignments");
    expect(container).not.toHaveTextContent("subscription.plan.free.name");

    mocks.subscription = {
      currentPlan: PlanType.TEAM,
      subscription: create(SubscriptionSchema, { plan: PlanType.TEAM }),
    };
    act(() => root.render(<SubscriptionPage />));
    expect(container).toHaveTextContent("subscription.plan.team.title");
    expect(container.querySelector("header code")).toHaveTextContent("workspace-id");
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
          auditLogRetentionDays: 7,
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
      "$0subscription.plan.cloud.included 10"
    );
    expect(container).toHaveTextContent("subscription.plan.cloud.instances 10");
    expect(container).toHaveTextContent("subscription.plan.cloud.features");
    expect(
      Array.from(container.querySelectorAll("li"), (node) => node.textContent)
    ).toEqual([
      "dynamic.subscription.features.FEATURE_APPROVAL_WORKFLOW.title",
      "dynamic.subscription.features.FEATURE_DATA_MASKING.title",
      "dynamic.subscription.features.FEATURE_AUDIT_LOG.title",
    ]);
    expect(container).toHaveTextContent("4/18");
    expect(container).toHaveTextContent("subscription.plan.cloud.purchased 8");
    expect(container).toHaveTextContent("subscription.plan.cloud.pricing");
    expect(container).not.toHaveTextContent("purchase offers");
    const buttons = within(container).getAllByRole("button");
    expect(buttons).toHaveLength(1);
    expect(buttons[0]).toHaveAccessibleName("common.copy-workspace-id");
    await act(async () => buttons[0].click());
    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith("workspace-id");
    expect(mocks.getPaymentInfo).not.toHaveBeenCalled();
    act(() => root.unmount());
    container.remove();
  });

  describe("Cloud seat billing", () => {
    const offer = cloudOffer(5000, 10);
    const paid = create(PaymentInfoSchema, {
      status: Status.ACTIVE,
      etag: "current",
      seats: 12,
      periodStart: "2026-05-01",
      periodEnd: "2026-06-01",
      invoiceUrl: "https://example.com/invoices",
    });
    const button = (label: string) =>
      Array.from(container.querySelectorAll("button")).find(
        (b) => b.textContent === label || b.getAttribute("aria-label") === label
      )!;
    const click = async (label: string) =>
      act(async () => button(label).click());
    const render = async () =>
      act(async () => root.render(<SubscriptionPage />));
    const purchaseError = (code: Code, reason?: string) =>
      new ConnectError("provider detail", code, undefined, reason ? [
        {
          desc: ErrorInfoSchema,
          value: create(ErrorInfoSchema, { domain: "bytebase.com", reason }),
        },
      ] : []);

    beforeEach(() => {
      mocks.isSaaSMode = true;
      mocks.subscription = {
        currentPlan: PlanType.CLOUD,
        userCountLimit: 10,
        subscription: create(SubscriptionSchema, {
          plan: PlanType.CLOUD,
          entitlements: {},
        }),
      };
      mocks.listPurchasePlans.mockResolvedValue(offer);
    });
    afterEach(() => {
      act(() => root.unmount());
      container.remove();
    });

    test("hides the Cloud audit log when retention is zero", async () => {
      mocks.subscription.subscription = create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {
          auditLogRetentionDays: 0,
          features: [
            PlanFeature.FEATURE_AUDIT_LOG,
            PlanFeature.FEATURE_DATA_MASKING,
          ],
        },
      });
      await render();
      expect(
        Array.from(container.querySelectorAll("li"), (node) => node.textContent)
      ).toEqual(["dynamic.subscription.features.FEATURE_DATA_MASKING.title"]);
    });

    test("previews only extra seats, requires terms, and submits a single monthly checkout for the total", async () => {
      const checkout = Promise.withResolvers<{ paymentUrl: string }>();
      mocks.createPurchase.mockReturnValueOnce(checkout.promise);
      await render();
      expect(container).toHaveTextContent("subscription.plan.cloud.add");
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.monthly$0"
      );
      expect(button("subscription.plan.cloud.decrease")).toBeDisabled();
      await click("subscription.plan.cloud.increase");
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.monthly$50"
      );
      await click("subscription.plan.cloud.increase");
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.monthly$100"
      );
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.included-seats 10$0"
      );
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.extra-seats 2 $50$100"
      );
      const submit = button("subscription.plan.cloud.checkout");
      expect(submit).toBeDisabled();
      act(() =>
        container.querySelector<HTMLElement>('[role="checkbox"]')!.click()
      );
      expect(submit).toBeEnabled();
      act(() => {
        submit.click();
        submit.click();
      });
      expect(mocks.createPurchase).toHaveBeenCalledExactlyOnceWith(
        { plan: PlanType.CLOUD, interval: BillingInterval.MONTH, seats: 12 },
        expect.anything()
      );
      const { signal } = mocks.createPurchase.mock.calls[0][1];
      mocks.hasWorkspacePermissionV2.mockReturnValue(false);
      await render();
      expect(signal.aborted).toBe(true);
      await act(async () =>
        checkout.resolve({ paymentUrl: "https://example.com/checkout" })
      );
      expect(container).not.toHaveTextContent(
        "subscription.plan.cloud.total-seats"
      );
    });

    test("copies only the current Cloud workspace ID and resets feedback on switch", async () => {
      mocks.workspaceResourceName = "";
      await render();
      expect(container.querySelector("header")).toBeNull();
      mocks.workspaceResourceName = "workspaces/first";
      await render();
      await click("common.copy-workspace-id");
      expect(mocks.writeTextToClipboard).toHaveBeenCalledWith("first");
      expect(container.querySelector("header")).toHaveTextContent("common.copied");

      mocks.workspaceResourceName = "workspaces/second";
      await render();
      expect(container.querySelector("header code")).toHaveTextContent("second");
      expect(container.querySelector("header")).not.toHaveTextContent("common.copied");
      await click("common.copy-workspace-id");
      expect(mocks.writeTextToClipboard).toHaveBeenLastCalledWith("second");
    });

    test("ignores stale private responses after a workspace switch", async () => {
      const first = Promise.withResolvers<typeof paid>();
      mocks.getPaymentInfo.mockReturnValueOnce(first.promise);
      await render();
      mocks.workspaceResourceName = "workspaces/another";
      await render();
      expect(mocks.getPaymentInfo.mock.calls[0][1].signal.aborted).toBe(true);
      await act(async () => first.resolve(paid));
      expect(container).toHaveTextContent("subscription.plan.cloud.checkout");
      expect(container).not.toHaveTextContent(
        "subscription.purchase.manage-invoices"
      );
    });

    test("fails closed on a billing error, then lets managers refresh without retrying a purchase", async () => {
      mocks.getPaymentInfo.mockRejectedValueOnce(
        new ConnectError("access", Code.PermissionDenied)
      );
      await render();
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.billing-failed"
      );
      expect(container).not.toHaveTextContent(
        "subscription.plan.cloud.checkout"
      );
      await click("common.refresh");
      expect(container).toHaveTextContent("subscription.plan.cloud.checkout");
      expect(mocks.createPurchase).not.toHaveBeenCalled();
    });

    test("refresh does not repeat checkout after a rejected seat count", async () => {
      mocks.createPurchase.mockRejectedValueOnce(
        purchaseError(Code.InvalidArgument, "CLOUD_SEAT_COUNT_REJECTED")
      );
      await render();
      await click("subscription.plan.cloud.increase");
      act(() => container.querySelector<HTMLElement>('[role="checkbox"]')!.click());
      await click("subscription.plan.cloud.checkout");
      expect(container).toHaveTextContent("subscription.plan.cloud.invalid-seat-count");
      expect(container).not.toHaveTextContent("provider detail");
      await click("common.refresh");
      expect(button("subscription.plan.cloud.checkout")).toBeDisabled();
      expect(mocks.createPurchase).toHaveBeenCalledOnce();
    });

    test.each([
      { code: Code.FailedPrecondition, reason: "CLOUD_PAYMENT_DECLINED", message: "payment-declined" },
      { code: Code.InvalidArgument, reason: "CLOUD_SEAT_COUNT_REJECTED", message: "invalid-seat-count" },
      { code: Code.FailedPrecondition, reason: undefined, message: "billing-failed" },
      { code: Code.DeadlineExceeded, reason: undefined, message: "billing-failed" },
    ])(
      "shows $message for a failed seat increase ($code) without resubmitting",
      async ({ code, reason, message }) => {
        mocks.subscription.userCountLimit = paid.seats;
        mocks.getPaymentInfo.mockResolvedValue(paid);
        mocks.refreshSubscription.mockResolvedValue({ plan: PlanType.CLOUD, seats: paid.seats });
        mocks.updatePurchase.mockRejectedValueOnce(purchaseError(code, reason));
        await render();
        await click("subscription.plan.cloud.increase");
        await click("subscription.purchase.update");
        expect(container).toHaveTextContent(`subscription.plan.cloud.${message}`);
        expect(container).not.toHaveTextContent("provider detail");
        expect(container).not.toHaveTextContent("subscription.purchase.update");
        expect(button("common.retry")).toBeUndefined();
        await click("common.refresh");
        expect(container).toHaveTextContent("4/12");
        expect(mocks.getPaymentInfo).toHaveBeenCalledTimes(2);
        expect(mocks.updatePurchase).toHaveBeenCalledOnce();
        expect(mocks.createPurchase).not.toHaveBeenCalled();
      }
    );

    test("rechecks occupied seats after a membership change on entry and refresh", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.userCountInIam = 12;
      mocks.refreshServerInfo.mockImplementationOnce(async () => {
        mocks.userCountInIam = 11;
        return { userCountInIam: 11 };
      });
      mocks.getPaymentInfo.mockResolvedValue(paid);
      await render();
      await render();
      await click("subscription.plan.cloud.decrease");
      expect(button("subscription.purchase.update")).toBeEnabled();
      mocks.updatePurchase.mockRejectedValueOnce(new Error("stale revision"));
      await click("subscription.purchase.update");
      mocks.refreshSubscription.mockResolvedValue({ plan: PlanType.CLOUD, seats: 12 });
      mocks.refreshServerInfo.mockImplementationOnce(async () => {
        mocks.userCountInIam = 12;
        return { userCountInIam: 12 };
      });
      await click("common.refresh");
      await render();
      await click("subscription.plan.cloud.decrease");
      expect(button("subscription.purchase.update")).toBeDisabled();
      expect(container).toHaveTextContent("subscription.plan.cloud.in-use 12");
    });

    test("shows pricing without contacting billing when Stripe is not configured", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.listPurchasePlans.mockResolvedValue({
        plans: [{ ...offer.plans[0], selfServicePurchase: false }],
      });
      await render();
      expect(container).toHaveTextContent("$50 subscription.plan.cloud.price");
      expect(container).toHaveTextContent("subscription.plan.cloud.purchased 2");
      expect(container).toHaveTextContent("subscription.plan.cloud.unavailable");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.checkout");
      expect(mocks.getPaymentInfo).not.toHaveBeenCalled();
    });

    test("retries only the reserved reduction after usage grows above its target", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.userCountInIam = 11;
      const pending = { ...paid, pendingSeats: 11, etag: "pending" };
      mocks.getPaymentInfo
        .mockResolvedValueOnce(paid)
        .mockResolvedValueOnce(pending)
        .mockResolvedValueOnce({
          ...pending,
          etag: "scheduled",
          effectiveTime: { seconds: 1n },
        });
      mocks.refreshSubscription.mockResolvedValue({ plan: PlanType.CLOUD, seats: 12 });
      mocks.updatePurchase.mockRejectedValueOnce(new Error("timeout"));
      await render();
      await click("subscription.plan.cloud.decrease");
      await click("subscription.purchase.update");
      mocks.userCountInIam = 12;
      await click("common.refresh");
      await render();
      expect(mocks.updatePurchase).toHaveBeenCalledOnce();
      expect(button("subscription.plan.cloud.increase")).toBeDisabled();
      expect(button("subscription.plan.cloud.decrease")).toBeDisabled();
      expect(button("common.retry")).toBeEnabled();
      expect(container).toHaveTextContent("subscription.plan.cloud.retry-reduction 12");
      await click("common.retry");
      expect(mocks.updatePurchase).toHaveBeenCalledTimes(2);
      expect(mocks.updatePurchase).toHaveBeenLastCalledWith(
        { plan: PlanType.CLOUD, interval: BillingInterval.MONTH, seats: 11, etag: "pending" },
        expect.anything()
      );
      expect(container).toHaveTextContent("subscription.plan.cloud.scheduled 11 2026-06-01");
      expect(mocks.createPurchase).not.toHaveBeenCalled();
    });

    test.each([
      { pendingSeats: 11, effectiveTime: { seconds: 1n } },
      { pendingSeats: 13, effectiveTime: undefined },
    ])("does not promise a change to $pendingSeats seats while billing is paused", async (edit) => {
      vi.setSystemTime(new Date("2026-06-03"));
      mocks.getPaymentInfo.mockResolvedValueOnce({
        ...paid,
        ...edit,
        status: Status.PAUSED,
        seats: 10,
      });
      await render();
      expect(container).toHaveTextContent("4/10");
      expect(container).toHaveTextContent("subscription.plan.cloud.paused");
      expect(container).toHaveTextContent("subscription.plan.cloud.pricing");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.add");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.scheduled");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.pending");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.total-seats");
      expect(container.querySelector("a")?.href).toBe(paid.invoiceUrl);
      expect(button("subscription.plan.cloud.cancel")).toBeEnabled();
    });

    test("renewal grace keeps paid seats and cancellation, not edits, and rereads capacity after cancel", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.getPaymentInfo
        .mockResolvedValueOnce({ ...paid, renewalPending: true })
        .mockResolvedValueOnce({ status: Status.CANCELED, seats: 10, etag: "canceled" });
      mocks.refreshSubscription.mockImplementationOnce(async () => {
        mocks.subscription.userCountLimit = 10;
        return { plan: PlanType.CLOUD, seats: 10 };
      });
      await render();
      expect(container).toHaveTextContent("4/12");
      expect(container).toHaveTextContent("subscription.plan.cloud.renewal-pending");
      expect(container).toHaveTextContent("subscription.plan.cloud.pricing");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.total-seats");
      expect(container).toHaveTextContent("subscription.purchase.manage-invoices");
      await click("subscription.plan.cloud.cancel");
      await click("Confirm");
      await render();
      expect(mocks.refreshSubscription).toHaveBeenCalledOnce();
      expect(container).toHaveTextContent("4/10");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.unconfirmed");
      expect(container).toHaveTextContent("subscription.plan.cloud.checkout");
    });

    test("a reduction already applied during grace does not hide renewal recovery", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.getPaymentInfo.mockResolvedValueOnce({
        ...paid, renewalPending: true, pendingSeats: paid.seats, effectiveTime: { seconds: 1n },
      }).mockResolvedValueOnce(paid);
      mocks.refreshSubscription.mockResolvedValue({ plan: PlanType.CLOUD, seats: paid.seats });
      await render();
      expect(container).toHaveTextContent("subscription.plan.cloud.renewal-pending");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.scheduled");
      await click("common.refresh");
      expect(button("subscription.plan.cloud.increase")).toBeEnabled();
      expect(mocks.updatePurchase).not.toHaveBeenCalled();
    });

    test("does not confirm an increase from checkout alone or grant seats on timeout", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.getPaymentInfo.mockResolvedValue(paid);
      mocks.refreshSubscription.mockResolvedValue({
        plan: PlanType.CLOUD,
        seats: 12,
      });
      await render();
      expect(container.querySelector("a")?.href).toBe(paid.invoiceUrl);
      await click("subscription.plan.cloud.increase");
      expect(container).toHaveTextContent("subscription.plan.cloud.prorate");
      await click("subscription.purchase.update");
      expect(mocks.updatePurchase).toHaveBeenCalledExactlyOnceWith(
        {
          plan: PlanType.CLOUD,
          interval: BillingInterval.MONTH,
          seats: 13,
          etag: paid.etag,
        },
        expect.anything()
      );
      const [confirmed] = mocks.pollSubscriptionUntil.mock.calls[0];
      expect(confirmed({ plan: PlanType.CLOUD, seats: 12 })).toBe(false);
      expect(confirmed({ plan: PlanType.CLOUD, seats: 13 })).toBe(true);
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.unconfirmed"
      );
      expect(container).toHaveTextContent("4/12");
      mocks.getPaymentInfo.mockResolvedValue({
        ...paid,
        pendingSeats: 13,
        etag: "requested",
      });
      await click("common.refresh");
      expect(container).toHaveTextContent("subscription.plan.cloud.pending 13");
      expect(button("subscription.plan.cloud.increase")).toBeDisabled();
      expect(mocks.updatePurchase).toHaveBeenCalledOnce();
      mocks.updatePurchase.mockRejectedValueOnce(new Error("lost response"));
      await click("common.retry");
      expect(mocks.updatePurchase).toHaveBeenLastCalledWith(
        expect.objectContaining({ seats: 13, etag: "requested" }),
        expect.anything()
      );
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.billing-failed"
      );
    });

    test("retains capacity through a scheduled reduction and cancellation", async () => {
      mocks.subscription.userCountLimit = paid.seats;
      mocks.refreshSubscription.mockResolvedValue({ plan: PlanType.CLOUD, seats: 12 });
      mocks.getPaymentInfo
        .mockResolvedValueOnce(paid)
        .mockResolvedValueOnce({
          ...paid,
          pendingSeats: 11,
          etag: "reduced",
          effectiveTime: { seconds: 1n },
        })
        .mockResolvedValueOnce({
          ...paid,
          pendingSeats: 10,
          etag: "canceled",
          cancelAtPeriodEnd: true,
        });
      await render();
      expect(container).toHaveTextContent("subscription.plan.cloud.manage");
      expect(button("subscription.plan.cloud.increase")).toBeEnabled();
      await click("subscription.plan.cloud.decrease");
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.reduce 2026-06-01"
      );
      await click("subscription.purchase.update");
      expect(mocks.updatePurchase).toHaveBeenCalledExactlyOnceWith(
        {
          plan: PlanType.CLOUD,
          interval: BillingInterval.MONTH,
          seats: 11,
          etag: paid.etag,
        },
        expect.anything()
      );
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.scheduled 11 2026-06-01"
      );
      expect(container).toHaveTextContent("subscription.plan.cloud.pricing");
      await click("subscription.plan.cloud.cancel");
      expect(mocks.cancelPurchase).not.toHaveBeenCalled();
      await click("Confirm");
      expect(mocks.cancelPurchase).toHaveBeenCalledExactlyOnceWith(
        { feedback: "unused", comment: "", etag: "reduced" },
        expect.anything()
      );
      expect(container).toHaveTextContent(
        "subscription.plan.cloud.scheduled 10 2026-06-01"
      );
      expect(container).toHaveTextContent("4/12");
      expect(container).not.toHaveTextContent("subscription.plan.cloud.cancel");
      expect(mocks.pollSubscriptionUntil).not.toHaveBeenCalled();
    });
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

  test("still watches for a Team checkout when the Cloud offer is gone", async () => {
    mocks.isSaaSMode = true;
    mocks.subscription = {
      currentPlan: PlanType.CLOUD,
      subscription: create(SubscriptionSchema, {
        plan: PlanType.CLOUD,
        entitlements: {},
      }),
    };
    const url = window.location.href;
    window.history.replaceState({}, "", "?session_id=cs_team");
    try {
      await act(async () => root.render(<SubscriptionPage />));
      const [settled] = mocks.pollSubscriptionUntil.mock.calls[0];
      expect(settled({ plan: PlanType.TEAM })).toBe(true);
      expect(settled({ plan: PlanType.CLOUD, seats: 11 })).toBe(false);
      expect(mocks.getPaymentInfo).not.toHaveBeenCalled();
      expect(window.location.search).toBe("?session_id=cs_team");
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
    mocks.verifyCheckoutSession.mockResolvedValueOnce({ status: "complete" });
    mocks.pollSubscriptionUntil.mockResolvedValue({
      plan: PlanType.CLOUD,
      seats: 11,
    });
    mocks.getPaymentInfo.mockResolvedValue(
      create(PaymentInfoSchema, {
        status: Status.ACTIVE,
        seats: 11,
        etag: "paid",
      })
    );
    const url = window.location.href;
    window.history.replaceState({}, "", "?session_id=cs_cloud&tab=billing");
    try {
      await act(async () => root.render(<SubscriptionPage />));
      const [settled] = mocks.pollSubscriptionUntil.mock.calls[0];
      expect(settled({ plan: PlanType.CLOUD, seats: 10 })).toBe(false);
      expect(settled({ plan: PlanType.CLOUD, seats: 11 })).toBe(true);
      expect(mocks.verifyCheckoutSession).toHaveBeenCalledWith(
        { sessionId: "cs_cloud" },
        expect.anything()
      );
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
      "subscription.plan.cloud.included 12"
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
    expect(container.querySelector("dl > div")).toHaveTextContent(
      "subscription.expired"
    );
    expect(container).not.toHaveTextContent("subscription.contact-sales");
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

  test("copies the full workspace ID and confirms in place for two seconds", async () => {
    const id = "workspace-with-a-long-identifier-1234567890";
    mocks.workspaceResourceName = `workspaces/${id}`;
    act(() => {
      root.render(<SubscriptionPage />);
    });
    const page = within(container);
    const button = page.getByRole("button", { name: "common.copy-workspace-id" });
    const feedback = page.getByRole("status");
    expect(page.getByText(id)).toBeInTheDocument();
    expect(feedback).toBeEmptyDOMElement();

    await act(async () => button.click());
    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(id);
    expect(feedback).toHaveTextContent("common.copied");
    expect(button).toHaveAccessibleName("common.copy-workspace-id");
    expect(mocks.notify).not.toHaveBeenCalled();

    act(() => vi.advanceTimersByTime(2000));
    expect(feedback).toBeEmptyDOMElement();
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
    expect(within(container).getByRole("status")).toBeEmptyDOMElement();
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
