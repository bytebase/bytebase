import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ignoredCodesContextKey } from "@/api/context-key";
import dynamic from "@/locales/dynamic/en-US.json";
import enUS from "@/locales/en-US.json";
import {
  BillingInterval,
  PlanFeature,
  PlanType,
  PurchasePlanAdditional_Type,
  type Subscription,
  SubscriptionSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import { CloudPurchaseSection } from "./CloudPurchaseSection";

const api = vi.hoisted(() => ({
  listPurchasePlans: vi.fn(),
  getPaymentInfo: vi.fn(),
  cancelPurchase: vi.fn(),
  verifyCheckoutSession: vi.fn(),
}));
const app = vi.hoisted(() => ({
  workspaceRevision: 1,
  createPurchase: vi.fn(),
  updatePurchase: vi.fn(),
  refreshSubscription: vi.fn(),
  pollSubscriptionUntil: vi.fn(),
}));
vi.mock("@/api", () => ({ subscriptionServiceClientConnect: api }));
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (select: (state: typeof app) => unknown) => select(app),
    { getState: () => ({ ...app }) }
  ),
}));

const translations = createInstance();
const offer = {
  type: PlanType.CLOUD,
  selfServicePurchase: true,
  billingMethods: [{ interval: BillingInterval.MONTH }],
  additionals: [{
    type: PurchasePlanAdditional_Type.USER,
    unitPrice: 5000,
    minimumCount: 11,
    maximumCount: -1,
    freeCount: 10,
  }],
};

const cloud = (seats = 10, etag = "") => create(SubscriptionSchema, {
  plan: PlanType.CLOUD,
  seats,
  etag,
  entitlements: {
    maximumSeatCount: seats,
    maximumInstanceCount: 10,
    features: [PlanFeature.FEATURE_APPROVAL_WORKFLOW, PlanFeature.FEATURE_DATA_MASKING],
  },
});

function view(subscription = cloud(), allowManage = true) {
  return (
    <I18nextProvider i18n={translations}>
      <CloudPurchaseSection subscription={subscription} allowManage={allowManage} />
    </I18nextProvider>
  );
}

beforeEach(async () => {
  vi.resetAllMocks();
  app.workspaceRevision = 1;
  await translations.init({
    lng: "en-US",
    resources: { "en-US": { translation: { ...enUS, dynamic } } },
  });
  api.listPurchasePlans.mockResolvedValue({ plans: [offer] });
  api.getPaymentInfo.mockResolvedValue({
    currency: "usd",
    totalPrice: "10000",
    nextPeriodPrice: "10000",
    periodStart: "2030-03-01",
    periodEnd: "2030-04-01",
    invoiceUrl: "https://example.com/invoices",
  });
  api.verifyCheckoutSession.mockResolvedValue({ status: "complete" });
});

afterEach(() => {
  cleanup();
  window.history.replaceState({}, "", "/");
});

test("charges for extras only and sends the total after accepting terms", async () => {
  app.createPurchase.mockResolvedValue("#checkout");
  render(view());
  const checkout = await screen.findByRole("button", { name: "Continue to checkout" });
  expect(screen.getByText("Includes 10 users and 10 instances at no charge.")).toBeVisible();
  expect(screen.getByText("Approval workflow")).toBeVisible();
  expect(screen.getByText("Data masking")).toBeVisible();
  expect(screen.queryByText("Custom roles")).toBeNull();
  expect(screen.queryByText("Pro")).toBeNull();
  expect(screen.getByText("$0")).toBeVisible();
  const add = screen.getByRole("button", { name: "Add" });
  fireEvent.click(add);
  fireEvent.click(add);
  expect(screen.getByText("$100")).toBeVisible();
  expect(screen.getByText("12")).toBeVisible();
  expect(checkout).toBeDisabled();
  expect(screen.getByLabelText("Additional users")).toBeVisible();
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(checkout);
  await waitFor(() => expect(window.location.hash).toBe("#checkout"));
  expect(checkout).toBeDisabled();
  expect(app.createPurchase).toHaveBeenCalledExactlyOnceWith(PlanType.CLOUD, BillingInterval.MONTH, 12);
  expect(api.getPaymentInfo).not.toHaveBeenCalled();
  expect(app.updatePurchase).not.toHaveBeenCalled();
});

test("non-managers see the allowance without billing details, mutations or checkout verification", async () => {
  window.history.replaceState({}, "", "/?session_id=checkout");
  render(view(cloud(12, "v1"), false));
  expect(await screen.findByText("12")).toBeVisible();
  expect(screen.queryByRole("button")).toBeNull();
  expect(api.getPaymentInfo).not.toHaveBeenCalled();
  expect(api.verifyCheckoutSession).not.toHaveBeenCalled();
});

