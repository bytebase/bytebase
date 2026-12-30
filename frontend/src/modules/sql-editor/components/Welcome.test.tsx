import type { MouseEvent as ReactMouseEvent, ReactElement, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { State } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import type { router, ReactRoute } from "@/app/router";
import type { WelcomeDatabasesProps } from "./WelcomeDatabases";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  aiEnabled: true as boolean | undefined,
  routerPush: vi.fn(),
  beforeEach: vi.fn(),
  removeGuard: vi.fn(),
  navigationGuard: undefined as Parameters<typeof router.beforeEach>[0] | undefined,
  locationKey: "source-location",
  navigatePush: vi.fn(),
  navigateResolve: vi.fn(() => ({ fullPath: "/sql-editor/projects/selected" })),
  onChangeProject: vi.fn(),
  fetchDatabases: vi.fn(),
  openSidebar: vi.fn(),
  addTab: vi.fn(),
  initProject: vi.fn<(project: string, isCurrent?: () => boolean) => Promise<void>>(async () => {}),
  setCurrentTabId: vi.fn(),
  tabsById: new Map<string, { statement: string; status?: string }>(),
  setAsidePanelTab: vi.fn(),
  currentTabId: "",
  localRevision: 0,
  databaseProps: undefined as WelcomeDatabasesProps | undefined,
  projectName: "" as string,
  projectContextReady: true,
  setProjectContextReady: vi.fn(),
  notify: vi.fn(),
  setRecentProject: vi.fn(),
  projectData: { name: "projects/test", title: "Test project" },
  defaultProjectName: "",
  currentUser: { name: "users/reader", email: "reader@example.com", workspace: "workspaces/test" },
  deniedPermissions: new Set<string>(),
  route: { name: "sql-editor.home", fullPath: "/sql-editor", params: {}, hash: "", query: {}, requiredPermissions: [], overrideDocumentTitle: false } satisfies ReactRoute,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("react-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-router")>()),
  useLocation: () => ({ key: mocks.locationKey }),
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactElement }) => children,
  usePermissionCheck: (permissions: readonly string[]) => [
    !permissions.some((permission) => mocks.deniedPermissions.has(permission)),
    "missing permission",
  ],
}));

vi.mock("@/utils/featureGates", () => ({ isSaaSOrDev: (saas: boolean) => saas }));
vi.mock("./WelcomeQueries", () => ({
  WelcomeQueries: ({ children }: { children: ReactNode }) => (
    <section aria-label="Recent queries">{children}</section>
  ),
}));
vi.mock("./WelcomeAgentComposer", () => ({ WelcomeAgentComposer: () => <textarea aria-label="SQL landing prompt" /> }));
vi.mock("./OpenAIButton", () => ({ OpenAIButton: () => <button>Fallback Agent</button> }));
vi.mock("./WelcomeAccessGrants", () => ({ WelcomeAccessGrants: ({ onViewAll }: { onViewAll: (trigger: HTMLElement) => void }) => <section data-testid="grants-overview"><button onClick={(event) => onViewAll(event.currentTarget)}>View my grants</button></section> }));
vi.mock("@/modules/sql-editor/hooks/useSqlEditorAgentOverlay", () => ({ useSqlEditorAgentOverlay: vi.fn() }));
vi.mock("./WelcomeDatabases", () => ({ WelcomeDatabases: (props: WelcomeDatabasesProps) => {
  mocks.databaseProps = props;
  return (
    <section aria-label="Databases">
      {props.action}
      {props.children}
      <button onClick={() => props.onSelectDatabase(props.databases[0])}>Quick pick</button>
    </section>
  );
} }));
vi.mock("./SQLEditorSidebarContext", () => ({ useOpenSQLEditorSidebar: () => mocks.openSidebar }));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: (name: string) =>
    name ? { ...mocks.projectData, name } : undefined,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: { push: mocks.routerPush, beforeEach: mocks.beforeEach, currentRoute: { get value() { return mocks.route; } } },
  SQL_EDITOR_PROJECT_MODULE: "sql-editor.project",
  useNavigate: () => ({
    push: mocks.navigatePush,
    resolve: mocks.navigateResolve,
  }),
}));

vi.mock("@/utils/v1/project", () => ({
  extractProjectResourceName: (name: string) => name.replace("projects/", ""),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (
    selector: (state: { project: string; projectContextReady: boolean }) => unknown
  ) => selector({ project: mocks.projectName, projectContextReady: mocks.projectContextReady }),
  getSQLEditorEditorState: () => ({ project: mocks.projectName, projectContextReady: mocks.projectContextReady, setProjectContextReady: mocks.setProjectContextReady }),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({ getSQLEditorTabsState: () => ({
  currentTabId: mocks.currentTabId,
  localRevision: mocks.localRevision,
  addTab: mocks.addTab,
  initProject: mocks.initProject,
  setCurrentTabId: mocks.setCurrentTabId,
  tabsById: mocks.tabsById,
}) }));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: Object.assign((
    selector: (state: { maybeSwitchProject: typeof mocks.onChangeProject }) => unknown
  ) => selector({ maybeSwitchProject: mocks.onChangeProject }), { getState: () => ({ setAsidePanelTab: mocks.setAsidePanelTab }) }),
}));

