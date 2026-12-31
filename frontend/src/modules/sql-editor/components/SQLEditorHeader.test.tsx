import type { ReactElement, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { create, type StoreApi, type UseBoundStore } from "zustand";
import type { SQLEditorStoreState } from "../store/types";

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
        onOpenChange?: (open: boolean) => void;
        projectId?: string;
        currentProjectName?: string;
        projectSwitchExcludeDefaultProject?: boolean;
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
  profileSwitch: undefined as ((name:string,event:{ctrlKey:boolean;metaKey:boolean})=>void)|undefined,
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
  replace: vi.fn(),
  fetchProject: vi.fn(async (name: string) => ({ name })),
  loadProjectIamPolicy: vi.fn(async () => undefined),
  initProject: vi.fn(async () => undefined),
  cancelProjectInitialization: vi.fn(),
  actualEditor: undefined as typeof import("../store/editor") | undefined,
  routeStore: undefined as UseBoundStore<StoreApi<TestRoute>> | undefined,
  currentTabId: "",
  route: {
    name: "sql-editor.project",
    query: {},
  } as TestRoute,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => undefined },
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
    replace: mocks.replace,
    resolve: mocks.resolve,
  }),
  useCurrentRoute: () =>
    mocks.routeStore ? mocks.routeStore() : mocks.route,
  router: {
    currentRoute: { get value() { return mocks.route; } },
    beforeEach: mocks.beforeEach,
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useRecentVisit: () => ({
    record: mocks.record,
  }),
  useWorkspaceList: () => [],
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
        fetchProject: mocks.fetchProject,
        loadProjectIamPolicy: mocks.loadProjectIamPolicy,
        serverInfo: { workspace: mocks.workspaceName },
        currentUser: {
          name: mocks.userName,
          email: "actor@example.com",
          workspace: mocks.workspaceName,
        },
      }),
    }),
}));

vi.mock("@/types/v1/project", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/types/v1/project")>()),
  defaultProject: (name: string) => ({
    name,
    title: "Default project",
  }),
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: Object.assign(
    (
      selector: (state: {
        maybeSwitchProject: typeof mocks.maybeSwitchProject;
        setAsidePanelTab: () => void;
      }) => unknown
    ) =>
      selector({
        maybeSwitchProject: mocks.maybeSwitchProject,
        setAsidePanelTab: () => undefined,
      }),
    { getState: () => ({}) }
  ),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () =>
    mocks.actualEditor?.getSQLEditorEditorState() ?? {
      project: mocks.project,
      projectContextReady: mocks.projectContextReady,
    },
  useSQLEditorEditorState: (
    selector: (state: { project: string; projectContextReady: boolean }) => unknown
  ) =>
    mocks.actualEditor
      ? mocks.actualEditor.useSQLEditorEditorState(selector)
      : selector({
          project: mocks.project,
          projectContextReady: mocks.projectContextReady,
        }),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => ({
    openTmpTabList: mocks.openTmpTabList,
    tabsById: mocks.tabsById,
    localRevision: mocks.localRevision,
    currentTabId: mocks.currentTabId,
    initProject: mocks.initProject,
    cancelProjectInitialization: mocks.cancelProjectInitialization,
  }),
  useSQLEditorTabState: (selector: (state: unknown) => unknown) =>
    selector({
      tabsById: mocks.tabsById,
      currentTabId: mocks.currentTabId,
    }),
}));

