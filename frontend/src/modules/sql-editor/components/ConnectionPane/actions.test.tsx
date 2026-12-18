import { create } from "@bufbuild/protobuf";
import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { SQLEditorTreeNode } from "@/types";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  editor: { project: "projects/p", projectContextReady: true },
  hasProjectPermission: vi.fn((_project: unknown, _permission: string) => false),
  allowAdmin: false,
  sqlEditorEventsEmit: vi.fn().mockResolvedValue(undefined),
  setShowConnectionPanel: vi.fn(),
  setAsidePanelTab: vi.fn(),
  createSavedQuery: vi.fn().mockResolvedValue(undefined),
  maybeUpdateSavedQuery: vi.fn().mockResolvedValue(undefined),
  isSavedQueryWritableV1: vi.fn(() => true),
  isSavedQueryReadableV1: vi.fn(() => true),
  canCreateSavedQueryInProject: vi.fn(() => true),
  addTab: vi.fn(() => ({ id: "local-tab" })),
  updateTab: vi.fn(),
  tabsById: new Map<string, { id: string; mode: string }>(),
  currentTabId: "",
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/stores", () => ({}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useSQLEditorAllowAdmin: () => mocks.allowAdmin,
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (selector: (s: { project: string }) => unknown) =>
    selector(mocks.editor),
  // `tab.ts` (pulled in via `getSQLEditorTabsState`) subscribes to the
  // editor store at import time; provide a no-op subscriber + getter so
  // the real tabs store module initializes cleanly.
  getSQLEditorEditorState: () => mocks.editor,
  subscribeSQLEditorEditorState: () => () => {},
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: Object.assign(
    (
      selector: (s: { setShowConnectionPanel: (v: boolean) => void }) => unknown
    ) =>
      selector({
        setShowConnectionPanel: mocks.setShowConnectionPanel,
      }),
    {
      getState: () => ({
        setAsidePanelTab: mocks.setAsidePanelTab,
        createSavedQuery: mocks.createSavedQuery,
        maybeUpdateSavedQuery: mocks.maybeUpdateSavedQuery,
      }),
    }
  ),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: { resolve: vi.fn(() => ({ href: "/x" })) },
}));

vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { emit: mocks.sqlEditorEventsEmit },
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => ({
    tabsById: mocks.tabsById,
    currentTabId: mocks.currentTabId,
    addTab: mocks.addTab,
    updateTab: mocks.updateTab,
  }),
}));

vi.mock("@/utils", () => ({
  isSavedQueryWritableV1: mocks.isSavedQueryWritableV1,
  isSavedQueryReadableV1: mocks.isSavedQueryReadableV1,
  canCreateSavedQueryInProject: mocks.canCreateSavedQueryInProject,
  extractDatabaseResourceName: (name: string) => ({
    instance: "instances/prod",
    databaseName: name.split("/").pop() ?? "",
  }),
  extractInstanceResourceName: () => "prod",
  extractProjectResourceName: () => "p",
  getInstanceResource: () => ({ engine: "MYSQL" }),
  instanceV1HasAlterSchema: () => true,
}));

vi.mock("@/types", async () => {
  return {
    instanceOfSQLEditorTreeNode: () => ({ engine: "MYSQL" }),
    isConnectableSQLEditorTreeNode: () => true,
  };
});

// The SQL-editor tab/saved query stores now transitively load the Zustand
// app store (eagerly created). Stub it so the real `createAppStore()`
// (which reads `@/types` exports this test doesn't mock) never runs.
vi.mock("@/stores/app", () => {
  const useAppStore = Object.assign(
    (selector?: (state: unknown) => unknown) => (selector ? selector({}) : {}),
    {
      getState: () => ({
        projectsByName: { "projects/p": { name: "projects/p" } },
        getSavedQueryByName: (name: string) => ({ name }),
        hasProjectPermission: mocks.hasProjectPermission,
      }),
      subscribe: () => () => {},
    }
  );
  return { useAppStore };
});

let useConnectionMenu: typeof import("./actions").useConnectionMenu;

const renderHook = <T,>(hookFn: () => T) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  let value: T;
  function Host() {
    value = hookFn();
    return null;
  }
  act(() => {
    root.render(<Host />);
  });
  return {
    get value() {
      return value;
    },
    unmount: () => act(() => root.unmount()),
  };
};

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

