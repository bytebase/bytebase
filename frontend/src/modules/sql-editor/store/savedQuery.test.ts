// @vitest-environment node
import { beforeEach, describe, expect, test, vi } from "vitest";
import { create, type StoreApi } from "zustand";
import {
  getSQLEditorEditorState,
  subscribeSQLEditorEditorState,
} from "./editor";
import { createSavedQuerySaveSlice } from "./savedQuery";
import { getSQLEditorTabsState } from "./tab";
import type {
  QueryHistorySlice,
  SQLEditorStoreState,
  TreeSlice,
  UIStateSlice,
  WebTerminalSlice,
} from "./types";

// Stub all the other slices so the composed store satisfies
// `SQLEditorStoreState` without dragging in real implementations.
const stubUIStateSlice = (): UIStateSlice => ({
  asidePanelTab: "SAVED_QUERY",
  showConnectionPanel: false,
  highlightAccessGrantName: undefined,
  aiPanelSize: 0.3,
  resultPanelSize: 0.4,
  resultPanelMaximized: false,
  linkedQueryHistory: undefined,
  linkedQueryHistoryTabId: undefined,
  linkedQueryHistoryBaseline: undefined,
  setAsidePanelTab: vi.fn(),
  setLinkedQueryHistory: vi.fn(),
  setShowConnectionPanel: vi.fn(),
  setHighlightAccessGrantName: vi.fn(),
  handleEditorPanelResize: vi.fn(),
  setResultPanelMaximized: vi.fn(),
  handleResultPanelResize: vi.fn(),
});

const stubQueryHistorySlice = (): QueryHistorySlice => ({
  queryHistoryByKey: {},
  fetchQueryHistoryList: vi.fn(async () => undefined as never),
  resetPageToken: vi.fn(),
  mergeLatest: vi.fn(async () => undefined as never),
  fetchQueryHistory: vi.fn(async () => undefined as never),
});

const stubTreeSlice = (): TreeSlice => ({
  treeState: "UNSET",
  treeNodeKeysById: {},
  setTreeState: vi.fn(),
  collectTreeNode: vi.fn(),
  treeNodeKeysByTarget: vi.fn(() => []),
});

const stubWebTerminalSlice = (): WebTerminalSlice => ({
  webTerminalQueryItemsByTabId: {},
  ensureWebTerminalQueryState: vi.fn(),
  clearWebTerminalQueryState: vi.fn(),
  replaceWebTerminalQueryItems: vi.fn(),
  pushWebTerminalQueryItem: vi.fn(),
  updateWebTerminalQueryItem: vi.fn(),
});

const mocks = vi.hoisted(() => ({
  writable: vi.fn(() => true),
  savedQueryStore: {
    getSavedQueryByName: vi.fn(),
    patchSavedQuery: vi.fn(),
    createSavedQuery: vi.fn(),
    fetchProject: vi.fn(),
    loadProjectIamPolicy: vi.fn(),
  },
}));

vi.mock("@/stores", () => ({}));

vi.mock("@/utils/v1/savedQuery", async (original) => ({
  ...(await original<typeof import("@/utils/v1/savedQuery")>()),
  isSavedQueryWritableV1: mocks.writable,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.savedQueryStore },
}));

vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { emit: vi.fn() },
}));

vi.mock("@/modules/sql-editor/model/Sheet", () => ({
  openSavedQueryByName: vi.fn(),
}));

vi.mock("@/lib/sqlEditorConnection", () => ({
  extractSavedQueryConnection: vi.fn(
    async ({ database }: { database: string }) => ({
      instance: database ? "instances/cosmos" : "",
      database,
    })
  ),
}));

const makeStore = (): StoreApi<SQLEditorStoreState> =>
  create<SQLEditorStoreState>()((...args) => ({
    ...stubUIStateSlice(),
    ...stubQueryHistorySlice(),
    ...stubTreeSlice(),
    ...stubWebTerminalSlice(),
    ...createSavedQuerySaveSlice(...args),
  }));

beforeEach(() => {
  mocks.writable.mockReturnValue(true);
  Object.values(mocks).forEach((store) => {
    Object.values(store).forEach((v) => {
      if (typeof v === "function" && "mockReset" in v) {
        (v as { mockReset: () => void }).mockReset();
      }
    });
  });
  getSQLEditorEditorState().setProject("");
  getSQLEditorTabsState().reset();
});

