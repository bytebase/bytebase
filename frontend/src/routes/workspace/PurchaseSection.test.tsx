import { create } from "@bufbuild/protobuf";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  BillingInterval,
  PlanType,
  type PurchasePlan,
  PurchasePlanAdditional_Type,
  PurchasePlanSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import { PurchaseSection } from "./PurchaseSection";

const mocks = vi.hoisted(() => ({
  isTrialing: false,
  isExpired: false,
  allowManage: true,
  fetchPaymentInfo: vi.fn(),
  fetchPurchasePlans: vi.fn(),
  refreshSubscription: vi.fn(),
  cancelPurchase: vi.fn(),
  updatePurchase: vi.fn(),
  verifyCheckoutSession: vi.fn(),
  pollSubscriptionUntil: vi.fn(),
  subscription: { seats: 9, etag: "current" },
  purchasePlans: [] as PurchasePlan[],
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/hooks/useAppState", () => ({
  useSubscriptionState: () => ({
    currentPlan: PlanType.TEAM,
    isFreePlan: false,
    isExpired: mocks.isExpired,
    isTrialing: mocks.isTrialing,
    subscription: mocks.subscription,
  }),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: unknown) => unknown) =>
      selector({ ...mocks, paymentInfo: null }),
    { getState: () => mocks }
  ),
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: () => mocks.allowManage,
}));
vi.mock("./CancelSubscriptionDialog", () => ({
  CancelSubscriptionDialog: ({
    open,
    onConfirm,
  }: {
    open: boolean;
    onConfirm: (feedback: string, comment: string) => void;
  }) =>
    open && (
      <button type="button" onClick={() => onConfirm("other", "")}>
        confirm
      </button>
    ),
}));

beforeEach(() => {
  vi.clearAllMocks();
  mocks.isTrialing = false;
  mocks.isExpired = false;
  mocks.allowManage = true;
  mocks.purchasePlans = [];
});
afterEach(cleanup);

test("does not offer cancellation or fetch payment info for a license trial", () => {
  mocks.isTrialing = true;
  render(<PurchaseSection onRequireEnterprise={vi.fn()} />);
  expect(
    screen.queryByRole("button", { name: "subscription.purchase.cancel" })
  ).toBeNull();
  expect(mocks.fetchPaymentInfo).not.toHaveBeenCalled();
});

test("keeps cancellation available for an active paid subscription", () => {
  render(<PurchaseSection onRequireEnterprise={vi.fn()} />);
  expect(
    screen.getByRole("button", { name: "subscription.purchase.cancel" })
  ).toBeTruthy();
  expect(mocks.fetchPaymentInfo).toHaveBeenCalledTimes(1);
});

test("hides cancellation when the paid subscription has expired", () => {
  mocks.isExpired = true;
  render(<PurchaseSection onRequireEnterprise={vi.fn()} />);
  expect(
    screen.queryByRole("button", { name: "subscription.purchase.cancel" })
  ).toBeNull();
});

test.each([PlanType.FREE, PlanType.CLOUD])(
  "stops polling a canceled tier when the workspace returns to plan %s",
  async (plan) => {
    render(<PurchaseSection onRequireEnterprise={vi.fn()} />);
    fireEvent.click(
      screen.getByRole("button", { name: "subscription.purchase.cancel" })
    );
    fireEvent.click(screen.getByRole("button", { name: "confirm" }));
    await waitFor(() =>
      expect(mocks.pollSubscriptionUntil).toHaveBeenCalledOnce()
    );
    const [settled] = mocks.pollSubscriptionUntil.mock.calls[0];
    expect(settled({ plan: PlanType.TEAM })).toBe(false);
    expect(settled({ plan: PlanType.ENTERPRISE })).toBe(false);
    expect(settled({ plan })).toBe(true);
  }
);