vi.mock("@/stores/app", () => {
  const state = {
    isSaaSMode: () => false,
    get serverInfo() {
      return { aiEnabled: mocks.aiEnabled, defaultProject: mocks.defaultProjectName, workspace: "workspaces/test" };
    },
    get currentUser() { return mocks.currentUser; },
    workspace: { name: "workspaces/test", title: "Commerce" },
    fetchDatabases: mocks.fetchDatabases,
    notify: mocks.notify,
    setRecentProject: mocks.setRecentProject,
  };
  return {
    useAppStore: Object.assign(
      (selector: (store: typeof state) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});

vi.mock("./WelcomeProjects", () => ({
  WelcomeProjects: ({
    onSelectProject,
    action,
  }: {
    action?: ReactNode;
    onSelectProject: (
      project: { name: string },
      event: ReactMouseEvent<HTMLElement>
    ) => void;
  }) => (
    <section aria-label="Projects"><header><h2>Projects</h2>{action}</header><button
      data-testid="choose-project"
      onClick={(event) =>
        onSelectProject({ name: "projects/selected" }, event)
      }
    >
      Choose project
    </button></section>
  ),
}));

vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: ReactElement }) => <>{children}</>,
  PopoverContent: ({ children }: { children: ReactElement }) => <>{children}</>,
  PopoverTrigger: ({ render }: { render: ReactElement }) => render,
}));

