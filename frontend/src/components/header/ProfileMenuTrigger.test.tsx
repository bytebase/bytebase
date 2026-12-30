import { within } from "@testing-library/react";
import type { ComponentProps, ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router";
import { getLayerRoot } from "@/components/ui/layer";
import { BASIC_WORKSPACE_PERMISSIONS } from "@/types/iam";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  logout: vi.fn(),
  workspaces: [] as {name:string;title:string}[],
  permissions: new Set<string>(),
  uploadLicense: vi.fn(),
  emitStorageChangedEvent: vi.fn(),
  push: vi.fn(),
  resolve: vi.fn(({ name }: { name: string }) => ({
    fullPath: `/${name}`,
    href: `/${name}`,
  })),
  currentRoute: {
    name: "sql-editor.home",
    fullPath: "/sql-editor",
    params: {},
    query: {},
  },
  resumeQuickstart: vi.fn(),
  captureMetric: vi.fn(),
  scenarioId: "query-data" as string | undefined,
  workspaceUsage: undefined as string | undefined,
  introState: {} as Record<string, boolean>,
  hideQuickStart: false,
  canReadSetupResources: true,
  userCountInIam: 1,
  isDev: false,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    init: vi.fn(),
    type: "3rdParty",
  },
  useTranslation: () => ({
    i18n: {
      language: "en-US",
    },
    t: (key: string) =>
      ({
        "common.language": "Language",
        "common.license": "License",
        "issue.my-issues": "My Issues",
        "workspace-setup-guide.getting-started": "Getting started",
        "common.logout": "Logout",
        "settings.general.workspace.default-landing-page.go-to-sql-editor":
          "Go to SQL Editor",
        "subscription.plan.free.title": "Free",
        "subscription.plan.legacy-team.title": "Team (legacy)",
        "subscription.plan.enterprise.title": "Enterprise",
      })[key] ?? key,
  }),
}));

vi.mock("@/components/UserAvatar", () => ({
  UserAvatar: () => <div data-testid="user-avatar" />,
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children: ReactElement[] }) => (
    <div>{children}</div>
  ),
  DropdownMenuTrigger: ({ children }: { children: ReactElement }) => (
    <div>{children}</div>
  ),
  DropdownMenuContent: ({
    children,
    className,
  }: {
    children: ReactElement[];
    className?: string;
  }) => (
    <div data-testid="profile-menu-content" className={className}>
      {children}
    </div>
  ),
  DropdownMenuItem: ({
    render,
    ...props
  }: ComponentProps<"button"> & { render?: ReactElement }) =>
    render ?? <button type="button" {...props} />,
  DropdownMenuSeparator: () => <div />,
  DropdownMenuSubmenu: ({ children }: { children: ReactElement[] }) => (
    <div>{children}</div>
  ),
  DropdownMenuSubmenuTrigger: ({
    children,
  }: {
    children: ReactElement | ReactElement[] | string;
  }) => <div>{children}</div>,
  DropdownMenuSubmenuContent: ({ children }: { children: ReactElement[] }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/header/VersionMenuItem", () => ({
  VersionMenuItem: () => <div data-testid="version-item" />,
}));

vi.mock("./common", () => ({
  HEADER_LANGUAGE_OPTIONS: [{ label: "English", value: "en-US" }],
  setAppLocale: mocks.emitStorageChangedEvent,
}));

vi.mock("@/app/router", () => ({
  router: {
    push: mocks.push,
    resolve: mocks.resolve,
  },
  useCurrentRoute: () => mocks.currentRoute,
  useNavigate: () => ({
    push: mocks.push,
    resolve: mocks.resolve,
  }),
  isSqlEditorRouteName: (name?: string) => name?.startsWith("sql-editor"),
  AUTH_SIGNIN_MODULE: "auth.signin",
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
  WORKSPACE_ROUTE_MY_ISSUES: "workspace.my-issues",
  ACCOUNT_ROUTE: "account",
  SQL_EDITOR_DATABASE_MODULE: "sql-editor.database",
  SQL_EDITOR_HOME_MODULE: "sql-editor.home",
  SQL_EDITOR_PROJECT_MODULE: "sql-editor.project",
}));