describe("saved query save slice — autoSaveController", () => {
  test("initial value is null", () => {
    const store = makeStore();
    expect(store.getState().autoSaveController).toBeNull();
  });

  test("setAutoSaveController writes the new value", () => {
    const store = makeStore();
    const controller = new AbortController();
    store.getState().setAutoSaveController(controller);
    expect(store.getState().autoSaveController).toBe(controller);
  });

  test("abortAutoSave with no controller is a no-op", () => {
    const store = makeStore();
    expect(() => store.getState().abortAutoSave()).not.toThrow();
    expect(store.getState().autoSaveController).toBeNull();
  });

  test("abortAutoSave with a controller aborts and clears it", () => {
    const store = makeStore();
    const controller = new AbortController();
    const abortSpy = vi.spyOn(controller, "abort");
    store.getState().setAutoSaveController(controller);
    store.getState().abortAutoSave();
    expect(abortSpy).toHaveBeenCalledTimes(1);
    expect(store.getState().autoSaveController).toBeNull();
  });
});

describe("saved query save slice — maybeUpdateSavedQuery", () => {
  test.each(["autosave", "connection"])(
    "keeps the new target when %s starts first on the same worksheet",
    async (first) => {
      const { maybeUpdateSavedQuery } = makeStore().getState();
      const savedQuery = "projects/p/savedQueries/q";
      const old = "instances/cosmos/databases/old";
      const database = "instances/cosmos/databases/new";
      const tab = getSQLEditorTabsState().addTab({
        savedQuery,
        statement: "SELECT 42",
        status: "SAVING",
        connection: { instance: "instances/cosmos", database: old },
        batchQueryContext: { databases: [old] },
      });
      const pending = Promise.withResolvers<{ name: string }>();
      const { getSavedQueryByName, patchSavedQuery } = mocks.savedQueryStore;
      getSavedQueryByName.mockReturnValue({ name: savedQuery, database: old });
      patchSavedQuery
        .mockReturnValueOnce(pending.promise)
        .mockResolvedValue({ name: savedQuery });
      const opts = { tabId: tab.id, savedQuery, statement: tab.statement };
      const autosave = () => maybeUpdateSavedQuery({ ...opts, database: old });
      const change = () =>
        maybeUpdateSavedQuery({
          ...opts,
          database,
          connectionChange: {
            mode: "SAVED_QUERY",
            batchQueryContext: { databases: [] },
            isCurrent: () => true,
          },
        });
      const earlier = first === "autosave" ? autosave() : change();
      await vi.waitFor(() => expect(patchSavedQuery).toHaveBeenCalledOnce());
      const later = first === "autosave" ? change() : autosave();
      await Promise.resolve();
      expect(patchSavedQuery).toHaveBeenCalledOnce();
      pending.resolve({ name: savedQuery });
      await Promise.all([earlier, later]);
      expect(
        patchSavedQuery.mock.calls.map(([patch]) => patch.database)
      ).toEqual(first === "autosave" ? [old, database] : [database]);
      expect(getSQLEditorTabsState().tabsById.get(tab.id)).toMatchObject({
        connection: { database },
        batchQueryContext: { databases: [] },
        status: "CLEAN",
      });
    }
  );

  test("a rejected save releases the queue and the next save rechecks write permission", async () => {
    const savedQuery = "projects/p/savedQueries/q";
    const tab = getSQLEditorTabsState().addTab({
      savedQuery,
      statement: "SELECT 1",
      status: "DIRTY",
    });
    const { maybeUpdateSavedQuery } = makeStore().getState();
    const opts = {
      tabId: tab.id,
      savedQuery,
      database: tab.connection.database,
      statement: tab.statement,
    };
    const first = Promise.withResolvers<void>();
    mocks.savedQueryStore.getSavedQueryByName.mockReturnValue({
      name: savedQuery,
    });
    mocks.savedQueryStore.patchSavedQuery.mockReturnValueOnce(first.promise);
    const earlier = maybeUpdateSavedQuery(opts);
    const later = maybeUpdateSavedQuery(opts);
    mocks.writable.mockReturnValue(false);
    first.reject(new Error("denied"));
    await expect(earlier).rejects.toThrow("denied");
    expect(await later).toBeUndefined();
    expect(mocks.savedQueryStore.patchSavedQuery).toHaveBeenCalledOnce();
    expect(getSQLEditorTabsState().tabsById.get(tab.id)).toEqual(tab);
  });

  test("a successful rename survives edits and the next autosave", async () => {
    const savedQuery = "projects/p/savedQueries/q";
    const tab = getSQLEditorTabsState().addTab({
      savedQuery,
      statement: "SELECT 1",
      status: "SAVING",
    });
    const { getSavedQueryByName, patchSavedQuery } = mocks.savedQueryStore;
    let cached = { name: savedQuery, title: "" };
    getSavedQueryByName.mockImplementation(() => cached);
    const pending = Promise.withResolvers<void>();
    patchSavedQuery.mockImplementation(
      async (patch, _mask, _signal, isCurrent) => {
        await pending.promise;
        if (!isCurrent()) return;
        cached = patch;
        return patch;
      }
    );
    const { maybeUpdateSavedQuery } = makeStore().getState();
    const options = {
      tabId: tab.id,
      savedQuery,
      database: tab.connection.database,
    };
    const rename = maybeUpdateSavedQuery({
      ...options,
      statement: tab.statement,
      title: "New title",
    });
    getSQLEditorTabsState().updateTab(tab.id, {
      statement: "SELECT 2",
      status: "DIRTY",
    });
    pending.resolve();
    await rename;
    expect(cached.title).toBe("New title");
    expect(getSQLEditorTabsState().tabsById.get(tab.id)).toMatchObject({
      title: "New title",
      statement: "SELECT 2",
      status: "DIRTY",
    });
    await maybeUpdateSavedQuery({ ...options, statement: "SELECT 2" });
    expect(patchSavedQuery.mock.calls[0][1]).toContain("title");
    expect(patchSavedQuery.mock.calls[1][1]).not.toContain("title");
  });

  test.each(["project switch", "newer write"])(
    "checks cache freshness independently of the tab after a %s",
    async (change) => {
      const savedQuery = "projects/p/savedQueries/q";
      const tab = getSQLEditorTabsState().addTab({
        savedQuery,
        statement: "SELECT 2",
      });
      const { getSavedQueryByName, patchSavedQuery } = mocks.savedQueryStore;
      getSavedQueryByName.mockReturnValue({ name: savedQuery });
      patchSavedQuery.mockImplementation(
        async (patch, _mask, _signal, isCurrent) => {
          if (change === "project switch") {
            getSQLEditorTabsState().reset();
          } else {
            getSavedQueryByName.mockReturnValue({
              name: savedQuery,
              title: "Newer title",
            });
          }
          expect(isCurrent()).toBe(change === "project switch");
          if (!isCurrent()) return;
          return patch;
        }
      );
      await makeStore().getState().maybeUpdateSavedQuery({
        tabId: tab.id,
        savedQuery,
        database: tab.connection.database,
        statement: tab.statement,
      });
      expect(patchSavedQuery).toHaveBeenCalledOnce();
      expect(getSQLEditorTabsState().tabsById.get(tab.id)).toEqual(
        change === "project switch" ? undefined : tab
      );
    }
  );

  test.each(["before patch", "during patch", "allowed"])(
    "commits a saved connection and its batch together only while authorized: %s",
    async (timing) => {
      const savedQuery = "projects/p/savedQueries/q";
      const tab = getSQLEditorTabsState().addTab({
        savedQuery,
        status: "DIRTY",
        statement: "SELECT 42",
        connection: {
          database: "instances/cosmos/databases/old",
          instance: "instances/cosmos",
        },
      });
      const database = "instances/cosmos/databases/new";
      const batchQueryContext = {
        databases: [database, "instances/cosmos/databases/other"],
      };
      let allowed = true;
      mocks.savedQueryStore.getSavedQueryByName.mockReturnValue({
        name: savedQuery,
      });
      mocks.savedQueryStore.patchSavedQuery.mockImplementation(async () => {
        if (timing === "during patch") allowed = false;
        return { name: savedQuery };
      });
      const result = makeStore()
        .getState()
        .maybeUpdateSavedQuery({
          tabId: tab.id,
          savedQuery,
          database,
          statement: tab.statement,
          connectionChange: {
            mode: "SAVED_QUERY",
            batchQueryContext,
            isCurrent: () => allowed,
          },
        });
      if (timing === "before patch") allowed = false;
      if (timing === "allowed") {
        expect(await result).toMatchObject({
          connection: { database },
          batchQueryContext,
          status: "CLEAN",
        });
      } else {
        expect(await result).toBeUndefined();
        expect(getSQLEditorTabsState().tabsById.get(tab.id)).toEqual(tab);
      }
      expect(mocks.savedQueryStore.patchSavedQuery).toHaveBeenCalledTimes(
        timing === "before patch" ? 0 : 1
      );
    }
  );

  test("preserves the selected Cosmos DB container when saving the saved query", async () => {
    const store = makeStore();
    const tab = getSQLEditorTabsState().addTab({
      savedQuery: "projects/default/savedQueries/cosmos-sheet",
      connection: {
        instance: "instances/cosmos",
        database: "instances/cosmos/databases/grs",
        table: "SUPPORDERS_VIS.items",
      },
      statement: "select * from SUPPORDERS_VIS.items",
      status: "DIRTY",
    });
    mocks.savedQueryStore.getSavedQueryByName.mockReturnValue({
      name: tab.savedQuery,
      title: "Cosmos saved query",
      database: tab.connection.database,
    });
    mocks.savedQueryStore.patchSavedQuery.mockResolvedValue({
      name: tab.savedQuery,
    });

    await store.getState().maybeUpdateSavedQuery({
      tabId: tab.id,
      savedQuery: tab.savedQuery,
      database: tab.connection.database,
      statement: tab.statement,
    });

    expect(getSQLEditorTabsState().tabsById.get(tab.id)?.connection).toEqual({
      instance: "instances/cosmos",
      database: "instances/cosmos/databases/grs",
      table: "SUPPORDERS_VIS.items",
    });
  });
});

