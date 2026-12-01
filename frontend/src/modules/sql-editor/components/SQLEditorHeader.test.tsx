import type { ReactElement, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

type TestRoute = {
  name: string;
  query: Record<string, unknown>;
  fullPath?: string;
  params?: Record<string, string>;
};
type TestGuard = (
  to: TestRoute,
  from: TestRoute,
  next: () => void,
  options?: { historyAction: string }
) => void;

const overlay = vi.hoisted(() => vi.fn());
vi.mock("@/modules/sql-editor/hooks/useSqlEditorAgentOverlay", () => ({
  useSqlEditorAgentOverlay: overlay,
}));

const mocks = vi.hoisted(() => ({
  breadcrumbProps: undefined as
    | {
        projectId?: string;
        currentProjectName?: string;
        projectSwitchExcludeDefaultProject?: boolean;
        onBeforeSwitchWorkspace?: () => boolean;
        onSelectWorkspace?: (
          workspaceName: string,
          event: { ctrlKey?: boolean; metaKey?: boolean }
        ) => void;
        onSelectProject?: (
          project: { name: string },
          event: { ctrlKey?: boolean; metaKey?: boolean }
        ) => void;
      }
    | undefined,
  maybeSwitchProject: vi.fn().mockResolvedValue(undefined),
  record: vi.fn(),
  switchWorkspace: vi.fn().mockResolvedValue(undefined),
  assignLocation: vi.fn(),
  push: vi.fn(),
  setRecentProject: vi.fn(),
  loadWorkspacePermissionState: vi.fn().mockResolvedValue(undefined),
  hasProjectPermission: vi.fn(),
  allowAccessDefaultProject: true,
  defaultProjectName: "projects/default",
  openTmpTabList: [] as Array<{ id: string }>,
  tabsById: new Map<
    string,
    {
      status: "CLEAN" | "DIRTY" | "SAVING";
      statement?: string;
      savedQuery?: string;
    }
  >(),
  themeDark: true,
  resolve: vi.fn(
    ({
      params,
    }: {
      name: string;
      params?: { project?: string };
    }) => ({
      fullPath: params?.project
        ? `/sql-editor/projects/${params.project}`
        : "/sql-editor",
    })
  ),
  project: "projects/recent-project",
  projectContextReady: true,
  localRevision: 0,
  workspaceName: "workspaces/default",
  userName: "users/actor",
  routeGuards: new Set<TestGuard>(),
  beforeEach: vi.fn(),
  route: {
    name: "sql-editor.project",
    query: {},
  } as TestRoute,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) =>
      ({
        "sql-editor.self": "SQL Editor",
        "sql-editor.landing.workspace": "Workspace",
        "sql-editor.tab.unsaved-changes": "You have unsaved changes.",
      })[key] ?? key,
  }),
}));

