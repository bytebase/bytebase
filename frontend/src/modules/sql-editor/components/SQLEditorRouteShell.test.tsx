import { create } from "@bufbuild/protobuf";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { ReactRoute } from "@/app/router";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import {
  type RequestRoleDraft,
  saveAccessGrantDraft,
  wasDeniedQueryRequestDraftDelivered,
} from "@/modules/sql-editor/model/accessGrantDraft";
import type { SQLEditorTab } from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DatabaseMetadataSchema,
  DatabaseSchema$,
} from "@/types/proto-es/v1/database_service_pb";
import { SQLEditorRouteShell } from "./SQLEditorRouteShell";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => {
  const tabsState = {
    tabsById: new Map(),
    openTmpTabList: [] as Array<{ id: string }>,
    currentTabId: "",
    localRevision: 0,
    cancelProjectInitialization: vi.fn(),
    addTab: vi.fn((payload: Partial<SQLEditorTab> = {}) => {
      const tab = {
        id: "tab-1",
        savedQuery: "",
        connection: {
          instance: "",
          database: "",
        },
        ...payload,
      } as SQLEditorTab;
      tabsState.tabsById.set(tab.id, tab);
      tabsState.currentTabId = tab.id;
      return tab;
    }),
    initProject: vi.fn<(project: string, isCurrent?: () => boolean) => Promise<void>>(async () => undefined),
    setCurrentTabId: vi.fn((id: string) => {
      tabsState.currentTabId = id;
    }),
    updateTab: vi.fn((id: string, payload: Partial<SQLEditorTab>) => {
      const tab = tabsState.tabsById.get(id);
      if (tab) Object.assign(tab, payload);
      return tab;
    }),
    updateCurrentTab: vi.fn(),
  };
  const editorState = {
    project: "projects/proj1",
    projectContextReady: true,
    setProjectContextReady: vi.fn(),
    setProject: vi.fn(),
  };
  return {
    tabsState,
    editorState,
    owner: { name: "users/member", email: "member@example.com", workspace: "workspaces/one" },
    fetchQueryHistory: vi.fn(),
    setLinkedQueryHistory: vi.fn(),
    maybeSwitchProject: vi.fn<(project: string) => Promise<string | undefined>>(
      async (project: string) => project
    ),
    setAsidePanelTab: vi.fn(),
    useAppProject: vi.fn((name: string) => ({ name: name || "projects/-1" })),
    clampResultRowsLimit: vi.fn(),
    openAccessGrantDrawer: vi.fn(),
    openRequestRoleSheet: vi.fn(),
    notify: vi.fn(),
    getOrFetchProjectByName: vi.fn(),
    hasInstanceFeature: vi.fn(),
    roleList: [] as Array<{ name: string; permissions: string[] }>,
    cleanupLegacyPouchDatabases: vi.fn(async () => undefined),
    permissionState: {
      missedBasicPermissions: [] as string[],
      missedPermissions: [] as string[],
      permitted: true,
    },
    getOrFetchDatabaseByName: vi.fn(async (name: string) => ({
      name,
      project: "projects/proj1",
    })),
    getOrFetchDatabaseMetadata: vi.fn(),
    fetchInstance: vi.fn<
      (name: string) => Promise<{ name: string } | undefined>
    >(async (name: string) => ({ name })),
    getSavedQueryByName: vi.fn(),
    getOrFetchSavedQueryByName: vi.fn(),
    searchProjects: vi.fn(),
    beforeEach: vi.fn<(guard: Parameters<typeof import("@/app/router").router.beforeEach>[0]) => () => void>(() => vi.fn()),
    navigateReplace: vi.fn(),
    renderRoute: {
      name: "sql-editor.database",
      fullPath:
        "/sql-editor/projects/proj1/instances/inst1/databases/db1?schema=public&table=users",
      hash: "",
      params: {
        project: "proj1",
        instance: "inst1",
        database: "db1",
      },
      query: {
        schema: "public",
        table: "users",
      },
      requiredPermissions: [],
      overrideDocumentTitle: false,
      meta: {},
    } as ReactRoute,
    currentRoute: {
      name: "sql-editor.database",
      fullPath:
        "/sql-editor/projects/proj1/instances/inst1/databases/db1?schema=public&table=users",
      hash: "",
      params: {
        project: "proj1",
        instance: "inst1",
        database: "db1",
      },
      query: {
        schema: "public",
        table: "users",
      },
      requiredPermissions: [],
      overrideDocumentTitle: false,
      meta: {},
    } as ReactRoute,
  };
});

type DatabaseResponse = Awaited<ReturnType<typeof mocks.getOrFetchDatabaseByName>>;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => undefined },
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

vi.mock("@/components/ComponentPermissionGuard", () => ({
  PermissionDeniedFallback: () => <div data-testid="denied" />,
  useComponentPermissionState: vi.fn(() => mocks.permissionState),
  usePermissionDataReady: () => true,
}));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: (name: string) => mocks.useAppProject(name),
}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useClampResultRowsLimitToPolicy: (name: string) => mocks.clampResultRowsLimit(name),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    currentRoute: {
      get value() {
        return mocks.currentRoute;
      },
    },
    beforeEach: mocks.beforeEach,
  },
  useCurrentRoute: () => mocks.renderRoute,
  useNavigate: () => ({
    replace: mocks.navigateReplace,
  }),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      notify: mocks.notify,
      currentUser: mocks.owner,
      getOrFetchProjectByName: mocks.getOrFetchProjectByName,
      hasInstanceFeature: mocks.hasInstanceFeature,
      roleList: mocks.roleList,
      getOrFetchDatabaseByName: mocks.getOrFetchDatabaseByName,
      getOrFetchDatabaseMetadata: mocks.getOrFetchDatabaseMetadata,
      fetchInstance: mocks.fetchInstance,
      getSavedQueryByName: mocks.getSavedQueryByName,
      getOrFetchSavedQueryByName: mocks.getOrFetchSavedQueryByName,
      searchProjects: mocks.searchProjects,
      serverInfo: {
        defaultProject: "projects/proj1",
      },
    }),
  },
}));

vi.mock("./RequestDrawerHost", () => ({
  useRequestDrawerHost: () => ({
    openAccessGrantDrawer: mocks.openAccessGrantDrawer,
    openRequestRoleSheet: mocks.openRequestRoleSheet,
  }),
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: Object.assign(
    (selector: (state: unknown) => unknown) =>
      selector({
        maybeSwitchProject: mocks.maybeSwitchProject,
        setAsidePanelTab: mocks.setAsidePanelTab,
        asidePanelTab: "SCHEMA",
      }),
    {
      getState: () => ({
        fetchQueryHistory: mocks.fetchQueryHistory,
        setLinkedQueryHistory: mocks.setLinkedQueryHistory,
      }),
    }
  ),
}));

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  isSavedQueryReadableV1: vi.fn(() => true),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => mocks.editorState,
  useSQLEditorEditorState: (selector: (state: unknown) => unknown) =>
    selector(mocks.editorState),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => mocks.tabsState,
  useSQLEditorTabState: (selector: (state: unknown) => unknown) =>
    selector(mocks.tabsState),
}));

vi.mock("@/modules/sql-editor/legacy/migration", () => ({
  cleanupLegacyPouchDatabases: mocks.cleanupLegacyPouchDatabases,
}));

vi.mock("./SQLEditorHomePage", () => ({
  SQLEditorHomePage: () => <div data-testid="sql-editor-home" />,
}));

