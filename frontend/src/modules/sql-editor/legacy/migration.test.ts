// @vitest-environment node
import { afterEach, describe, expect, test, vi } from "vitest";
import {
  cleanupLegacyPouchDatabases,
  migrateDraftsFromCache,
} from "./migration";

const mocks = vi.hoisted(() => ({
  createSavedQuery: vi.fn(async () => ({
    name: "projects/example/savedQueries/migrated",
  })),
  connection: vi.fn(async () => ({
    instance: "instances/shared",
    database: "instances/shared/databases/example",
  })),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({ createSavedQuery: mocks.createSavedQuery }),
  },
}));
vi.mock("@/stores/modules/migration-helpers", () => ({
  getCurrentUserV1: () => ({ name: "users/member@example.com" }),
}));
vi.mock("@/stores/modules/v1", () => ({
  extractUserEmail: (name: string) => name.replace("users/", ""),
}));
vi.mock("@/lib/sqlEditorConnection", () => ({
  extractSavedQueryConnection: mocks.connection,
}));
vi.mock("@/utils", () => ({
  canCreateSavedQueryInProject: () => true,
  defaultSQLEditorTab: () => ({
    id: "default",
    connection: { instance: "", database: "" },
  }),
}));

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("legacy draft migration ownership", () => {
  const key =
    "bb.sql-editor-tab.projects/example.member@example.com.draft-tab-list";
  const drafts = [
    {
      id: "draft-one",
      title: "Query",
      statement: "SELECT 42;",
      connection: { database: "instances/shared/databases/example" },
    },
  ];
  const installStorage = () => {
    const data = new Map([[key, JSON.stringify(drafts)]]);
    vi.stubGlobal("localStorage", {
      getItem: (name: string) => data.get(name) ?? null,
      setItem: (name: string, value: string) => data.set(name, value),
      removeItem: (name: string) => data.delete(name),
    });
    mocks.connection.mockClear();
    mocks.createSavedQuery.mockClear();
    return data;
  };

  test("does not create or remove a draft after its pending connection loses ownership", async () => {
    const data = installStorage();
    let finishConnection!: (value: {
      instance: string;
      database: string;
    }) => void;
    mocks.connection.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishConnection = resolve;
        })
    );
    let current = true;
    const migration = migrateDraftsFromCache("projects/example", () => current);
    await vi.waitFor(() => expect(finishConnection).toBeTypeOf("function"));
    current = false;
    finishConnection({
      instance: "instances/shared",
      database: "instances/shared/databases/example",
    });
    await migration;
    expect(mocks.createSavedQuery).not.toHaveBeenCalled();
    expect(data.get(key)).toBe(JSON.stringify(drafts));
  });

  test("settles an already accepted save without starting the next draft after cancellation", async () => {
    const data = installStorage();
    const second = { ...drafts[0], id: "draft-two" };
    data.set(key, JSON.stringify([...drafts, second]));
    let finishSave!: (value: { name: string }) => void;
    mocks.createSavedQuery.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishSave = resolve;
        })
    );
    let current = true;
    const migration = migrateDraftsFromCache("projects/example", () => current);
    await vi.waitFor(() => expect(finishSave).toBeTypeOf("function"));
    current = false;
    finishSave({ name: "projects/example/savedQueries/migrated" });
    await migration;
    expect(mocks.createSavedQuery).toHaveBeenCalledTimes(1);
    expect(data.get(key)).toBe(JSON.stringify([second]));
  });
});

describe("legacy PouchDB cleanup", () => {
  test("preserves AI conversation and message databases for explicit recovery", async () => {
    const deleteDatabase = vi.fn((_name: string) => {
      const request = {} as IDBOpenDBRequest;
      queueMicrotask(() => request.onsuccess?.(new Event("success")));
      return request;
    });
    vi.stubGlobal("indexedDB", { deleteDatabase });

    await cleanupLegacyPouchDatabases();

    expect(deleteDatabase.mock.calls.map(([name]) => name)).toEqual([
      "_pouch_bb.sql-editor.extended-tab",
      "_pouch_bb.storage",
    ]);
  });

  test("continues when deleting a database throws synchronously", async () => {
    const deleteDatabase = vi.fn((name: string) => {
      if (name === "_pouch_bb.sql-editor.extended-tab") {
        throw new DOMException("IndexedDB unavailable", "InvalidStateError");
      }
      const request = {} as IDBOpenDBRequest;
      queueMicrotask(() => request.onsuccess?.(new Event("success")));
      return request;
    });
    vi.stubGlobal("indexedDB", { deleteDatabase });

    await expect(cleanupLegacyPouchDatabases()).resolves.toBeUndefined();
    expect(deleteDatabase).toHaveBeenCalledTimes(2);
  });
});