test("does not use legacy offers for Cloud and can retry a failed price lookup", async () => {
  api.listPurchasePlans.mockResolvedValueOnce({ plans: [{ ...offer, type: PlanType.TEAM }] });
  app.refreshSubscription.mockResolvedValueOnce(cloud());
  render(view());
  fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
  expect(await screen.findByRole("button", { name: "Continue to checkout" })).toBeDisabled();
  expect(api.listPurchasePlans).toHaveBeenCalledTimes(2);
});

test("a completed checkout awaits confirmed paid capacity, preserving other URL state", async () => {
  window.history.replaceState({}, "", "/setting/subscription?x=other&session_id=checkout#section");
  app.pollSubscriptionUntil.mockImplementation((ready: (s: Subscription) => boolean) => {
    expect(ready(cloud())).toBe(false);
    expect(ready(cloud(10, "paused"))).toBe(false);
    expect(ready(cloud(11, "v1"))).toBe(true);
    return cloud(11, "v1");
  });
  render(view());
  await waitFor(() => expect(window.location.search).toBe("?x=other"));
  expect(window.location.hash).toBe("#section");
  expect(api.verifyCheckoutSession).toHaveBeenCalledExactlyOnceWith({ sessionId: "checkout" }, expect.anything());
  expect(app.createPurchase).not.toHaveBeenCalled();
});

test.each([Code.PermissionDenied, Code.FailedPrecondition, Code.NotFound])(
  "a superseded checkout returns to the current subscription (code %s)",
  async (code) => {
    window.history.replaceState({}, "", "/?session_id=old&view=usage");
    api.verifyCheckoutSession.mockRejectedValueOnce(new ConnectError("stale", code));
    app.refreshSubscription.mockResolvedValueOnce(cloud());
    render(view());
    expect(await screen.findByRole("button", { name: "Continue to checkout" })).toBeDisabled();
    expect(window.location.search).toBe("?view=usage");
    const { contextValues } = api.verifyCheckoutSession.mock.calls[0][1];
    expect(contextValues.get(ignoredCodesContextKey)).toContain(code);
    expect(app.refreshSubscription).toHaveBeenCalledOnce();
    expect(app.pollSubscriptionUntil).not.toHaveBeenCalled();
    expect(app.createPurchase).not.toHaveBeenCalled();
  }
);

test("a timed out checkout can return to current billing without replaying the request", async () => {
  window.history.replaceState({}, "", "/?session_id=old");
  app.pollSubscriptionUntil.mockResolvedValueOnce(undefined);
  app.refreshSubscription.mockResolvedValueOnce(cloud(10, "paused"));
  render(view(cloud(10, "paused")));
  fireEvent.click(await screen.findByRole("button", { name: "View current subscription" }));
  expect(await screen.findByRole("link", { name: "Manage Invoices" })).toBeVisible();
  expect(window.location.search).toBe("");
  expect(app.refreshSubscription).toHaveBeenCalledOnce();
  expect(api.verifyCheckoutSession).toHaveBeenCalledOnce();
  expect(app.createPurchase).not.toHaveBeenCalled();
});

test("a transient verification failure can retry the same checkout", async () => {
  window.history.replaceState({}, "", "/?session_id=checkout");
  api.verifyCheckoutSession.mockRejectedValueOnce(new ConnectError("retry", Code.Unavailable));
  app.pollSubscriptionUntil.mockResolvedValueOnce(cloud(12, "v1"));
  render(view());
  fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
  await waitFor(() => expect(window.location.search).toBe(""));
  expect(api.verifyCheckoutSession).toHaveBeenCalledTimes(2);
  expect(app.refreshSubscription).not.toHaveBeenCalled();
  expect(app.createPurchase).not.toHaveBeenCalled();
});

