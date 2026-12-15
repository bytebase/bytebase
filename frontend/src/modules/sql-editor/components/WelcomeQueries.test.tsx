import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ignoredCodesContextKey, silentContextKey, skipErrorNotificationContextKey } from "@/api/context-key";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { QueryHistorySchema, QueryHistory_Type } from "@/types/proto-es/v1/query_history_service_pb";

const mocks = vi.hoisted(() => ({
  currentUser: { name: "users/alice", email: "alice@example.com", workspace: "workspaces/demo" },
  editorProject: "projects/orders",
  workspace: "workspaces/demo",
  fetchSavedQueries: vi.fn(),
  searchHistories: vi.fn(),
  openSidebar: vi.fn(),
  query: vi.fn(),
  emit: vi.fn(),
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/api", () => ({
  savedQueryServiceClientConnect: { searchSavedQueries: mocks.fetchSavedQueries },
  queryHistoryServiceClientConnect: { searchQueryHistories: mocks.searchHistories },
}));
vi.mock("@/stores/app", () => {
  const state = () => ({
    currentUser: mocks.currentUser,
    workspaceResourceName: () => mocks.workspace,
    isSaaSMode: () => false,
    query: mocks.query,
  });
  return {
    useAppStore: Object.assign(
      (selector: (value: ReturnType<typeof state>) => unknown) => selector(state()),
      { getState: state }
    ),
  };
});
vi.mock("@/modules/sql-editor/model/events", () => ({ sqlEditorEvents: { emit: mocks.emit } }));
vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => ({ project: mocks.editorProject }),
  subscribeSQLEditorEditorState: () => () => {},
}));
vi.mock("./SQLEditorSidebarContext", () => ({ useOpenSQLEditorSidebar: () => mocks.openSidebar }));

import { WelcomeQueries } from "./WelcomeQueries";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";

const project = create(ProjectSchema, { name: "projects/orders", title: "Orders" });
const history = (id: string, statement = id, parent = project.name) => create(QueryHistorySchema, {
  name: `${parent}/queryHistories/${id}`,
  creator: `users/${mocks.currentUser.email}`,
  statement,
  database: "instances/primary/databases/orders",
  type: QueryHistory_Type.QUERY,
});
const historyRegion = () => screen.getByRole("region", { name: "sql-editor.landing.recent-queries" });
const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.currentUser = { name: "users/alice", email: "alice@example.com", workspace: "workspaces/demo" };
  mocks.editorProject = "projects/orders";
  mocks.workspace = "workspaces/demo";
  mocks.fetchSavedQueries.mockReset().mockResolvedValue({ savedQueries: [] });
  mocks.searchHistories.mockReset().mockResolvedValue({ queryHistories: [] });
  getSQLEditorTabsState().reset();
});

