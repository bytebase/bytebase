import type { ReactElement, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { WorkspaceProfileSetting } from "@/types/proto-es/v1/setting_service_pb";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import { hexToColor } from "@/utils";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  getMinimumRequiredPlan: vi.fn(),
  isDev: vi.fn(),
  routerPush: vi.fn(),
  t: vi.fn(),
  urlfy: vi.fn((value: string) => `https://${value}`),
  useAppStore: vi.fn(),
  usePlanFeature: vi.fn(),
  useServerState: vi.fn(),
  useSubscriptionState: vi.fn(),
  useWorkspacePermission: vi.fn(),
  useWorkspaceProfile: vi.fn(),
}));

const translations: Record<string, string> = {
  "banner.external-url": "Bytebase has not configured --external-url",
  "banner.license-expired": "{{plan}} expired on {{expireAt}}",
  "banner.license-expires": "{{plan}} expires in {{days}} days on {{expireAt}}",
  "common.configure-now": "Configure now",
  "common.dismiss": "Dismiss",
  "subscription.overuse-modal.description": "Overuse {{plan}}",
  "subscription.overuse-warning": "{{neededPlan}} on {{currentPlan}}",
  "subscription.plan.enterprise.title": "Enterprise",
  "subscription.plan-features": "{{plan}} Features",
  "subscription.plan.free.title": "Free",
  "subscription.plan.legacy-team.title": "Team (legacy)",
  "subscription.purchase.subscribe": "Subscribe now",
  "subscription.purchase.update": "Update Subscription",
  "subscription.upgrade": "Upgrade",
  "subscription.upgrade-now": "Upgrade Now",
};

function interpolate(key: string, values?: Record<string, unknown>) {
  let result = translations[key] ?? key;
  for (const [name, value] of Object.entries(values ?? {})) {
    result = result.replaceAll(`{{${name}}}`, String(value));
  }
  return result;
}

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: mocks.t,
  }),
  Trans: ({
    i18nKey,
    values,
  }: {
    i18nKey: string;
    values?: Record<string, unknown>;
    components?: Record<string, ReactNode>;
  }) => <span>{interpolate(i18nKey, values)}</span>,
}));

vi.mock("@/hooks/useAppState", () => ({
  usePlanFeature: mocks.usePlanFeature,
  useServerState: mocks.useServerState,
  useSubscriptionState: mocks.useSubscriptionState,
  useWorkspacePermission: mocks.useWorkspacePermission,
  useWorkspaceProfile: mocks.useWorkspaceProfile,
}));

vi.mock("@/app/router", () => ({
  SETTING_ROUTE_WORKSPACE_GENERAL: "setting.workspace.general",
  SETTING_ROUTE_WORKSPACE_SUBSCRIPTION: "setting.workspace.subscription",
  router: {
    push: mocks.routerPush,
    resolve: (to: unknown) => ({ href: String(to), fullPath: String(to) }),
  },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: mocks.useAppStore,
}));