const renderShell = () => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(<SQLEditorRouteShell />);
  });
  return {
    container,
    rerender: () =>
      act(() => {
        root.render(<SQLEditorRouteShell />);
      }),
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  sessionStorage.clear();
  mocks.maybeSwitchProject.mockImplementation(
    async (project: string) => project
  );
  mocks.getOrFetchProjectByName.mockResolvedValue({
    name: "projects/proj1",
    allowRequestRole: true,
  });
  mocks.hasInstanceFeature.mockReturnValue(false);
  mocks.roleList = [
    { name: "roles/sqlEditorReadUser", permissions: ["bb.sql.select"] },
  ];
  mocks.openAccessGrantDrawer.mockReturnValue(true);
  mocks.openRequestRoleSheet.mockReturnValue(true);
  mocks.tabsState.addTab.mockImplementation(
    (payload: Partial<SQLEditorTab> = {}) => {
      const tab = {
        id: "tab-1",
        savedQuery: "",
        connection: {
          instance: "",
          database: "",
        },
        ...payload,
      } as SQLEditorTab;
      mocks.tabsState.tabsById.set(tab.id, tab);
      mocks.tabsState.currentTabId = tab.id;
      return tab;
    }
  );
  mocks.getOrFetchDatabaseByName.mockImplementation(async (name: string) =>
    create(DatabaseSchema$, {
      name,
      project: "projects/proj1",
      instanceResource: {
        name: "instances/inst1",
        engine: Engine.POSTGRES,
      },
    })
  );
  mocks.getOrFetchDatabaseMetadata.mockResolvedValue(
    create(DatabaseMetadataSchema, {
      schemas: [
        {
          name: "public",
          tables: [{ name: "users" }],
        },
      ],
    })
  );
  mocks.fetchInstance.mockImplementation(async (name: string) => ({ name }));
  mocks.getSavedQueryByName.mockImplementation((name: string) => ({
    name,
    project: "projects/proj1",
  }));
  mocks.getOrFetchSavedQueryByName.mockImplementation(async (name: string) => ({
    name,
    project: "projects/proj1",
    database: "instances/inst1/databases/db1",
    content: new TextEncoder().encode("select 1"),
    contentSize: BigInt(new TextEncoder().encode("select 1").length),
  }));
  mocks.editorState.project = "projects/proj1";
  mocks.editorState.projectContextReady = true;
  mocks.cleanupLegacyPouchDatabases.mockResolvedValue(undefined);
  mocks.permissionState = {
    missedBasicPermissions: [],
    missedPermissions: [],
    permitted: true,
  };
  mocks.tabsState.tabsById = new Map();
  mocks.tabsState.openTmpTabList = [];
  mocks.tabsState.currentTabId = "";
  mocks.tabsState.localRevision = 0;
  mocks.owner = { name: "users/member", email: "member@example.com", workspace: "workspaces/one" };
  mocks.renderRoute = {
    ...mocks.renderRoute,
    name: "sql-editor.database",
    params: {
      project: "proj1",
      instance: "inst1",
      database: "db1",
    },
    query: {
      schema: "public",
      table: "users",
    },
    requiredPermissions: [],
  };
  mocks.currentRoute = {
    ...mocks.currentRoute,
    name: "sql-editor.database",
    params: {
      project: "proj1",
      instance: "inst1",
      database: "db1",
    },
    query: {
      schema: "public",
      table: "users",
    },
    requiredPermissions: [],
  };
});