test("refreshes a stale tier instead of exposing Cloud checkout or cancellation", () => {
  mocks.purchasePlans = [
    create(PurchasePlanSchema, {
      type: PlanType.CLOUD,
      selfServicePurchase: true,
    }),
  ];
  const { rerender } = render(
    <PurchaseSection onRequireEnterprise={vi.fn()} />
  );
  rerender(<PurchaseSection onRequireEnterprise={vi.fn()} />);
  expect(mocks.refreshSubscription).toHaveBeenCalledOnce();
  expect(mocks.fetchPaymentInfo).not.toHaveBeenCalled();
  expect(screen.queryByText("subscription.plan.free.title")).toBeNull();
  expect(screen.queryByRole("button")).toBeNull();
});

function teamOffer() {
  return create(PurchasePlanSchema, {
    type: PlanType.TEAM,
    selfServicePurchase: true,
    billingMethods: [{ interval: BillingInterval.MONTH }],
    additionals: [{ type: PurchasePlanAdditional_Type.USER, unitPrice: 2000 }],
  });
}

test("keeps the legacy monthly Team offer and management controls", () => {
  mocks.purchasePlans = [teamOffer()];
  render(<PurchaseSection onRequireEnterprise={vi.fn()} />);
  expect(screen.getByText("subscription.plan.team.title")).toBeVisible();
  expect(screen.getByText("$20")).toBeVisible();
  expect(
    screen.getByRole("button", { name: "subscription.purchase.cancel" })
  ).toBeEnabled();
  expect(mocks.refreshSubscription).not.toHaveBeenCalled();
});

test("a Team update waits for the requested tier even when Cloud has the same seat count", async () => {
  mocks.purchasePlans = [teamOffer()];
  mocks.updatePurchase.mockResolvedValueOnce("");
  const pending = Promise.withResolvers<void>();
  mocks.pollSubscriptionUntil.mockReturnValueOnce(pending.promise);
  const { unmount } = render(
    <PurchaseSection onRequireEnterprise={vi.fn()} />
  );
  fireEvent.click(screen.getByText("9").nextElementSibling!);
  fireEvent.click(
    screen.getByRole("button", { name: "subscription.purchase.update" })
  );
  await waitFor(() =>
    expect(mocks.pollSubscriptionUntil).toHaveBeenCalledOnce()
  );
  expect(mocks.updatePurchase).toHaveBeenCalledWith(
    PlanType.TEAM,
    BillingInterval.MONTH,
    10,
    "current"
  );
  const [settled, options] = mocks.pollSubscriptionUntil.mock.calls[0];
  expect(settled({ plan: PlanType.CLOUD, seats: 10 })).toBe(false);
  expect(settled({ plan: PlanType.TEAM, seats: 9 })).toBe(false);
  expect(settled({ plan: PlanType.TEAM, seats: 10 })).toBe(true);
  unmount();
  expect(options.signal.aborted).toBe(true);
  await act(async () => pending.resolve());
  expect(mocks.refreshSubscription).not.toHaveBeenCalled();
});

test("a completed legacy checkout does not settle on the temporary Cloud profile", async () => {
  mocks.verifyCheckoutSession.mockResolvedValueOnce("complete");
  const url = window.location.href;
  window.history.replaceState({}, "", "?session_id=cs_team");
  try {
    render(<PurchaseSection onRequireEnterprise={vi.fn()} />);
    await waitFor(() =>
      expect(mocks.pollSubscriptionUntil).toHaveBeenCalledOnce()
    );
    expect(mocks.verifyCheckoutSession).toHaveBeenCalledWith("cs_team");
    const [settled] = mocks.pollSubscriptionUntil.mock.calls[0];
    expect(settled({ plan: PlanType.FREE })).toBe(false);
    expect(settled({ plan: PlanType.CLOUD })).toBe(false);
    expect(settled({ plan: PlanType.ENTERPRISE, trialing: true })).toBe(false);
    expect(settled({ plan: PlanType.TEAM })).toBe(true);
  } finally {
    window.history.replaceState({}, "", url);
  }
});