vi.mock("@/app/router", () => ({
  SQL_EDITOR_HOME_MODULE: "sql-editor.home",
  SQL_EDITOR_PROJECT_MODULE: "sql-editor.project",
  SQL_EDITOR_DATABASE_MODULE: "sql-editor.database",
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
  useNavigate: () => ({
    push: mocks.push,
    resolve: mocks.resolve,
  }),
  useCurrentRoute: () => mocks.route,
  router: {
    currentRoute: { get value() { return mocks.route; } },
    beforeEach: mocks.beforeEach,
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useRecentVisit: () => ({
    record: mocks.record,
  }),
  useSwitchWorkspace: () => mocks.switchWorkspace,
  useWorkspace: () => ({
    name: "workspaces/default",
  }),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign((
    selector: (state: {
      serverInfo: { defaultProject: string };
      setRecentProject: typeof mocks.setRecentProject;
      loadWorkspacePermissionState: typeof mocks.loadWorkspacePermissionState;
      hasProjectPermission: typeof mocks.hasProjectPermission;
    }) => unknown
  ) =>
    selector({
      serverInfo: { defaultProject: mocks.defaultProjectName },
      setRecentProject: mocks.setRecentProject,
      loadWorkspacePermissionState: mocks.loadWorkspacePermissionState,
      hasProjectPermission: mocks.hasProjectPermission,
    }), {
      getState: () => ({
        serverInfo: { workspace: mocks.workspaceName },
        currentUser: {
          name: mocks.userName,
          email: "actor@example.com",
          workspace: mocks.workspaceName,
        },
      }),
    }),
}));

vi.mock("@/types/v1/project", () => ({
  defaultProject: (name: string) => ({
    name,
    title: "Default project",
  }),
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: (
    selector: (state: {
      maybeSwitchProject: typeof mocks.maybeSwitchProject;
    }) => unknown
  ) =>
    selector({
      maybeSwitchProject: mocks.maybeSwitchProject,
    }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => ({
    project: mocks.project,
    projectContextReady: mocks.projectContextReady,
  }),
  useSQLEditorEditorState: (
    selector: (state: { project: string; projectContextReady: boolean }) => unknown
  ) =>
    selector({
      project: mocks.project,
      projectContextReady: mocks.projectContextReady,
    }),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => ({
    openTmpTabList: mocks.openTmpTabList,
    tabsById: mocks.tabsById,
    localRevision: mocks.localRevision,
  }),
}));

vi.mock("@/modules/sql-editor/components/theme/SQLEditorThemeScope", () => ({
  useSQLEditorTheme: () => ({
    id: mocks.themeDark ? "dark" : "light",
  }),
}));

vi.mock("@/modules/sql-editor/components/theme/derive", () => ({
  isDarkTheme: () => mocks.themeDark,
}));

vi.mock("@/components/BytebaseLogo", () => ({
  BytebaseLogo: ({
    redirect,
    builtinTheme,
  }: {
    redirect?: string;
    builtinTheme?: string;
    className?: string;
  }) => (
    <div
      data-testid="sql-editor-logo"
      data-redirect={redirect}
      data-builtin-theme={builtinTheme}
    />
  ),
}));

vi.mock("@/components/header/HeaderBreadcrumb", () => ({
  HeaderBreadcrumb: (props: NonNullable<typeof mocks.breadcrumbProps>) => {
    mocks.breadcrumbProps = props;
    return (
      <div
        data-testid="sql-editor-breadcrumb"
        data-project-id={props.projectId}
        data-current-project-name={props.currentProjectName}
      />
    );
  },
}));

vi.mock("@/components/header/ProfileMenuTrigger", () => ({
  ProfileMenuTrigger: ({
    children,
    onOpenChange,
  }: {
    children?: ReactNode;
    onOpenChange?: (open: boolean) => void;
    size?: string;
    link?: boolean;
  }) => <button type="button" data-testid="sql-editor-profile" onClick={() => onOpenChange?.(true)}>{children}</button>,
}));

let SQLEditorHeader: typeof import("./SQLEditorHeader").SQLEditorHeader;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.breadcrumbProps = undefined;
  mocks.project = "projects/recent-project";
  mocks.projectContextReady = true;
  mocks.route = {
    name: "sql-editor.project",
    fullPath: "/sql-editor/projects/recent-project",
    params: { project: "recent-project" },
    query: {},
  };
  mocks.localRevision = 0;
  mocks.workspaceName = "workspaces/default";
  mocks.userName = "users/actor";
  mocks.routeGuards.clear();
  mocks.beforeEach.mockImplementation((guard: TestGuard) => {
    mocks.routeGuards.add(guard);
    return () => mocks.routeGuards.delete(guard);
  });
  mocks.push.mockImplementation((target: { fullPath: string }) => {
    const nextRoute = {
      name: target.fullPath === "/sql-editor" ? "sql-editor.home" : "sql-editor.project",
      fullPath: target.fullPath,
      query: {},
      params: {},
    };
    for (const guard of mocks.routeGuards) {
      guard(nextRoute, mocks.route, () => {}, { historyAction: "PUSH" });
    }
    mocks.route = nextRoute;
  });
  mocks.allowAccessDefaultProject = true;
  mocks.defaultProjectName = "projects/default";
  mocks.openTmpTabList = [];
  mocks.tabsById = new Map();
  mocks.hasProjectPermission.mockImplementation(
    () => mocks.allowAccessDefaultProject
  );
  mocks.maybeSwitchProject.mockImplementation(async (projectName: string, isCurrent?: () => boolean) => {
    if (isCurrent && !isCurrent()) return;
    mocks.project = projectName;
    return projectName;
  });
  mocks.loadWorkspacePermissionState.mockResolvedValue(undefined);
  mocks.themeDark = true;
  window.alert = vi.fn();
  window.open = vi.fn();
  Object.defineProperty(globalThis, "location", {
    writable: true,
    value: { ...globalThis.location, assign: mocks.assignLocation },
  });
  ({ SQLEditorHeader } = await import("./SQLEditorHeader"));
});