describe("WelcomeQueries", () => {
  test("does not search saved queries on landing render, history retry, or identity switch", async () => {
    mocks.searchHistories.mockRejectedValueOnce(new Error("Temporary failure")).mockResolvedValue({ queryHistories: [history("h1", "SELECT 1")] });
    const view = render(<WelcomeQueries project={project} />);
    await within(historyRegion()).findByText("sql-editor.landing.history-error");
    expect(within(historyRegion()).getByRole("alert")).toHaveClass("border-error/40");
    const retry = within(historyRegion()).getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry).toHaveClass("h-auto", "min-h-7", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(retry.lastChild).toHaveClass("lucide-refresh-cw", "size-3.5", "shrink-0");
    fireEvent.click(retry);
    await screen.findByText("SELECT 1");
    const nextProject = create(ProjectSchema, { name: "projects/next" });
    mocks.currentUser = { name: "users/bob", email: "bob@example.com", workspace: "workspaces/next" };
    mocks.workspace = "workspaces/next";
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("h2", "SELECT 2", nextProject.name)] });
    view.rerender(<WelcomeQueries project={nextProject} />);
    await screen.findByText("SELECT 2");
    expect(mocks.searchHistories).toHaveBeenCalledTimes(3);
    expect(mocks.fetchSavedQueries).not.toHaveBeenCalled();
    expect(screen.queryByRole("region", { name: "sql-editor.landing.my-saved-queries" })).toBeNull();
  });

  test("loads at most three own-project histories independently of full history pagination", async () => {
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("h1", "SELECT 1"), history("h2", "SELECT 2"), history("h3", "SELECT 3"), history("h4", "SELECT 4")] });
    render(<WelcomeQueries project={project} />);
    await screen.findByRole("button", { name: /SELECT 1/ });

    expect(mocks.searchHistories).toHaveBeenCalledWith(expect.objectContaining({ parent: "projects/orders", pageSize: 3, filter: 'type == "QUERY"', pageToken: "" }), expect.objectContaining({ contextValues: expect.anything() }));
    expect(screen.queryByText("SELECT 4")).toBeNull();
    expect(within(historyRegion()).getAllByRole("listitem")).toHaveLength(3);
  });

  test("handles preview errors locally without suppressing session recovery", async () => {
    render(<WelcomeQueries project={project} />);
    await screen.findByText("sql-editor.landing.no-recent-queries");
    const options = mocks.searchHistories.mock.calls[0][1];
    expect(options?.contextValues).toBeDefined();
    expect(options.contextValues.get(ignoredCodesContextKey)).toEqual([Code.PermissionDenied]);
    expect(options.contextValues.get(skipErrorNotificationContextKey)).toBe(true);
    expect(options.contextValues.get(silentContextKey)).toBe(false);
  });

  test("distinguishes identically named databases on different instances", async () => {
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("h1", "SELECT 1"), create(QueryHistorySchema, { ...history("h2", "SELECT 2"), database: "instances/secondary/databases/orders" })] });
    render(<WelcomeQueries project={project} />);
    await screen.findByText("SELECT 1");
    expect(within(historyRegion()).getByText("orders / primary").getAttribute("title")).toBe("instances/primary/databases/orders");
    expect(within(historyRegion()).getByText("orders / secondary").getAttribute("title")).toBe("instances/secondary/databases/orders");
  });

  test("keeps pending previews distinct from empty results", async () => {
    const pendingHistory = deferred<{ queryHistories: ReturnType<typeof history>[] }>();
    mocks.searchHistories.mockReturnValue(pendingHistory.promise);
    render(<WelcomeQueries project={project} />);
    expect(within(historyRegion()).getByRole("status").textContent).toBe("common.loading");
    expect(screen.queryByText("sql-editor.landing.no-recent-queries")).toBeNull();
    await act(async () => {
      pendingHistory.resolve({ queryHistories: [] });
    });
    expect(screen.getByText("sql-editor.landing.no-recent-queries")).toBeTruthy();
  });

  test("does not render rows outside the current project and creator", async () => {
    mocks.searchHistories.mockResolvedValue({ queryHistories: [
      history("own", "Own query history"),
      history("foreign", "Foreign project history", "projects/other"),
      create(QueryHistorySchema, { ...history("other-user", "Other user's history"), creator: "users/bob@example.com" }),
    ] });
    render(<WelcomeQueries project={project} />);
    await screen.findByText("Own query history");
    expect(screen.queryByText("Foreign project history")).toBeNull();
    expect(screen.queryByText("Other user's history")).toBeNull();
  });

  test("does not request history without a signed-in identity", () => {
    mocks.currentUser.email = "";
    render(<WelcomeQueries project={project} />);
    expect(mocks.searchHistories).not.toHaveBeenCalled();
    expect(within(historyRegion()).getByText("sql-editor.landing.unavailable")).toBeTruthy();
    expect(within(historyRegion()).getByRole("button", { name: "sql-editor.landing.view-history" })).toBeDisabled();
  });

  test("does not offer retry or browse when the history service denies access", async () => {
    mocks.searchHistories.mockRejectedValue(new ConnectError("Denied", Code.PermissionDenied));
    render(<WelcomeQueries project={project} />);
    await within(historyRegion()).findByText("sql-editor.landing.unavailable");
    expect(within(historyRegion()).queryByRole("button", { name: "common.retry" })).toBeNull();
    expect(within(historyRegion()).getByRole("button", { name: "sql-editor.landing.view-history" })).toBeDisabled();
  });

  test("retries failed history without executing SQL", async () => {
    mocks.searchHistories.mockRejectedValueOnce(new Error("Temporary failure")).mockResolvedValue({ queryHistories: [history("h1", "SELECT 1")] });
    render(<WelcomeQueries project={project} />);
    await within(historyRegion()).findByText("sql-editor.landing.history-error");
    fireEvent.click(within(historyRegion()).getByRole("button", { name: "common.retry" }));
    await screen.findByText("SELECT 1");
    expect(mocks.searchHistories).toHaveBeenCalledTimes(2);
    expect(mocks.query).not.toHaveBeenCalled();
    expect(mocks.emit).not.toHaveBeenCalled();
  });

  test.each(["project", "user-email", "user-name", "user-workspace", "workspace"])("ignores stale requests after a %s switch", async (identity) => {
    const pendingHistory = deferred<{ queryHistories: ReturnType<typeof history>[] }>();
    const oldHistory = history("old", "Old history");
    mocks.searchHistories.mockReturnValueOnce(pendingHistory.promise);
    const view = render(<WelcomeQueries project={project} />);
    const nextProject = identity === "project" ? create(ProjectSchema, { name: "projects/next" }) : project;
    if (identity === "user-email") mocks.currentUser = { ...mocks.currentUser, email: "bob@example.com" };
    if (identity === "user-name") mocks.currentUser = { ...mocks.currentUser, name: "users/replaced" };
    if (identity === "user-workspace") mocks.currentUser = { ...mocks.currentUser, workspace: "workspaces/next" };
    if (identity === "workspace") mocks.workspace = "workspaces/next";
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("new", "New history", nextProject.name)] });
    view.rerender(<WelcomeQueries project={nextProject} />);
    await screen.findByText("New history");
    await act(async () => {
      pendingHistory.resolve({ queryHistories: [oldHistory] });
    });
    expect(screen.queryByText("Old history")).toBeNull();
    expect(screen.getByText("New history")).toBeTruthy();
  });

  test.each(["project", "user-email", "user-name", "user-workspace", "workspace"])("hides loaded rows immediately after a %s switch", async (identity) => {
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("old", "Old history")] });
    const view = render(<WelcomeQueries project={project} />);
    await screen.findByText("Old history");
    const pendingHistory = deferred<{ queryHistories: ReturnType<typeof history>[] }>();
    mocks.searchHistories.mockReturnValue(pendingHistory.promise);
    const nextProject = identity === "project" ? create(ProjectSchema, { name: "projects/next" }) : project;
    if (identity === "user-email") mocks.currentUser = { ...mocks.currentUser, email: "bob@example.com" };
    if (identity === "user-name") mocks.currentUser = { ...mocks.currentUser, name: "users/replaced" };
    if (identity === "user-workspace") mocks.currentUser = { ...mocks.currentUser, workspace: "workspaces/next" };
    if (identity === "workspace") mocks.workspace = "workspaces/next";
    view.rerender(<WelcomeQueries project={nextProject} />);
    expect(screen.queryByText("Old history")).toBeNull();
    expect(within(historyRegion()).getByRole("status").textContent).toBe("common.loading");
    await act(async () => {
      pendingHistory.resolve({ queryHistories: [] });
    });
  });

  test("opens history in a new disconnected draft without modifying existing unsaved SQL or executing", async () => {
    const original = getSQLEditorTabsState().addTab({
      statement: "SELECT 'unsaved';",
      status: "DIRTY",
      connection: { instance: "instances/current", database: "instances/current/databases/current" },
    });
    getSQLEditorTabsState().setCurrentTabId("");
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("h1", "SELECT 1;\nSELECT 2;")] });
    render(<WelcomeQueries project={project} />);
    fireEvent.click(await screen.findByRole("button", { name: /SELECT 1; SELECT 2;/ }));
    const state = getSQLEditorTabsState();
    const opened = state.tabsById.get(state.currentTabId)!;
    expect(state.openTmpTabList).toHaveLength(2);
    expect(state.tabsById.get(original.id)).toEqual(original);
    expect(opened.id).not.toBe(original.id);
    expect(opened.title).toBe("Query history");
    expect(opened.statement).toBe("SELECT 1;\nSELECT 2;");
    expect(opened.connection).toEqual({ instance: "", database: "" });
    expect(opened.status).toBe("CLEAN");
    expect(opened.databaseQueryContexts).toBeUndefined();
    expect(mocks.query).not.toHaveBeenCalled();
    expect(mocks.emit).not.toHaveBeenCalled();
  });

  test.each(["project", "user-email", "user-name", "user-workspace", "workspace"])("ignores a history click after its %s context changes", async (identity) => {
    mocks.searchHistories.mockResolvedValue({ queryHistories: [history("h1", "SELECT 1")] });
    render(<WelcomeQueries project={project} />);
    const openHistory = await screen.findByRole("button", { name: /SELECT 1/ });
    if (identity === "project") mocks.editorProject = "projects/next";
    else if (identity === "user-email") mocks.currentUser = { ...mocks.currentUser, email: "bob@example.com" };
    else if (identity === "user-name") mocks.currentUser = { ...mocks.currentUser, name: "users/replaced" };
    else if (identity === "user-workspace") mocks.currentUser = { ...mocks.currentUser, workspace: "workspaces/next" };
    else mocks.workspace = "workspaces/next";
    fireEvent.click(openHistory);
    expect(getSQLEditorTabsState().openTmpTabList).toHaveLength(0);
    expect(mocks.query).not.toHaveBeenCalled();
    expect(mocks.emit).not.toHaveBeenCalled();
  });

  test("opens full history using the actual section action as its focus trigger", async () => {
    render(<WelcomeQueries project={project} />);
    await screen.findByText("sql-editor.landing.no-recent-queries");
    const historyMore = within(historyRegion()).getByRole("button", { name: "sql-editor.landing.view-history" });
    fireEvent.click(historyMore);
    expect(mocks.openSidebar).toHaveBeenCalledWith("HISTORY", historyMore);
  });
});