vi.mock("@/components/ComponentPermissionGuard", () => ({
  PermissionDeniedFallback: () => <span>Denied</span>,
  useComponentPermissionState: () => ({
    missedBasicPermissions: [],
    missedPermissions: [],
    permitted: true,
  }),
  usePermissionDataReady: () => true,
}));
vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: (name: string) => ({ name }),
}));
vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useClampResultRowsLimitToPolicy: () => undefined,
}));
vi.mock("@/modules/sql-editor/legacy/migration", () => ({
  cleanupLegacyPouchDatabases: async () => undefined,
}));
vi.mock("@/modules/sql-editor/model/Sheet", () => ({
  openSavedQueryByName: vi.fn(),
}));
vi.mock("@/lib/sqlEditorConnection", () => ({
  extractSavedQueryConnection: vi.fn(),
}));
vi.mock("./RequestDrawerHost", () => ({
  useRequestDrawerHost: () => ({}),
}));
vi.mock("./SQLEditorHomePage", () => ({
  SQLEditorHomePage: () => <SQLEditorHeader />,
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
    onSwitchWorkspace,
    children,
    onOpenChange,
  }: {
    children?: ReactNode;
    onSwitchWorkspace: typeof mocks.profileSwitch;
    onOpenChange?: (open: boolean) => void;
    size?: string;
    link?: boolean;
  }) => {
    mocks.profileSwitch = (name, event) => {
      onSwitchWorkspace?.(name, event);
      onOpenChange?.(false);
    };
    return <button type="button" data-testid="sql-editor-profile" onClick={() => onOpenChange?.(true)}>{children}</button>;
  },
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
  mocks.actualEditor = undefined;
  mocks.routeStore = undefined;
  mocks.currentTabId = "";
  mocks.initProject.mockResolvedValue(undefined);
  mocks.fetchProject.mockImplementation(async (name: string) => ({ name }));
  mocks.loadProjectIamPolicy.mockResolvedValue(undefined);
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
  window.open = vi.fn(() => window);
  Object.defineProperty(globalThis, "location", {
    writable: true,
    value: { ...globalThis.location, assign: mocks.assignLocation },
  });
  ({ SQLEditorHeader } = await import("./SQLEditorHeader"));
});