vi.mock("@/hooks/useAppState", () => ({
  useOptionalCurrentUser: () => ({
    title: "Alice",
    email: "alice@example.com",
  }),
  useSubscription: () => ({
    subscription: { plan: PlanType.FREE },
    uploadLicense: mocks.uploadLicense,
  }),
  useWorkspaceList: () => mocks.workspaces,
  useWorkspace: () => ({
    name: "workspaces/one",
    title: "One",
    logo: "",
  }),
  useAppFeature: () => mocks.hideQuickStart,
  useWorkspaceSetupGuideResume: () => mocks.resumeQuickstart,
  useIntroStateByKey: (key: string) => mocks.introState[key] ?? false,
}));

vi.mock("@/app/analytics/provider", () => ({
  behaviorAnalytics: {
    captureMetric: mocks.captureMetric,
  },
}));

vi.mock("@/modules/workspace-setup-guide/selection", () => ({
  readGuideWorkspaceUsage: () => mocks.workspaceUsage,
  readSelectedGuideScenarioId: () => mocks.scenarioId,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: unknown) => unknown) =>
      selector({
        hasWorkspacePermission: (name:string)=>mocks.permissions.has(name),
        workspaceSetupGuideEnabled: (allowMultipleMembers = false) =>
          !mocks.hideQuickStart &&
          mocks.canReadSetupResources &&
          (mocks.userCountInIam === 1 || allowMultipleMembers),
      }),
    {
      getState: () => ({
        logout: mocks.logout,
      }),
    }
  ),
}));

vi.mock("@/utils/util", () => ({
  isDev: () => mocks.isDev,
}));

let ProfileMenuTrigger: typeof import("./ProfileMenuTrigger").ProfileMenuTrigger;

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
  mocks.permissions = new Set(BASIC_WORKSPACE_PERMISSIONS);
  mocks.hideQuickStart = false;
  mocks.canReadSetupResources = true;
  mocks.userCountInIam = 1;
  mocks.isDev = false;
  mocks.scenarioId = "query-data";
  mocks.workspaceUsage = undefined;
  mocks.introState = {};
  mocks.currentRoute.name = "sql-editor.home";
  window.open = vi.fn();
  ({ ProfileMenuTrigger } = await import("./ProfileMenuTrigger"));
});