describe("SQLEditorHeader", () => {
  test("renders logo, breadcrumb, and profile dropdown", () => {
    const { container, render, unmount } = renderIntoContainer(
      <SQLEditorHeader />
    );
    render();

    const logo = container.querySelector("[data-testid='sql-editor-logo']");
    expect(logo?.getAttribute("data-redirect")).toBeNull();
    expect(logo?.getAttribute("data-builtin-theme")).toBe("dark");
    expect(
      container.querySelector("[data-testid='sql-editor-breadcrumb']")
    ).not.toBeNull();
    expect(
      container.querySelector("[data-testid='sql-editor-profile']")
    ).not.toBeNull();
    expect(mocks.breadcrumbProps?.projectId).toBe("recent-project");
    expect(overlay).toHaveBeenLastCalledWith(false);
    act(() => container.querySelector<HTMLButtonElement>("[data-testid='sql-editor-profile']")?.click());
    expect(overlay).toHaveBeenLastCalledWith(true);
    expect(mocks.breadcrumbProps?.currentProjectName).toBe(
      "projects/recent-project"
    );
    expect(mocks.breadcrumbProps?.projectSwitchExcludeDefaultProject).toBe(
      false
    );
    expect(mocks.loadWorkspacePermissionState).toHaveBeenCalled();
    expect(mocks.breadcrumbProps?.onBeforeSwitchWorkspace?.()).toBe(true);
    expect(mocks.breadcrumbProps?.onSelectWorkspace).toEqual(expect.any(Function));
    expect(window.alert).not.toHaveBeenCalled();

    unmount();
  });

  test("alerts and blocks workspace switching when SQL Editor has dirty tabs", () => {
    mocks.openTmpTabList = [{ id: "tab-1" }];
    mocks.tabsById = new Map([["tab-1", { status: "DIRTY" }]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    expect(mocks.breadcrumbProps?.onBeforeSwitchWorkspace?.()).toBe(false);
    expect(window.alert).toHaveBeenCalledWith("You have unsaved changes.");

    unmount();
  });

  test("excludes the default project when SQL Editor cannot access it", () => {
    mocks.allowAccessDefaultProject = false;
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    expect(mocks.breadcrumbProps?.projectSwitchExcludeDefaultProject).toBe(true);

    unmount();
  });

  test("switches the SQL Editor project from the breadcrumb switcher", async () => {
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    await act(async () => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/other-project" },
        { ctrlKey: false, metaKey: false }
      );
    });

    expect(mocks.resolve).toHaveBeenCalledWith({
      name: "sql-editor.project",
      params: { project: "other-project" },
    });
    expect(mocks.record).toHaveBeenCalledWith(
      "/sql-editor/projects/other-project"
    );
    expect(mocks.setRecentProject).toHaveBeenCalledWith(
      "projects/other-project"
    );
    expect(mocks.maybeSwitchProject).toHaveBeenCalledWith(
      "projects/other-project",
      expect.any(Function)
    );
    expect(mocks.push).toHaveBeenCalledWith({
      fullPath: "/sql-editor/projects/other-project",
    });
    expect(window.open).not.toHaveBeenCalled();

    unmount();
  });

  test("navigates to the SQL Editor project route when clicking the current project", async () => {
    mocks.openTmpTabList = [{ id: "tab-1" }];
    mocks.tabsById = new Map([["tab-1", { status: "DIRTY" }]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    await act(async () => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/recent-project" },
        { ctrlKey: false, metaKey: false }
      );
    });

    expect(mocks.record).toHaveBeenCalledWith(
      "/sql-editor/projects/recent-project"
    );
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.push).toHaveBeenCalledWith({
      fullPath: "/sql-editor/projects/recent-project",
    });
    expect(window.open).not.toHaveBeenCalled();

    unmount();
  });

  test("opens workspace Home without changing the retained editor session", () => {
    const draft = {
      status: "DIRTY" as const,
      statement: "SELECT 42;",
      savedQuery: "",
    };
    mocks.openTmpTabList = [{ id: "tab-1" }];
    mocks.tabsById = new Map([["tab-1", draft]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    act(() => {
      mocks.breadcrumbProps?.onSelectWorkspace?.("workspaces/default", {
        ctrlKey: false,
        metaKey: false,
      });
    });

    expect(mocks.resolve).toHaveBeenCalledWith({ name: "sql-editor.home" });
    expect(mocks.record).toHaveBeenCalledWith("/sql-editor");
    expect(mocks.push).toHaveBeenCalledWith({ fullPath: "/sql-editor" });
    expect(mocks.switchWorkspace).not.toHaveBeenCalled();
    expect(mocks.assignLocation).not.toHaveBeenCalled();
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.project).toBe("projects/recent-project");
    expect(mocks.openTmpTabList).toEqual([{ id: "tab-1" }]);
    expect(mocks.tabsById.get("tab-1")).toEqual(draft);
    expect(window.alert).not.toHaveBeenCalled();

    unmount();
  });

  test("keeps a compact accessible Workspace Home control available below the desktop breakpoint", () => {
    const { container, render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    const button = within(container).getByRole("button", { name: "Workspace" });
    expect(button.textContent).toBe("");
    expect(button.querySelector("svg")).not.toBeNull();
    expect(button.classList.contains("shrink-0")).toBe(true);
    expect(button.parentElement?.classList.contains("md:hidden")).toBe(true);
    expect(button.parentElement?.classList.contains("shrink-0")).toBe(true);
    unmount();
  });

  test.each(["none", "ctrlKey", "metaKey"] as const)(
    "opens Workspace Home from its mobile control with %s without changing retained SQL",
    (modifier) => {
      const draft = {
        status: "DIRTY" as const,
        statement: "SELECT 42;",
        savedQuery: "",
      };
      mocks.openTmpTabList = [{ id: "tab-1" }];
      mocks.tabsById = new Map([["tab-1", draft]]);
      const { container, render, unmount } = renderIntoContainer(<SQLEditorHeader />);
      render();
      const button = within(container).getByRole("button", { name: "Workspace" });
      act(() => {
        button.dispatchEvent(new MouseEvent("click", {
          bubbles: true,
          ...(modifier === "none" ? {} : { [modifier]: true }),
        }));
      });
      expect(mocks.record).toHaveBeenCalledWith("/sql-editor");
      if (modifier === "none") {
        expect(mocks.push).toHaveBeenCalledWith({ fullPath: "/sql-editor" });
        expect(window.open).not.toHaveBeenCalled();
      } else {
        expect(window.open).toHaveBeenCalledWith("/sql-editor", "_blank");
        expect(mocks.push).not.toHaveBeenCalled();
      }
      expect(mocks.switchWorkspace).not.toHaveBeenCalled();
      expect(mocks.assignLocation).not.toHaveBeenCalled();
      expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
      expect(mocks.project).toBe("projects/recent-project");
      expect(mocks.openTmpTabList).toEqual([{ id: "tab-1" }]);
      expect(mocks.tabsById.get("tab-1")).toEqual(draft);
      expect(window.alert).not.toHaveBeenCalled();
      unmount();
    }
  );

  test.each(["ctrlKey", "metaKey"] as const)(
    "opens workspace Home in a new tab with %s",
    (modifier) => {
      const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
      render();
      act(() => {
        mocks.breadcrumbProps?.onSelectWorkspace?.("workspaces/default", {
          [modifier]: true,
        });
      });
      expect(mocks.record).toHaveBeenCalledWith("/sql-editor");
      expect(window.open).toHaveBeenCalledWith("/sql-editor", "_blank");
      expect(mocks.push).not.toHaveBeenCalled();
      expect(mocks.switchWorkspace).not.toHaveBeenCalled();
      expect(mocks.assignLocation).not.toHaveBeenCalled();
      unmount();
    }
  );

  test("displays no selected project on workspace Home while retaining the editor project", () => {
    mocks.route = { name: "sql-editor.home", query: {} };
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    expect(mocks.breadcrumbProps?.projectId).toBeUndefined();
    expect(mocks.breadcrumbProps?.currentProjectName).toBe("");
    expect(mocks.project).toBe("projects/recent-project");
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    unmount();
  });

  test("does not hide an explicitly selected project on the legacy Home route", () => {
    mocks.route = {
      name: "sql-editor.home",
      query: { project: "recent-project" },
    };
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    expect(mocks.breadcrumbProps?.projectId).toBe("recent-project");
    expect(mocks.breadcrumbProps?.currentProjectName).toBe(
      "projects/recent-project"
    );
    unmount();
  });

  test("blocks a different project while preserving a dirty SQL session", async () => {
    const draft = {
      status: "DIRTY" as const,
      statement: "SELECT 42;",
      savedQuery: "",
    };
    mocks.openTmpTabList = [{ id: "tab-1" }];
    mocks.tabsById = new Map([["tab-1", draft]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    await act(async () => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/other-project" },
        {}
      );
    });
    expect(window.alert).toHaveBeenCalledWith("You have unsaved changes.");
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.project).toBe("projects/recent-project");
    expect(mocks.openTmpTabList).toEqual([{ id: "tab-1" }]);
    expect(mocks.tabsById.get("tab-1")).toEqual(draft);
    unmount();
  });

  test("does not record a project choice that cannot be admitted", async () => {
    mocks.maybeSwitchProject.mockResolvedValueOnce(undefined);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    await act(async () => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/other-project" },
        {}
      );
    });
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
    unmount();
  });

  test("does not reclaim workspace Home when project admission finishes after navigation", async () => {
    let finishAdmission!: () => void;
    const pending = new Promise<void>((resolve) => { finishAdmission = resolve; });
    mocks.maybeSwitchProject.mockImplementationOnce(async (project: string, isCurrent?: () => boolean) => {
      await pending;
      if (isCurrent && !isCurrent()) return;
      mocks.project = project;
      return project;
    });
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    act(() => {
      mocks.breadcrumbProps?.onSelectProject?.({ name: "projects/other-project" }, {});
      mocks.breadcrumbProps?.onSelectWorkspace?.("workspaces/default", {});
    });
    await act(async () => { finishAdmission(); await pending; });
    expect(mocks.project).toBe("projects/recent-project");
    expect(mocks.record).toHaveBeenCalledTimes(1);
    expect(mocks.record).toHaveBeenCalledWith("/sql-editor");
    expect(mocks.push).toHaveBeenCalledTimes(1);
    expect(mocks.push).toHaveBeenCalledWith({ fullPath: "/sql-editor" });
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.routeGuards.size).toBe(0);
    unmount();
  });

  test("cancels project admission as soon as a different workspace is selected", async () => {
    let finishAdmission!: () => void;
    const pending = new Promise<void>((resolve) => { finishAdmission = resolve; });
    mocks.maybeSwitchProject.mockImplementationOnce(async (project: string, isCurrent?: () => boolean) => {
      await pending;
      if (isCurrent && !isCurrent()) return;
      mocks.project = project;
      return project;
    });
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    act(() => {
      mocks.breadcrumbProps?.onSelectProject?.({ name: "projects/other-project" }, {});
      mocks.breadcrumbProps?.onSelectWorkspace?.("workspaces/other", {});
    });
    await act(async () => { finishAdmission(); await pending; });
    expect(mocks.project).toBe("projects/recent-project");
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.assignLocation).toHaveBeenCalledWith("/sql-editor");
    expect(mocks.routeGuards.size).toBe(0);
    unmount();
  });

  test("allows only the admitted project's automatic route sync to retain navigation ownership", async () => {
    mocks.maybeSwitchProject.mockImplementationOnce(async (project: string, isCurrent?: () => boolean) => {
      if (isCurrent && !isCurrent()) return;
      mocks.project = project;
      const nextRoute = {
        name: "sql-editor.project",
        fullPath: "/sql-editor/projects/other-project",
        params: { project: "other-project" },
        query: {},
      };
      for (const guard of mocks.routeGuards) {
        guard(nextRoute, mocks.route, () => {}, { historyAction: "REPLACE" });
      }
      mocks.route = nextRoute;
      return project;
    });
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    await act(async () => {
      mocks.breadcrumbProps?.onSelectProject?.({ name: "projects/other-project" }, {});
    });
    expect(mocks.record).toHaveBeenCalledWith("/sql-editor/projects/other-project");
    expect(mocks.push).toHaveBeenCalledWith({ fullPath: "/sql-editor/projects/other-project" });
    expect(mocks.routeGuards.size).toBe(0);
    unmount();
  });

  test.each(["revision", "actor", "workspace", "project", "same-path navigation", "target replace before admission", "unmount"] as const)(
    "does not admit or record a stale project choice after %s changes",
    async (change) => {
      let finishAdmission!: () => void;
      const pending = new Promise<void>((resolve) => { finishAdmission = resolve; });
      mocks.maybeSwitchProject.mockImplementationOnce(async (project: string, isCurrent?: () => boolean) => {
        await pending;
        if (isCurrent && !isCurrent()) return;
        mocks.project = project;
        return project;
      });
      const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
      render();
      act(() => {
        mocks.breadcrumbProps?.onSelectProject?.({ name: "projects/other-project" }, {});
      });
      if (change === "revision") mocks.localRevision += 1;
      if (change === "actor") mocks.userName = "users/other-actor";
      if (change === "workspace") mocks.workspaceName = "workspaces/other";
      if (change === "project") mocks.project = "projects/new-session";
      if (change === "same-path navigation") {
        for (const guard of mocks.routeGuards) {
          guard(mocks.route, mocks.route, () => {}, { historyAction: "PUSH" });
        }
      }
      if (change === "target replace before admission") {
        const nextRoute = {
          name: "sql-editor.project",
          fullPath: "/sql-editor/projects/other-project",
          params: { project: "other-project" },
          query: {},
        };
        for (const guard of mocks.routeGuards) {
          guard(nextRoute, mocks.route, () => {}, { historyAction: "REPLACE" });
        }
        mocks.route = nextRoute;
      }
      if (change === "unmount") unmount();
      await act(async () => { finishAdmission(); await pending; });
      expect(mocks.project).not.toBe("projects/other-project");
      expect(mocks.record).not.toHaveBeenCalled();
      expect(mocks.setRecentProject).not.toHaveBeenCalled();
      expect(mocks.push).not.toHaveBeenCalled();
      expect(mocks.routeGuards.size).toBe(0);
      if (change !== "unmount") unmount();
    }
  );

  test("rechecks the draft revision after project admission before recording navigation", async () => {
    let finishAdmission!: () => void;
    const pending = new Promise<void>((resolve) => { finishAdmission = resolve; });
    mocks.maybeSwitchProject.mockImplementationOnce(async (project: string, isCurrent?: () => boolean) => {
      if (isCurrent && !isCurrent()) return;
      mocks.project = project;
      await pending;
      return project;
    });
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    act(() => {
      mocks.breadcrumbProps?.onSelectProject?.({ name: "projects/other-project" }, {});
    });
    expect(mocks.project).toBe("projects/other-project");
    mocks.localRevision += 1;
    await act(async () => { finishAdmission(); await pending; });
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.routeGuards.size).toBe(0);
    unmount();
  });

  test("blocks a different project when a local SQL statement has no persisted query", async () => {
    const draft = {
      status: "CLEAN" as const,
      statement: "SELECT 42;",
      savedQuery: "",
    };
    mocks.openTmpTabList = [{ id: "local-tab" }];
    mocks.tabsById = new Map([["local-tab", draft]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    await act(async () => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/other-project" },
        {}
      );
    });
    expect(window.alert).toHaveBeenCalledWith("You have unsaved changes.");
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.tabsById.get("local-tab")).toEqual(draft);
    unmount();
  });

  test("keeps SQL Editor when switching workspace", async () => {
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    await act(async () => {
      mocks.breadcrumbProps?.onSelectWorkspace?.("workspaces/other", {
        ctrlKey: false,
        metaKey: false,
      });
    });

    expect(mocks.resolve).toHaveBeenCalledWith({
      name: "sql-editor.home",
    });
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.switchWorkspace).toHaveBeenCalledWith(
      "workspaces/other",
      false,
      true
    );
    expect(mocks.assignLocation).toHaveBeenCalledWith("/sql-editor");
    expect(mocks.push).not.toHaveBeenCalled();

    unmount();
  });

  test("records recent project when opening the SQL Editor project in a new tab", () => {
    mocks.openTmpTabList = [{ id: "dirty-tab" }];
    mocks.tabsById = new Map([["dirty-tab", { status: "DIRTY" }]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    act(() => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/other-project" },
        { ctrlKey: true, metaKey: false }
      );
    });

    expect(mocks.record).toHaveBeenCalledWith(
      "/sql-editor/projects/other-project"
    );
    expect(mocks.setRecentProject).toHaveBeenCalledWith(
      "projects/other-project"
    );
    expect(window.open).toHaveBeenCalledWith(
      "/sql-editor/projects/other-project",
      "_blank"
    );
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(window.alert).not.toHaveBeenCalled();

    unmount();
  });
});