const makeDatabaseNode = (
  overrides?: Partial<{ disabled: boolean }>
): SQLEditorTreeNode =>
  ({
    key: "databases/bb",
    disabled: overrides?.disabled ?? false,
    meta: {
      type: "database",
      target: {
        name: "instances/prod/databases/bb",
        project: "projects/p",
      },
    },
  }) as unknown as SQLEditorTreeNode;

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.editor.project = "projects/p";
  mocks.editor.projectContextReady = true;
  mocks.hasProjectPermission.mockReturnValue(false);
  mocks.allowAdmin = false;
  mocks.isSavedQueryWritableV1.mockReturnValue(true);
  mocks.isSavedQueryReadableV1.mockReturnValue(true);
  mocks.canCreateSavedQueryInProject.mockReturnValue(true);
  mocks.addTab.mockReturnValue({ id: "local-tab" });
  mocks.createSavedQuery.mockResolvedValue(undefined);
  mocks.updateTab.mockReset();
  mocks.tabsById.clear();
  mocks.currentTabId = "";
  ({ useConnectionMenu } = await import("./actions"));
});

describe("setConnection", () => {
  const database = create(DatabaseSchema$, {
    name: "instances/prod/databases/db1",
    project: "projects/p",
  });

  test.each(["viewer", "unreadable"])("does not patch a %s worksheet on connection change", async (access) => {
    const { setConnection } = await import("./actions");
    const tab = {
      id: "saved",
      mode: "SAVED_QUERY",
      savedQuery: "projects/p/savedQueries/q",
      statement: "SELECT 42",
    };
    mocks.currentTabId = tab.id;
    mocks.tabsById.set(tab.id, tab);
    mocks.isSavedQueryWritableV1.mockReturnValue(false);
    mocks.isSavedQueryReadableV1.mockReturnValue(access === "viewer");
    const batchQueryContext = { databases: [database.name, "instances/prod/databases/db2"] };
    const accepted = await setConnection({ database, newTab: false, batchQueryContext });
    expect(mocks.maybeUpdateSavedQuery).not.toHaveBeenCalled();
    expect(mocks.updateTab).not.toHaveBeenCalled();
    expect(accepted).toBe(access === "viewer");
    if (access === "viewer") {
      expect(mocks.addTab).toHaveBeenCalledWith(expect.objectContaining({
        statement: tab.statement,
        connection: { instance: "instances/prod", database: database.name },
        batchQueryContext,
        status: "CLEAN",
      }));
      expect(mocks.addTab.mock.calls[0]).not.toEqual([expect.objectContaining({ savedQuery: tab.savedQuery })]);
    } else {
      expect(mocks.addTab).not.toHaveBeenCalled();
    }
  });

  test.each(["autosave", "different database", "different batch"])(
    "rechecks target values during a pending switch: %s",
    async (change) => {
      const { setConnection } = await import("./actions");
      const tab = {
        id: "saved",
        mode: "SAVED_QUERY",
        savedQuery: "projects/p/savedQueries/q",
        statement: "SELECT 42",
        connection: {
          instance: "instances/prod",
          database: "instances/prod/databases/a",
        },
        batchQueryContext: { databases: [] as string[] },
        status: "SAVING",
      };
      mocks.currentTabId = tab.id;
      mocks.tabsById.set(tab.id, tab);
      const save = Promise.withResolvers<void>();
      mocks.maybeUpdateSavedQuery.mockImplementationOnce(
        async ({ connectionChange }) => {
          await save.promise;
          return connectionChange.isCurrent() ? tab : undefined;
        }
      );
      const pending = setConnection({ database, newTab: false });
      const latest = structuredClone(tab);
      latest.status = "CLEAN";
      if (change === "different database") {
        latest.connection.database = "instances/prod/databases/b";
      }
      if (change === "different batch") {
        latest.batchQueryContext.databases.push("instances/prod/databases/b");
      }
      mocks.tabsById.set(tab.id, latest);
      save.resolve();
      expect(await pending).toBe(change === "autosave");
    }
  );

  test.each(["project changed", "read revoked", "write revoked", "superseded", "edited"])(
    "invalidates an in-flight saved worksheet connection when %s",
    async (reason) => {
      const { setConnection } = await import("./actions");
      const tab = {
        id: "saved",
        mode: "SAVED_QUERY",
        savedQuery: "projects/p/savedQueries/q",
        statement: "SELECT 42",
      };
      mocks.currentTabId = tab.id;
      mocks.tabsById.set(tab.id, tab);
      const controller = new AbortController();
      const save = Promise.withResolvers<undefined>();
      mocks.maybeUpdateSavedQuery.mockReturnValueOnce(save.promise);
      const result = setConnection({ database, newTab: false, signal: controller.signal });
      const { connectionChange } = mocks.maybeUpdateSavedQuery.mock.calls[0][0];
      expect(connectionChange.isCurrent()).toBe(true);
      expect(connectionChange.batchQueryContext).toEqual({ databases: [] });
      if (reason === "project changed") mocks.editor.project = "projects/other";
      if (reason === "read revoked") mocks.isSavedQueryReadableV1.mockReturnValue(false);
      if (reason === "write revoked") mocks.isSavedQueryWritableV1.mockReturnValue(false);
      if (reason === "superseded") controller.abort();
      if (reason === "edited") {
        const edited = {...tab, statement: "SELECT 43"};
        mocks.tabsById.set(tab.id, edited);
      }
      expect(connectionChange.isCurrent()).toBe(false);
      save.resolve(undefined);
      expect(await result).toBe(false);
      expect(mocks.setAsidePanelTab).not.toHaveBeenCalled();
      expect(mocks.updateTab).not.toHaveBeenCalled();
    }
  );

  test.each(["not ready", "different project"])("does not change a dirty worksheet when the project is %s", async (state) => {
    if (state === "not ready") mocks.editor.projectContextReady = false;
    else mocks.editor.project = "projects/other";
    const tab = {
      id: "draft",
      mode: "SAVED_QUERY",
      statement: "SELECT 42",
      status: "DIRTY",
      connection: { instance: "instances/prod", database: "instances/prod/databases/original" },
    };
    mocks.currentTabId = tab.id;
    mocks.tabsById.set(tab.id, tab);
    const before = structuredClone(tab);
    const { setConnection } = await import("./actions");
    await act(async () => {
      setConnection({
        database,
        newTab: false,
        batchQueryContext: { databases: [database.name] },
      });
    });
    expect(mocks.tabsById.get(tab.id)).toEqual(before);
    expect(mocks.updateTab).not.toHaveBeenCalled();
    expect(mocks.setAsidePanelTab).not.toHaveBeenCalled();
  });

  test("opens a local tab instead of creating without the permission", async () => {
    // "Connect in new tab" would otherwise POST a saved query and 403 for a
    // role that can query but not create, leaving no connected tab at all.
    mocks.canCreateSavedQueryInProject.mockReturnValue(false);
    const { setConnection } = await import("./actions");

    await act(async () => {
      setConnection({
        database,
        newTab: true,
      });
      await Promise.resolve();
    });

    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(mocks.addTab).toHaveBeenCalled();
  });

  test("opens an unsaved local tab when the caller may", async () => {
    mocks.canCreateSavedQueryInProject.mockReturnValue(true);
    const { setConnection } = await import("./actions");

    await act(async () => {
      setConnection({
        database,
        newTab: true,
      });
      await Promise.resolve();
    });

    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(mocks.addTab).toHaveBeenCalled();
  });

  test("does not replace a data explorer tab", async () => {
    mocks.currentTabId = "data-explorer";
    mocks.tabsById.set("data-explorer", {
      id: "data-explorer",
      mode: "DATA_EXPLORER",
    });
    const { setConnection } = await import("./actions");

    await act(async () => {
      setConnection({
        database,
        mode: "DATA_EXPLORER",
        newTab: false,
      });
      await Promise.resolve();
    });

    expect(mocks.maybeUpdateSavedQuery).not.toHaveBeenCalled();
    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(mocks.addTab).toHaveBeenCalled();
  });

  test("keeps a local draft dirty when changing its connection", async () => {
    mocks.currentTabId = "local-tab";
    mocks.tabsById.set("local-tab", {
      id: "local-tab",
      mode: "SAVED_QUERY",
      savedQuery: "",
      status: "DIRTY",
      statement: "SELECT 1",
      title: "",
    } as never);
    const { setConnection } = await import("./actions");

    await act(async () => {
      setConnection({
        database,
        newTab: false,
      });
      await Promise.resolve();
    });

    expect(mocks.maybeUpdateSavedQuery).not.toHaveBeenCalled();
    expect(mocks.updateTab).toHaveBeenCalledWith("local-tab", {
      mode: "SAVED_QUERY",
      batchQueryContext: { databases: [] },
      connection: {
        instance: "instances/prod",
        database: "instances/prod/databases/db1",
      },
    });
  });
});

