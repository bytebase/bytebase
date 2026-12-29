import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  DATABASE_ROUTE_DASHBOARD,
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MEMBERS,
} from "@/app/router";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  currentRoute: {
    name: "workspace.landing",
    fullPath: "/",
    params: {},
    query: {},
  },
  isSaaSMode: false,
  project: undefined as { name: string; title: string } | undefined,
  workspace: {
    name: "workspaces/default",
    title: "Default Workspace",
    logo: "",
  },
  workspaceList: [
    {
      name: "workspaces/default",
      title: "Default Workspace",
    },
  ],
  subscription: {
    plan: 0,
  },
  record: vi.fn(),
  push: vi.fn(),
  resolve: vi.fn((target: string | { name?: string; path?: string }) => {
    const routePathByName: Record<string, string> = {
      "sql-editor.home": "/sql-editor",
      "workspace.database": "/databases",
      "workspace.environment": "/environments",
      "workspace.instance": "/instances",
      "workspace.landing": "/landing",
      "workspace.project": "/projects",
    };
    const href =
      typeof target === "string"
        ? target
        : (target.path ??
          (target.name
            ? (routePathByName[target.name] ?? `/${target.name}`)
            : "/"));
    return {
      href,
      fullPath: href,
    };
  }),
}));

const t = vi.hoisted(
  () => (key: string) =>
    ({
      "common.home": "Home",
      "common.workspace-home": "Workspace home",
      "common.projects": "Projects",
      "common.instances": "Instances",
      "common.databases": "Databases",
      "common.environments": "Environments",
      "common.users": "Users",
      "common.settings": "Settings",
      "project.select": "Select project",
      "subscription.plan.free.title": "Free",
      "subscription.plan.legacy-team.title": "Team (legacy)",
      "subscription.plan.enterprise.title": "Enterprise",
      "settings.sidebar.iam-and-admin": "IAM & Admin",
      "settings.members.service-accounts": "Service Accounts",
      "settings.members.workload-identities": "Workload Identities",
      "settings.sidebar.members": "Members",
      "settings.members.groups.self": "Groups",
      "settings.sidebar.custom-roles": "Custom Roles",
      "settings.sidebar.sso": "SSO",
      "settings.sidebar.audit-log": "Audit Log",
      "sql-review.title": "SQL Review",
      "custom-approval.risk.self": "Risk Assessment",
      "custom-approval.self": "Custom Approval",
      "settings.sidebar.data-access": "Data Access",
      "settings.sensitive-data.semantic-types.self": "Semantic Types",
      "settings.sidebar.data-classification": "Data Classification",
      "settings.sidebar.global-masking": "Global Masking",
      "settings.sidebar.integration": "Integration",
      "settings.sidebar.im-integration": "IM Integration",
      "settings.sidebar.mcp": "MCP",
      "settings.sidebar.general": "General",
      "settings.sidebar.subscription": "Subscription",
    })[key] ?? key
);

vi.mock("react-i18next", () => ({
  initReactI18next: {type:"3rdParty",init:vi.fn()},
  useTranslation: () => ({
    t,
  }),
}));

vi.mock("@/stores/app",()=>({useAppStore:(select:(state:unknown)=>unknown)=>select({currentUser:{workspace:mocks.workspace.name,email:"demo@example.com"}})}));
vi.mock("@/hooks/useAppState", () => ({
  useIsSaaSMode: () => mocks.isSaaSMode,
  useProject: () => mocks.project,
  useRecentVisit: () => ({
    record: mocks.record,
  }),
  useSubscription: () => ({
    subscription: mocks.subscription,
  }),
  useSwitchWorkspace: () => vi.fn(),
  useWorkspace: () => mocks.workspace,
  useWorkspaceList: () => mocks.workspaceList,
}));

vi.mock("@/app/router", () => ({
  useCurrentRoute: () => mocks.currentRoute,
  useNavigate: () => ({
    push: mocks.push,
    resolve: mocks.resolve,
  }),
  SQL_EDITOR_HOME_MODULE:"sql-editor.home",
  router: {
    push: mocks.push,
    resolve: mocks.resolve,
  },
  DATABASE_ROUTE_DASHBOARD: "workspace.database",
  ENVIRONMENT_V1_ROUTE_DASHBOARD: "workspace.environment",
  INSTANCE_ROUTE_DASHBOARD: "workspace.instance",
  PROJECT_V1_ROUTE_DASHBOARD: "workspace.project",
  SETTING_ROUTE_WORKSPACE_GENERAL: "setting.workspace.general",
  SETTING_ROUTE_WORKSPACE_SUBSCRIPTION: "setting.workspace.subscription",
  WORKSPACE_ROUTE_AUDIT_LOG: "workspace.audit-log",
  WORKSPACE_ROUTE_CUSTOM_APPROVAL: "workspace.custom-approval",
  WORKSPACE_ROUTE_DATA_CLASSIFICATION: "workspace.data-classification",
  WORKSPACE_ROUTE_GLOBAL_MASKING: "workspace.global-masking",
  WORKSPACE_ROUTE_GROUPS: "workspace.groups",
  WORKSPACE_ROUTE_IDENTITY_PROVIDERS: "workspace.identity-providers",
  WORKSPACE_ROUTE_IM: "workspace.integration.im",
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
  WORKSPACE_ROUTE_MCP: "workspace.integration.mcp",
  WORKSPACE_ROUTE_MEMBERS: "workspace.members",
  WORKSPACE_ROUTE_RISK_ASSESSMENT: "workspace.risk-assessment",
  WORKSPACE_ROUTE_ROLES: "workspace.roles",
  WORKSPACE_ROUTE_SEMANTIC_TYPES: "workspace.semantic-types",
  WORKSPACE_ROUTE_SERVICE_ACCOUNTS: "workspace.service-accounts",
  WORKSPACE_ROUTE_EXPORT_DESTINATIONS: "workspace.integration.export-destinations",
  WORKSPACE_ROUTE_SQL_REVIEW: "workspace.sql-review",
  WORKSPACE_ROUTE_USERS: "workspace.users",
  WORKSPACE_ROUTE_WORKLOAD_IDENTITIES: "workspace.workload-identities",
}));