describe("ProfileMenuTrigger", () => {
  test.each([null, "Alice", "alice@example.com"])(
    "shows the profile tooltip only for overflow (truncated line: %s)",
    async (truncated) => {
      const { container, render, unmount } = renderIntoContainer(
        <ProfileMenuTrigger />
      );
      render();
      const menu = within(container);
      for (const text of ["Alice", "alice@example.com"]) {
        Object.defineProperties(menu.getByText(text), {
          clientWidth: { value: 180 },
          scrollWidth: { value: text === truncated ? 200 : 180 },
        });
      }
      const profile = menu.getByRole("button", { name: /Alice/ });
      await act(async () => profile.focus());

      const overlay = getLayerRoot("overlay");
      if (truncated) {
        const tooltip = overlay.querySelector('[data-side="left"]');
        expect(tooltip).toHaveTextContent("Alice");
        expect(tooltip).toHaveTextContent("alice@example.com");
      } else {
        expect(overlay).toBeEmptyDOMElement();
      }
      act(() => profile.click());
      expect(mocks.push).toHaveBeenCalledWith({ name: "account" });
      unmount();
    }
  );

  test("only exposes allowed workspace actions and switches through the account menu", () => {
    mocks.workspaces=[{name:"workspaces/one",title:"One"},{name:"workspaces/two",title:"Two"}];
    mocks.permissions.add("bb.instances.list");
    mocks.permissions.add("bb.settings.getWorkspaceProfile");
    const change=vi.fn();
    const view=renderIntoContainer(<ProfileMenuTrigger sidebar onSwitchWorkspace={change}/>);
    try {
      view.render();
      const menu=within(view.container);
      expect(menu.queryByText("project.picker.workspace-instances")).toBeNull();
      expect(menu.queryByText("common.workspace-settings")).toBeNull();
      act(()=>menu.getByRole("button", {name:"common.switch-workspace"}).click());
      expect(view.container.querySelector('[aria-current="true"]')).toHaveTextContent("One");
      act(()=>menu.getByText("common.back").click());
      expect(change).not.toHaveBeenCalled();
      act(()=>menu.getByRole("button", {name:"common.switch-workspace"}).click());
      act(()=>menu.getByText("Two").click());
      expect(change).toHaveBeenCalledWith("workspaces/two",expect.anything());
    } finally {
      view.unmount();
      mocks.workspaces=[];
      mocks.permissions.clear();
    }
  });

  test.each([
    ["workspace.project.detail", true, true],
    ["workspace.project.detail", false, false],
    ["setting.workspace.general", true, true],
    [WORKSPACE_ROUTE_LANDING, true, false],
    ["sql-editor.home", false, false],
  ] as const)("links the current workspace on %s with basic access %s: %s", (route, permitted, linked) => {
    mocks.currentRoute.name = route;
    if (!permitted) mocks.permissions.delete("bb.settings.getWorkspaceProfile");
    const view = renderIntoContainer(<ProfileMenuTrigger sidebar />);
    try {
      view.render();
      const menu = within(within(view.container).getByTestId("profile-menu-content"));
      expect(menu.getByText("common.current-workspace")).toBeInTheDocument();
      expect(menu.getByText("Free")).toBeInTheDocument();
      expect(menu.getByText("One")).toBeInTheDocument();
      expect(menu.queryByText("common.workspace-home")).toBeNull();
      expect(menu.queryByText("common.workspace-settings")).toBeNull();
      expect(menu.queryByText("project.picker.workspace-instances")).toBeNull();
      const home = menu.queryByRole("link", {name: "One"});
      if (!linked) {
        expect(home).toBeNull();
        return;
      }
      expect(home).toHaveAttribute("href", `/${WORKSPACE_ROUTE_LANDING}`);
      expect(home).not.toHaveAttribute("target");
      expect(home).toHaveAccessibleDescription("common.workspace-home");
      act(() => home!.click());
      expect(mocks.push).toHaveBeenCalledWith({name: WORKSPACE_ROUTE_LANDING});
      expect(window.open).not.toHaveBeenCalled();
    } finally {
      view.unmount();
    }
  });

  test("offers My Issues in the profile menu for both dashboard and SQL Editor", () => {
    localStorage.clear();
    mocks.currentRoute.name = WORKSPACE_ROUTE_MY_ISSUES;
    const dashboardView = renderIntoContainer(<ProfileMenuTrigger sidebar />);
    try {
      dashboardView.render();
      const menu = within(
        within(dashboardView.container).getByTestId("profile-menu-content")
      );
      const myIssues = menu.getByRole("link", { name: "My Issues" });
      expect(myIssues).toHaveAttribute("href", `/${WORKSPACE_ROUTE_MY_ISSUES}`);
      expect(myIssues).not.toHaveAttribute("target");
      act(() => myIssues.click());
      expect(mocks.push).toHaveBeenCalledWith(
        { name: WORKSPACE_ROUTE_MY_ISSUES },
        expect.objectContaining({
          state: { sidebarPath: `/${WORKSPACE_ROUTE_MY_ISSUES}` },
        })
      );
      expect(localStorage.getItem("bb.components.MY_ISSUES.id")).not.toBeNull();
    } finally {
      dashboardView.unmount();
    }

    mocks.currentRoute.name = "sql-editor.home";
    const editorView = renderIntoContainer(<ProfileMenuTrigger />);
    try {
      editorView.render();
      const menu = within(
        within(editorView.container).getByTestId("profile-menu-content")
      );
      const myIssues = menu.getByRole("link", { name: "My Issues" });
      expect(myIssues).toHaveAttribute("href", `/${WORKSPACE_ROUTE_MY_ISSUES}`);
      expect(myIssues).toHaveAttribute("target", "_blank");
      expect(myIssues).toHaveAttribute("rel", "noopener noreferrer");
      expect(myIssues).toHaveAccessibleDescription("sql-editor.open-in-new-tab");
    } finally {
      editorView.unmount();
    }
  });

  test("keeps Free-plan help reachable from the sidebar account", () => {
    mocks.currentRoute.name = "workspace.landing";
    const view = renderIntoContainer(<ProfileMenuTrigger sidebar />);
    view.render();
    const help = within(view.container).getByText("common.want-help");
    act(() => help.click());
    expect(window.open).toHaveBeenCalledWith(
      "https://docs.bytebase.com/faq#how-to-reach-us",
      "_blank",
      "noopener,noreferrer"
    );
    view.unmount();
  });

  test("keeps editor account actions scrollable on short desktop viewports", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    const content = container.querySelector(
      "[data-testid='profile-menu-content']"
    );
    expect(content?.className).toContain("max-h-[var(--available-height)]");
    expect(content?.className).toContain("overflow-y-auto");

    unmount();
  });

  test("supports locale changes, workspace toggle, and logout", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    const englishButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("English")
    );
    act(() => {
      englishButton?.click();
    });
    expect(mocks.emitStorageChangedEvent).toHaveBeenCalled();

    const workspaceButton = within(container).getByRole("link", {name:"One"});
    expect(container.textContent).not.toContain("Go to workspace");
    expect(workspaceButton).toHaveAttribute("href", `/${WORKSPACE_ROUTE_LANDING}`);
    expect(workspaceButton).toHaveAttribute("target","_blank");
    expect(workspaceButton).toHaveAttribute("rel","noopener noreferrer");
    expect(workspaceButton).toHaveAccessibleDescription("sql-editor.open-in-new-tab");

    const logoutButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("Logout")
    );
    act(() => {
      logoutButton?.click();
    });
    expect(mocks.logout).toHaveBeenCalled();

    unmount();
  });

  test("renders the shared SQL Editor link outside SQL Editor", () => {
    mocks.currentRoute.name = "workspace.landing";
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    const sqlEditorLink = within(container).getByRole("link", {
      name: "Go to SQL Editor",
    });
    expect(sqlEditorLink).toHaveAttribute("target", "_blank");

    unmount();
  });

  test("hides getting started when the app feature disables it", () => {
    mocks.hideQuickStart = true;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    expect(container.textContent).not.toContain("Getting started");
    unmount();
  });

  test("records a selected guide opening", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    const gettingStartedButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent === "Getting started");
    expect(gettingStartedButton).not.toBeUndefined();
    act(() => gettingStartedButton?.click());
    expect(mocks.resumeQuickstart).toHaveBeenCalledTimes(1);
    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "workspace setup guide opened",
      properties: {
        journey: "query-data",
        scenario: "query-data",
        collaboration_type: "unselected",
      },
    });
    unmount();
  });

  test("records a generic guide opening", () => {
    mocks.scenarioId = undefined;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    const gettingStartedButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent === "Getting started");
    act(() => gettingStartedButton?.click());
    expect(mocks.resumeQuickstart).toHaveBeenCalledTimes(1);
    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "workspace setup guide opened",
      properties: {
        journey: "workspace-setup",
        scenario: "unselected",
        collaboration_type: "unselected",
      },
    });
    unmount();
  });

  test.each([0, 2])("hides getting started for IAM user count %s", (count) => {
    mocks.userCountInIam = count;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    expect(container.textContent).not.toContain("Getting started");
    unmount();
  });

  test("keeps the original admin's unfinished team guide resumable", () => {
    mocks.userCountInIam = 2;
    mocks.workspaceUsage = "team";
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    expect(container.textContent).toContain("Getting started");
    unmount();
  });

  test("ends the multi-member exception after completion acknowledgment", () => {
    mocks.userCountInIam = 2;
    mocks.workspaceUsage = "team";
    mocks.introState["workspace-setup-guide.completed.query-data"] = true;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    expect(container.textContent).not.toContain("Getting started");
    unmount();
  });

  test("does not give an invited member the local team exception", () => {
    mocks.userCountInIam = 2;
    mocks.workspaceUsage = undefined;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    expect(container.textContent).not.toContain("Getting started");
    unmount();
  });

  test("hides getting started without setup resource permissions", () => {
    mocks.canReadSetupResources = false;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    expect(container.textContent).not.toContain("Getting started");
    unmount();
  });

  test("uploads a development license from the dev license menu", () => {
    mocks.isDev = true;
    const { container, render, unmount } = renderIntoContainer(
      <ProfileMenuTrigger size="medium" link />
    );

    render();

    const teamButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("Team")
    );
    expect(teamButton).not.toBeUndefined();
    act(() => {
      teamButton?.click();
    });

    expect(mocks.uploadLicense).toHaveBeenCalledTimes(1);
    unmount();
  });
});