describe("saved query save slice — createSavedQuery", () => {
  test("preserves edits and a connection change while the first save is pending", async () => {
    const tab = getSQLEditorTabsState().addTab({
      connection: {
        instance: "instances/cosmos",
        database: "instances/cosmos/databases/a",
      },
      statement: "SELECT 1",
      status: "SAVING",
    });
    const response = Promise.withResolvers<{ name: string }>();
    const create = mocks.savedQueryStore.createSavedQuery;
    create.mockReturnValueOnce(response.promise);
    const pending = makeStore().getState().createSavedQuery({
      tabId: tab.id,
      database: tab.connection.database,
      statement: tab.statement,
    });
    await vi.waitFor(() => expect(create).toHaveBeenCalledOnce());
    const changes = {
      connection: {
        instance: "instances/cosmos",
        database: "instances/cosmos/databases/b",
      },
      statement: "SELECT 2",
      batchQueryContext: {
        databases: [],
        databaseGroups: ["projects/p/databaseGroups/g"],
      },
    };
    getSQLEditorTabsState().updateTab(tab.id, changes);
    const savedQuery = "projects/p/savedQueries/new";
    response.resolve({ name: savedQuery });
    await pending;
    expect(getSQLEditorTabsState().tabsById.get(tab.id)).toMatchObject({
      ...changes,
      savedQuery,
      status: "DIRTY",
    });
  });

  test("keeps a newer database selection after a first save response", async () => {
    const store = makeStore();
    const tab = getSQLEditorTabsState().addTab({
      connection: {
        instance: "instances/inst2",
        database: "instances/inst2/databases/db2",
      },
      statement: "SELECT 1",
      status: "SAVING",
    });
    mocks.savedQueryStore.createSavedQuery.mockResolvedValue({
      name: "projects/default/savedQueries/query1",
    });

    await store.getState().createSavedQuery({
      tabId: tab.id,
      database: "instances/inst1/databases/db1",
      statement: tab.statement,
    });

    expect(getSQLEditorTabsState().tabsById.get(tab.id)).toMatchObject({
      connection: {
        instance: "instances/inst2",
        database: "instances/inst2/databases/db2",
      },
      status: "DIRTY",
    });
  });

  test("preserves the selected Cosmos DB container when first saving a local draft", async () => {
    const store = makeStore();
    const tab = getSQLEditorTabsState().addTab({
      connection: {
        instance: "instances/cosmos",
        database: "instances/cosmos/databases/grs",
        table: "SUPPORDERS_VIS.items",
      },
      statement: "select * from SUPPORDERS_VIS.items",
      status: "SAVING",
    });
    mocks.savedQueryStore.createSavedQuery.mockResolvedValue({
      name: "projects/default/savedQueries/cosmos-sheet",
    });

    await store.getState().createSavedQuery({
      tabId: tab.id,
      database: tab.connection.database,
      statement: tab.statement,
    });

    expect(getSQLEditorTabsState().tabsById.get(tab.id)?.connection).toEqual({
      instance: "instances/cosmos",
      database: "instances/cosmos/databases/grs",
      table: "SUPPORDERS_VIS.items",
    });
  });

  test("keeps newer local SQL when an earlier create response arrives", async () => {
    const store = makeStore();
    const tab = getSQLEditorTabsState().addTab({
      statement: "SELECT newer",
      status: "SAVING",
    });
    mocks.savedQueryStore.createSavedQuery.mockResolvedValue({
      name: "projects/default/savedQueries/query1",
    });

    await store.getState().createSavedQuery({
      tabId: tab.id,
      database: "instances/inst1/databases/db1",
      statement: "SELECT earlier",
    });

    expect(getSQLEditorTabsState().tabsById.get(tab.id)).toMatchObject({
      statement: "SELECT newer",
      status: "DIRTY",
      savedQuery: "projects/default/savedQueries/query1",
    });
  });
});