describe("useConnectionMenu", () => {
  const runSelection: import("./actions").RunSelection = (select) =>
    select(new AbortController().signal);
  test.each(["connect", "connect-in-new-tab"] as const)(
    "%s replaces previous databases and groups with only the chosen target",
    async (key) => {
      const previous = {
        id: "previous",
        mode: "SAVED_QUERY",
        batchQueryContext: {
          databases: ["instances/prod/databases/old"],
          databaseGroups: ["projects/p/databaseGroups/all"],
        },
      };
      mocks.currentTabId = previous.id;
      mocks.tabsById.set(previous.id, previous);
      mocks.updateTab.mockReturnValueOnce(previous);
      const hook = renderHook(() => useConnectionMenu(makeDatabaseNode(), runSelection));
      await act(async () => { hook.value.handleSelect(key); });
      const expected = {
        connection: { database: "instances/prod/databases/bb", instance: "instances/prod" },
        batchQueryContext: { databases: [] },
        mode: "SAVED_QUERY",
      };
      if (key === "connect") {
        expect(mocks.updateTab).toHaveBeenCalledExactlyOnceWith(previous.id, expected);
      } else {
        expect(mocks.addTab).toHaveBeenCalledExactlyOnceWith(expected);
        expect(mocks.updateTab).not.toHaveBeenCalled();
      }
      expect(mocks.hasProjectPermission).not.toHaveBeenCalled();
      expect(mocks.setShowConnectionPanel).toHaveBeenCalledWith(false);
      hook.unmount();
    }
  );

  test.each([true, false])(
    "checks only live admin permission for admin mode: %s",
    async (allowed) => {
      const key = "connect-in-admin-mode";
      mocks.allowAdmin = true;
      const hook = renderHook(() => useConnectionMenu(makeDatabaseNode(), runSelection));
      expect(hook.value.items.some((item) => item.key === key)).toBe(true);
      mocks.hasProjectPermission.mockImplementation(
        (_project, permission) => allowed && permission === "bb.sql.admin"
      );
      await act(async () => {
        hook.value.handleSelect(key);
      });
      expect(mocks.hasProjectPermission).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ name: "projects/p" }), "bb.sql.admin"
      );
      if (allowed) {
        expect(mocks.addTab).toHaveBeenCalledWith(expect.objectContaining({ mode: "ADMIN" }));
        expect(mocks.setShowConnectionPanel).toHaveBeenCalledWith(false);
      } else {
        expect(mocks.addTab).not.toHaveBeenCalled();
        expect(mocks.setShowConnectionPanel).not.toHaveBeenCalled();
      }
      expect(mocks.updateTab).not.toHaveBeenCalled();
      expect(mocks.maybeUpdateSavedQuery).not.toHaveBeenCalled();
      hook.unmount();
    }
  );

  test("returns empty array when node is null", () => {
    const hook = renderHook(() => useConnectionMenu(null, runSelection));
    expect(hook.value.items).toEqual([]);
    hook.unmount();
  });

  test("returns empty array when node is disabled", () => {
    const hook = renderHook(() =>
      useConnectionMenu(makeDatabaseNode({ disabled: true }), runSelection)
    );
    expect(hook.value.items).toEqual([]);
    hook.unmount();
  });

  test("includes connect + new-tab + view-detail + alter-schema for a plain database node", () => {
    const hook = renderHook(() => useConnectionMenu(makeDatabaseNode(), runSelection));
    const keys = hook.value.items.map((i) => i.key);
    expect(keys).toContain("connect");
    expect(keys).toContain("connect-in-new-tab");
    expect(keys).toContain("view-database-detail");
    expect(keys).toContain("alter-schema");
    expect(keys).not.toContain("connect-in-admin-mode");
    hook.unmount();
  });

  test("adds connect-in-admin-mode when editorStore.allowAdmin is true", () => {
    mocks.allowAdmin = true;
    const hook = renderHook(() => useConnectionMenu(makeDatabaseNode(), runSelection));
    const keys = hook.value.items.map((i) => i.key);
    expect(keys).toContain("connect-in-admin-mode");
    hook.unmount();
  });

  test("alter-schema item emits sqlEditorEvents.alter-schema with the database name", () => {
    // Render via a React component so the menu item's handler runs in act
    // scope.
    function Harness() {
      const { items } = useConnectionMenu(makeDatabaseNode(), runSelection);
      return (
        <button
          type="button"
          data-testid="alter"
          onClick={() =>
            items.find((i) => i.key === "alter-schema")?.onSelect()
          }
        />
      );
    }
    const { container, render, unmount } = renderIntoContainer(<Harness />);
    render();
    act(() => {
      container
        .querySelector("[data-testid='alter']")
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(mocks.sqlEditorEventsEmit).toHaveBeenCalledWith(
      "alter-schema",
      expect.objectContaining({ databaseName: "instances/prod/databases/bb" })
    );
    unmount();
  });
});
