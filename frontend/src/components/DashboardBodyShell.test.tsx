import { act, useState } from "react";
import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import type {
  DashboardBodyShellProps,
  DashboardShellTargets,
} from "@/app/dashboard-shell";
import { DashboardBodyShell } from "./DashboardBodyShell";
import { LAYER_ROOT_ID } from "./ui/layer";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("@/components/header/SidebarChrome", () => ({
  SidebarChrome: ({ children }: { children: React.ReactNode }) => children,
  SidebarLogo: () => null,
}));
vi.mock("@/components/header/DashboardHeader", () => ({
  DashboardHeader: ({
    sidebarHidden,
    onShowSidebar,
    showRef,
    onOpenMobileSidebar,
  }: import("./header/DashboardHeader").DashboardHeaderProps) => (
    <div data-label="bb-dashboard-header">
      <button
        type="button"
        ref={showRef}
        data-testid="dashboard-header"
        onClick={(event) =>
          sidebarHidden
            ? onShowSidebar?.()
            : onOpenMobileSidebar?.(event.currentTarget)
        }
      />
    </div>
  ),
}));

function setWindowWidth(width: number) {
  act(() => {
    Object.defineProperty(window, "innerWidth", {
      configurable: true,
      writable: true,
      value: width,
    });
    window.dispatchEvent(new Event("resize"));
  });
}

function createShellHarness(
  props: Partial<DashboardBodyShellProps> = {},
  onReady = vi.fn<(targets: DashboardShellTargets) => void>()
) {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);

  const render = (nextProps: Partial<DashboardBodyShellProps> = {}) => {
    act(() => {
      root.render(
        <DashboardBodyShell
          routeKey="/"
          onReady={onReady}
          {...props}
          {...nextProps}
        />
      );
    });
  };

  const unmount = () => {
    act(() => {
      root.unmount();
    });
    container.remove();
  };

  return {
    container,
    onReady,
    render,
    unmount,
  };
}

function getLastTargets(mock: ReturnType<typeof vi.fn>) {
  const targets = mock.mock.lastCall?.[0] as DashboardShellTargets | undefined;
  expect(targets).toBeDefined();
  if (!targets) {
    throw new Error("Expected onReady to receive shell targets");
  }
  return targets;
}

afterEach(() => {
  localStorage.clear();
  document.body.innerHTML = "";
  setWindowWidth(1024);
});