describe("SQLEditorRouteShell", () => {
  test.each(["SELECT retained;", "", "   "])("checks parked CLEAN drafts before unload: SQL=%j", async (statement) => {
    const tab = { id: "retained", statement, savedQuery: "", status: "CLEAN", connection: { instance: "", database: "" } } as SQLEditorTab;
    mocks.tabsState.tabsById.set(tab.id, tab);
    mocks.tabsState.openTmpTabList = [{ id: tab.id }];
    mocks.tabsState.currentTabId = tab.id;
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    const { unmount } = renderShell();
    try {
      await act(async () => { await Promise.resolve(); });
      const event = new Event("beforeunload", { cancelable: true });
      Object.defineProperty(event, "returnValue", { value: "", writable: true });
      window.dispatchEvent(event);
      expect(Reflect.get(event, "returnValue")).toBe(statement.trim() ? "sql-editor.tab.unsaved-changes common.leave-without-saving" : "");
    } finally {
      unmount();
    }
  });

  test.each(["SELECT retained;", "", "   "])("checks parked CLEAN drafts when leaving SQL Editor: SQL=%j", async (statement) => {
    const tab = { id: "retained", statement, savedQuery: "", status: "CLEAN", connection: { instance: "", database: "" } } as SQLEditorTab;
    mocks.tabsState.tabsById.set(tab.id, tab);
    mocks.tabsState.openTmpTabList = [{ id: tab.id }];
    mocks.tabsState.currentTabId = tab.id;
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    const { unmount } = renderShell();
    try {
      await act(async () => { await Promise.resolve(); });
      const guard = mocks.beforeEach.mock.calls.at(-1)![0];
      const next = vi.fn();
      guard({ ...mocks.renderRoute, name: "workspace.home" }, mocks.renderRoute, next);
      if (statement.trim()) {
        expect(confirm).toHaveBeenCalledExactlyOnceWith("sql-editor.tab.unsaved-changes common.leave-without-saving");
        expect(next).toHaveBeenCalledExactlyOnceWith(false);
      } else {
        expect(confirm).not.toHaveBeenCalled();
        expect(next).toHaveBeenCalledExactlyOnceWith();
      }
    } finally {
      confirm.mockRestore();
      unmount();
    }
  });

  test("does not prompt for internal Home navigation with retained CLEAN draft SQL", async () => {
    const tab = { id: "retained", statement: "SELECT retained;", savedQuery: "", status: "CLEAN", connection: { instance: "", database: "" } } as SQLEditorTab;
    mocks.tabsState.tabsById.set(tab.id, tab);
    mocks.tabsState.openTmpTabList = [{ id: tab.id }];
    mocks.tabsState.currentTabId = tab.id;
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "proj1" }, query: {}, fullPath: "/sql-editor/projects/proj1" };
    mocks.currentRoute = mocks.renderRoute;
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    const { unmount } = renderShell();
    try {
      await act(async () => { await Promise.resolve(); });
      const guard = mocks.beforeEach.mock.calls.at(-1)![0];
      const next = vi.fn();
      guard({ ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" }, mocks.renderRoute, next);
      expect(confirm).not.toHaveBeenCalled();
      expect(next).toHaveBeenCalledExactlyOnceWith();
    } finally {
      confirm.mockRestore();
      unmount();
    }
  });

  test.each([false, true])(
    "keeps a remembered dirty session untouched on workspace Home when ready=%s",
    async (ready) => {
      mocks.editorState.project = "projects/retained";
      mocks.editorState.projectContextReady = ready;
      mocks.permissionState.permitted = false;
      const tab = {
        id: "dirty",
        statement: "SELECT unsaved;",
        status: "DIRTY",
        savedQuery: "projects/retained/savedQueries/one",
        connection: { instance: "instances/inst1", database: "instances/inst1/databases/db1" },
      } as SQLEditorTab;
      mocks.tabsState.tabsById.set(tab.id, tab);
      mocks.tabsState.currentTabId = tab.id;
      mocks.tabsState.localRevision = 7;
      mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
      mocks.currentRoute = mocks.renderRoute;
      const { container, unmount } = renderShell();
      await act(async () => { await Promise.resolve(); });

      expect(container.querySelector('[data-testid="sql-editor-home"]')).not.toBeNull();
      expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
      expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
      expect(mocks.editorState.setProject).not.toHaveBeenCalled();
      expect(mocks.editorState.setProjectContextReady).not.toHaveBeenCalled();
      expect(mocks.tabsState.currentTabId).toBe(tab.id);
      expect(mocks.tabsState.localRevision).toBe(7);
      expect(mocks.tabsState.tabsById.get(tab.id)).toBe(tab);
      expect(mocks.useAppProject).not.toHaveBeenCalledWith("projects/retained");
      expect(mocks.clampResultRowsLimit).not.toHaveBeenCalledWith("projects/retained");
      expect(mocks.navigateReplace).not.toHaveBeenCalled();
      unmount();
    }
  );

  test("keeps workspace Home authoritative across state updates and returning to the retained project", async () => {
    const { container, rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    const dirty = mocks.tabsState.tabsById.get("tab-1") as SQLEditorTab;
    dirty.statement = "SELECT unsaved;";
    dirty.status = "DIRTY";
    mocks.tabsState.localRevision++;
    mocks.tabsState.initProject.mockClear();
    mocks.navigateReplace.mockClear();
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { await Promise.resolve(); });
    dirty.connection = { instance: "instances/inst2", database: "" };
    mocks.tabsState.localRevision++;
    rerender();
    await act(async () => { await Promise.resolve(); });
    expect(container.querySelector('[data-testid="sql-editor-home"]')).not.toBeNull();
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    expect(mocks.tabsState.currentTabId).toBe(dirty.id);
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();

    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "proj1" }, fullPath: "/sql-editor/projects/proj1" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { await Promise.resolve(); });
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
    expect(mocks.tabsState.tabsById.get(dirty.id)?.statement).toBe("SELECT unsaved;");
    unmount();
  });

  test("does not let late initial project admission hydrate or connect after workspace Home", async () => {
    mocks.editorState.projectContextReady = false;
    let finishAdmission!: (value: string) => void;
    mocks.maybeSwitchProject.mockImplementationOnce(() => new Promise((resolve) => { finishAdmission = resolve; }));
    const { container, rerender, unmount } = renderShell();
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { finishAdmission("projects/proj1"); });
    expect(container.querySelector('[data-testid="sql-editor-home"]')).not.toBeNull();
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    unmount();
  });

  test("selects an already opened saved query without replacing its dirty statement after Home", async () => {
    const dirty = {
      id: "dirty",
      savedQuery: "projects/proj1/savedQueries/sheet1",
      statement: "SELECT unsaved;",
      status: "DIRTY",
      connection: { instance: "instances/inst1", database: "instances/inst1/databases/db1" },
    } as SQLEditorTab;
    mocks.tabsState.tabsById.set(dirty.id, dirty);
    mocks.tabsState.currentTabId = dirty.id;
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.saved-query", params: { project: "proj1", savedQuery: "sheet1" }, fullPath: "/sql-editor/projects/proj1/savedQueries/sheet1" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { await Promise.resolve(); });
    expect(mocks.tabsState.currentTabId).toBe(dirty.id);
    expect(mocks.tabsState.tabsById.get(dirty.id)).toBe(dirty);
    expect(dirty.statement).toBe("SELECT unsaved;");
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    unmount();
  });

  test("opens a different same-layout saved query target", async () => {
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.saved-query", params: { project: "proj1", savedQuery: "sheet1" }, query: {} };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    mocks.tabsState.addTab.mockClear();
    mocks.renderRoute = { ...mocks.renderRoute, params: { project: "proj1", savedQuery: "sheet2" }, fullPath: "/sql-editor/projects/proj1/savedQueries/sheet2" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { await Promise.resolve(); });
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith(expect.objectContaining({ savedQuery: "projects/proj1/savedQueries/sheet2" }));
    unmount();
  });

  describe.each([false, true])("explicit saved-query scope: restored=%s", (restored) => {
    test.each([
      { query: { schema: "tenant_a", table: "orders" }, scope: { schema: "tenant_a", table: "orders" } },
      { query: { schema: "tenant_a" }, scope: { schema: "tenant_a" } },
      { query: { table: "orders" }, scope: { schema: "", table: "orders" } },
      { query: { schema: "", table: "orders" }, scope: { schema: "", table: "orders" } },
      { query: { schema: "" }, scope: { schema: "" } },
      { query: { table: "" }, scope: {} },
    ])("replaces scope with $query without replacing local SQL", async ({ query, scope }) => {
      const connection = { instance: "instances/inst1", database: "instances/inst1/databases/db1", dataSourceId: "readonly" };
      const existing = {
        id: "retained",
        savedQuery: "projects/proj1/savedQueries/sheet1",
        title: "Local query",
        statement: "SELECT unsaved;",
        status: restored ? "CLEAN" : "DIRTY",
        connection: { ...connection, schema: "old_schema", table: "old_table" },
        databaseQueryContexts: new Map(),
      } as SQLEditorTab;
      if (restored) {
        mocks.editorState.projectContextReady = false;
        mocks.tabsState.initProject.mockImplementationOnce(async () => {
          mocks.tabsState.tabsById.set(existing.id, existing);
          mocks.tabsState.currentTabId = existing.id;
        });
      } else {
        mocks.tabsState.tabsById.set(existing.id, existing);
      }
      mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.saved-query", params: { project: "proj1", savedQuery: "sheet1" }, query, fullPath: "/sql-editor/projects/proj1/savedQueries/sheet1" };
      mocks.currentRoute = mocks.renderRoute;
      const { unmount } = renderShell();
      await act(async () => { await Promise.resolve(); });
      expect(mocks.tabsState.currentTabId).toBe(existing.id);
      expect(mocks.tabsState.tabsById.get(existing.id)).toMatchObject({
        statement: "SELECT unsaved;",
        title: "Local query",
        status: restored ? "CLEAN" : "DIRTY",
        databaseQueryContexts: existing.databaseQueryContexts,
      });
      expect(existing.connection).toEqual({ ...connection, ...scope });
      expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
      expect(mocks.navigateReplace).toHaveBeenLastCalledWith({
        name: "sql-editor.saved-query",
        params: { project: "proj1", savedQuery: "sheet1" },
        query: scope.schema || "table" in scope ? scope : {},
      });
      unmount();
    });
  });

  test("ignores a late saved query fetch after workspace Home", async () => {
    let finishSheet!: (sheet: unknown) => void;
    mocks.getOrFetchSavedQueryByName.mockImplementationOnce(() => new Promise((resolve) => { finishSheet = resolve; }));
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.saved-query", params: { project: "proj1", savedQuery: "sheet1" }, query: {} };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    const isCurrent = mocks.getOrFetchSavedQueryByName.mock.calls[0]?.[2];
    expect(isCurrent).toBeTypeOf("function");
    expect(isCurrent()).toBe(true);
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    expect(isCurrent()).toBe(false);
    await act(async () => {
      finishSheet({ name: "projects/proj1/savedQueries/sheet1", project: "projects/proj1", database: "instances/inst1/databases/db1", content: new TextEncoder().encode("SELECT 1"), contentSize: BigInt(8) });
    });
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    unmount();
  });

  test("honors same-layout project Home while retaining its dirty tab", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    const dirty = mocks.tabsState.tabsById.get("tab-1") as SQLEditorTab;
    dirty.statement = "SELECT unsaved;";
    dirty.status = "DIRTY";
    mocks.tabsState.initProject.mockClear();
    mocks.navigateReplace.mockClear();
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "proj1" }, query: { home: "1" }, fullPath: "/sql-editor/projects/proj1?home=1" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { await Promise.resolve(); });
    expect(mocks.tabsState.currentTabId).toBe("");
    expect(mocks.tabsState.tabsById.get(dirty.id)?.statement).toBe("SELECT unsaved;");
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
    expect(mocks.navigateReplace).toHaveBeenCalledExactlyOnceWith({ name: "sql-editor.project", params: { project: "proj1" }, query: {} });
    unmount();
  });

  test.each(["local", "missing"])("handles a projectless local tab link: %s", async (target) => {
    mocks.editorState.project = "";
    const local = { id: "local", statement: "SELECT unsaved;", status: "DIRTY", savedQuery: "", connection: { instance: "", database: "" } } as SQLEditorTab;
    mocks.tabsState.tabsById.set(local.id, local);
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: { tab: target }, fullPath: `/sql-editor?tab=${target}` };
    mocks.currentRoute = mocks.renderRoute;
    const { unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    expect(mocks.tabsState.currentTabId).toBe(target === "local" ? local.id : "");
    expect(mocks.tabsState.tabsById.get(local.id)).toBe(local);
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
    if (target === "missing") expect(mocks.navigateReplace).toHaveBeenCalledWith({ name: "sql-editor.home" });
    unmount();
  });

  test("rejects local tab links when a project session is retained", async () => {
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: { tab: "local" }, fullPath: "/sql-editor?tab=local" };
    mocks.currentRoute = mocks.renderRoute;
    const { container, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    expect(container.querySelector('[data-testid="sql-editor-home"]')).toBeNull();
    expect(mocks.useAppProject).not.toHaveBeenCalledWith("projects/proj1");
    expect(mocks.navigateReplace).toHaveBeenCalledExactlyOnceWith({ name: "sql-editor.home" });
    expect(mocks.editorState.setProject).not.toHaveBeenCalled();
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    unmount();
  });

  test("invalidates initial tab hydration without changing the local revision on workspace Home", async () => {
    mocks.editorState.projectContextReady = false;
    let finishHydration!: () => void;
    let hydrationCurrent!: () => boolean;
    mocks.tabsState.initProject.mockImplementationOnce((_project, isCurrent) => {
      hydrationCurrent = isCurrent!;
      return new Promise((resolve) => { finishHydration = resolve; });
    });
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    expect(hydrationCurrent()).toBe(true);
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    expect(hydrationCurrent()).toBe(false);
    expect(mocks.tabsState.cancelProjectInitialization).toHaveBeenCalledOnce();
    expect(mocks.tabsState.localRevision).toBe(0);
    await act(async () => { finishHydration(); });
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    unmount();
  });

  test("ignores an initial database read completing after workspace Home", async () => {
    let finishDatabase!: (database: DatabaseResponse) => void;
    mocks.getOrFetchDatabaseByName.mockImplementationOnce(() => new Promise((resolve) => { finishDatabase = resolve; }));
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { finishDatabase(create(DatabaseSchema$, { name: "instances/inst1/databases/db1", project: "projects/proj1" })); });
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    unmount();
  });

  test("ignores a state-to-URL database read completing after workspace Home", async () => {
    let finishSync!: (database: DatabaseResponse) => void;
    let reads = 0;
    mocks.getOrFetchDatabaseByName.mockImplementation((name: string) => {
      if (++reads === 2) return new Promise((resolve) => { finishSync = resolve; });
      return Promise.resolve(create(DatabaseSchema$, { name, project: "projects/proj1" }));
    });
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    expect(finishSync).toBeTypeOf("function");
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { finishSync(create(DatabaseSchema$, { name: "instances/inst1/databases/db1", project: "projects/proj1" })); });
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    unmount();
  });

  test.each(["actor", "workspace", "revision"])("ignores a database read after its %s changes", async (change) => {
    let finishDatabase!: (database: DatabaseResponse) => void;
    mocks.getOrFetchDatabaseByName.mockImplementationOnce(() => new Promise((resolve) => { finishDatabase = resolve; }));
    const { unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    if (change === "actor") mocks.owner.name = "users/another";
    if (change === "workspace") mocks.owner.workspace = "workspaces/two";
    if (change === "revision") mocks.tabsState.localRevision++;
    await act(async () => { finishDatabase(create(DatabaseSchema$, { name: "instances/inst1/databases/db1", project: "projects/proj1" })); });
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    unmount();
  });

  test("ignores a query-history fetch completing after workspace Home", async () => {
    let finishHistory!: (history: unknown) => void;
    mocks.fetchQueryHistory.mockImplementationOnce(() => new Promise((resolve) => { finishHistory = resolve; }));
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.query-history", params: { project: "proj1", queryHistory: "history1" }, query: {} };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => { finishHistory({ statement: "SELECT 1", database: "instances/inst1/databases/db1" }); });
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.setLinkedQueryHistory).not.toHaveBeenCalled();
    expect(mocks.navigateReplace).not.toHaveBeenCalled();
    unmount();
  });

  test.each([false, true])("requires consent before replacing a dirty retained project: accepted=%s", async (accepted) => {
    const dirty = { id: "dirty", savedQuery: "", statement: "SELECT unsaved;", status: "DIRTY", connection: { instance: "", database: "" } } as SQLEditorTab;
    mocks.tabsState.tabsById.set(dirty.id, dirty);
    mocks.tabsState.currentTabId = dirty.id;
    mocks.tabsState.localRevision = 4;
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "another" }, query: {}, fullPath: "/sql-editor/projects/another" };
    mocks.currentRoute = mocks.renderRoute;
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(accepted);
    let finishAdmission!: (project: string) => void;
    if (accepted) mocks.maybeSwitchProject.mockImplementationOnce(() => new Promise((resolve) => { finishAdmission = resolve; }));
    const { container, unmount } = renderShell();
    expect(container.querySelector('[data-testid="sql-editor-home"]')).toBeNull();
    expect(confirm).toHaveBeenCalledExactlyOnceWith("sql-editor.tab.unsaved-changes common.leave-without-saving");
    if (accepted) {
      expect(mocks.maybeSwitchProject).toHaveBeenCalledWith("projects/another", expect.any(Function));
      await act(async () => { finishAdmission("projects/another"); });
      expect(mocks.tabsState.initProject).toHaveBeenCalled();
    } else {
      await act(async () => { await Promise.resolve(); });
      expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
      expect(mocks.editorState.setProjectContextReady).not.toHaveBeenCalled();
      expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
      expect(mocks.navigateReplace).toHaveBeenCalledExactlyOnceWith({ name: "sql-editor.home" });
    }
    expect(mocks.editorState.project).toBe("projects/proj1");
    expect(mocks.tabsState.tabsById.get(dirty.id)).toBe(dirty);
    expect(mocks.tabsState.currentTabId).toBe(dirty.id);
    expect(mocks.tabsState.localRevision).toBe(4);
    confirm.mockRestore();
    unmount();
  });

  test("does not admit a cross-project destination after consent changes identity", async () => {
    mocks.tabsState.tabsById.set("dirty", { id: "dirty", savedQuery: "", statement: "SELECT unsaved;", status: "DIRTY", connection: { instance: "", database: "" } } as SQLEditorTab);
    mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "another" }, query: {} };
    mocks.currentRoute = mocks.renderRoute;
    const confirm = vi.spyOn(window, "confirm").mockImplementation(() => {
      mocks.owner.name = "users/another";
      return true;
    });
    const { unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
    confirm.mockRestore();
    unmount();
  });

  test.each([
    { source: "", savedQuery: "", statement: "SELECT retained;", accepted: false, title: "projectless draft canceled" },
    { source: "", savedQuery: "", statement: "SELECT retained;", accepted: true, title: "projectless draft accepted" },
    { source: "projects/proj1", savedQuery: "projects/proj1/savedQueries/sheet1", statement: "", accepted: false, title: "cleared saved query canceled" },
    { source: "projects/proj1", savedQuery: "projects/proj1/savedQueries/sheet1", statement: "", accepted: true, title: "cleared saved query accepted" },
  ])("protects every unsaved source on explicit project entry: $title", async ({ source, savedQuery, statement, accepted }) => {
    mocks.editorState.project = source;
    const dirty = { id: "dirty", savedQuery, statement, status: "DIRTY", connection: { instance: "", database: "" } } as SQLEditorTab;
    mocks.tabsState.tabsById.set(dirty.id, dirty);
    mocks.tabsState.currentTabId = dirty.id;
    mocks.tabsState.localRevision = 9;
    mocks.renderRoute = source
      ? { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "proj1" }, query: {}, fullPath: "/sql-editor/projects/proj1" }
      : { ...mocks.renderRoute, name: "sql-editor.home", params: {}, query: { tab: dirty.id }, fullPath: "/sql-editor?tab=dirty" };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    const retainedTabs = mocks.tabsState.tabsById;
    mocks.maybeSwitchProject.mockClear();
    mocks.tabsState.initProject.mockClear();
    mocks.editorState.setProject.mockClear();
    mocks.editorState.setProjectContextReady.mockClear();
    mocks.navigateReplace.mockClear();
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(accepted);
    try {
      mocks.renderRoute = { ...mocks.renderRoute, name: "sql-editor.project", params: { project: "another" }, query: {}, fullPath: "/sql-editor/projects/another" };
      mocks.currentRoute = mocks.renderRoute;
      rerender();
      await act(async () => { await Promise.resolve(); });
      expect(confirm).toHaveBeenCalledExactlyOnceWith("sql-editor.tab.unsaved-changes common.leave-without-saving");
      if (accepted) {
        expect(mocks.maybeSwitchProject).toHaveBeenCalledWith("projects/another", expect.any(Function));
        expect(mocks.tabsState.initProject).toHaveBeenCalled();
      } else {
        expect(mocks.navigateReplace).toHaveBeenCalledExactlyOnceWith({ name: "sql-editor.home" });
        expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
        expect(mocks.tabsState.initProject).not.toHaveBeenCalled();
        expect(mocks.editorState.setProject).not.toHaveBeenCalled();
        expect(mocks.editorState.setProjectContextReady).not.toHaveBeenCalled();
        expect(mocks.editorState.project).toBe(source);
        expect(mocks.tabsState.tabsById).toBe(retainedTabs);
        expect(mocks.tabsState.tabsById.get(dirty.id)).toBe(dirty);
        expect(mocks.tabsState.currentTabId).toBe(dirty.id);
        expect(mocks.tabsState.localRevision).toBe(9);
      }
    } finally {
      confirm.mockRestore();
      unmount();
    }
  });

  test("shows loading without the editor controls until the admitted project is ready", async () => {
    mocks.editorState.projectContextReady = false;
    const { container, rerender, unmount } = renderShell();
    await act(async () => { await Promise.resolve(); });
    expect(container.querySelector('[data-testid="sql-editor-home"]')).toBeNull();
    expect(container.querySelector('[role="status"]')?.textContent).toBe("common.loading");
    mocks.editorState.projectContextReady = true;
    rerender();
    expect(container.querySelector('[data-testid="sql-editor-home"]')).not.toBeNull();
    expect(container.querySelector('[role="status"]')).toBeNull();
    unmount();
  });

  test.each([false, true])(
    "restores project tabs but honors an explicit landing intent: landing=%s",
    async (landing) => {
      mocks.editorState.projectContextReady = false;
      mocks.renderRoute = {
        ...mocks.renderRoute,
        name: "sql-editor.project",
        fullPath: `/sql-editor/projects/proj1${landing ? "?home=1" : ""}`,
        params: { project: "proj1" },
        query: landing ? { home: "1" } : {},
      };
      mocks.currentRoute = mocks.renderRoute;
      const restoredTab = {
        id: "restored",
        statement: "SELECT 42;",
        savedQuery: "",
        connection: {
          instance: "instances/inst1",
          database: "instances/inst1/databases/db1",
        },
      } as SQLEditorTab;
      let finishHydration: (() => void) | undefined;
      mocks.tabsState.initProject.mockImplementationOnce(
        () =>
          new Promise<undefined>((resolve) => {
            finishHydration = () => {
              mocks.tabsState.tabsById.set(restoredTab.id, restoredTab);
              mocks.tabsState.currentTabId = restoredTab.id;
              resolve(undefined);
            };
          })
      );
      const { unmount } = renderShell();
      await act(async () => {
        await Promise.resolve();
      });
      expect(mocks.tabsState.setCurrentTabId).not.toHaveBeenCalled();
      await act(async () => {
        finishHydration?.();
      });
      expect(mocks.tabsState.currentTabId).toBe(landing ? "" : restoredTab.id);
      expect(mocks.tabsState.tabsById).toEqual(
        new Map([[restoredTab.id, restoredTab]])
      );
      expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
      if (landing) {
        expect(mocks.navigateReplace).toHaveBeenCalledWith({
          name: "sql-editor.project",
          params: { project: "proj1" },
          query: {},
        });
      } else {
        expect(mocks.navigateReplace).toHaveBeenCalledWith(
          expect.objectContaining({ name: "sql-editor.database" })
        );
      }
      unmount();
    }
  );

  test("does not apply a landing intent to a database route", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { ...mocks.renderRoute.query, home: "1" },
    };
    mocks.currentRoute = mocks.renderRoute;
    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    expect(mocks.tabsState.currentTabId).toBe("tab-1");
    expect(mocks.tabsState.setCurrentTabId).not.toHaveBeenCalled();
    unmount();
  });

  test("opens a prefilled Access Grant draft after the database route is ready", async () => {
    const draft = {
      project: "projects/proj1",
      sourceDatabase: "instances/inst1/databases/db1",
      targets: ["instances/inst1/databases/db1"],
      statement: "SELECT id FROM users",
      schema: "public",
      reason: "Investigate a reported account issue",
    };
    const accessGrantDraftKey = saveAccessGrantDraft(draft);
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { accessGrantDraftKey },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.openAccessGrantDrawer).toHaveBeenCalledOnce();
    expect(mocks.openAccessGrantDrawer).toHaveBeenCalledWith({
      query: draft.statement,
      targets: draft.targets,
      schema: draft.schema,
      reason: draft.reason,
    });
    expect(sessionStorage.getItem(accessGrantDraftKey)).toBeNull();
    expect(wasDeniedQueryRequestDraftDelivered(accessGrantDraftKey)).toBe(true);
    expect(mocks.navigateReplace).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "sql-editor.database",
        query: {},
      })
    );
    unmount();
  });

  test.each([true, false])(
    "opens an Access Grant draft with its explicit unmask=%s preference",
    async (unmask) => {
      const draft = {
        project: "projects/proj1",
        sourceDatabase: "instances/inst1/databases/db1",
        targets: [
          "instances/inst1/databases/db1",
          "instances/inst1/databases/db2",
        ],
        statement: "SELECT email FROM public.users WHERE id = 42;",
        schema: "public",
        container: "tenant1",
        unmask,
      };
      const accessGrantDraftKey = saveAccessGrantDraft(draft);
      mocks.renderRoute = {
        ...mocks.renderRoute,
        query: { accessGrantDraftKey },
      };
      mocks.currentRoute = mocks.renderRoute;

      const { unmount } = renderShell();
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
        await Promise.resolve();
      });

      expect(mocks.openAccessGrantDrawer).toHaveBeenCalledOnce();
      expect(mocks.openAccessGrantDrawer).toHaveBeenCalledWith({
        query: draft.statement,
        targets: draft.targets,
        schema: draft.schema,
        container: draft.container,
        unmask,
      });
      expect(wasDeniedQueryRequestDraftDelivered(accessGrantDraftKey)).toBe(true);
      unmount();
    }
  );

  test("opens a project instance draft when workspace IDs collide", async () => {
    const sourceDatabase =
      "projects/proj1/instances/inst1/databases/db1";
    const accessGrantDraftKey = saveAccessGrantDraft({
      project: "projects/proj1",
      sourceDatabase,
      targets: [sourceDatabase],
      statement: "SELECT id FROM users",
    });
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: {
        parent: "projects/proj1/instances/inst1",
        accessGrantDraftKey,
      },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.getOrFetchDatabaseByName).toHaveBeenCalledWith(sourceDatabase);
    expect(mocks.getOrFetchDatabaseByName).not.toHaveBeenCalledWith(
      "instances/inst1/databases/db1"
    );
    expect(mocks.openAccessGrantDrawer).toHaveBeenCalledWith({
      query: "SELECT id FROM users",
      targets: [sourceDatabase],
    });
    expect(wasDeniedQueryRequestDraftDelivered(accessGrantDraftKey)).toBe(true);
    unmount();
  });

  test("opens a draft when an already mounted editor receives a database route", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });
    mocks.openAccessGrantDrawer.mockClear();
    mocks.tabsState.addTab.mockClear();
    const accessGrantDraftKey = saveAccessGrantDraft({
      project: "projects/proj1",
      sourceDatabase: "instances/inst1/databases/db1",
      targets: ["instances/inst1/databases/db1"],
      statement: "SELECT id FROM users",
    });
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { accessGrantDraftKey },
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.openAccessGrantDrawer).toHaveBeenCalledOnce();
    expect(mocks.openAccessGrantDrawer).toHaveBeenCalledWith({
      query: "SELECT id FROM users",
      targets: ["instances/inst1/databases/db1"],
    });
    expect(mocks.navigateReplace).toHaveBeenCalledWith(
      expect.objectContaining({ query: {} })
    );
    unmount();
  });

  test("opens a prefilled Request Role sheet for a non-JIT denied query", async () => {
    const draft: RequestRoleDraft = {
      kind: "requestRole",
      project: "projects/proj1",
      sourceDatabase: "instances/inst1/databases/db1",
      targets: ["instances/inst1/databases/db1"],
      resources: [
        "instances/inst1/databases/db1/schemas/public/tables/users",
      ],
      statement: "SELECT id FROM users",
      requiredPermissions: ["bb.sql.select"],
    };
    const accessGrantDraftKey = saveAccessGrantDraft(draft);
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { accessGrantDraftKey },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.openAccessGrantDrawer).not.toHaveBeenCalled();
    expect(mocks.openRequestRoleSheet).toHaveBeenCalledOnce();
    expect(mocks.openRequestRoleSheet).toHaveBeenCalledWith({
      project: expect.objectContaining({ name: "projects/proj1" }),
      requiredPermissions: ["bb.sql.select"],
      initialRole: "roles/sqlEditorReadUser",
      initialDatabaseResources: [
        expect.objectContaining({
          databaseFullName: "instances/inst1/databases/db1",
          schema: "public",
          table: "users",
        }),
      ],
    });
    expect(sessionStorage.getItem(accessGrantDraftKey)).toBeNull();
    expect(wasDeniedQueryRequestDraftDelivered(accessGrantDraftKey)).toBe(true);
    unmount();
  });

  test("does not mark a draft delivered when another request drawer stays open", async () => {
    const accessGrantDraftKey = saveAccessGrantDraft({
      project: "projects/proj1",
      sourceDatabase: "instances/inst1/databases/db1",
      targets: ["instances/inst1/databases/db1"],
      statement: "SELECT 1",
    });
    mocks.openAccessGrantDrawer.mockReturnValue(false);
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { accessGrantDraftKey },
    };
    mocks.currentRoute = mocks.renderRoute;
    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(wasDeniedQueryRequestDraftDelivered(accessGrantDraftKey)).toBe(false);
    expect(mocks.notify).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL" })
    );
    unmount();
  });

  test("warns when a draft link has expired", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { accessGrantDraftKey: "missing" },
    };
    mocks.currentRoute = mocks.renderRoute;
    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.openAccessGrantDrawer).not.toHaveBeenCalled();
    expect(mocks.notify).toHaveBeenCalledWith(
      expect.objectContaining({
        style: "CRITICAL",
        title: "sql-editor.access-request-draft-unavailable",
      })
    );
    unmount();
  });

  test("does not open a draft for a different database than the route", async () => {
    const accessGrantDraftKey = saveAccessGrantDraft({
      project: "projects/proj1",
      sourceDatabase: "instances/inst1/databases/other",
      targets: ["instances/inst1/databases/other"],
      statement: "SELECT 1",
    });
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { accessGrantDraftKey },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.openAccessGrantDrawer).not.toHaveBeenCalled();
    expect(mocks.notify).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL" })
    );
    unmount();
  });
  test("renders workspace Home without waiting for legacy cleanup", async () => {
    let finishCleanup: (value: undefined) => void;
    const cleanup = new Promise<undefined>((resolve) => {
      finishCleanup = resolve;
    });
    mocks.editorState.project = "";
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.home",
      params: {},
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    mocks.cleanupLegacyPouchDatabases.mockReturnValueOnce(cleanup);

    const { container, unmount } = renderShell();

    expect(
      container.querySelector('[data-testid="sql-editor-home"]')
    ).not.toBeNull();

    await act(async () => {
      finishCleanup(undefined);
      await cleanup;
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(
      container.querySelector('[data-testid="sql-editor-home"]')
    ).not.toBeNull();
    unmount();
  });

  test("renders the project selector before workspace-level route permissions", async () => {
    mocks.editorState.project = "";
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.home",
      params: {},
      query: {},
      requiredPermissions: ["bb.projects.get"],
    };
    mocks.currentRoute = mocks.renderRoute;
    mocks.permissionState = {
      missedBasicPermissions: ["bb.roles.list"],
      missedPermissions: ["bb.projects.get"],
      permitted: false,
    };

    const { container, unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(
      container.querySelector('[data-testid="sql-editor-home"]')
    ).not.toBeNull();
    expect(container.querySelector('[data-testid="denied"]')).toBeNull();
    unmount();
  });

  test("does not auto-select a project when the editor has no selection", async () => {
    mocks.editorState.project = "";
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor",
      params: {},
      query: {},
    };
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor",
      params: {},
      query: {},
    };
    mocks.maybeSwitchProject.mockImplementation(async (project: string) =>
      project ? project : undefined
    );

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.searchProjects).not.toHaveBeenCalled();
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalledWith(
      "projects/proj1"
    );
    expect(mocks.editorState.setProject).toHaveBeenCalledWith("");
    unmount();
  });

  test("does not restore the default project when it is the only project", async () => {
    mocks.editorState.project = "projects/proj1";
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor",
      params: {},
      query: {},
    };
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor",
      params: {},
      query: {},
    };
    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.searchProjects).not.toHaveBeenCalled();
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalledWith(
      "projects/proj1"
    );
    expect(mocks.editorState.setProject).toHaveBeenCalledWith("");
    unmount();
  });

  test("keeps a restored data explorer tab that matches the database route", async () => {
    mocks.editorState.projectContextReady = false;
    mocks.tabsState.initProject.mockImplementationOnce(async () => {
      const tab = {
        id: "explorer",
        savedQuery: "",
        mode: "DATA_EXPLORER",
        connection: {
          instance: "instances/inst1",
          database: "instances/inst1/databases/db1",
          schema: "public",
          table: "users",
        },
        dataExplorer: {
          filter: "WHERE active = true",
          initialized: false,
        },
      } as SQLEditorTab;
      mocks.tabsState.tabsById.set(tab.id, tab);
      mocks.tabsState.currentTabId = tab.id;
    });

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.tabsState.currentTabId).toBe("explorer");

    unmount();
  });

  test("opens a query tab instead of reusing a restored data explorer tab for a guided query", async () => {
    mocks.editorState.projectContextReady = false;
    mocks.tabsState.initProject.mockImplementationOnce(async () => {
      const tab = {
        id: "explorer",
        savedQuery: "",
        mode: "DATA_EXPLORER",
        connection: {
          instance: "instances/inst1",
          database: "instances/inst1/databases/db1",
          schema: "public",
          table: "users",
        },
        dataExplorer: {
          filter: "WHERE active = true",
          initialized: false,
        },
      } as SQLEditorTab;
      mocks.tabsState.tabsById.set(tab.id, tab);
      mocks.tabsState.currentTabId = tab.id;
    });
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: {
        schema: "public",
        table: "users",
        intro: "run-query",
      },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
      statement: 'SELECT * FROM "public"."users" LIMIT 50;',
    });
    expect(mocks.tabsState.currentTabId).toBe("tab-1");

    unmount();
  });

  test("seeds database route tabs with schema and table from the URL", async () => {
    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });
    expect(mocks.navigateReplace).toHaveBeenCalledWith({
      name: "sql-editor.database",
      params: {
        project: "proj1",
        instance: "inst1",
        database: "db1",
      },
      query: {
        table: "users",
        schema: "public",
      },
    });

    unmount();
  });

  test("generates a SELECT statement for a guided query target", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: {
        schema: "public",
        table: "users",
        intro: "run-query",
      },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.getOrFetchDatabaseMetadata).toHaveBeenCalledWith({
      database: "instances/inst1/databases/db1",
      silent: true,
    });
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
      statement: 'SELECT * FROM "public"."users" LIMIT 50;',
    });

    unmount();
  });

  test("generates a SELECT statement when a mounted editor receives a guided query route", async () => {
    const { rerender, unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });
    mocks.tabsState.addTab.mockClear();

    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: {
        schema: "public",
        table: "users",
        intro: "run-query",
      },
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
      statement: 'SELECT * FROM "public"."users" LIMIT 50;',
    });

    unmount();
  });

  test("does not generate a statement outside the guided query intro", async () => {
    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.getOrFetchDatabaseMetadata).not.toHaveBeenCalled();
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });

    unmount();
  });

  test("does not generate a guided statement for an unknown table", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: {
        schema: "public",
        table: "missing",
        intro: "run-query",
      },
    };
    mocks.currentRoute = mocks.renderRoute;

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "missing",
      },
      mode: "SAVED_QUERY",
    });

    unmount();
  });

  test("uses the render route when the imperative router snapshot is still on the parent route", async () => {
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor",
      params: {},
      query: {},
      requiredPermissions: [],
    };

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });
    expect(mocks.navigateReplace).toHaveBeenCalledWith({
      name: "sql-editor.database",
      params: {
        project: "proj1",
        instance: "inst1",
        database: "db1",
      },
      query: {
        table: "users",
        schema: "public",
      },
    });

    unmount();
  });

  test("opens the database route when the editor is already on that project", async () => {
    mocks.editorState.project = "projects/proj1";
    let switchProjectCallCount = 0;
    mocks.maybeSwitchProject.mockImplementation(async (project: string) => {
      switchProjectCallCount++;
      return switchProjectCallCount === 1 ? project : undefined;
    });

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });

    unmount();
  });

  test("connects a corrected database route after an unresolved initial database", async () => {
    const databaseRoute = mocks.renderRoute;
    mocks.getOrFetchDatabaseByName.mockImplementation(async (name: string) =>
      create(DatabaseSchema$, {
        name: name.endsWith("/missing") ? "instances/-1/databases/-1" : name,
        project: "projects/proj1",
      })
    );
    mocks.renderRoute = {
      ...databaseRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/missing",
      params: { project: "proj1", instance: "inst1", database: "missing" },
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();

    mocks.renderRoute = databaseRoute;
    mocks.currentRoute = databaseRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledOnce();
    expect(
      mocks.tabsState.tabsById.get(mocks.tabsState.currentTabId)?.connection
    ).toEqual({
      instance: "instances/inst1",
      database: "instances/inst1/databases/db1",
      schema: "public",
      table: "users",
    });
    expect(mocks.tabsState.addTab.mock.calls[0][0]).not.toHaveProperty(
      "statement"
    );
    unmount();
  });

  test("does not duplicate the connected draft when its URL is synchronized", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    const tab = mocks.tabsState.tabsById.get(mocks.tabsState.currentTabId);
    tab.statement = "SELECT 1 AS unsaved_draft";
    tab.connection.database = "instances/inst1/databases/db2";
    mocks.renderRoute = {
      ...mocks.renderRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/db2",
      params: { project: "proj1", instance: "inst1", database: "db2" },
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledOnce();
    expect(mocks.tabsState.tabsById.get(mocks.tabsState.currentTabId)).toBe(
      tab
    );
    expect(tab.statement).toBe("SELECT 1 AS unsaved_draft");
    unmount();
  });

  test("keeps the canonical project connection when URL sync removes its parent", async () => {
    const parent = "projects/proj1/instances/inst1";
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { ...mocks.renderRoute.query, parent },
    };
    mocks.currentRoute = mocks.renderRoute;
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    mocks.renderRoute = {
      ...mocks.renderRoute,
      query: { schema: "public", table: "users" },
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledOnce();
    expect(
      mocks.tabsState.tabsById.get(mocks.tabsState.currentTabId)?.connection
        .database
    ).toBe(`${parent}/databases/db1`);
    unmount();
  });

  test("connects a different instance route after bootstrap", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    mocks.tabsState.addTab.mockClear();
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.instance",
      fullPath: "/sql-editor/projects/proj1/instances/inst2",
      params: { project: "proj1", instance: "inst2" },
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledOnce();
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: { instance: "instances/inst2", database: "" },
      mode: "SAVED_QUERY",
    });
    unmount();
  });

  test("ignores a late database resolution after a newer route is connected", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    mocks.tabsState.addTab.mockClear();
    let resolveDatabase!: (
      database: ReturnType<typeof create<typeof DatabaseSchema$>>
    ) => void;
    mocks.getOrFetchDatabaseByName.mockImplementation((name: string) => {
      if (name.endsWith("/slow"))
        return new Promise((resolve) => {
          resolveDatabase = resolve;
        });
      return Promise.resolve(
        create(DatabaseSchema$, { name, project: "projects/proj1" })
      );
    });
    mocks.renderRoute = {
      ...mocks.renderRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/slow",
      params: { project: "proj1", instance: "inst1", database: "slow" },
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });
    expect(resolveDatabase).toBeTypeOf("function");
    mocks.renderRoute = {
      ...mocks.renderRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/latest",
      params: { project: "proj1", instance: "inst1", database: "latest" },
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });
    await act(async () => {
      resolveDatabase(
        create(DatabaseSchema$, {
          name: "instances/inst1/databases/slow",
          project: "projects/proj1",
        })
      );
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledOnce();
    expect(
      mocks.tabsState.tabsById.get(mocks.tabsState.currentTabId)?.connection
        .database
    ).toBe("instances/inst1/databases/latest");
    unmount();
  });

  test("does not let a late old URL sync replace a newer database route", async () => {
    let resolveOldSync!: (
      database: ReturnType<typeof create<typeof DatabaseSchema$>>
    ) => void;
    let firstDatabaseReads = 0;
    mocks.getOrFetchDatabaseByName.mockImplementation((name: string) => {
      if (
        name === "instances/inst1/databases/db1" &&
        ++firstDatabaseReads === 2
      )
        return new Promise((resolve) => {
          resolveOldSync = resolve;
        });
      return Promise.resolve(
        create(DatabaseSchema$, { name, project: "projects/proj1" })
      );
    });
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    expect(resolveOldSync).toBeTypeOf("function");
    mocks.renderRoute = {
      ...mocks.renderRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/latest",
      params: { project: "proj1", instance: "inst1", database: "latest" },
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });
    await act(async () => {
      resolveOldSync(
        create(DatabaseSchema$, {
          name: "instances/inst1/databases/db1",
          project: "projects/proj1",
        })
      );
    });

    expect(mocks.navigateReplace).not.toHaveBeenCalledWith(
      expect.objectContaining({
        name: "sql-editor.database",
        params: expect.objectContaining({ database: "db1" }),
      })
    );
    expect(
      mocks.tabsState.tabsById.get(mocks.tabsState.currentTabId)?.connection
        .database
    ).toBe("instances/inst1/databases/latest");
    unmount();
  });

  test("does not connect a deferred target after the shell unmounts", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    mocks.tabsState.addTab.mockClear();
    let resolveDatabase!: (
      database: ReturnType<typeof create<typeof DatabaseSchema$>>
    ) => void;
    mocks.getOrFetchDatabaseByName.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveDatabase = resolve;
        })
    );
    mocks.renderRoute = {
      ...mocks.renderRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/slow",
      params: { project: "proj1", instance: "inst1", database: "slow" },
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });
    expect(resolveDatabase).toBeTypeOf("function");
    unmount();
    await act(async () => {
      resolveDatabase(
        create(DatabaseSchema$, {
          name: "instances/inst1/databases/slow",
          project: "projects/proj1",
        })
      );
    });

    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
  });

  test("does not switch project when a corrected route resolves outside the active project", async () => {
    const { rerender, unmount } = renderShell();
    await act(async () => {
      await Promise.resolve();
    });
    mocks.tabsState.addTab.mockClear();
    mocks.maybeSwitchProject.mockClear();
    mocks.getOrFetchDatabaseByName.mockResolvedValue(
      create(DatabaseSchema$, {
        name: "instances/inst1/databases/other",
        project: "projects/other",
      })
    );
    mocks.renderRoute = {
      ...mocks.renderRoute,
      fullPath: "/sql-editor/projects/proj1/instances/inst1/databases/other",
      params: { project: "proj1", instance: "inst1", database: "other" },
      query: {},
    };
    mocks.currentRoute = mocks.renderRoute;
    rerender();
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).not.toHaveBeenCalled();
    expect(mocks.maybeSwitchProject).not.toHaveBeenCalled();
    expect(mocks.editorState.project).toBe("projects/proj1");
    unmount();
  });

  test("resolves a project instance database without a parent query", async () => {
    const parent = "projects/proj1/instances/inst1";
    mocks.getOrFetchDatabaseByName.mockImplementation(async (name: string) =>
      name.startsWith("projects/")
        ? { name, project: "projects/proj1" }
        : {
            name: "instances/-1/databases/-1",
            project: "projects/-1",
          }
    );

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.getOrFetchDatabaseByName).toHaveBeenNthCalledWith(
      1,
      "instances/inst1/databases/db1"
    );
    expect(mocks.getOrFetchDatabaseByName).toHaveBeenNthCalledWith(
      2,
      `${parent}/databases/db1`
    );
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: parent,
        database: `${parent}/databases/db1`,
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });
    expect(mocks.navigateReplace).toHaveBeenCalledWith({
      name: "sql-editor.database",
      params: {
        project: "proj1",
        instance: "inst1",
        database: "db1",
      },
      query: {
        table: "users",
        schema: "public",
      },
    });

    unmount();
  });

  test("restores a project instance connection without a parent query", async () => {
    const parent = "projects/proj1/instances/inst1";
    mocks.fetchInstance.mockImplementation(async (name: string) =>
      name.startsWith("projects/") ? { name } : undefined
    );
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.instance",
      params: {
        project: "proj1",
        instance: "inst1",
      },
      query: {},
    };
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor.instance",
      params: {
        project: "proj1",
        instance: "inst1",
      },
      query: {},
    };

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.fetchInstance).toHaveBeenNthCalledWith(
      1,
      "instances/inst1"
    );
    expect(mocks.fetchInstance).toHaveBeenNthCalledWith(2, parent);
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: parent,
        database: "",
      },
      mode: "SAVED_QUERY",
    });
    expect(mocks.navigateReplace).toHaveBeenCalledWith({
      name: "sql-editor.instance",
      params: {
        project: "proj1",
        instance: "inst1",
      },
      query: {},
    });

    unmount();
  });

  test("opens the database route when project context enrichment fails after database fetch", async () => {
    mocks.editorState.project = "projects/other";
    let switchProjectCallCount = 0;
    mocks.maybeSwitchProject.mockImplementation(async (project: string) => {
      switchProjectCallCount++;
      return switchProjectCallCount === 1 ? project : undefined;
    });

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.editorState.setProject).toHaveBeenCalledWith("projects/proj1");
    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });

    unmount();
  });

  test("does not downgrade a database deep link while the tab connection is pending", async () => {
    mocks.tabsState.addTab.mockImplementation(
      (payload: Partial<SQLEditorTab> = {}) =>
        ({
          id: "tab-pending",
          savedQuery: "",
          connection: {
            instance: "",
            database: "",
          },
          ...payload,
        }) as SQLEditorTab
    );

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "users",
      },
      mode: "SAVED_QUERY",
    });
    expect(mocks.navigateReplace).not.toHaveBeenCalledWith({
      name: "sql-editor.project",
      params: {
        project: "proj1",
      },
      query: {
        table: "users",
      },
    });

    unmount();
  });

  test("restores the sidebar tab from project-scoped localStorage", async () => {
    localStorage.setItem(
      "bb.sql-editor.sidebar.last-visited-tab.projects/proj1",
      JSON.stringify("SAVED_QUERY")
    );

    const { unmount } = renderShell();

    await act(async () => {
      await sqlEditorEvents.emit("project-context-ready", {
        project: "projects/proj1",
      });
      await new Promise((resolve) => requestAnimationFrame(resolve));
    });

    expect(mocks.setAsidePanelTab).toHaveBeenCalledWith("SAVED_QUERY");

    unmount();
  });

  test("defaults the sidebar to schema for a database route", async () => {
    const { unmount } = renderShell();

    mocks.setAsidePanelTab.mockClear();
    await act(async () => {
      await sqlEditorEvents.emit("project-context-ready", {
        project: "projects/proj1",
      });
      await new Promise((resolve) => requestAnimationFrame(resolve));
    });

    expect(mocks.setAsidePanelTab).toHaveBeenLastCalledWith("SCHEMA");

    unmount();
  });

  test("defaults the sidebar to saved queries for a project route", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.project",
      params: { project: "proj1" },
      query: {},
    };
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor.project",
      params: { project: "proj1" },
      query: {},
    };

    const { unmount } = renderShell();

    mocks.setAsidePanelTab.mockClear();
    await act(async () => {
      await sqlEditorEvents.emit("project-context-ready", {
        project: "projects/proj1",
      });
      await new Promise((resolve) => requestAnimationFrame(resolve));
    });

    expect(mocks.setAsidePanelTab).toHaveBeenLastCalledWith("SAVED_QUERY");

    unmount();
  });

  test("updates a stale database URL when the active tab is disconnected", async () => {
    mocks.tabsState.tabsById.set("tab-blank", {
      id: "tab-blank",
      savedQuery: "",
      connection: {
        instance: "",
        database: "",
      },
    } as SQLEditorTab);
    mocks.tabsState.currentTabId = "tab-blank";
    mocks.tabsState.addTab.mockImplementation(
      (payload: Partial<SQLEditorTab> = {}) => {
        const tab = {
          id: "tab-from-route",
          savedQuery: "",
          connection: {
            instance: "",
            database: "",
          },
          ...payload,
        } as SQLEditorTab;
        mocks.tabsState.tabsById.set(tab.id, tab);
        return tab;
      }
    );

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.navigateReplace).toHaveBeenCalledWith({
      name: "sql-editor.project",
      params: {
        project: "proj1",
      },
      query: {},
    });

    unmount();
  });

  test("seeds saved query route tabs with schema and table from the URL", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.saved-query",
      params: {
        project: "proj1",
        savedQuery: "sheet1",
      },
      query: {
        schema: "public",
        table: "SUPPORDERS_VIS.items",
      },
      requiredPermissions: [],
    };
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor.saved-query",
      params: {
        project: "proj1",
        savedQuery: "sheet1",
      },
      query: {
        schema: "public",
        table: "SUPPORDERS_VIS.items",
      },
      requiredPermissions: [],
    };

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.tabsState.addTab).toHaveBeenCalledWith({
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "SUPPORDERS_VIS.items",
      },
      savedQuery: "projects/proj1/savedQueries/sheet1",
      title: undefined,
      statement: "select 1",
      status: "CLEAN",
    });

    unmount();
  });

  test("keeps schema and table query parameters when syncing saved query tabs", async () => {
    mocks.renderRoute = {
      ...mocks.renderRoute,
      name: "sql-editor.project",
      params: {
        project: "proj1",
      },
      query: {},
      requiredPermissions: [],
    };
    mocks.currentRoute = {
      ...mocks.currentRoute,
      name: "sql-editor.project",
      params: {
        project: "proj1",
      },
      query: {},
      requiredPermissions: [],
    };
    mocks.tabsState.tabsById.set("tab-savedQuery", {
      id: "tab-savedQuery",
      savedQuery: "projects/proj1/savedQueries/sheet1",
      connection: {
        instance: "instances/inst1",
        database: "instances/inst1/databases/db1",
        schema: "public",
        table: "SUPPORDERS_VIS.items",
      },
    } as SQLEditorTab);
    mocks.tabsState.currentTabId = "tab-savedQuery";

    const { unmount } = renderShell();

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.navigateReplace).toHaveBeenCalledWith({
      name: "sql-editor.saved-query",
      params: {
        project: "proj1",
        savedQuery: "sheet1",
      },
      query: {
        table: "SUPPORDERS_VIS.items",
        schema: "public",
      },
    });

    unmount();
  });
});