vi.mock("@/utils", () => ({
  colorToHex: (color: { red: number; green: number; blue: number }) => {
    const channelToHex = (value: number) =>
      Math.round(value * 255)
        .toString(16)
        .padStart(2, "0");
    return `#${channelToHex(color.red)}${channelToHex(color.green)}${channelToHex(color.blue)}`;
  },
  hexToColor: (hex: string) => {
    const value = hex.replace(/^#/, "");
    return {
      red: Number.parseInt(value.slice(0, 2), 16) / 255,
      green: Number.parseInt(value.slice(2, 4), 16) / 255,
      blue: Number.parseInt(value.slice(4, 6), 16) / 255,
    };
  },
  isDev: mocks.isDev,
  urlfy: mocks.urlfy,
}));

let BannersWrapper: typeof import("./BannersWrapper").BannersWrapper;

const defaultSubscriptionState = {
  currentPlan: PlanType.FREE,
  daysBeforeExpire: undefined,
  expireAt: "",
  isExpired: false,
  isTrialing: false,
};

function renderIntoContainer(element: ReactElement) {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  act(() => {
    root.render(element);
  });
  return {
    container,
    unmount: () => {
      act(() => root.unmount());
      container.remove();
    },
  };
}

beforeEach(async () => {
  mocks.getMinimumRequiredPlan.mockReset();
  mocks.getMinimumRequiredPlan.mockReturnValue(PlanType.FREE);
  mocks.isDev.mockReset();
  mocks.isDev.mockReturnValue(false);
  mocks.routerPush.mockReset();
  mocks.t.mockReset();
  mocks.t.mockImplementation(interpolate);
  mocks.urlfy.mockClear();
  mocks.usePlanFeature.mockReset();
  mocks.usePlanFeature.mockReturnValue(false);
  mocks.useServerState.mockReset();
  mocks.useServerState.mockReturnValue({
    needConfigureExternalUrl: false,
    serverInfo: undefined,
  });
  mocks.useSubscriptionState.mockReset();
  mocks.useSubscriptionState.mockReturnValue(defaultSubscriptionState);
  mocks.useWorkspacePermission.mockReset();
  mocks.useWorkspacePermission.mockReturnValue(false);
  mocks.useWorkspaceProfile.mockReset();
  mocks.useWorkspaceProfile.mockReturnValue(undefined);
  mocks.useAppStore.mockReset();
  mocks.useAppStore.mockImplementation((selector) =>
    selector({
      getMinimumRequiredPlan: mocks.getMinimumRequiredPlan,
      hasFeature: mocks.usePlanFeature,
    })
  );
  ({ BannersWrapper } = await import("./BannersWrapper"));
});

describe("BannersWrapper", () => {
  test("does not promote subscriptions during an existing trial", () => {
    mocks.useServerState.mockReturnValue({ isSaaSMode: true });
    mocks.useSubscriptionState.mockReturnValue({
      ...defaultSubscriptionState,
      currentPlan: PlanType.TEAM,
      daysBeforeExpire: 3,
      expireAt: "2030-01-01",
      isTrialing: true,
    });
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    expect(container.textContent).not.toContain("2030-01-01");
    expect(container.textContent).not.toContain("Subscribe now");
    unmount();
  });

  test("shows legacy Team expiry and only the suggested Enterprise upgrade on self-hosted", () => {
    mocks.useServerState.mockReturnValue({
      isSaaSMode: false,
      serverInfo: { unlicensedFeatures: ["FEATURE_DATA_MASKING"] },
    });
    mocks.useSubscriptionState.mockReturnValue({
      ...defaultSubscriptionState,
      currentPlan: PlanType.TEAM,
      daysBeforeExpire: 5,
      expireAt: "2030-01-01",
    });
    mocks.getMinimumRequiredPlan.mockReturnValue(PlanType.ENTERPRISE);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);
    expect(container).toHaveTextContent("Team (legacy) expires in 5 days on 2030-01-01");
    expect(container).toHaveTextContent("Enterprise Features on Team (legacy)");
    expect(container).not.toHaveTextContent("Pro");
    unmount();
  });

  test("does not treat a self-hosted license without an expiry date as expiring", () => {
    mocks.useServerState.mockReturnValue({ isSaaSMode: false });
    mocks.useSubscriptionState.mockReturnValue({
      ...defaultSubscriptionState,
      currentPlan: PlanType.ENTERPRISE,
    });
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);
    expect(container.textContent).toBe("");
    unmount();
  });

  test("does not treat a Cloud subscription without an expiry date as expiring", () => {
    mocks.useServerState.mockReturnValue({ isSaaSMode: true });
    mocks.useSubscriptionState.mockReturnValue({
      ...defaultSubscriptionState,
      currentPlan: PlanType.CLOUD,
    });
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);
    expect(container.textContent).toBe("");
    unmount();
  });

  test("renders external URL banner with configure action for permitted users", () => {
    mocks.useServerState.mockReturnValue({
      needConfigureExternalUrl: true,
      serverInfo: undefined,
    });
    mocks.useWorkspacePermission.mockReturnValue(true);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    expect(container.textContent).toContain(
      "Bytebase has not configured --external-url"
    );

    const configureButton = Array.from(container.querySelectorAll("a")).find(
      (link) => link.textContent?.includes("Configure now")
    );
    const configureButtonClasses =
      configureButton?.className.split(/\s+/) ?? [];
    expect(configureButtonClasses).toContain("h-7");
    expect(configureButtonClasses).toContain("bg-background");
    expect(configureButtonClasses).toContain("hover:bg-control-bg");
    expect(configureButtonClasses).toContain("border-control-border");
    expect(configureButtonClasses).not.toContain("h-auto");
    expect(configureButtonClasses).not.toContain("bg-white");
    expect(configureButtonClasses).not.toContain("bg-accent");
    expect(configureButtonClasses).not.toContain("text-accent-text");

    act(() => {
      configureButton?.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
    });

    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "setting.workspace.general",
      hash: "#external-url",
      query: { intro: "external-url" },
    });
    unmount();
  });

  test("hides external URL banner in dev mode", () => {
    mocks.isDev.mockReturnValue(true);
    mocks.useServerState.mockReturnValue({
      needConfigureExternalUrl: true,
      serverInfo: undefined,
    });
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    expect(container.textContent).not.toContain(
      "Bytebase has not configured --external-url"
    );
    unmount();
  });

  test("renders announcement with stored inline theme when feature is available", () => {
    mocks.usePlanFeature.mockReturnValue(true);
    mocks.useWorkspaceProfile.mockReturnValue({
      announcement: {
        theme: {
          background: hexToColor("#0053e2"),
          text: hexToColor("#ffffff"),
        },
        link: "example.com/path",
        text: "Maintenance window",
      },
    } as WorkspaceProfileSetting);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    const link = container.querySelector("a");
    const banner = Array.from(container.querySelectorAll("div")).find((el) =>
      el.textContent?.includes("Maintenance window")
    );
    expect(container.textContent).toContain("Maintenance window");
    expect(link?.getAttribute("href")).toBe("https://example.com/path");
    expect(banner?.style.backgroundColor).toBe("rgb(0, 83, 226)");
    expect(banner?.style.color).toBe("rgb(255, 255, 255)");
    unmount();
  });

  test("falls back to the info preset when an announcement has no theme", () => {
    mocks.usePlanFeature.mockReturnValue(true);
    mocks.useWorkspaceProfile.mockReturnValue({
      announcement: {
        link: "",
        text: "Untheméd banner",
      },
    } as WorkspaceProfileSetting);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    const banner = Array.from(container.querySelectorAll("div")).find((el) =>
      el.textContent?.includes("Untheméd banner")
    );
    expect(banner?.style.backgroundColor).toBe("rgb(43, 102, 255)");
    expect(banner?.style.color).toBe("rgb(255, 255, 255)");
    unmount();
  });

  test("does not advertise Enterprise for an unknown upgrade target", () => {
    mocks.useServerState.mockReturnValue({
      serverInfo: { unlicensedFeatures: ["FEATURE_BATCH_QUERY"] },
    });
    mocks.getMinimumRequiredPlan.mockReturnValue(99);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);
    expect(container.querySelector(".bb-banner-scroll")).toBeNull();
    unmount();
  });

  test("renders upgrade banner for unlicensed features above current plan", () => {
    mocks.useServerState.mockReturnValue({
      needConfigureExternalUrl: false,
      serverInfo: { unlicensedFeatures: ["FEATURE_BATCH_QUERY"] },
    });
    mocks.getMinimumRequiredPlan.mockReturnValue(PlanType.ENTERPRISE);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    expect(container.textContent).toContain("Enterprise Features on Free");
    expect(container.textContent).toContain("Upgrade");
    unmount();
  });

  test("allows the upgrade banner to grow when the message wraps", () => {
    mocks.useServerState.mockReturnValue({
      needConfigureExternalUrl: false,
      serverInfo: { unlicensedFeatures: ["FEATURE_BATCH_QUERY"] },
    });
    mocks.getMinimumRequiredPlan.mockReturnValue(PlanType.ENTERPRISE);
    const { container, unmount } = renderIntoContainer(<BannersWrapper />);

    const banner = container.querySelector(".bb-banner-scroll");
    const classes = banner?.className.split(/\s+/) ?? [];
    expect(classes).toContain("min-h-10");
    expect(classes).not.toContain("h-10");
    const content = banner?.firstElementChild;
    const contentClasses = content?.className.split(/\s+/) ?? [];
    expect(contentClasses).toContain("flex-row");
    expect(contentClasses).toContain("flex-wrap");
    expect(contentClasses).not.toContain("flex-col");
    const messageContainer = container.querySelector(
      '[data-label="bb-upgrade-banner-message"]'
    )?.parentElement;
    expect(messageContainer?.className).toContain("flex-[0_1_auto]");
    expect(
      container.querySelector('[data-label="bb-upgrade-banner-message"]')
    ).not.toBeNull();

    unmount();
  });
});