describe("SQLEditorHeader", () => {
  test.each(["no tabs", "a clean saved-query tab"])(
    "lets the route shell admit a selected project from %s",
    async (sourceTabs) => {
      const editor = await vi.importActual<typeof import("../store/editor")>(
        "../store/editor"
      );
      mocks.actualEditor = editor;
      editor.getSQLEditorEditorState().setProject("projects/recent-project");
      mocks.routeStore = create<TestRoute>(() => mocks.route);
      if (sourceTabs === "a clean saved-query tab") {
        mocks.openTmpTabList = [{ id: "saved" }];
        mocks.tabsById.set("saved", {
          status: "CLEAN",
          statement: "SELECT 1",
          savedQuery: "projects/recent-project/savedQueries/saved",
        });
      }
      const navigate = (
        target: {
          fullPath?: string;
          name?: string;
          params?: Record<string, string>;
          query?: Record<string, unknown>;
        },
        historyAction: string
      ) => {
        const project =
          target.params?.project ?? target.fullPath?.split("/").at(-1);
        const nextRoute: TestRoute = {
          name: "sql-editor.project",
          fullPath: `/sql-editor/projects/${project}`,
          params: { project: project ?? "" },
          query: target.query ?? {},
        };
        for (const guard of mocks.routeGuards) {
          guard(nextRoute, mocks.route, () => undefined, { historyAction });
        }
        if (nextRoute.fullPath !== mocks.route.fullPath) {
          mocks.route = nextRoute;
          mocks.routeStore?.setState(nextRoute, true);
        }
      };
      mocks.push.mockImplementation((target) => navigate(target, "PUSH"));
      mocks.replace.mockImplementation((target) => navigate(target, "REPLACE"));
      const { createSavedQuerySaveSlice } = await import("../store/savedQuery");
      const slice = createSavedQuerySaveSlice(
        vi.fn(),
        () => ({}) as SQLEditorStoreState,
        {} as StoreApi<SQLEditorStoreState>
      );
      mocks.maybeSwitchProject.mockImplementation(slice.maybeSwitchProject);
      const { SQLEditorRouteShell } = await import("./SQLEditorRouteShell");
      const { container, render, unmount } = renderIntoContainer(
        <SQLEditorRouteShell />
      );
      try {
        await act(async () => render());
        expect(container.querySelector("header")).not.toBeNull();

        await act(async () => {
          await mocks.breadcrumbProps?.onSelectProject?.(
            { name: "projects/other-project" },
            {}
          );
        });

        expect(mocks.route.fullPath).toBe("/sql-editor/projects/other-project");
        expect(editor.getSQLEditorEditorState()).toMatchObject({
          project: "projects/other-project",
          projectContextReady: true,
        });
        expect(mocks.initProject).toHaveBeenCalledWith(
          "projects/other-project",
          expect.any(Function)
        );
        expect(mocks.maybeSwitchProject).toHaveBeenCalledTimes(1);
        expect(container.querySelector("header")).not.toBeNull();
        expect(container.querySelector('[role="status"]')).toBeNull();
      } finally {
        unmount();
      }
    }
  );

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
    expect(mocks.profileSwitch).toEqual(expect.any(Function));
    expect(mocks.breadcrumbProps?.onSelectWorkspace).toEqual(expect.any(Function));
    expect(window.alert).not.toHaveBeenCalled();

    unmount();
  });

  test("alerts and blocks workspace switching when SQL Editor has dirty tabs", () => {
    mocks.openTmpTabList = [{ id: "tab-1" }];
    mocks.tabsById = new Map([["tab-1", { status: "DIRTY" }]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    mocks.profileSwitch?.("workspaces/other", {ctrlKey:false,metaKey:false});
    expect(mocks.switchWorkspace).not.toHaveBeenCalled();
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
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.fetchProject).not.toHaveBeenCalled();
    expect(mocks.project).toBe("projects/recent-project");
    expect(mocks.push).toHaveBeenCalledWith({
      fullPath: "/sql-editor/projects/other-project",
    });
    expect(window.open).not.toHaveBeenCalled();

    unmount();
  });

  test.each(["sql-editor.project", "sql-editor.home"])("navigates to the retained project from %s without readmitting it", async (routeName) => {
    mocks.route.name = routeName;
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

  test("does not duplicate the workspace action outside the picker", () => {
    const { container, render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    expect(within(container).queryByRole("button", { name: "Workspace" })).toBeNull();
    expect(mocks.breadcrumbProps?.onSelectWorkspace).toEqual(expect.any(Function));
    unmount();
  });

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

  test("does not record a visit or switch projects when the browser blocks new tabs", () => {
    window.open = vi.fn(() => null);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();
    act(() => {
      mocks.breadcrumbProps?.onSelectWorkspace?.("workspaces/default", { metaKey: true });
      mocks.breadcrumbProps?.onSelectProject?.({ name: "projects/other-project" }, { ctrlKey: true });
    });
    expect(window.open).toHaveBeenCalledTimes(2);
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
    unmount();
  });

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

  test("yields the Agent while the project picker is open", () => {
    const view = renderIntoContainer(<SQLEditorHeader />);
    view.render();
    act(() => mocks.breadcrumbProps?.onOpenChange?.(true));
    expect(overlay).toHaveBeenLastCalledWith(true);
    act(() => mocks.breadcrumbProps?.onOpenChange?.(false));
    expect(overlay).toHaveBeenLastCalledWith(false);
    view.unmount();
  });

  test.each(["verification", "failure"])("keeps the Agent minimized through workspace %s until cancel", async (outcome) => {
    if (outcome === "verification") mocks.switchWorkspace.mockResolvedValueOnce("challenge");
    else mocks.switchWorkspace.mockRejectedValueOnce(new Error("Switch failed"));
    const view = renderIntoContainer(<SQLEditorHeader />);
    view.render();
    try {
      act(() => within(view.container).getByTestId("sql-editor-profile").click());
      overlay.mockClear();
      await act(async () => {
        mocks.profileSwitch?.("workspaces/other", { ctrlKey: false, metaKey: false });
      });
      const dialog = within(document.body).getByRole("dialog");
      expect(overlay).toHaveBeenCalledWith(true);
      expect(overlay).not.toHaveBeenCalledWith(false);
      await act(async () => within(dialog).getByRole("button", { name: "common.cancel" }).click());
      expect(overlay).toHaveBeenLastCalledWith(false);
    } finally {
      view.unmount();
    }
  });

  test("keeps SQL Editor when switching workspace", async () => {
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    await act(async () => {
      mocks.profileSwitch?.("workspaces/other", {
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
      "/sql-editor", false, undefined
    );
    expect(mocks.assignLocation).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();

    unmount();
  });

  test.each(["ctrlKey", "metaKey"] as const)("records recent project when opening the SQL Editor project in a new tab with %s", (modifier) => {
    mocks.openTmpTabList = [{ id: "dirty-tab" }];
    mocks.tabsById = new Map([["dirty-tab", { status: "DIRTY" }]]);
    const { render, unmount } = renderIntoContainer(<SQLEditorHeader />);
    render();

    act(() => {
      mocks.breadcrumbProps?.onSelectProject?.(
        { name: "projects/other-project" },
        { [modifier]: true }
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