let Welcome: typeof import("./Welcome").Welcome;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: (nextElement = element) => {
      act(() => {
        root.render(nextElement);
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

const flushEffects = async () => {
  await act(async () => {
    await Promise.resolve();
  });
};

beforeEach(async () => {
  mocks.aiEnabled = true;
  vi.clearAllMocks();
  mocks.fetchDatabases.mockReset();
  mocks.addTab.mockReset();
  mocks.projectName = "";
  mocks.projectContextReady = true;
  mocks.setProjectContextReady.mockImplementation((ready: boolean) => { mocks.projectContextReady = ready; });
  mocks.defaultProjectName = "";
  mocks.currentTabId = "";
  mocks.localRevision = 0;
  mocks.databaseProps = undefined;
  mocks.currentUser = { name: "users/reader", email: "reader@example.com", workspace: "workspaces/test" };
  mocks.deniedPermissions.clear();
  mocks.tabsById.clear();
  mocks.navigationGuard = undefined;
  mocks.locationKey = "source-location";
  mocks.beforeEach.mockImplementation((guard: Parameters<typeof router.beforeEach>[0]) => {
    mocks.navigationGuard = guard;
    return mocks.removeGuard;
  });
  mocks.initProject.mockReset().mockResolvedValue(undefined);
  mocks.route = { ...mocks.route, name: "sql-editor.home", fullPath: "/sql-editor", params: {} };
  mocks.navigatePush.mockImplementation(async (target: { fullPath: string }) => {
    mocks.route = { ...mocks.route, name: "sql-editor.project", fullPath: target.fullPath, params: { project: "selected" } };
  });
  mocks.onChangeProject.mockImplementation(async (name: string, isCurrent?: () => boolean) => { if (isCurrent && !isCurrent()) return; mocks.projectName = name; mocks.projectContextReady = false; return name; });
  window.open = vi.fn(() => window);
  mocks.fetchDatabases.mockResolvedValue({ databases: [] });
  ({ Welcome } = await import("./Welcome"));
});

describe("Welcome", () => {
  test("starts one blank worksheet before opening the database drawer and preserves parked SQL", async () => {
    mocks.projectName = "projects/test";
    mocks.fetchDatabases.mockResolvedValue({ databases: [{ name: "instances/main/databases/app" }] });
    mocks.tabsById.set("parked", { statement: "SELECT 42;", status: "DIRTY" });
    mocks.addTab.mockImplementation(() => {
      const draft = { id: "new-draft", statement: "", status: "CLEAN" };
      mocks.tabsById.set(draft.id, draft);
      mocks.currentTabId = draft.id;
      return draft;
    });
    const openedTabs: string[] = [];
    const onChangeConnection = vi.fn(() => openedTabs.push(mocks.currentTabId));
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={onChangeConnection} />);
    render();
    await flushEffects();
    const command = within(container).getByRole("button", { name: "sql-editor.landing.query-database" });
    act(() => {
      command.click();
      command.click();
    });
    expect(mocks.addTab).toHaveBeenCalledExactlyOnceWith();
    expect(onChangeConnection).toHaveBeenCalledOnce();
    expect(openedTabs).toEqual(["new-draft"]);
    expect(mocks.tabsById.get("new-draft")?.statement).toBe("");
    expect(mocks.addTab.mock.invocationCallOrder[0]).toBeLessThan(onChangeConnection.mock.invocationCallOrder[0]);
    expect(mocks.tabsById.get("parked")).toEqual({ statement: "SELECT 42;", status: "DIRTY" });
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.initProject).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["project", "user", "workspace", "active tab", "project readiness"])("does not start a blank worksheet from a stale project landing after %s changes", async (change) => {
    mocks.projectName = "projects/test";
    mocks.fetchDatabases.mockResolvedValue({ databases: [{ name: "instances/main/databases/app" }] });
    const onChangeConnection = vi.fn();
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={onChangeConnection} />);
    render();
    await flushEffects();
    const command = within(container).getByRole("button", { name: "sql-editor.landing.query-database" });
    if (change === "project") mocks.projectName = "projects/other";
    if (change === "user") mocks.currentUser = { ...mocks.currentUser, email: "other@example.com" };
    if (change === "workspace") mocks.currentUser = { ...mocks.currentUser, workspace: "workspaces/other" };
    if (change === "active tab") mocks.currentTabId = "another-draft";
    if (change === "project readiness") mocks.projectContextReady = false;
    act(() => command.click());
    expect(mocks.addTab).not.toHaveBeenCalled();
    expect(onChangeConnection).not.toHaveBeenCalled();
    unmount();
  });

  test("shows only Workspace content without mutating a retained Project worksheet", () => {
    mocks.projectName = "projects/selected";
    mocks.currentTabId = "draft";
    mocks.tabsById.set("draft", { statement: "SELECT 42;", status: "DIRTY" });
    const { container, render, unmount } = renderIntoContainer(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    render();
    expect(within(container).getByRole("button", { name: "Choose project" })).toBeVisible();
    expect(within(container).queryByText("Test project")).toBeNull();
    expect(within(container).queryByTestId("grants-overview")).toBeNull();
    expect(mocks.fetchDatabases).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.tabsById.get("draft")?.statement).toBe("SELECT 42;");
    unmount();
  });

  test("returns to the retained Project Home without rehydrating or discarding dirty worksheets", async () => {
    mocks.projectName = "projects/selected";
    mocks.currentTabId = "draft";
    mocks.tabsById.set("draft", { statement: "SELECT 42;", status: "DIRTY" });
    const { container, render, unmount } = renderIntoContainer(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByRole("button", { name: "Choose project" }).click());
    expect(mocks.navigatePush).toHaveBeenCalled();
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.initProject).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).toHaveBeenCalledWith("");
    expect(mocks.tabsById.get("draft")?.statement).toBe("SELECT 42;");
    unmount();
  });

  test.each(["DIRTY", "CLEAN"])("blocks switching projects without offering to discard parked SQL with status %s", async (status) => {
    const alert = vi.spyOn(window, "alert").mockImplementation(() => {});
    mocks.projectName = "projects/retained";
    mocks.currentTabId = "draft";
    mocks.tabsById.set("draft", { statement: "SELECT 42;", status });
    const { container, render, unmount } = renderIntoContainer(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByRole("button", { name: "Choose project" }).click());
    expect(alert).toHaveBeenCalledWith("sql-editor.tab.unsaved-changes");
    alert.mockRestore();
    expect(within(document.body).queryByRole("dialog")).toBeNull();
    expect(mocks.initProject).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.currentTabId).toBe("draft");
    expect(mocks.tabsById.get("draft")?.statement).toBe("SELECT 42;");
    unmount();
  });

  test("keeps workspace landing project-first without a query command", () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    expect(within(container).getByRole("region", { name: "sql-editor.self" })).toBeVisible();
    expect(within(container).queryByText("Commerce")).toBeNull();
    expect(within(container).queryByText("sql-editor.landing.workspace")).toBeNull();
    expect(within(container).getByRole("textbox", { name: "SQL landing prompt" })).toBeVisible();
    expect(within(container).queryByRole("button", { name: "sql-editor.landing.query-database" })).toBeNull();
    expect(within(container).queryByRole("dialog", { name: "Workspace query picker" })).toBeNull();
    expect(mocks.fetchDatabases).not.toHaveBeenCalled();
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["", "projects/test"])("hides AI setup on self-hosted Home (%s)", async (projectName) => {
    mocks.projectName = projectName;
    mocks.aiEnabled = false;
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    expect(within(container).queryByRole("button", { name: "Fallback Agent" })).toBeNull();
    expect(within(container).getByRole("region", { name: projectName ? "Databases" : "Projects" })).toBeVisible();
    unmount();
  });

  test("starts workspace content with the SQL composer and keeps the fallback Agent in the Projects header", () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    const heading = within(container).getByRole("heading", { level: 1, name: "sql-editor.self" });
    expect(heading).toHaveClass("sr-only");
    const composer = within(container).getByRole("textbox", { name: "SQL landing prompt" });
    const directory = within(container).getByRole("region", { name: "Projects" });
    expect(composer.compareDocumentPosition(directory) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const action = within(directory).getByRole("button", { name: "Fallback Agent" });
    expect(action.closest("header")).toContainElement(within(directory).getByRole("heading", { name: "Projects" }));
    expect(action).toBeVisible();
    unmount();
  });

  test("hydrates the chosen project before navigating to its landing", async () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.initProject).toHaveBeenCalledWith("projects/selected", expect.any(Function));
    expect(mocks.navigatePush).toHaveBeenCalledOnce();
    expect(mocks.setRecentProject).toHaveBeenCalledExactlyOnceWith("projects/selected");
    expect(mocks.navigatePush.mock.invocationCallOrder[0]).toBeLessThan(mocks.setRecentProject.mock.invocationCallOrder[0]);
    expect(mocks.initProject.mock.invocationCallOrder[0]).toBeLessThan(mocks.navigatePush.mock.invocationCallOrder[0]);
    expect(mocks.addTab).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["ctrlKey", "metaKey"])("records accepted %s project selection without switching the current editor", async (modifier) => {
    mocks.tabsById.set("unsaved", { statement: "SELECT 42;", status: "DIRTY" });
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByTestId("choose-project").dispatchEvent(new MouseEvent("click", { bubbles: true, [modifier]: true })));
    expect(window.open).toHaveBeenCalledWith("/sql-editor/projects/selected", "_blank");
    expect(mocks.setRecentProject).toHaveBeenCalledExactlyOnceWith("projects/selected");
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.tabsById.get("unsaved")?.statement).toBe("SELECT 42;");
    unmount();
  });

  test.each(["ctrlKey", "metaKey"])("does not record blocked %s project selection or change the current draft", async (modifier) => {
    window.open = vi.fn(() => null);
    mocks.tabsById.set("unsaved", { statement: "SELECT 42;", status: "DIRTY" });
    mocks.currentTabId = "unsaved";
    mocks.localRevision = 17;
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByTestId("choose-project").dispatchEvent(new MouseEvent("click", { bubbles: true, [modifier]: true })));
    expect(window.open).toHaveBeenCalledWith("/sql-editor/projects/selected", "_blank");
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.initProject).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.currentTabId).toBe("unsaved");
    expect(mocks.localRevision).toBe(17);
    expect(mocks.tabsById.get("unsaved")?.statement).toBe("SELECT 42;");
    unmount();
  });

  test("does not record a project when landing navigation fails", async () => {
    mocks.navigatePush.mockRejectedValueOnce(new Error("Navigation failed"));
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).toHaveBeenCalledOnce();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    unmount();
  });

  test("does not record a project when landing navigation is blocked", async () => {
    mocks.navigatePush.mockImplementationOnce(async () => {});
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).toHaveBeenCalledOnce();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    unmount();
  });

  test.each([false, true])("completes its own transition unmount but not unrelated navigation: leaving=%s", async (leaving) => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    mocks.initProject.mockImplementation(async () => {
      if (leaving) mocks.route = { ...mocks.route, name: "workspace.home", fullPath: "/landing", params: {} };
      unmount();
    });
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).toHaveBeenCalledTimes(leaving ? 0 : 1);
    expect(mocks.projectContextReady).toBe(!leaving);
  });

  test.each([
    ["database", "PUSH"],
    ["saved-query", "POP"],
    ["query-history", "PUSH"],
    ["query-history", "REPLACE"],
  ] as const)("does not override a new %s %s navigation during project hydration", async (module, historyAction) => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    mocks.initProject.mockImplementation(async () => {
      const next = vi.fn();
      const target = { ...mocks.route, name: `sql-editor.${module}`, fullPath: `/sql-editor/projects/selected/${module}/other`, params: { project: "selected" } };
      mocks.navigationGuard?.(target, mocks.route, next, { historyAction });
      mocks.route = target;
      expect(next).not.toHaveBeenCalledWith(false);
    });
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.removeGuard).toHaveBeenCalledOnce();
    unmount();
  });

  test.each(["database", "instance", "saved-query", "project"])("allows its own %s REPLACE sync during project hydration", async (module) => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    mocks.initProject.mockImplementation(async () => {
      const next = vi.fn();
      const target = { ...mocks.route, name: `sql-editor.${module}`, fullPath: `/sql-editor/projects/selected/${module}/restored`, params: { project: "selected" } };
      mocks.navigationGuard?.(target, mocks.route, next, { historyAction: "REPLACE" });
      mocks.route = target;
      expect(next).toHaveBeenCalledExactlyOnceWith();
      unmount();
    });
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).toHaveBeenCalledOnce();
    expect(mocks.setCurrentTabId).toHaveBeenCalledWith("");
    expect(mocks.removeGuard).toHaveBeenCalledOnce();
  });

  test("does not revive a canceled project selection when navigation returns to its source", async () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    const source = mocks.route;
    mocks.initProject.mockImplementation(async () => {
      const foreign = { ...mocks.route, name: "sql-editor.database", fullPath: "/sql-editor/projects/selected/instances/main/databases/other", params: { project: "selected" } };
      mocks.navigationGuard?.(foreign, source, vi.fn(), { historyAction: "PUSH" });
      mocks.route = foreign;
      mocks.navigationGuard?.(source, foreign, vi.fn(), { historyAction: "POP" });
      mocks.route = source;
    });
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.removeGuard).toHaveBeenCalledOnce();
    unmount();
  });

  test("does not override a newer draft opened during directory hydration", async () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    let finishHydration: (() => void) | undefined;
    mocks.initProject.mockImplementation(() => new Promise<void>((resolve) => { finishHydration = resolve; }));
    act(() => within(container).getByTestId("choose-project").click());
    await flushEffects();
    expect(mocks.initProject).toHaveBeenCalledOnce();
    mocks.tabsById.set("newer-draft", { statement: "", status: "DIRTY" });
    mocks.currentTabId = "newer-draft";
    mocks.localRevision += 1;
    const target = { ...mocks.route, name: "sql-editor.database", fullPath: "/sql-editor/projects/selected/instances/main/databases/newer", params: { project: "selected", instance: "main", database: "newer" } };
    const next = vi.fn();
    mocks.navigationGuard?.(target, mocks.route, next, { historyAction: "REPLACE" });
    mocks.route = target;
    mocks.tabsById.set("newer-draft", { statement: "SELECT 'keep this draft';", status: "DIRTY" });
    mocks.localRevision += 1;
    await act(async () => { finishHydration?.(); });
    expect(next).toHaveBeenCalledExactlyOnceWith();
    expect(mocks.currentTabId).toBe("newer-draft");
    expect(mocks.tabsById.get("newer-draft")?.statement).toBe("SELECT 'keep this draft';");
    expect(mocks.addTab).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["admission", "hydration"])("cancels pending %s on a same-path Workspace Home navigation", async (stage) => {
    let finish: (() => void) | undefined;
    let canHydrate: (() => boolean) | undefined;
    if (stage === "admission") {
      mocks.onChangeProject.mockImplementation((name: string, canContinue: () => boolean) => new Promise<string | undefined>((resolve) => {
        finish = () => {
          if (!canContinue()) return resolve(undefined);
          mocks.projectName = name;
          mocks.projectContextReady = false;
          resolve(name);
        };
      }));
    } else {
      mocks.initProject.mockImplementation((_name, isCurrent) => {
        canHydrate = isCurrent;
        return new Promise<void>((resolve) => {
          finish = () => {
            if (isCurrent?.()) mocks.tabsById.set("late-restored", { statement: "SELECT private;", status: "CLEAN" });
            resolve();
          };
        });
      });
    }
    const { container, render, unmount } = renderIntoContainer(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    render();
    act(() => within(container).getByTestId("choose-project").click());
    await flushEffects();
    expect(finish).toBeTypeOf("function");
    const sourcePath = mocks.route.fullPath;
    mocks.locationKey = "explicit-home-location";
    render(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    await flushEffects();
    await act(async () => { finish?.(); });
    expect(mocks.route.fullPath).toBe(sourcePath);
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    expect(mocks.setProjectContextReady).not.toHaveBeenCalled();
    expect(mocks.notify).not.toHaveBeenCalled();
    expect(mocks.tabsById.has("late-restored")).toBe(false);
    if (stage === "hydration") {
      expect(canHydrate).toBeTypeOf("function");
      expect(canHydrate?.()).toBe(false);
    } else expect(mocks.initProject).not.toHaveBeenCalled();
    unmount();
  });

  test("allows an admitted automatic target REPLACE with a new location key", async () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    render();
    mocks.initProject.mockImplementation(async (_name, isCurrent) => {
      expect(isCurrent?.()).toBe(true);
      const target = { ...mocks.route, name: "sql-editor.project", fullPath: "/sql-editor/projects/selected", params: { project: "selected" } };
      mocks.navigationGuard?.(target, mocks.route, vi.fn(), { historyAction: "REPLACE" });
      mocks.route = target;
      mocks.locationKey = "automatic-target-location";
      render(<Welcome onChangeConnection={() => {}} />);
      expect(isCurrent?.()).toBe(true);
      unmount();
    });
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.navigatePush).toHaveBeenCalledOnce();
    expect(mocks.setCurrentTabId).toHaveBeenCalledExactlyOnceWith("");
    expect(mocks.setProjectContextReady).toHaveBeenCalledExactlyOnceWith(true);
  });

  test("ignores a hydration failure after same-path Workspace Home navigation", async () => {
    let failHydration: ((error: Error) => void) | undefined;
    mocks.initProject.mockImplementation(() => new Promise<void>((_resolve, reject) => { failHydration = reject; }));
    const { container, render, unmount } = renderIntoContainer(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    render();
    act(() => within(container).getByTestId("choose-project").click());
    await flushEffects();
    mocks.locationKey = "explicit-home-location";
    render(<Welcome workspaceLanding onChangeConnection={() => {}} />);
    await act(async () => { failHydration?.(new Error("canceled restoration")); });
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    expect(mocks.setProjectContextReady).not.toHaveBeenCalled();
    expect(mocks.notify).not.toHaveBeenCalled();
    expect(within(container).queryByText("sql-editor.landing.open-project-error")).toBeNull();
    unmount();
  });

  test("keeps the admitted project pending until its tab hydration completes", async () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    let finishHydration: (() => void) | undefined;
    mocks.initProject.mockImplementation(() => new Promise<void>((resolve) => { finishHydration = resolve; }));
    act(() => within(container).getByTestId("choose-project").click());
    await flushEffects();
    expect(mocks.projectName).toBe("projects/selected");
    expect(mocks.projectContextReady).toBe(false);
    expect(mocks.setProjectContextReady).not.toHaveBeenCalled();
    unmount();
    await act(async () => { finishHydration?.(); });
    expect(mocks.projectContextReady).toBe(true);
    expect(mocks.setProjectContextReady).toHaveBeenCalledExactlyOnceWith(true);
    expect(mocks.setCurrentTabId).toHaveBeenCalledWith("");
  });

  test.each(["route", "project", "actor", "error"])("releases only its own hydrated project after %s changes", async (change) => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    let finishHydration: (() => void) | undefined;
    let failHydration: ((error: Error) => void) | undefined;
    mocks.initProject.mockImplementation(() => new Promise<void>((resolve, reject) => { finishHydration = resolve; failHydration = reject; }));
    act(() => within(container).getByTestId("choose-project").click());
    await flushEffects();
    expect(mocks.projectContextReady).toBe(false);
    if (change === "route") {
      const target = { ...mocks.route, name: "workspace.home", fullPath: "/landing", params: {} };
      mocks.navigationGuard?.(target, mocks.route, vi.fn(), { historyAction: "PUSH" });
      mocks.route = target;
    }
    if (change === "project") mocks.projectName = "projects/newer";
    if (change === "actor") mocks.currentUser = { ...mocks.currentUser, email: "newer@example.com" };
    if (change === "error") {
      await act(async () => { failHydration?.(new Error("restore failed")); });
      expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ title: "sql-editor.landing.open-project-error" }));
    } else await act(async () => { finishHydration?.(); });
    expect(mocks.projectContextReady).toBe(change === "error");
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    unmount();
  });

  test("does not start hydration when navigation cancels the action before switching resolves", async () => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    mocks.onChangeProject.mockImplementation(async (name: string) => {
      mocks.projectName = name;
      mocks.projectContextReady = false;
      const target = { ...mocks.route, name: "workspace.home", fullPath: "/landing", params: {} };
      mocks.navigationGuard?.(target, mocks.route, vi.fn(), { historyAction: "PUSH" });
      mocks.route = target;
      return name;
    });
    await act(async () => within(container).getByTestId("choose-project").click());
    expect(mocks.initProject).not.toHaveBeenCalled();
    expect(mocks.projectContextReady).toBe(false);
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["route", "project", "actor", "active tab", "tab revision"])("cancels pending project admission after %s changes", async (change) => {
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    let finish: (() => void) | undefined;
    let canCommit: (() => boolean) | undefined;
    mocks.onChangeProject.mockImplementation((_project: string, canContinue: () => boolean) => {
      canCommit = canContinue;
      return new Promise<string | undefined>((resolve) => { finish = () => {
        if (!canContinue()) return resolve(undefined);
        mocks.projectName = "projects/selected";
        resolve(mocks.projectName);
      }; });
    });
    act(() => within(container).getByTestId("choose-project").click());
    if (change === "route") {
      const target = { ...mocks.route, name: "workspace.home", fullPath: "/landing", params: {} };
      mocks.navigationGuard?.(target, mocks.route, vi.fn(), { historyAction: "PUSH" });
      mocks.route = target;
    }
    if (change === "project") mocks.projectName = "projects/newer";
    if (change === "actor") mocks.currentUser = { ...mocks.currentUser, email: "newer@example.com" };
    if (change === "active tab") mocks.currentTabId = "newer-draft";
    if (change === "tab revision") mocks.localRevision += 1;
    expect(canCommit?.()).toBe(false);
    await act(async () => { finish?.(); });
    expect(mocks.projectName).toBe(change === "project" ? "projects/newer" : "");
    expect(mocks.initProject).not.toHaveBeenCalled();
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setCurrentTabId).not.toHaveBeenCalled();
    unmount();
  });

  test("requires confirmation before project selection can discard a projectless query", async () => {
    mocks.tabsById.set("unsaved", { statement: "SELECT 42;", status: "DIRTY" });
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    act(() => within(container).getByTestId("choose-project").click());
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    const dialog = within(document.body).getByRole("dialog");
    await act(async () => within(dialog).getByRole("button", { name: "common.cancel" }).click());
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.tabsById.get("unsaved")?.statement).toBe("SELECT 42;");
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    unmount();
  });

  test("shows a recoverable error when the chosen project cannot be opened", async () => {
    mocks.onChangeProject.mockResolvedValue(undefined);
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await act(async () => within(container).getByTestId("choose-project").click());
    const alert = within(container).getByRole("alert");
    expect(alert).toHaveTextContent("sql-editor.landing.open-project-error");
    expect(alert).toHaveClass("border-error/40");
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    expect(mocks.setRecentProject).not.toHaveBeenCalled();
    unmount();
  });

  test("places grants after query history and opens the native Access pane", async () => {
    mocks.projectName = "projects/test";
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    const grants = within(container).getByTestId("grants-overview");
    expect(grants.previousElementSibling).toBe(within(container).getByRole("region", { name: "Recent queries" }));
    const trigger = within(grants).getByRole("button", { name: "View my grants" });
    act(() => trigger.click());
    expect(mocks.openSidebar).toHaveBeenCalledWith("ACCESS", trigger);
    unmount();
  });

  test("uses the shared project layout with the Agent composer before database content", async () => {
    mocks.projectName = "projects/test";
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    const heading = within(container).getByRole("heading", { level: 1, name: "Test project" });
    const composer = within(container).getByRole("textbox", { name: "SQL landing prompt" });
    const database = within(container).getByRole("button", { name: "Quick pick" });
    expect(heading.closest('[data-slot="project-page-layout"]')).toContainElement(composer);
    expect(heading.compareDocumentPosition(composer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(composer.compareDocumentPosition(database) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    unmount();
  });

  test("opens the saved-query drawer from a compact borderless action", async () => {
    mocks.projectName = "projects/test";
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    const shortcut = within(container).getByRole("button", { name: "sql-editor.landing.open-saved-query" });
    expect(within(container).getByRole("region", { name: "Recent queries" })).toContainElement(shortcut);
    expect(shortcut).toHaveClass("h-7");
    expect(shortcut).not.toHaveClass("border");
    expect(shortcut.querySelector(".lucide-folder-open")).not.toBeNull();
    act(() => shortcut.click());
    expect(mocks.openSidebar).toHaveBeenCalledWith("SAVED_QUERY", shortcut);
    unmount();
  });

  test("does not enable saved-query browsing without search permission", async () => {
    mocks.projectName = "projects/test";
    mocks.deniedPermissions.add("bb.savedQueries.search");
    mocks.fetchDatabases.mockResolvedValue({ databases: [{ name: "instances/main/databases/app" }] });
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    const shortcut = within(container).getByRole("button", { name: "sql-editor.landing.open-saved-query" });
    expect(shortcut).toBeDisabled();
    act(() => shortcut.click());
    expect(mocks.openSidebar).not.toHaveBeenCalled();
    expect(within(container).getByRole("button", { name: "sql-editor.landing.query-database" })).toBeEnabled();
    unmount();
  });

  test("keeps the global SQL Editor banner distinct from the landing header", async () => {
    mocks.projectName = "projects/test";
    const { container, render, unmount } = renderIntoContainer(<><header aria-label="Global editor" /><Welcome onChangeConnection={() => {}} /></>);
    render();
    await flushEffects();
    expect(within(container).getAllByRole("banner")).toHaveLength(1);
    unmount();
  });

  test("shows project context and prioritizes database selection over instance setup", async () => {
    mocks.projectName = "projects/test";
    mocks.fetchDatabases.mockResolvedValue({ databases: [{ name: "instances/main/databases/app" }] });
    const onChangeConnection = vi.fn();
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={onChangeConnection} />);
    render();
    await flushEffects();

    expect(within(container).getByRole("heading", { level: 1, name: "Test project" })).toBeVisible();
    expect(within(container).getByText("Test project")).toBeVisible();
    expect(within(container).getByText("projects/test")).toBeVisible();
    const select = within(container).getByRole("button", { name: "sql-editor.landing.query-database" });
    expect(within(container).getByRole("region", { name: "Databases" })).toContainElement(select);
    expect(select).toBeEnabled();
    expect(container.querySelector('[data-testid="create-project-instance"]')).toBeNull();
    act(() => select.click());
    expect(onChangeConnection).toHaveBeenCalledOnce();
    unmount();
  });

  test("keeps database selection visible but disabled until discovery resolves", async () => {
    mocks.projectName = "projects/test";
    mocks.fetchDatabases.mockImplementation(() => new Promise(() => {}));
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    expect(within(container).getByRole("button", { name: "sql-editor.landing.query-database" })).toBeDisabled();
    expect(within(container).getByRole("status")).toHaveTextContent("sql-editor.loading-databases");
    expect(container.querySelector('[data-testid="create-project-instance"]')).toBeNull();
    unmount();
  });

  test("switches to a selected accessible project", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();

    expect(within(container).getByRole("region", { name: "sql-editor.self" })).toBeVisible();
    expect(container.querySelector('[data-testid="choose-project"]')).toBeVisible();
    expect(mocks.fetchDatabases).not.toHaveBeenCalled();

    act(() => {
      (
        container.querySelector(
          '[data-testid="choose-project"]'
        ) as HTMLButtonElement
      ).click();
    });
    await flushEffects();
    expect(mocks.onChangeProject).toHaveBeenCalledWith("projects/selected", expect.any(Function));
    expect(mocks.initProject).toHaveBeenCalledWith("projects/selected", expect.any(Function));
    expect(mocks.setCurrentTabId).toHaveBeenCalledWith("");
    expect(mocks.navigatePush).toHaveBeenCalledWith({
      fullPath: "/sql-editor/projects/selected",
    });
    unmount();
  });

  test("keeps database connection available for an explicit default project", async () => {
    mocks.projectName = "projects/default";
    mocks.defaultProjectName = "projects/default";
    mocks.fetchDatabases.mockResolvedValue({
      databases: [{ name: "databases/default" }],
    });
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();
    await flushEffects();

    expect(
      container.querySelector('[data-testid="create-project"]')
    ).toBeNull();
    expect(
      container.querySelector('[data-testid="create-project-instance"]')
    ).toBeNull();
    expect(
      container.querySelector('[data-testid="connect-database"]')
    ).not.toBeNull();

    unmount();
  });

  test("does not render database quick picks before selecting a project", () => {
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();

    expect(mocks.databaseProps).toBeUndefined();
    expect(mocks.fetchDatabases).not.toHaveBeenCalled();
    unmount();
  });

  test("opens a selected project in a new tab on a modified click", async () => {
    mocks.navigateResolve.mockReturnValueOnce({ fullPath: "/sql-editor/projects/selected?home=1" });
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();

    act(() => {
      container
        .querySelector('[data-testid="choose-project"]')
        ?.dispatchEvent(
          new MouseEvent("click", { bubbles: true, ctrlKey: true })
        );
    });
    await flushEffects();

    expect(window.open).toHaveBeenCalledWith(
      "/sql-editor/projects/selected?home=1",
      "_blank"
    );
    expect(mocks.navigateResolve).toHaveBeenCalledWith({ name: "sql-editor.project", params: { project: "selected" }, query: { home: "1" } });
    expect(mocks.onChangeProject).not.toHaveBeenCalled();
    expect(mocks.navigatePush).not.toHaveBeenCalled();
    unmount();
  });

  test("creates an instance in the selected project when it has no databases", async () => {
    mocks.projectName = "projects/test";
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();
    await flushEffects();

    const addInstance = container.querySelector(
      '[data-testid="create-project-instance"]'
    ) as HTMLButtonElement;
    expect(addInstance).not.toBeNull();
    expect(container.querySelector('[data-testid="connect-database"]')).toBeNull();
    act(() => addInstance.click());
    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "workspace.project.instance.create",
      params: { projectId: "test" },
    });
    unmount();
  });

  test("keeps instance creation visible but disabled without project permission", async () => {
    mocks.projectName = "projects/test";
    mocks.deniedPermissions.add("bb.instances.create");
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();
    await flushEffects();

    expect(
      container.querySelector('[data-testid="create-project-instance"]')
    ).toBeDisabled();
    unmount();
  });

  test("opens the connection panel without standing query access", async () => {
    mocks.projectName = "projects/test";
    mocks.deniedPermissions.add("bb.sql.select");
    mocks.deniedPermissions.add("bb.projects.getIamPolicy");
    mocks.fetchDatabases.mockResolvedValue({
      databases: [{ name: "databases/db" }],
    });
    const onChangeConnection = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={onChangeConnection} />
    );
    render();
    await flushEffects();

    act(() => {
      (
        container.querySelector(
          '[data-testid="connect-database"]'
        ) as HTMLButtonElement
      ).click();
    });
    expect(onChangeConnection).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("keeps database selection available without suggesting instance setup after a discovery failure", async () => {
    mocks.projectName = "projects/test";
    mocks.fetchDatabases.mockRejectedValue(new Error("network error"));
    const { container, render, unmount } = renderIntoContainer(
      <Welcome onChangeConnection={() => {}} />
    );
    render();
    await flushEffects();

    expect(
      container.querySelector('[data-testid="create-project-instance"]')
    ).toBeNull();
    expect(
      container.querySelector('[data-testid="connect-database"]')
    ).not.toBeNull();

    unmount();
  });

  test("shows discovery loading before an explicit database empty state", async () => {
    mocks.projectName = "projects/test";
    let resolveDiscovery: ((response: { databases: [] }) => void) | undefined;
    mocks.fetchDatabases.mockImplementation(() => new Promise((resolve) => { resolveDiscovery = resolve; }));
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    expect(within(container).getByRole("status").textContent).toBe("sql-editor.loading-databases");
    await act(async () => { resolveDiscovery?.({ databases: [] }); });
    expect(within(container).getByRole("status").textContent).toBe("sql-editor.database-discovery-empty");
    unmount();
  });

  test("retries database discovery without losing recovery actions or duplicating pending work", async () => {
    mocks.projectName = "projects/test";
    let resolveRetry: ((response: { databases: { name: string }[] }) => void) | undefined;
    mocks.fetchDatabases.mockRejectedValueOnce(new Error("network unavailable"));
    mocks.fetchDatabases.mockImplementationOnce(() => new Promise((resolve) => { resolveRetry = resolve; }));
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    const alert = within(container).getByRole("alert");
    expect(alert).toHaveTextContent("sql-editor.database-discovery-unavailable");
    expect(alert).toHaveClass("border-error/40", "mt-3");
    const retry = within(container).getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry).toHaveClass("h-auto", "min-h-7", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(retry.lastChild).toHaveClass("lucide-refresh-cw", "size-3.5", "shrink-0");
    act(() => { retry.click(); retry.click(); });
    expect(retry).toBeDisabled();
    expect(within(container).getByRole("alert")).toHaveClass("mt-3");
    expect(container.querySelector('[data-testid="create-project-instance"]')).toBeNull();
    expect(container.querySelector('[data-testid="connect-database"]')).not.toBeNull();
    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(2);
    await act(async () => { resolveRetry?.({ databases: [{ name: "databases/app" }] }); });
    expect(within(container).queryByRole("alert")).toBeNull();
    expect(within(container).queryByText("sql-editor.database-discovery-empty")).toBeNull();
    unmount();
  });

  test("ignores a database discovery retry after switching projects", async () => {
    mocks.projectName = "projects/test";
    let resolveRetry: ((response: { databases: { name: string }[] }) => void) | undefined;
    mocks.fetchDatabases.mockRejectedValueOnce(new Error("network unavailable"));
    mocks.fetchDatabases.mockImplementationOnce(() => new Promise((resolve) => { resolveRetry = resolve; }));
    mocks.fetchDatabases.mockResolvedValueOnce({ databases: [] });
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    act(() => { within(container).getByRole("button", { name: "common.retry" }).click(); });
    mocks.projectName = "projects/second";
    render(<Welcome onChangeConnection={() => {}} />);
    await flushEffects();
    await act(async () => { resolveRetry?.({ databases: [{ name: "databases/stale" }] }); });
    expect(within(container).getByRole("status").textContent).toBe("sql-editor.database-discovery-empty");
    expect(container.querySelector('[data-testid="connect-database"]')).toBeNull();
    unmount();
  });

  test("does not reuse another user's database discovery result", async () => {
    mocks.projectName = "projects/test";
    let resolveFirst: ((response: { databases: { name: string }[] }) => void) | undefined;
    mocks.fetchDatabases.mockImplementationOnce(() => new Promise((resolve) => { resolveFirst = resolve; }));
    mocks.fetchDatabases.mockResolvedValueOnce({ databases: [] });
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    mocks.currentUser = { ...mocks.currentUser, name: "users/second", email: "second@example.com" };
    render(<Welcome onChangeConnection={() => {}} />);
    await flushEffects();
    await act(async () => { resolveFirst?.({ databases: [{ name: "instances/main/databases/private" }] }); });
    expect(within(container).queryByRole("button", { name: "sql-editor.landing.query-database" })).toBeNull();
    expect(within(container).getByRole("status")).toHaveTextContent("sql-editor.database-discovery-empty");
    unmount();
  });

  test("reuses bounded discovery for quick picks and opens a fresh draft without standing query access", async () => {
    mocks.projectName = "projects/test";
    mocks.deniedPermissions.add("bb.sql.select");
    mocks.deniedPermissions.add("bb.databases.list");
    const database = create(DatabaseSchema$, { name: "instances/main/databases/app", project: mocks.projectName, state: State.ACTIVE });
    mocks.fetchDatabases.mockResolvedValue({ databases: [database] });
    const { container, render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    expect(mocks.fetchDatabases).toHaveBeenCalledExactlyOnceWith({ parent: "projects/test", pageSize: 5, silent: true });
    expect(mocks.databaseProps?.databases).toEqual([database]);
    expect(mocks.databaseProps?.children).toBeUndefined();
    act(() => within(container).getByRole("button", { name: "Quick pick" }).click());
    expect(mocks.addTab).toHaveBeenCalledExactlyOnceWith({ connection: { instance: "instances/main", database: database.name } }, true);
    expect(mocks.setAsidePanelTab).toHaveBeenCalledWith("SCHEMA");
    unmount();
  });

  test.each(["project", "user", "workspace", "active tab"])("ignores a stale database action after a change to %s", async (change) => {
    mocks.projectName = "projects/test";
    const database = create(DatabaseSchema$, { name: "instances/main/databases/app", project: mocks.projectName, state: State.ACTIVE });
    mocks.fetchDatabases.mockResolvedValue({ databases: [database] });
    const { render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    const select = mocks.databaseProps?.onSelectDatabase;
    expect(select).toBeDefined();
    if (change === "project") mocks.projectName = "projects/other";
    if (change === "user") mocks.currentUser = { ...mocks.currentUser, email: "other@example.com" };
    if (change === "workspace") mocks.currentUser = { ...mocks.currentUser, workspace: "workspaces/other" };
    if (change === "active tab") mocks.currentTabId = "another-draft";
    act(() => select?.(database));
    expect(mocks.addTab).not.toHaveBeenCalled();
    unmount();
  });

  test("does not connect an archived or foreign project database", async () => {
    mocks.projectName = "projects/test";
    mocks.fetchDatabases.mockResolvedValue({ databases: [] });
    const { render, unmount } = renderIntoContainer(<Welcome onChangeConnection={() => {}} />);
    render();
    await flushEffects();
    for (const [project, state] of [["projects/other", State.ACTIVE], ["projects/test", State.DELETED]] as const) {
      act(() => mocks.databaseProps?.onSelectDatabase(create(DatabaseSchema$, { name: "instances/main/databases/app", project, state })));
    }
    expect(mocks.addTab).not.toHaveBeenCalled();
    unmount();
  });

});
