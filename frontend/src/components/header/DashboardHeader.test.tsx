import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";

import { beforeEach, describe, expect, test, vi } from "vitest";
import { SQL_EDITOR_DATABASE_MODULE } from "@/app/router";
import { PROJECT_V1_ROUTE_DETAIL, WORKSPACE_ROUTE_LANDING } from "@/app/router/handles";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  openAgent: vi.fn(),
  toggleAgent: vi.fn(),
  resolve: vi.fn(({ name }: { name: string }) => ({
    href: `/${name}`,
    fullPath: `/${name}`,
  })),
  push: vi.fn(),
  currentRoute: {
    name: "workspace.project.database.detail",
    fullPath: "/projects/sample-project",
    params: {
      projectId: "sample-project",
      instanceId: "prod",
      databaseName: "db",
    } as Record<string, string>,
    query: {},
  },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    init: vi.fn(),
    type: "3rdParty",
  },
  useTranslation: () => ({
    t: (key: string) =>
      ({
        "agent.self": "Agent",
        "sql-editor.self": "SQL Editor",
      })[key] ?? key,
  }),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (select: (state: unknown) => unknown) => select({
    workspace: { title: "Sample Workspace" },
    projectsByName: { "projects/sample-project": { title: "Sample Project" } },
  }),
}));

vi.mock("@/components/header/HeaderBreadcrumb", () => ({
  HeaderBreadcrumb: () => <button type="button">Sample Project</button>,
}));
vi.mock("@/components/DashboardSidebar", () => ({
  useWorkspaceNavigation: () => [{ name: "workspace.integration.mcp", title: "MCP" }],
}));
vi.mock("@/components/ProjectSidebar", () => ({
  useProjectNavigation: () => [
    { title: "Databases", name: "workspace.project.database" },
    { title: "Plans", name: "workspace.project.plan" },
    { title: "Masking Exemptions", name: "workspace.project.masking-exemption" },
    { title: "Webhooks", name: "workspace.project.webhook" },
    { title: "Releases", name: "workspace.project.release", activeRoutes: ["workspace.project.gitops"] },
  ],
}));
vi.mock("@/app/router", () => ({
  router: {
    resolve: mocks.resolve,
    push: mocks.push,
  },
  useCurrentRoute: () => mocks.currentRoute,
  useNavigate: () => ({
    resolve: mocks.resolve,
    push: mocks.push,
  }),
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
  WORKSPACE_ROUTE_MY_ISSUES: "workspace.my-issues",
  SQL_EDITOR_HOME_MODULE: "sql-editor.home",
  SQL_EDITOR_PROJECT_MODULE: "sql-editor.project",
  SQL_EDITOR_DATABASE_MODULE: "sql-editor.database",
}));

vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: {
    getState: () => ({
      open: mocks.openAgent,
      toggle: mocks.toggleAgent,
    }),
  },
}));

let DashboardHeader: typeof import("./DashboardHeader").DashboardHeader;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  Object.defineProperty(window, "innerWidth", {
    configurable: true,
    writable: true,
    value: 1024,
  });
  window.open = vi.fn();
  mocks.currentRoute = {
    name: "workspace.project.database.detail",
    fullPath: "/projects/sample-project",
    params: {
      projectId: "sample-project",
      instanceId: "prod",
      databaseName: "db",
    },
    query: {},
  };
  ({ DashboardHeader } = await import("./DashboardHeader"));
});

