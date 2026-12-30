import { within } from "@testing-library/react";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ReturnProjectContext } from "@/app/dashboard-shell";
import {
  PROJECT_V1_ROUTE_DETAIL,
  WORKSPACE_ROUTE_CHOOSE_PROJECT,
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router/handles";
import { SidebarChrome } from "./SidebarChrome";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  currentRoute: {
    name: "workspace.landing",
    fullPath: "/landing",
    params: {} as Record<string, string>,
    query: {},
  },
  projectsByName: {} as Record<string, { name: string; title: string }>,
  push: vi.fn(),
  resolve: vi.fn(
    (target: { name?: string; params?: Record<string, string> }) => {
      const href = target.params?.projectId
        ? `/projects/${target.params.projectId}`
        : `/${target.name ?? ""}`;
      return { href, fullPath: href };
    }
  ),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: vi.fn() },
  useTranslation: () => ({
    t: (key: string, params?: Record<string, string>) =>
      key === "project.back-to" ? `Back to ${params?.project ?? ""}` : key,
  }),
}));

vi.mock("@/app/router", () => ({
  useCurrentRoute: () => mocks.currentRoute,
  useNavigate: () => ({
    push: mocks.push,
    resolve: mocks.resolve,
  }),
  router: {
    push: mocks.push,
    resolve: mocks.resolve,
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useProject: (name?: string) => (name ? mocks.projectsByName[name] : undefined),
}));

vi.mock("./HeaderBreadcrumb", () => ({
  HeaderBreadcrumb: ({ projectId }: { projectId?: string }) => (
    <button type="button" data-testid="project-switcher">
      {projectId ?? "Select project"}
    </button>
  ),
}));

vi.mock("./ProfileMenuTrigger", () => ({
  ProfileMenuTrigger: () => <div data-testid="profile-menu-trigger" />,
}));

function renderChrome(
  element: ReactElement
) {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(element);
  });
  return {
    container,
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.currentRoute = {
    name: WORKSPACE_ROUTE_LANDING,
    fullPath: "/landing",
    params: {},
    query: {},
  };
  mocks.projectsByName = {};
});

describe("SidebarChrome", () => {
  test("shows Back to project in workspace context when a valid last-visited project exists", () => {
    const view = renderChrome(
      <ReturnProjectContext.Provider
        value={{
          projectId: "checkout",
          projectTitle: "Checkout",
          pending: false,
        }}
      >
        <SidebarChrome visible>
          <div data-testid="nav" />
        </SidebarChrome>
      </ReturnProjectContext.Provider>
    );
    try {
      const scope = within(view.container);
      expect(scope.queryByTestId("project-switcher")).toBeNull();
      const backLink = scope.getByRole("link", { name: "Back to Checkout" });
      expect(backLink).toHaveAttribute("href", "/projects/checkout");
      expect(backLink).toHaveAttribute("title", "Back to Checkout");
      act(() => backLink.click());
      expect(mocks.push).toHaveBeenCalledWith({
        name: PROJECT_V1_ROUTE_DETAIL,
        params: { projectId: "checkout" },
      });
    } finally {
      view.unmount();
    }
  });

  test("falls back to the project selector in workspace context when no last-visited project exists", () => {
    const view = renderChrome(
      <ReturnProjectContext.Provider value={{ pending: false }}>
        <SidebarChrome visible>
          <div data-testid="nav" />
        </SidebarChrome>
      </ReturnProjectContext.Provider>
    );
    try {
      const scope = within(view.container);
      expect(scope.getByTestId("project-switcher")).toHaveTextContent(
        "Select project"
      );
      expect(scope.queryByRole("link", { name: /Back to/ })).toBeNull();
    } finally {
      view.unmount();
    }
  });

  test("keeps the project selector on project routes and My Issues with a retained project", () => {
    mocks.currentRoute = {
      name: WORKSPACE_ROUTE_MY_ISSUES,
      fullPath: "/issues",
      params: {},
      query: {},
    };
    const view = renderChrome(
      <ReturnProjectContext.Provider
        value={{
          projectId: "checkout",
          projectTitle: "Checkout",
          pending: false,
        }}
      >
        <SidebarChrome visible>
          <div data-testid="nav" />
        </SidebarChrome>
      </ReturnProjectContext.Provider>
    );
    try {
      const scope = within(view.container);
      expect(scope.getByTestId("project-switcher")).toHaveTextContent(
        "checkout"
      );
      expect(scope.queryByRole("link", { name: /Back to/ })).toBeNull();
      expect(scope.queryByRole("link", { name: /My Issues/ })).toBeNull();
    } finally {
      view.unmount();
    }
  });

  test("omits both the back link and selector on ChooseProjectPage", () => {
    mocks.currentRoute = {
      name: WORKSPACE_ROUTE_CHOOSE_PROJECT,
      fullPath: "/choose-project",
      params: {},
      query: {},
    };
    const view = renderChrome(
      <ReturnProjectContext.Provider
        value={{
          projectId: "checkout",
          projectTitle: "Checkout",
          pending: false,
        }}
      >
        <SidebarChrome visible>
          <div data-testid="nav" />
        </SidebarChrome>
      </ReturnProjectContext.Provider>
    );
    try {
      const scope = within(view.container);
      expect(scope.queryByTestId("project-switcher")).toBeNull();
      expect(scope.queryByRole("link", { name: /Back to/ })).toBeNull();
    } finally {
      view.unmount();
    }
  });
});