describe("DashboardBodyShell", () => {
  test("keeps stable shell selectors and reports targets", () => {
    setWindowWidth(1024);
    const harness = createShellHarness();
    harness.render();

    const targets = getLastTargets(harness.onReady);
    expect(targets.desktopSidebar).toBeInstanceOf(HTMLDivElement);
    expect(targets.mobileSidebar).toBeInstanceOf(HTMLDivElement);
    expect(targets.content).toBeInstanceOf(HTMLDivElement);
    expect(targets.quickstart).toBeInstanceOf(HTMLDivElement);
    const selectionSlot = targets.mainContainer?.nextElementSibling;
    expect(selectionSlot?.id).toBe("bb-layout-selection");
    expect(selectionSlot?.nextElementSibling).toBe(targets.quickstart);
    expect(targets.quickstart?.parentElement).toHaveClass("flex-col");
    expect(targets.mainContainer?.id).toBe("bb-layout-main");
    expect(targets.mainContainer?.className).toContain("overscroll-y-contain");
    expect(targets.mainContainer?.className).toContain("overflow-x-auto");
    expect(targets.desktopSidebar?.className).toContain("overscroll-y-contain");
    expect(targets.mobileSidebar?.className).toContain("overscroll-y-contain");
    expect(
      harness.container.querySelector('[data-label="bb-main-body-wrapper"]')
    ).not.toBeNull();
    const header = harness.container.querySelector(
      '[data-label="bb-dashboard-header"]'
    );
    const body = harness.container.querySelector(
      '[data-label="bb-dashboard-body"]'
    );
    const mainBody = harness.container.querySelector(
      '[data-label="bb-main-body-wrapper"]'
    );
    const sidebar = harness.container.querySelector(
      '[data-label="bb-dashboard-static-sidebar"]'
    );
    expect(header).not.toBeNull();
    expect(body).not.toBeNull();
    expect(sidebar?.nextElementSibling).toBe(mainBody);
    expect(body?.contains(sidebar)).toBe(true);
    expect(body?.contains(mainBody)).toBe(true);
    expect(mainBody?.firstElementChild).toBe(header);
    expect(sidebar).not.toBeNull();

    harness.unmount();
  });

  test("switches sidebar visibility between desktop and mobile layouts", () => {
    setWindowWidth(500);
    const harness = createShellHarness();
    harness.render();

    const targets = getLastTargets(harness.onReady);
    const desktopAside = harness.container.querySelector(
      '[data-label="bb-dashboard-static-sidebar"]'
    );
    expect(desktopAside?.className).toContain("hidden");
    expect(targets.mobileSidebar?.closest('[role="dialog"]')?.hasAttribute("hidden")).toBe(true);

    setWindowWidth(1024);
    harness.render();
    expect(desktopAside?.className).toContain("flex");
    expect(targets.mobileSidebar?.closest('[role="dialog"]')?.hasAttribute("hidden")).toBe(true);

    harness.unmount();
  });

  test("opens the mobile sidebar when the header toggle is clicked", () => {
    setWindowWidth(500);
    const harness = createShellHarness();
    harness.render();

    let targets = getLastTargets(harness.onReady);
    expect(targets.mobileSidebar?.closest('[role="dialog"]')?.hasAttribute("hidden")).toBe(true);

    const headerButton = harness.container.querySelector(
      '[data-testid="dashboard-header"]'
    ) as HTMLButtonElement | null;
    expect(headerButton).not.toBeNull();
    act(() => {
      headerButton?.click();
    });
    targets = getLastTargets(harness.onReady);
    expect(targets.mobileSidebar?.closest('[role="dialog"]')?.hasAttribute("hidden")).toBe(false);
    expect(
      document
        .getElementById(LAYER_ROOT_ID.overlay)
        ?.contains(targets.mobileSidebar)
    ).toBe(true);

    harness.unmount();
  });

  test("closes the mobile sidebar when the route key changes", () => {
    setWindowWidth(500);
    const harness = createShellHarness();
    harness.render({ routeKey: "/a" });

    const headerButton = harness.container.querySelector(
      '[data-testid="dashboard-header"]'
    ) as HTMLButtonElement | null;
    act(() => {
      headerButton?.click();
    });

    let targets = getLastTargets(harness.onReady);
    expect(targets.mobileSidebar?.closest('[role="dialog"]')?.hasAttribute("hidden")).toBe(false);

    harness.render({ routeKey: "/b" });
    targets = getLastTargets(harness.onReady);
    expect(targets.mobileSidebar?.closest('[role="dialog"]')?.hasAttribute("inert")).toBe(true);

    harness.unmount();
  });

  test("keeps a stable hidden portal target and restores focus to an unfocused opener after Escape", async () => {
    setWindowWidth(390);
    const harness = createShellHarness();
    harness.render();
    const targets = getLastTargets(harness.onReady);
    const drawer = targets.mobileSidebar?.closest<HTMLElement>('[role="dialog"]');
    expect(drawer).toBeInstanceOf(HTMLElement);
    expect(drawer?.hidden).toBe(true);
    expect(drawer?.hasAttribute("inert")).toBe(true);
    expect(harness.container.querySelector('[role="main"]#bb-layout-main')).not.toBeNull();

    const opener = harness.container.querySelector<HTMLButtonElement>('[data-testid="dashboard-header"]')!;
    const previousFocus = document.createElement("button");
    document.body.appendChild(previousFocus);
    await act(async () => previousFocus.focus());
    expect(document.activeElement).toBe(previousFocus);
    expect(document.activeElement).not.toBe(opener);
    await act(async () => {
      opener.click();
    });
    await vi.waitFor(() => expect(drawer?.contains(document.activeElement)).toBe(true));
    expect(drawer?.hasAttribute("inert")).toBe(false);
    expect(getLastTargets(harness.onReady).mobileSidebarOpen).toBe(true);

    await act(async () => {
      document.activeElement?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    await vi.waitFor(() => expect(document.activeElement).toBe(opener));
    expect(drawer?.hasAttribute("inert")).toBe(true);
    expect(getLastTargets(harness.onReady).mobileSidebarOpen).toBe(false);
    expect(getLastTargets(harness.onReady).mobileSidebar).toBe(targets.mobileSidebar);

    harness.unmount();
    previousFocus.remove();
  });

  test("closes an open drawer when resizing to desktop", () => {
    setWindowWidth(390);
    const harness = createShellHarness();
    harness.render();
    act(() => harness.container.querySelector<HTMLButtonElement>("button")?.click());
    const target = getLastTargets(harness.onReady).mobileSidebar;
    const drawer = target?.closest('[role="dialog"]');
    expect(drawer?.hasAttribute("inert")).toBe(false);
    setWindowWidth(1024);
    expect(drawer?.hasAttribute("inert")).toBe(true);
    expect(getLastTargets(harness.onReady).mobileSidebar).toBe(target);
    harness.unmount();
  });

  test("preserves portal children mounted into the closed drawer target", async () => {
    setWindowWidth(390);
    const container = document.createElement("div");
    document.body.appendChild(container);
    const root = createRoot(container);
    function PortalHarness() {
      const [targets, setTargets] = useState<DashboardShellTargets>();
      return (
        <>
          <DashboardBodyShell  onReady={setTargets} />
          {targets?.mobileSidebar && createPortal(
            <input aria-label="Sidebar filter" defaultValue="" />,
            targets.mobileSidebar
          )}
        </>
      );
    }
    await act(async () => root.render(<PortalHarness />));
    const input = document.querySelector<HTMLInputElement>('input[aria-label="Sidebar filter"]');
    expect(input).not.toBeNull();
    expect(input?.closest<HTMLElement>('[role="dialog"]')?.hidden).toBe(true);
    input!.value = "production";
    const opener = container.querySelector<HTMLButtonElement>('[data-testid="dashboard-header"]')!;
    await act(async () => opener.click());
    expect(input?.closest<HTMLElement>('[role="dialog"]')?.hidden).toBe(false);
    await act(async () => {
      input?.focus();
      input?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    await act(async () => opener.click());
    expect(document.querySelector('input[aria-label="Sidebar filter"]')).toBe(input);
    expect(input?.value).toBe("production");
    await act(async () => root.unmount());
    container.remove();
  });

  test("returns null sidebar and header targets for workspace root", () => {
    const harness = createShellHarness({ isRootPath: true });
    harness.render();

    const targets = getLastTargets(harness.onReady);
    expect(targets.desktopSidebar).toBeNull();
    expect(targets.mobileSidebar).toBeNull();
    expect(targets.content).toBeInstanceOf(HTMLDivElement);
    expect(
      harness.container.querySelector('[data-testid="dashboard-header"]')
    ).toBeNull();

    harness.unmount();
  });


  test("remembers a manual hide across My Issues, reload and phone layout, and restores keyboard focus", () => {
    setWindowWidth(1440);
    const view = createShellHarness({ routeKey: "/issues" });
    view.render();
    const sidebar = view.container.querySelector("aside")!;
    expect(sidebar.hasAttribute("inert")).toBe(false);
    act(() => sidebar.querySelector("button")!.click());
    expect(sidebar.hasAttribute("inert")).toBe(true);
    expect(document.activeElement).toBe(
      view.container.querySelector("[data-testid=dashboard-header]")
    );
    view.unmount();
    const next = createShellHarness({ routeKey: "/projects/sample/issues" });
    next.render();
    setWindowWidth(390);
    setWindowWidth(1440);
    const restored = next.container.querySelector("aside")!;
    expect(restored.hasAttribute("inert")).toBe(true);
    act(() =>
      next.container
        .querySelector<HTMLButtonElement>("[data-testid=dashboard-header]")!
        .click()
    );
    expect(restored.hasAttribute("inert")).toBe(false);
    expect(document.activeElement).toBe(restored.querySelector("button"));
    next.unmount();
  });
});