vi.mock("@/components/header/ProjectCreateDialog", () => ({
  ProjectCreateDialog: () => null,
}));

vi.mock("@/components/header/ProjectSwitchPanel", () => ({
  ProjectSwitchPanel: () => <div data-testid="project-switch-panel" />,
}));

let DashboardSidebar: typeof import("./DashboardSidebar").DashboardSidebar;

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
  localStorage.clear();
  mocks.currentRoute.name = WORKSPACE_ROUTE_LANDING;
  mocks.currentRoute.fullPath = "/";
  mocks.currentRoute.params = {};
  mocks.isSaaSMode = false;
  mocks.project = undefined;
  mocks.workspace = {
    name: "workspaces/default",
    title: "Default Workspace",
    logo: "",
  };
  mocks.workspaceList = [
    {
      name: "workspaces/default",
      title: "Default Workspace",
    },
  ];
  ({ DashboardSidebar } = await import("./DashboardSidebar"));
});

describe("DashboardSidebar", () => {
  test.each([
    ["Default Workspace", "Default Workspace"],
    ["  ", "Workspace home"],
    ["Workspace with a very long name", "Workspace with a very long name"],
  ])("names the landing destination for workspace %s", (title, label) => {
    mocks.workspace.title = title;
    const view = renderIntoContainer(<DashboardSidebar />);
    try {
      view.render();
      const home = view.container.querySelector('nav a[aria-current="page"]');
      expect(home).toHaveAccessibleName(label);
      expect(home).toHaveAttribute("title", title.trim() ? `Workspace home: ${label}` : label);
      expect(home?.querySelector("span")).toHaveClass("truncate");
    } finally {
      view.unmount();
    }
  });

  test.each(["IAM & Admin", "CI/CD", "Data Access", "Integration", "Settings"])(
    "uses primary navigation padding, icon size, and spacing for %s",
    (title) => {
      const view = renderIntoContainer(<DashboardSidebar />);
      view.render();
      try {
        const group = Array.from(view.container.querySelectorAll("button")).find(
          (button) => button.textContent?.trim() === title
        );
        expect(group?.classList).toContain("px-2");
        expect(group?.classList).toContain("gap-2");
        expect(group?.querySelector("svg")?.classList).toContain("size-4");
      } finally {
        view.unmount();
      }
    }
  );

  test("uses consistent typography for top-level links and group headings", () => {
    const view = renderIntoContainer(<DashboardSidebar />);
    view.render();
    try {
      const rows = view.container.querySelectorAll(
        "nav > div:last-child > a, nav > div:last-child > div > button"
      );
      expect(rows).toHaveLength(8);
      expect(view.container.querySelector('nav a[target="_blank"]')).toBeNull();
      for (const row of rows) {
        expect(row.classList).toContain(
          row.hasAttribute("aria-current") ? "text-main" : "text-control"
        );
        expect(row.classList).toContain("text-sm");
        expect(row.classList).toContain("leading-5");
        expect(row.classList).toContain(
          row.getAttribute("aria-current") === "page"
            ? "font-medium"
            : "font-normal"
        );
        expect(row.classList).toContain("hover:bg-link-hover");
        expect(row.classList).not.toContain("outline-item");
        expect(row.classList).not.toContain("text-inherit");
      }
    } finally {
      view.unmount();
    }
  });

  test("emphasizes only the active child in secondary navigation", () => {
    mocks.currentRoute.name = WORKSPACE_ROUTE_MEMBERS;
    const view = renderIntoContainer(<DashboardSidebar />);
    view.render();
    try {
      const children = view.container.querySelectorAll(
        "nav > div:last-child > div > div a"
      );
      expect(children.length).toBeGreaterThan(0);
      expect(
        view.container.querySelector('a[aria-current="page"]')
      ).toHaveClass("font-medium");
      for (const child of children) {
        expect(child.classList).toContain(
          child.getAttribute("aria-current") === "page"
            ? "font-medium"
            : "font-normal"
        );
        expect(child.classList).toContain(
          child.hasAttribute("aria-current") ? "text-main" : "text-control"
        );
        expect(child.classList).not.toContain("text-inherit");
      }
    } finally {
      view.unmount();
    }
  });

  test("uses named buttons to expand navigation groups", () => {
    const view = renderIntoContainer(<DashboardSidebar />);
    view.render();
    const group = Array.from(view.container.querySelectorAll("button")).find(
      (button) => button.textContent?.trim() === "IAM & Admin"
    );
    expect(group).toBeInstanceOf(HTMLButtonElement);
    expect(view.container.querySelectorAll("button[aria-expanded=true]")).toHaveLength(6);
    expect(view.container.textContent).toContain("Service Accounts");
    act(()=>{group?.focus();group?.click()});
    expect(document.activeElement).toBe(group);
    expect(group).toHaveAttribute("aria-expanded","false");
    expect(view.container.textContent).not.toContain("Service Accounts");
    act(()=>group?.click());
    expect(group).toHaveAttribute("aria-expanded","true");
    expect(view.container.textContent).toContain("Service Accounts");
    view.unmount();
  });

  test("renders non-SaaS IAM routes and hides SaaS-only exclusions", () => {
    mocks.currentRoute.name = WORKSPACE_ROUTE_MEMBERS;
    const { container, render, unmount } = renderIntoContainer(
      <DashboardSidebar />
    );
    render();

    expect(container.textContent).toContain("Users");
    expect(container.textContent).toContain("Service Accounts");
    expect(container.textContent).toContain("Workload Identities");
    expect(container.textContent).toContain("SSO");

    unmount();

    mocks.isSaaSMode = true;
    const saas = renderIntoContainer(<DashboardSidebar />);
    saas.render();

    expect(saas.container.textContent).not.toContain("Users");
    expect(saas.container.textContent).not.toContain("Service Accounts");
    expect(saas.container.textContent).not.toContain("Workload Identities");
    expect(saas.container.textContent).not.toContain("SSO");
    expect(saas.container.textContent).toContain("Members");

    saas.unmount();
  });

  test("does not render the workspace logo in the sidebar", () => {
    mocks.workspace.logo = "https://example.com/logo.png";
    const { container, render, unmount } = renderIntoContainer(
      <DashboardSidebar />
    );
    render();

    expect(container.querySelector("nav > a > img")).toBeNull();
    expect(
      container.querySelector("nav > div:last-child")?.className
    ).toContain("py-2");
    expect(mocks.record).not.toHaveBeenCalled();

    unmount();
  });

  test("offers My Issues as a workspace destination and records its tab", () => {
    mocks.currentRoute.name = "workspace.my-issues";
    const { container, render, unmount } = renderIntoContainer(
      <DashboardSidebar mobile />
    );
    render();
    const link = container.querySelector<HTMLAnchorElement>(
      "a[aria-current=page]"
    )!;
    expect(link.textContent).toContain(t("issue.my-issues"));
    act(() => link.click());
    expect(mocks.push).toHaveBeenCalledWith({ name: "workspace.my-issues" }, expect.objectContaining({state:{sidebarPath:"/workspace.my-issues"}}));
    expect(mocks.record).not.toHaveBeenCalled();
    expect(localStorage.getItem("bb.components.MY_ISSUES.id")).not.toBeNull();
    unmount();
  });

  test("highlights the active route", () => {
    mocks.currentRoute.name = DATABASE_ROUTE_DASHBOARD;
    const { container, render, unmount } = renderIntoContainer(
      <DashboardSidebar />
    );
    render();

    const databaseLink = Array.from(container.querySelectorAll("a")).find(
      (link) => link.textContent?.includes("Databases")
    );
    expect(databaseLink?.className).toContain("router-link-active");
    expect(databaseLink).toHaveClass("font-medium");
    expect(databaseLink?.getAttribute("aria-current")).toBe("page");

    unmount();
  });

  test("leaves modified and middle-click route navigation to the browser", () => {
    const { container, render, unmount } = renderIntoContainer(
      <DashboardSidebar />
    );
    render();

    const projectsLink = Array.from(container.querySelectorAll("a")).find(
      (link) => link.textContent?.includes("Projects")
    );
    expect(projectsLink).toBeInstanceOf(HTMLAnchorElement);

    const clickOptions: MouseEventInit[] = [
      { ctrlKey: true },
      { metaKey: true },
      { shiftKey: true },
      { altKey: true },
      { button: 1 },
    ];

    for (const options of clickOptions) {
      const event = new MouseEvent("click", {
        bubbles: true,
        cancelable: true,
        button: 0,
        ...options,
      });
      projectsLink?.dispatchEvent(event);

      expect(event.defaultPrevented).toBe(false);
    }

    expect(mocks.push).not.toHaveBeenCalled();

    unmount();
  });
});