describe("saved query save slice — maybeSwitchProject", () => {
  test("keeps a guarded destination pending atomically until its owner hydrates tabs", async () => {
    mocks.savedQueryStore.fetchProject.mockResolvedValue({
      name: "projects/aaa",
    });
    mocks.savedQueryStore.loadProjectIamPolicy.mockResolvedValue(undefined);
    const destinationSnapshots: boolean[] = [];
    const unsubscribe = subscribeSQLEditorEditorState((state) => {
      if (state.project === "projects/aaa")
        destinationSnapshots.push(state.projectContextReady);
    });
    const switching = makeStore()
      .getState()
      .maybeSwitchProject("projects/aaa", () => true);
    expect(getSQLEditorEditorState().projectContextReady).toBe(true);
    expect(await switching).toBe("projects/aaa");
    unsubscribe();
    expect(destinationSnapshots).toEqual([false]);
    expect(getSQLEditorEditorState().projectContextReady).toBe(false);
  });

  test("does not commit a project after its caller's scope changes", async () => {
    let resolveProject: (project: { name: string }) => void = () => {};
    mocks.savedQueryStore.fetchProject.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveProject = resolve;
        })
    );
    let current = true;
    const store = makeStore();
    const switching = store
      .getState()
      .maybeSwitchProject("projects/aaa", () => current);
    expect(getSQLEditorEditorState().projectContextReady).toBe(true);
    current = false;
    resolveProject({ name: "projects/aaa" });
    expect(await switching).toBeUndefined();
    expect(getSQLEditorEditorState().project).toBe("");
    expect(getSQLEditorEditorState().projectContextReady).toBe(true);
    expect(mocks.savedQueryStore.loadProjectIamPolicy).not.toHaveBeenCalled();
  });

  test("does not commit a project after its caller changes while loading IAM", async () => {
    let resolvePolicy: () => void = () => {};
    mocks.savedQueryStore.fetchProject.mockResolvedValue({
      name: "projects/aaa",
    });
    mocks.savedQueryStore.loadProjectIamPolicy.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          resolvePolicy = resolve;
        })
    );
    let current = true;
    const switching = makeStore()
      .getState()
      .maybeSwitchProject("projects/aaa", () => current);
    await vi.waitFor(() =>
      expect(mocks.savedQueryStore.loadProjectIamPolicy).toHaveBeenCalled()
    );
    current = false;
    resolvePolicy();
    expect(await switching).toBeUndefined();
    expect(getSQLEditorEditorState().project).toBe("");
  });

  test("with an invalid project name returns undefined without setting project", async () => {
    const store = makeStore();
    const result = await store.getState().maybeSwitchProject("not-a-project");
    expect(result).toBeUndefined();
    expect(getSQLEditorEditorState().project).toBe("");
  });

  test("switches project even when project IAM policy preload fails", async () => {
    mocks.savedQueryStore.fetchProject.mockResolvedValue({
      name: "projects/aaa",
    });
    mocks.savedQueryStore.loadProjectIamPolicy.mockRejectedValue(
      new Error("permission denied")
    );

    const store = makeStore();
    const result = await store.getState().maybeSwitchProject("projects/aaa");

    expect(result).toBe("projects/aaa");
    expect(getSQLEditorEditorState().project).toBe("projects/aaa");
    expect(getSQLEditorEditorState().projectContextReady).toBe(true);
  });
});
