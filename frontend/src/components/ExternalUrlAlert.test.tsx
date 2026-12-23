import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { AlertActions } from "@/components/ui/alert";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  hasWorkspacePermissionV2: vi.fn(),
  routerPush: vi.fn(),
  useServerState: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router/handles", () => ({
  SETTING_ROUTE_WORKSPACE_GENERAL: "setting.workspace.general",
}));

vi.mock("@/app/router", () => ({
  router: {
    push: mocks.routerPush,
    resolve: (to: unknown) => ({ href: JSON.stringify(to) }),
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useServerState: mocks.useServerState,
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

let ExternalUrlAlert: typeof import("./ExternalUrlAlert").ExternalUrlAlert;

describe("ExternalUrlAlert", () => {
  beforeEach(async () => {
    mocks.hasWorkspacePermissionV2.mockReset();
    mocks.hasWorkspacePermissionV2.mockReturnValue(true);
    mocks.routerPush.mockReset();
    mocks.useServerState.mockReset();
    mocks.useServerState.mockReturnValue({ needConfigureExternalUrl: true });
    ({ ExternalUrlAlert } = await import("./ExternalUrlAlert"));
  });

  test("routes configure action to workspace general settings with external URL intro", () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(<ExternalUrlAlert />);
    });

    const link = Array.from(container.querySelectorAll("a")).find(
      (element) => element.textContent === "common.configure-now"
    ) as HTMLAnchorElement;

    expect(link).toBeTruthy();
    const row = link.closest('[data-slot="alert-actions"]');
    expect(row).toBeTruthy();
    expect(row).toHaveClass("mt-3", "flex-wrap", "gap-2");
    expect(row?.parentElement).toHaveAttribute("data-slot", "alert-footer");
    expect(link).toHaveClass("min-h-7", "text-xs", "leading-4", "px-2");
    expect(link).toHaveClass("border-control-border", "bg-background", "text-control");

    act(() => {
      link.click();
    });

    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "setting.workspace.general",
      hash: "#external-url",
      query: { intro: "external-url" },
    });

    act(() => {
      root.unmount();
    });
  });

  test("hides configure action without workspace profile permission", () => {
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);

    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(<ExternalUrlAlert />);
    });

    expect(container.querySelector("a")).toBeNull();
    expect(container.querySelector('[data-slot="alert-footer"]')).toBeNull();

    act(() => {
      root.unmount();
    });
  });

  test("renders nothing when external URL does not need configuration", () => {
    mocks.useServerState.mockReturnValue({ needConfigureExternalUrl: false });

    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(<ExternalUrlAlert />);
    });

    expect(container.textContent).toBe("");

    act(() => {
      root.unmount();
    });
  });

  test("preserves additional footer actions and configuration overrides", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => {
      root.render(
        <ExternalUrlAlert
          actionAppearance="outline"
          actionClassName="max-w-48"
          actions={<AlertActions><button type="button">Review configuration</button></AlertActions>}
        />
      );
    });
    const footer = container.querySelector('[data-slot="alert-footer"]');
    expect(footer).toHaveTextContent("common.configure-now");
    expect(footer).toHaveTextContent("Review configuration");
    expect(footer?.querySelector("a")).toHaveClass("max-w-48", "border-control-border");
    act(() => root.unmount());
  });
});
