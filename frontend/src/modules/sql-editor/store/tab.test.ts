import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { extractSavedQueryConnection } from "@/lib/sqlEditorConnection";
import { useAppStore } from "@/stores/app";
import type { SQLEditorDatabaseQueryContext } from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { QueryResponseSchema } from "@/types/proto-es/v1/sql_service_pb";
import {
  storageKeySqlEditorCurrentTab,
  storageKeySqlEditorTabs,
} from "@/utils";
import {
  __resetTabStoreProjectCursor,
  getSQLEditorTabsState,
  subscribeSQLEditorTabsState,
  useSQLEditorTabsStore,
} from "./tab";

const mocks = vi.hoisted(() => ({
  project: "projects/aaa",
  workspace: "",
  loadCurrentUser: vi.fn(async () => undefined),
  getOrFetchSavedQueryByName: vi.fn(),
  getOrFetchDatabaseByName: vi.fn(),
  notifyEditorState: (_state: { project: string }) => {},
}));

vi.mock("./editor", () => ({
  getSQLEditorEditorState: () => ({ project: mocks.project }),
  subscribeSQLEditorEditorState: (listener: typeof mocks.notifyEditorState) => {
    mocks.notifyEditorState = listener;
    return vi.fn();
  },
}));

vi.mock("@/lib/sqlEditorConnection", () => ({
  extractSavedQueryConnection: vi.fn(async () => ({
    instance: "instances/mysql-instance",
    database: "instances/mysql-instance/databases/bytebase",
  })),
  isConnectedSQLEditorTab: vi.fn(() => true),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      currentUser: {
        email: "ed@bytebase.com",
        workspace: mocks.workspace,
      },
      isSaaSMode: () => false,
      loadCurrentUser: mocks.loadCurrentUser,
      getOrFetchSavedQueryByName: mocks.getOrFetchSavedQueryByName,
      getOrFetchDatabaseByName: mocks.getOrFetchDatabaseByName,
    }),
  },
}));

vi.mock("@/modules/sql-editor/legacy/migration", () => ({
  migrateDraftsFromCache: vi.fn(async () => undefined),
  migrateTabViewState: vi.fn(),
}));

const storage = new Map<string, string>();
const originalLocalStorage = globalThis.localStorage;

const localStorageMock = {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => {
    storage.set(key, value);
  },
  removeItem: (key: string) => {
    storage.delete(key);
  },
  clear: () => {
    storage.clear();
  },
  key: (index: number) => Array.from(storage.keys())[index] ?? null,
  get length() {
    return storage.size;
  },
};

beforeEach(() => {
  mocks.project = "projects/aaa";
  mocks.workspace = "";
  storage.clear();
  Object.defineProperty(globalThis, "localStorage", {
    value: localStorageMock,
    configurable: true,
    writable: true,
  });
  getSQLEditorTabsState().reset();
  __resetTabStoreProjectCursor();
  mocks.loadCurrentUser.mockClear();
  mocks.getOrFetchSavedQueryByName.mockImplementation(async (name: string) => ({
    name,
    project: name.startsWith("projects/project-sample/")
      ? "projects/project-sample"
      : "projects/aaa",
    database: "instances/mysql-instance/databases/bytebase",
    content: new TextEncoder().encode("SELECT 1"),
    contentSize: BigInt(new TextEncoder().encode("SELECT 1").length),
  }));
  mocks.getOrFetchDatabaseByName.mockImplementation(async (name: string) => ({
    name,
    project: "projects/aaa",
  }));
});

afterEach(() => {
  Object.defineProperty(globalThis, "localStorage", {
    value: originalLocalStorage,
    configurable: true,
    writable: true,
  });
});