test("seat updates reconcile the exact total, retrying only the read on a timeout", async () => {
  app.pollSubscriptionUntil.mockResolvedValueOnce(undefined).mockResolvedValueOnce(cloud(13, "v2"));
  const { rerender } = render(view(cloud(12, "v1")));
  const update = await screen.findByRole("button", { name: "Update Subscription" });
  expect(screen.getByRole("link", { name: "Manage Invoices" })).toHaveAttribute("href", "https://example.com/invoices");
  expect(update).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "Add" }));
  fireEvent.click(update);
  const retry = await screen.findByRole("button", { name: "Retry" });
  const ready = app.pollSubscriptionUntil.mock.calls[0][0];
  expect(ready(cloud(12, "v1"))).toBe(false);
  expect(ready(cloud(13))).toBe(false);
  expect(ready(cloud(13, "v2"))).toBe(true);
  fireEvent.click(retry);
  await waitFor(() => expect(app.pollSubscriptionUntil).toHaveBeenCalledTimes(2));
  expect(app.updatePurchase).toHaveBeenCalledExactlyOnceWith(PlanType.CLOUD, BillingInterval.MONTH, 13, "v1");
  rerender(view(cloud(13, "v2")));
  expect(await screen.findByText("13")).toBeVisible();
  expect(api.getPaymentInfo).toHaveBeenCalledTimes(3);
});

test("a failed update requires a fresh read, never an automatic repeat", async () => {
  app.updatePurchase.mockRejectedValueOnce(new Error("rejected"));
  app.refreshSubscription.mockResolvedValueOnce(cloud(12, "v1"));
  render(view(cloud(12, "v1")));
  fireEvent.click(await screen.findByRole("button", { name: "Remove" }));
  fireEvent.click(screen.getByRole("button", { name: "Update Subscription" }));
  fireEvent.click(await screen.findByRole("button", { name: "Refresh" }));
  await screen.findByRole("button", { name: "Update Subscription" });
  expect(app.updatePurchase).toHaveBeenCalledExactlyOnceWith(PlanType.CLOUD, BillingInterval.MONTH, 11, "v1");
  expect(app.refreshSubscription).toHaveBeenCalledOnce();
  expect(app.pollSubscriptionUntil).not.toHaveBeenCalled();
});

test("a paused account can open billing or cancel, but cannot start another checkout", async () => {
  app.pollSubscriptionUntil.mockResolvedValue(cloud());
  api.getPaymentInfo.mockResolvedValueOnce({ invoiceUrl: "https://example.com/portal" });
  render(view(cloud(10, "paused")));
  expect(await screen.findByRole("link", { name: "Manage Invoices" })).toBeVisible();
  expect(screen.queryByText("-")).toBeNull();
  expect(screen.queryByText("$0")).toBeNull();
  expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Continue to checkout" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Cancel Subscription" }));
  fireEvent.click(await screen.findByRole("radio", { name: "Not using it enough" }));
  fireEvent.click(screen.getByRole("button", { name: "Confirm cancellation" }));
  await waitFor(() => expect(app.pollSubscriptionUntil).toHaveBeenCalledOnce());
  expect(api.cancelPurchase).toHaveBeenCalledExactlyOnceWith({ feedback: "unused", comment: "", etag: "paused" });
  const ready = app.pollSubscriptionUntil.mock.calls[0][0];
  expect(ready(cloud(10, "paused"))).toBe(false);
  expect(ready(cloud())).toBe(true);
  expect(ready(create(SubscriptionSchema, { plan: PlanType.FREE }))).toBe(false);
});

test("a stale cancellation refreshes the subscription without canceling its replacement", async () => {
  api.cancelPurchase.mockRejectedValueOnce(new ConnectError("stale", Code.Aborted));
  app.refreshSubscription.mockResolvedValueOnce(cloud(14, "v2"));
  const { rerender } = render(view(cloud(12, "v1")));
  fireEvent.click(await screen.findByRole("button", { name: "Cancel Subscription" }));
  fireEvent.click(await screen.findByRole("radio", { name: "Not using it enough" }));
  fireEvent.click(screen.getByRole("button", { name: "Confirm cancellation" }));
  fireEvent.click(await screen.findByRole("button", { name: "Refresh" }));
  rerender(view(cloud(14, "v2")));
  expect(await screen.findByText("14")).toBeVisible();
  expect(api.cancelPurchase).toHaveBeenCalledExactlyOnceWith({ feedback: "unused", comment: "", etag: "v1" });
  expect(app.refreshSubscription).toHaveBeenCalledOnce();
  expect(app.pollSubscriptionUntil).not.toHaveBeenCalled();
});

test("a late verification cannot start polling in a different workspace", async () => {
  const pending = Promise.withResolvers<{ status: string }>();
  api.verifyCheckoutSession.mockReturnValue(pending.promise);
  window.history.replaceState({}, "", "/?session_id=checkout");
  render(view());
  await waitFor(() => expect(api.verifyCheckoutSession).toHaveBeenCalledOnce());
  app.workspaceRevision++;
  await act(async () => pending.resolve({ status: "complete" }));
  expect(app.pollSubscriptionUntil).not.toHaveBeenCalled();
  expect(window.location.search).toBe("?session_id=checkout");
});
