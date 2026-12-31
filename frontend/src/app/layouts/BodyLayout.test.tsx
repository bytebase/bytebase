import { act, useContext, useEffect } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { SidebarVisibilityContext, type DashboardShellTargets } from "@/app/dashboard-shell";
import { BodyLayout } from "./BodyLayout";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  mobileSidebarOpen: true,
  targets: {
    desktopSidebar: null,
    mobileSidebar: null,
    content: null,
    quickstart: null,
    mainContainer: null,
  } as DashboardShellTargets,
}));

vi.mock("react-router", () => ({
  Outlet: () => null,
  useLocation: () => ({ pathname: "/landing", search: "" }),
  useMatches: () => [{ handle: { name: "workspace.landing" } }],
}));

vi.mock("@/components/header/HeaderBreadcrumb",()=>({DashboardSwitchProvider: ({children}:{children:React.ReactNode})=>children}));
vi.mock("@/components/DashboardBodyShell", () => ({
  DashboardBodyShell: ({ onReady }: { onReady: (targets: DashboardShellTargets) => void }) => {
    const open = mocks.mobileSidebarOpen;
    useEffect(() => {
      onReady({ ...mocks.targets, mobileSidebarOpen: open });
    }, [onReady, open]);
    return null;
  },
}));

function SidebarProbe() {
  const visible = useContext(SidebarVisibilityContext);
  return <div data-visible={String(visible)}><input aria-label="Sidebar filter" /></div>;
}

vi.mock("@/components/DashboardSidebar", () => ({ DashboardSidebar: () => <SidebarProbe /> }));
vi.mock("@/components/ProjectSidebar", () => ({ ProjectSidebar: () => <SidebarProbe /> }));
vi.mock("@/components/RoutePermissionGuardShell", () => ({ RoutePermissionGuardShell: () => null }));
vi.mock("@/modules/workspace-setup-guide/GuideContextProvider", () => ({ GuideContextProvider: ({ children }: { children: React.ReactNode }) => children }));
vi.mock("@/modules/workspace-setup-guide/WorkspaceSetupGuide", () => ({ WorkspaceSetupGuide: () => null }));

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  mocks.mobileSidebarOpen = true;
  mocks.targets.desktopSidebar = document.createElement("div");
  mocks.targets.mobileSidebar = document.createElement("div");
  document.body.append(mocks.targets.desktopSidebar, mocks.targets.mobileSidebar);
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  document.body.innerHTML = "";
});

test("reports mobile visibility across the sidebar portal without remounting its children", async () => {
  await act(async () => root.render(<BodyLayout />));
  const mobile = mocks.targets.mobileSidebar!;
  const desktop = mocks.targets.desktopSidebar!;
  const input = mobile.querySelector("input")!;
  input.value = "production";
  expect(mobile.querySelector("[data-visible]")?.getAttribute("data-visible")).toBe("true");
  mocks.mobileSidebarOpen = false;
  await act(async () => root.render(<BodyLayout />));
  expect(mobile.querySelector("[data-visible]")?.getAttribute("data-visible")).toBe("false");
  expect(desktop.querySelector("[data-visible]")?.getAttribute("data-visible")).toBe("true");
  mocks.mobileSidebarOpen = true;
  await act(async () => root.render(<BodyLayout />));
  expect(mobile.querySelector("input")).toBe(input);
  expect(input.value).toBe("production");
});