describe("useSQLEditorTabsStore", () => {
  test.each(["result", "context-map", "autosave"])(
    "finishes guarded cross-project hydration after a background %s update",
    async (operation) => {
      const database = "instances/mysql-instance/databases/bytebase";
      const context: SQLEditorDatabaseQueryContext = {
        id: "running",
        status: "EXECUTING",
        params: {
          statement: "SELECT 1;",
          connection: { instance: "instances/mysql-instance", database },
          engine: Engine.MYSQL,
          explain: false,
          selection: null,
        },
      };
      const source = getSQLEditorTabsState().addTab({
        savedQuery: "projects/source/savedQueries/source",
        statement: "SELECT 1;",
        status: "CLEAN",
        databaseQueryContexts: new Map([[database, [context]]]),
      });
      storage.set(
        storageKeySqlEditorTabs(
          "",
          "projects/aaa",
          useAppStore.getState().currentUser!.email
        ),
        JSON.stringify([
          {
            id: "destination",
            savedQuery: "projects/aaa/savedQueries/destination",
            mode: "SAVED_QUERY",
          },
        ])
      );
      let finishSavedQuery!: (value: unknown) => void;
      mocks.getOrFetchSavedQueryByName.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finishSavedQuery = resolve;
          })
      );
      const revision = getSQLEditorTabsState().localRevision;
      const isCurrent = () =>
        getSQLEditorTabsState().localRevision === revision;
      const hydration = getSQLEditorTabsState().initProject(
        "projects/aaa",
        isCurrent
      );
      await vi.waitFor(() => expect(finishSavedQuery).toBeTypeOf("function"));
      if (operation === "result") {
        getSQLEditorTabsState().updateDatabaseQueryContext({
          database,
          contextId: context.id,
          context: {
            status: "DONE",
            resultSet: { ...create(QueryResponseSchema), error: "" },
          },
        });
      } else if (operation === "context-map") {
        getSQLEditorTabsState().updateTab(source.id, {
          databaseQueryContexts: new Map([
            [database, [{ ...context, status: "DONE" }]],
          ]),
        });
      } else {
        getSQLEditorTabsState().updateTab(source.id, { status: "SAVING" });
        getSQLEditorTabsState().updateTab(source.id, {
          status: "CLEAN",
          statement: source.statement,
          connection: { ...source.connection },
          savedQuery: source.savedQuery,
          title: source.title,
        });
      }
      const stillCurrent = isCurrent();
      finishSavedQuery({
        name: "projects/aaa/savedQueries/destination",
        project: "projects/aaa",
        content: new TextEncoder().encode("SELECT 2;"),
      });
      await hydration;
      expect(stillCurrent).toBe(true);
      expect(getSQLEditorTabsState().currentTabId).toBe("destination");
      expect(getSQLEditorTabsState().tabsById.has(source.id)).toBe(false);
    }
  );

  test("keeps a tab opened after initProject when the editor state first notifies", async () => {
    // Reopening the remembered project changes nothing in the editor state, so
    // the first notification comes only once the route has opened its tab.
    await getSQLEditorTabsState().initProject(mocks.project);
    const tab = getSQLEditorTabsState().addTab();
    mocks.notifyEditorState({ project: mocks.project });
    await new Promise((resolve) => setTimeout(resolve));

    expect(getSQLEditorTabsState().tabsById.has(tab.id)).toBe(true);
    expect(getSQLEditorTabsState().currentTabId).toBe(tab.id);
  });

  test("query parameter edits still invalidate pending tab hydration", () => {
    const database = "instances/mysql-instance/databases/bytebase";
    const context: SQLEditorDatabaseQueryContext = {
      id: "running",
      status: "DONE",
      params: {
        statement: "SELECT 1;",
        connection: { instance: "instances/mysql-instance", database },
        engine: Engine.MYSQL,
        explain: false,
        selection: null,
      },
    };
    getSQLEditorTabsState().addTab({
      databaseQueryContexts: new Map([[database, [context]]]),
    });
    const revision = getSQLEditorTabsState().localRevision;
    getSQLEditorTabsState().updateDatabaseQueryContext({
      database,
      contextId: context.id,
      context: { params: { ...context.params, statement: "SELECT 2;" } },
    });
    expect(getSQLEditorTabsState().localRevision).toBeGreaterThan(revision);
  });

  test("does not start a database lookup after a canceled saved-query hydration resolves", async () => {
    const draft = getSQLEditorTabsState().addTab({
      statement: "SELECT 42;",
      status: "DIRTY",
    });
    const key = storageKeySqlEditorTabs(
      "",
      "projects/aaa",
      useAppStore.getState().currentUser!.email
    );
    storage.set(
      key,
      JSON.stringify([
        {
          id: "stored",
          savedQuery: "projects/aaa/savedQueries/stored",
          mode: "SAVED_QUERY",
        },
      ])
    );
    let finishQuery!: (value: unknown) => void;
    mocks.getOrFetchSavedQueryByName.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishQuery = resolve;
        })
    );
    vi.mocked(extractSavedQueryConnection).mockClear();
    const hydration = getSQLEditorTabsState().initProject("projects/aaa");
    await vi.waitFor(() => expect(finishQuery).toBeTypeOf("function"));
    const isCurrent = mocks.getOrFetchSavedQueryByName.mock.calls[0]?.[2];
    expect(isCurrent).toBeTypeOf("function");
    expect(isCurrent()).toBe(true);
    getSQLEditorTabsState().cancelProjectInitialization();
    expect(isCurrent()).toBe(false);
    finishQuery({
      name: "projects/aaa/savedQueries/stored",
      project: "projects/aaa",
      database: "instances/shared/databases/example",
      content: new TextEncoder().encode("SELECT 1;"),
    });
    await hydration;
    expect(extractSavedQueryConnection).not.toHaveBeenCalled();
    expect(getSQLEditorTabsState().currentTabId).toBe(draft.id);
    expect(getSQLEditorTabsState().tabsById.get(draft.id)?.statement).toBe(
      "SELECT 42;"
    );
  });

  test.each(["cancel", "guard", "joined guard"])(
    "keeps unsaved SQL when project hydration loses its view intent: %s",
    async (mode) => {
      const draft = getSQLEditorTabsState().addTab({
        statement: "SELECT 42;",
        status: "DIRTY",
      });
      const before = getSQLEditorTabsState();
      let finishUser!: () => void;
      mocks.loadCurrentUser.mockImplementationOnce(
        () =>
          new Promise<undefined>((resolve) => {
            finishUser = () => resolve(undefined);
          })
      );
      let current = true;
      const hydration = getSQLEditorTabsState().initProject(
        "projects/aaa",
        mode === "guard" ? () => current : undefined
      );
      await vi.waitFor(() => expect(finishUser).toBeTypeOf("function"));
      const joined =
        mode === "joined guard"
          ? getSQLEditorTabsState().initProject("projects/aaa", () => current)
          : undefined;
      if (mode === "cancel")
        getSQLEditorTabsState().cancelProjectInitialization();
      else current = false;
      finishUser();
      await hydration;
      await joined;
      expect(getSQLEditorTabsState().tabsById).toBe(before.tabsById);
      expect(getSQLEditorTabsState().currentTabId).toBe(draft.id);
      expect(getSQLEditorTabsState().localRevision).toBe(before.localRevision);
      expect(getSQLEditorTabsState().tabsById.get(draft.id)?.statement).toBe(
        "SELECT 42;"
      );
    }
  );

  test.each(["draft-edit", "selection-return"])(
    "retains newer local tabs during same-project hydration: %s",
    async (operation) => {
      const first =
        operation === "selection-return"
          ? getSQLEditorTabsState().addTab({ statement: "SELECT 1;" })
          : undefined;
      const second = first
        ? getSQLEditorTabsState().addTab({ statement: "SELECT 2;" })
        : undefined;
      if (first) getSQLEditorTabsState().setCurrentTabId(first.id);
      storage.set(
        storageKeySqlEditorTabs(
          "",
          "projects/aaa",
          useAppStore.getState().currentUser!.email
        ),
        JSON.stringify([
          {
            id: "restored-tab",
            savedQuery: "projects/aaa/savedQueries/restored",
            mode: "SAVED_QUERY",
          },
        ])
      );
      let resolveSavedQuery: (value: unknown) => void = () => {};
      mocks.getOrFetchSavedQueryByName.mockClear().mockImplementation(
        () =>
          new Promise((resolve) => {
            resolveSavedQuery = resolve;
          })
      );
      const localRevision = getSQLEditorTabsState().localRevision;
      const hydration = getSQLEditorTabsState().initProject("projects/aaa");
      await vi.waitFor(() =>
        expect(mocks.getOrFetchSavedQueryByName).toHaveBeenCalled()
      );
      const retained = first ?? getSQLEditorTabsState().addTab();
      if (second) {
        getSQLEditorTabsState().setCurrentTabId(second.id);
        getSQLEditorTabsState().setCurrentTabId(retained.id);
      } else {
        getSQLEditorTabsState().updateCurrentTab({ statement: "SELECT 42;" });
      }
      const liveTabs = getSQLEditorTabsState().tabsById;
      const liveRevision = getSQLEditorTabsState().localRevision;
      expect(liveRevision).toBeGreaterThan(localRevision);
      resolveSavedQuery({
        name: "projects/aaa/savedQueries/restored",
        project: "projects/aaa",
        content: new TextEncoder().encode("SELECT 0;"),
      });
      await hydration;
      expect(getSQLEditorTabsState().tabsById).toBe(liveTabs);
      expect(getSQLEditorTabsState().tabsById.get(retained.id)?.statement).toBe(
        first ? "SELECT 1;" : "SELECT 42;"
      );
      expect(getSQLEditorTabsState().currentTabId).toBe(retained.id);
      expect(getSQLEditorTabsState().tabsById.has("restored-tab")).toBe(false);
      expect(getSQLEditorTabsState().localRevision).toBe(liveRevision);
      expect(
        storage.get(
          storageKeySqlEditorCurrentTab(
            "",
            "projects/aaa",
            useAppStore.getState().currentUser!.email
          )
        )
      ).toBe(JSON.stringify(retained.id));
    }
  );

  test.each(["project", "workspace"])(
    "does not replace newer tabs after %s changes during hydration",
    async (scope) => {
      mocks.getOrFetchSavedQueryByName.mockClear();
      storage.set(
        storageKeySqlEditorTabs(
          "",
          "projects/aaa",
          useAppStore.getState().currentUser!.email
        ),
        JSON.stringify([
          {
            id: "old-tab",
            savedQuery: "projects/aaa/savedQueries/old",
            mode: "SAVED_QUERY",
          },
        ])
      );
      let resolveSavedQuery: (value: unknown) => void = () => {};
      mocks.getOrFetchSavedQueryByName.mockImplementation(
        () =>
          new Promise((resolve) => {
            resolveSavedQuery = resolve;
          })
      );
      const hydration = getSQLEditorTabsState().initProject("projects/aaa");
      await vi.waitFor(() =>
        expect(mocks.getOrFetchSavedQueryByName).toHaveBeenCalled()
      );
      if (scope === "project") mocks.project = "projects/other";
      else mocks.workspace = "workspaces/other";
      const retained = getSQLEditorTabsState().addTab({
        statement: "SELECT 42;",
      });
      resolveSavedQuery({
        name: "projects/aaa/savedQueries/old",
        project: "projects/aaa",
        content: new TextEncoder().encode("SELECT 1;"),
      });
      await hydration;
      expect(getSQLEditorTabsState().tabsById.get(retained.id)?.statement).toBe(
        "SELECT 42;"
      );
      expect(getSQLEditorTabsState().tabsById.has("old-tab")).toBe(false);
    }
  );

  test("addTab seeds a new tab, sets it current, and tracks open order", () => {
    const tab = getSQLEditorTabsState().addTab({ title: "first" });

    const state = useSQLEditorTabsStore.getState();
    expect(state.currentTabId).toBe(tab.id);
    expect(state.tabsById.get(tab.id)?.title).toBe("first");
    expect(state.openTmpTabList.map((t) => t.id)).toEqual([tab.id]);
  });

  test("addTab appends or inserts beside the current tab based on flag", () => {
    const a = getSQLEditorTabsState().addTab({ title: "a" });
    const c = getSQLEditorTabsState().addTab({ title: "c" });
    // Insert "b" beside the current tab (c) — should land after c.
    const b = getSQLEditorTabsState().addTab({ title: "b" }, true);

    const order = useSQLEditorTabsStore
      .getState()
      .openTmpTabList.map((t) => t.id);
    expect(order).toEqual([a.id, c.id, b.id]);
  });

  test("updateTab merges fields into the existing tab", () => {
    const tab = getSQLEditorTabsState().addTab({ title: "before" });
    getSQLEditorTabsState().updateTab(tab.id, {
      title: "after",
      status: "DIRTY",
    });

    const stored = useSQLEditorTabsStore.getState().tabsById.get(tab.id);
    expect(stored?.title).toBe("after");
    expect(stored?.status).toBe("DIRTY");
  });

  test("updateCurrentTab is a shorthand over updateTab", () => {
    const tab = getSQLEditorTabsState().addTab({ statement: "SELECT 1" });
    getSQLEditorTabsState().updateCurrentTab({ statement: "SELECT 2" });

    const stored = useSQLEditorTabsStore.getState().tabsById.get(tab.id);
    expect(stored?.statement).toBe("SELECT 2");
  });

  test("closeTab removes the tab and advances currentTabId", () => {
    const a = getSQLEditorTabsState().addTab({ title: "a" });
    const b = getSQLEditorTabsState().addTab({ title: "b" });

    getSQLEditorTabsState().closeTab(b.id);

    const state = useSQLEditorTabsStore.getState();
    expect(state.tabsById.has(b.id)).toBe(false);
    expect(state.openTmpTabList.map((t) => t.id)).toEqual([a.id]);
    expect(state.currentTabId).toBe(a.id);
  });

  test("closeTab on the only tab clears currentTabId", () => {
    const a = getSQLEditorTabsState().addTab({ title: "lonely" });

    getSQLEditorTabsState().closeTab(a.id);

    const state = useSQLEditorTabsStore.getState();
    expect(state.openTmpTabList).toHaveLength(0);
    expect(state.currentTabId).toBe("");
  });

  test("persists the data explorer target and filter without runtime state", () => {
    const tab = getSQLEditorTabsState().addTab({
      id: "explorer",
      title: "users",
      mode: "DATA_EXPLORER",
      connection: {
        instance: "instances/mysql-instance",
        database: "instances/mysql-instance/databases/bytebase",
        schema: "public",
        table: "users",
      },
      dataExplorer: {
        filter: "",
        initialized: false,
      },
    });
    getSQLEditorTabsState().updateTab(tab.id, {
      dataExplorer: {
        filter: "WHERE active = true",
        initialized: true,
        selectedRowKey: 7,
      },
    });

    const persisted = JSON.parse(
      storage.get(
        storageKeySqlEditorTabs("", "projects/aaa", "ed@bytebase.com")
      ) ?? "[]"
    );
    expect(persisted).toEqual([
      expect.objectContaining({
        id: "explorer",
        mode: "DATA_EXPLORER",
        connection: {
          instance: "instances/mysql-instance",
          database: "instances/mysql-instance/databases/bytebase",
          schema: "public",
          table: "users",
        },
        dataExplorer: { filter: "WHERE active = true" },
      }),
    ]);
  });

  test("setOpenTabListOrder preserves data explorer metadata", () => {
    const a = getSQLEditorTabsState().addTab({ title: "a" });
    const b = getSQLEditorTabsState().addTab({
      title: "users",
      mode: "DATA_EXPLORER",
      connection: {
        instance: "instances/mysql-instance",
        database: "instances/mysql-instance/databases/bytebase",
        table: "users",
      },
      dataExplorer: {
        filter: "WHERE active = true",
        initialized: false,
      },
    });

    getSQLEditorTabsState().setOpenTabListOrder([b.id, a.id]);

    const order = useSQLEditorTabsStore
      .getState()
      .openTmpTabList.map((t) => t.id);
    expect(order).toEqual([b.id, a.id]);
    expect(useSQLEditorTabsStore.getState().openTmpTabList[0]).toEqual(
      expect.objectContaining({
        connection: b.connection,
        dataExplorer: { filter: "WHERE active = true" },
      })
    );
    // Live tab map unchanged.
    expect(useSQLEditorTabsStore.getState().tabsById.size).toBe(2);
  });

  test("cloneTab copies statement and connection into a new tab", () => {
    const original = getSQLEditorTabsState().addTab({
      title: "orig",
      statement: "SELECT *",
    });
    const cloned = getSQLEditorTabsState().cloneTab(original.id, {
      title: "clone",
    });

    expect(cloned.id).not.toBe(original.id);
    expect(cloned.statement).toBe("SELECT *");
    expect(useSQLEditorTabsStore.getState().currentTabId).toBe(cloned.id);
  });

  test("updateBatchQueryContext seeds and merges batch context", () => {
    const tab = getSQLEditorTabsState().addTab({ title: "batch" });

    getSQLEditorTabsState().updateBatchQueryContext({
      databases: ["instances/x/databases/y"],
    });

    const stored = useSQLEditorTabsStore.getState().tabsById.get(tab.id);
    expect(stored?.batchQueryContext.databases).toEqual([
      "instances/x/databases/y",
    ]);
  });

  test("database query context add/update/remove flow", () => {
    const tab = getSQLEditorTabsState().addTab({ title: "ctx" });
    const db = "instances/x/databases/y";
    // Seed the context map via updateTab (the public action) so the
    // mutation flows through the same immer path that production
    // callers use.
    getSQLEditorTabsState().updateTab(tab.id, {
      databaseQueryContexts: new Map([
        [
          db,
          [
            // The tests below don't read params/engine/etc., so cast a
            // shape-light fixture rather than constructing a full
            // SQLEditorQueryParams (which would require monaco types).
            { id: "c1", status: "PENDING" } as never,
            { id: "c2", status: "PENDING" } as never,
          ],
        ],
      ]),
    });

    getSQLEditorTabsState().updateDatabaseQueryContext({
      database: db,
      contextId: "c1",
      context: { status: "DONE" },
    });
    expect(
      useSQLEditorTabsStore
        .getState()
        .tabsById.get(tab.id)
        ?.databaseQueryContexts?.get(db)
        ?.find((c) => c.id === "c1")?.status
    ).toBe("DONE");

    getSQLEditorTabsState().removeDatabaseQueryContext({
      database: db,
      contextId: "c1",
    });
    const remainingIds = useSQLEditorTabsStore
      .getState()
      .tabsById.get(tab.id)
      ?.databaseQueryContexts?.get(db)
      ?.map((c) => c.id);
    expect(remainingIds).toEqual(["c2"]);

    getSQLEditorTabsState().deleteDatabaseQueryContext(db);
    expect(
      useSQLEditorTabsStore
        .getState()
        .tabsById.get(tab.id)
        ?.databaseQueryContexts?.has(db)
    ).toBe(false);
  });

  test("subscribeSQLEditorTabsState fires on every mutation", () => {
    let count = 0;
    const unsubscribe = subscribeSQLEditorTabsState(() => {
      count++;
    });

    const a = getSQLEditorTabsState().addTab({ title: "a" });
    getSQLEditorTabsState().updateTab(a.id, { title: "a2" });
    // Force a distinct mutation so immer produces a new state and the
    // subscription fires (setting currentTabId to its current value is
    // a no-op that immer collapses away).
    getSQLEditorTabsState().setCurrentTabId("");

    expect(count).toBeGreaterThanOrEqual(3);
    unsubscribe();
  });

  test.each([true, false])(
    "restores group-only targets only for the original database: %s",
    async (sameDatabase) => {
      const batchQueryContext = {
        databases: [],
        databaseGroups: ["projects/aaa/databaseGroups/team"],
      };
      const tab = getSQLEditorTabsState().addTab({
        savedQuery: "projects/aaa/savedQueries/group",
        connection: {
          instance: "instances/mysql-instance",
          database: sameDatabase
            ? "instances/mysql-instance/databases/bytebase"
            : "instances/mysql-instance/databases/old",
        },
        batchQueryContext,
      });
      getSQLEditorTabsState().reset();
      await getSQLEditorTabsState().initProject(mocks.project);
      expect(
        getSQLEditorTabsState().tabsById.get(tab.id)?.batchQueryContext
      ).toEqual(sameDatabase ? batchQueryContext : { databases: [] });
    }
  );

  test.each(["databases", "groups", "explicit clear"])(
    "restores only retained targets after a temporary database lookup failure: %s",
    async (kind) => {
      const database = "instances/mysql-instance/databases/bytebase";
      const batchQueryContext =
        kind === "groups"
          ? {
              databases: [],
              databaseGroups: ["projects/aaa/databaseGroups/team"],
            }
          : {
              databases: [database, "instances/mysql-instance/databases/other"],
            };
      const tab = getSQLEditorTabsState().addTab({
        savedQuery: "projects/aaa/savedQueries/sheet",
        connection: { instance: "instances/mysql-instance", database },
        batchQueryContext,
      });
      getSQLEditorTabsState().reset();
      vi.mocked(extractSavedQueryConnection).mockResolvedValueOnce({
        instance: "",
        database: "",
      });
      await getSQLEditorTabsState().initProject(mocks.project);
      const disconnected = getSQLEditorTabsState().tabsById.get(tab.id);
      expect(disconnected?.connection.database).toBe("");
      expect(disconnected?.batchQueryContext).toEqual({ databases: [] });
      const clear = kind === "explicit clear";
      getSQLEditorTabsState().updateTab(
        tab.id,
        clear ? { batchQueryContext: { databases: [] } } : { status: "DIRTY" }
      );
      getSQLEditorTabsState().reset();
      await getSQLEditorTabsState().initProject(mocks.project);
      expect(getSQLEditorTabsState().tabsById.get(tab.id)).toMatchObject({
        connection: { database },
        batchQueryContext: clear ? { databases: [] } : batchQueryContext,
      });
    }
  );

  test("restores only batch targets consistent with the current worksheet database", async () => {
    const key = storageKeySqlEditorTabs("", mocks.project, "ed@bytebase.com");
    const old = "instances/mysql-instance/databases/old";
    const current = "instances/mysql-instance/databases/bytebase";
    const group = "projects/aaa/databaseGroups/team";
    const contexts = [
      { databases: [old] },
      { databases: [current, old] },
      { databases: [current], databaseGroups: [group] },
      { databases: [old, "instances/mysql-instance/databases/other"] },
      { databases: [old], databaseGroups: [group] },
      { databases: [], databaseGroups: [group] },
    ];
    storage.set(
      key,
      JSON.stringify(
        contexts.map((batchQueryContext, index) => ({
          id: String(index),
          savedQuery: `projects/aaa/savedQueries/sheet-${index}`,
          mode: "SAVED_QUERY",
          batchQueryContext,
        }))
      )
    );

    await getSQLEditorTabsState().initProject(mocks.project);

    const state = getSQLEditorTabsState();
    expect(state.tabsById.get("0")?.connection.database).toBe(current);
    const empty = { databases: [] };
    const expected = [empty, contexts[1], contexts[2], empty, empty, empty];
    expect(
      Array.from(state.tabsById.values(), (tab) => tab.batchQueryContext)
    ).toEqual(expected);
    expect(JSON.parse(storage.get(key)!)).toEqual(
      expected.map((batchQueryContext) =>
        expect.objectContaining({ batchQueryContext })
      )
    );
  });

  test("initProject ignores persisted saved queries from other projects", async () => {
    storage.set(
      storageKeySqlEditorTabs("", "projects/aaa", "ed@bytebase.com"),
      JSON.stringify([
        {
          id: "cross-project-tab",
          savedQuery: "projects/project-sample/savedQueries/sample-sheet",
          mode: "SAVED_QUERY",
        },
        {
          id: "same-project-tab",
          savedQuery: "projects/aaa/savedQueries/aaa-sheet",
          mode: "SAVED_QUERY",
        },
      ])
    );

    await getSQLEditorTabsState().initProject("projects/aaa");

    const state = useSQLEditorTabsStore.getState();
    expect(state.tabsById.has("cross-project-tab")).toBe(false);
    expect(state.tabsById.has("same-project-tab")).toBe(true);
    expect(state.openTmpTabList.map((tab) => tab.id)).toEqual([
      "same-project-tab",
    ]);
    expect(state.currentTabId).toBe("same-project-tab");
  });

  test("initProject normalizes tabs persisted before the saved query rename", async () => {
    // Backstop for storage-migrate's v2 rewrite: a tab stored with the
    // legacy `worksheet` field, old name format, and "WORKSHEET" mode
    // must still hydrate into a saved-query-linked tab.
    storage.set(
      storageKeySqlEditorTabs("", "projects/aaa", "ed@bytebase.com"),
      JSON.stringify([
        {
          id: "legacy-tab",
          worksheet: "projects/aaa/worksheets/legacy-sheet",
          mode: "WORKSHEET",
        },
      ])
    );

    await getSQLEditorTabsState().initProject("projects/aaa");

    expect(mocks.getOrFetchSavedQueryByName).toHaveBeenCalledWith(
      "projects/aaa/savedQueries/legacy-sheet",
      true,
      expect.any(Function)
    );
    const state = useSQLEditorTabsStore.getState();
    const tab = state.tabsById.get("legacy-tab");
    expect(tab?.savedQuery).toBe("projects/aaa/savedQueries/legacy-sheet");
    expect(tab?.mode).toBe("SAVED_QUERY");
    expect(
      state.openTmpTabList.find((t) => t.id === "legacy-tab")
    ).not.toHaveProperty("worksheet");
  });

  test("initProject restores the current data explorer tab and its filter", async () => {
    const tabsKey = storageKeySqlEditorTabs(
      "",
      "projects/aaa",
      "ed@bytebase.com"
    );
    storage.set(
      tabsKey,
      JSON.stringify([
        {
          id: "saved-query",
          savedQuery: "projects/aaa/savedQueries/aaa-sheet",
          mode: "SAVED_QUERY",
        },
        {
          id: "explorer",
          savedQuery: "",
          mode: "DATA_EXPLORER",
          connection: {
            instance: "instances/mysql-instance",
            database: "instances/mysql-instance/databases/bytebase",
            schema: "public",
            table: "users",
          },
          dataExplorer: { filter: "WHERE active = true" },
        },
      ])
    );
    storage.set(
      storageKeySqlEditorCurrentTab("", "projects/aaa", "ed@bytebase.com"),
      JSON.stringify("explorer")
    );

    await getSQLEditorTabsState().initProject("projects/aaa");

    const state = useSQLEditorTabsStore.getState();
    expect(state.currentTabId).toBe("explorer");
    expect(state.openTmpTabList.map((tab) => tab.id)).toEqual([
      "saved-query",
      "explorer",
    ]);
    expect(state.tabsById.get("explorer")).toEqual(
      expect.objectContaining({
        title: "users",
        mode: "DATA_EXPLORER",
        connection: {
          instance: "instances/mysql-instance",
          database: "instances/mysql-instance/databases/bytebase",
          schema: "public",
          table: "users",
        },
        dataExplorer: {
          filter: "WHERE active = true",
          initialized: false,
        },
        databaseQueryContexts: undefined,
      })
    );
  });

  test("initProject drops data explorer tabs from another project", async () => {
    storage.set(
      storageKeySqlEditorTabs("", "projects/aaa", "ed@bytebase.com"),
      JSON.stringify([
        {
          id: "explorer",
          savedQuery: "",
          mode: "DATA_EXPLORER",
          connection: {
            instance: "instances/mysql-instance",
            database: "instances/mysql-instance/databases/bytebase",
            table: "users",
          },
          dataExplorer: { filter: "" },
        },
      ])
    );
    mocks.getOrFetchDatabaseByName.mockResolvedValueOnce({
      name: "instances/mysql-instance/databases/bytebase",
      project: "projects/other",
    });

    await getSQLEditorTabsState().initProject("projects/aaa");

    const state = useSQLEditorTabsStore.getState();
    expect(state.tabsById.has("explorer")).toBe(false);
    expect(state.openTmpTabList).toEqual([]);
  });
});