describe("DashboardHeader", () => {
  test.each([["create","plan.create-plan"],["123","#123"]])("labels plan %s without exposing route sentinels", (planId, label) => {
    mocks.currentRoute.name = "workspace.project.plan.detail";
    mocks.currentRoute.params = {projectId: "sample-project", planId};
    const view = renderIntoContainer(<DashboardHeader />);
    view.render();
    expect(view.container).toHaveTextContent("Plans/" + label);
    expect(view.container.querySelector("a")).toHaveAttribute("href", "/workspace.project.plan");
    view.unmount();
  });
  test.each([
    ["workspace.integration.mcp", "MCP"],
    ["workspace.my-issues", "issue.my-issues"],
    ["workspace.project.database.detail", "Databases/db"],
    ["workspace.project.masking-exemption.create", "Masking Exemptions/project.masking-exemption.grant-exemption"],
    ["workspace.project.webhook.create", "Webhooks/common.create"],
    ["workspace.project.gitops", "Releases/release.gitops-setup"],
  ])("owns the page heading for %s", (name, heading) => {
    mocks.currentRoute.name = name;
    if (!name.startsWith("workspace.project.")) mocks.currentRoute.params = {};
    const view = renderIntoContainer(<DashboardHeader />);
    view.render();
    expect(view.container.querySelector("h1")).toHaveTextContent(heading);
    view.unmount();
  });

  test("links two-factor settings back to the account", () => {
    mocks.currentRoute.name = "account.two-factor";
    mocks.currentRoute.params = {};
    const view = renderIntoContainer(<DashboardHeader />);
    view.render();
    expect(view.container).toHaveTextContent("settings.account.self/two-factor.self");
    expect(view.container.querySelector("a")).toHaveAttribute("href", "/account");
    view.unmount();
  });
  test("uses the shared open action for every Agent launch", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <DashboardHeader />
    );
    try {
      render();
      const agent = container.querySelector(
        'button[aria-label="Agent"]'
      ) as HTMLButtonElement;
      expect(agent).toHaveClass(
        "h-7",
        "border",
        "border-control-border",
        "text-control",
        "bg-transparent"
      );
      expect(agent).not.toHaveClass("text-accent", "hover:bg-accent/10");
      expect(agent.querySelector("svg")).toHaveClass("shrink-0");
      await act(async () => agent.click());
      await act(async () => agent.click());
      expect(mocks.openAgent).toHaveBeenCalledTimes(2);
      expect(mocks.toggleAgent).not.toHaveBeenCalled();
    } finally {
      unmount();
    }
  });

  test.each([390, 768, 1023])(
    "keeps both tools square with one icon each at %ipx",
    (width) => {
      window.innerWidth = width;
      const { container, render, unmount } = renderIntoContainer(
        <DashboardHeader />
      );
      try {
        render();
        const agent = container.querySelector('button[aria-label="Agent"]');
        const sql = container.querySelector('a[aria-label="SQL Editor"]');
        expect(sql).toHaveClass("w-7", "px-0");
        expect(sql?.textContent).toBe("");
        expect(sql?.querySelectorAll("svg")).toHaveLength(1);
        expect(sql?.querySelector("svg")).toHaveClass("lucide-square-terminal");
        expect(agent).toHaveClass(
          "h-7",
          "w-7",
          "px-0",
          "border",
          "text-control"
        );
        expect(agent).toHaveAttribute("title", "Agent");
        expect(agent).toHaveTextContent("");
        expect(agent?.querySelector("svg")).toHaveAttribute("width", "16");
      } finally {
        unmount();
      }
    }
  );

  test.each([320, 390, 1440])(
    "keeps project, destination and database SQL target when the sidebar is not visible at %ipx",
    (width) => {
      window.innerWidth = width;
      const onOpenMobileSidebar = vi.fn();
      const onShowSidebar = vi.fn();
      const view = renderIntoContainer(
        <DashboardHeader
          sidebarHidden
          onOpenMobileSidebar={onOpenMobileSidebar}
          onShowSidebar={onShowSidebar}
        />
      );
      view.render();
      expect(view.container.textContent).toContain(
        "Sample Project/Databases/db"
      );
      const sql = view.container.querySelector('a[aria-label="SQL Editor"]');
      expect(sql).toHaveAttribute("target", "_blank");
      expect(sql).toHaveAttribute("rel", "noopener noreferrer");
      expect(sql).toHaveAttribute(
        "aria-description",
        "sql-editor.open-in-new-tab"
      );
      expect(mocks.resolve).toHaveBeenCalledWith({
        name: SQL_EDITOR_DATABASE_MODULE,
        params: { project: "sample-project", instance: "prod", database: "db" },
      });
      act(() => view.container.querySelector("button")!.click());
      expect(
        width < 768 ? onOpenMobileSidebar : onShowSidebar
      ).toHaveBeenCalledTimes(1);
      view.unmount();
    }
  );
  test("links the parent without repeating the visible project switcher", () => {
    const view = renderIntoContainer(<DashboardHeader />);
    view.render();
    expect(view.container.textContent).not.toContain("Sample Project");
    expect(view.container.querySelector("a")).toHaveAttribute(
      "href",
      "/workspace.project.database"
    );
    const sql = view.container.querySelector("a[target=_blank]");
    expect(sql).toHaveAttribute("href", "/sql-editor.database");
    expect(sql).toHaveTextContent("SQL Editor");
    expect(sql?.querySelectorAll("svg")).toHaveLength(1);
    expect(sql?.lastElementChild).toHaveClass("lucide-arrow-up-right");
    expect(sql?.nextElementSibling).toHaveAccessibleName("Agent");
    view.unmount();
  });

  test.each([
    [WORKSPACE_ROUTE_LANDING, "Sample Workspace", "sql-editor.home"],
    [PROJECT_V1_ROUTE_DETAIL, "Sample Project", "sql-editor.project"],
  ])("shows scope-specific Home context and tools on %s", (name, title, target) => {
    mocks.currentRoute.name = name;
    mocks.currentRoute.params = name === WORKSPACE_ROUTE_LANDING ? {} : { projectId: "sample-project" };
    const view = renderIntoContainer(<DashboardHeader />);
    view.render();
    expect(view.container.querySelector('h1')).toHaveAccessibleName(title);
    if (name === PROJECT_V1_ROUTE_DETAIL) {
      expect(view.container).toHaveTextContent("projects/sample-project");
    }
    expect(view.container.querySelector('a[target=_blank]')).toHaveAttribute("href", "/" + target);
    view.unmount();
  });
});
