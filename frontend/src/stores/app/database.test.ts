// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  type BatchSyncDatabasesRequest,
  DatabaseSchema$,
} from "@/types/proto-es/v1/database_service_pb";
import { InstanceSchema } from "@/types/proto-es/v1/instance_service_pb";
import { createDatabaseSlice } from "./database";

const mocks = vi.hoisted(() => ({
  getDatabase: vi.fn(),
  batchGetDatabases: vi.fn(),
  listDatabases: vi.fn(),
  batchSyncDatabases: vi.fn(),
  batchFetchProjects: vi.fn(),
  removeDatabaseMetadataCache: vi.fn(),
}));

vi.mock("@/api", () => ({
  databaseServiceClientConnect: {
    getDatabase: mocks.getDatabase,
    batchGetDatabases: mocks.batchGetDatabases,
    listDatabases: mocks.listDatabases,
    batchSyncDatabases: mocks.batchSyncDatabases,
  },
}));

const createStore = () => {
  const state: Record<string, unknown> = {
    activationRevision: 0,
    instancesByName: {},
    projectsByName: {},
    batchFetchProjects: mocks.batchFetchProjects,
    removeDatabaseMetadataCache: mocks.removeDatabaseMetadataCache,
  };
  const set = (updater: unknown) => {
    const patch =
      typeof updater === "function"
        ? (updater as (value: typeof state) => object)(state)
        : updater;
    Object.assign(state, patch);
  };
  const get = () => state;
  Object.assign(
    state,
    createDatabaseSlice(set as never, get as never, {} as never)
  );
  return state as ReturnType<typeof createDatabaseSlice> & {
    activationRevision: number;
  };
};

describe("database store project instance scope", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.batchSyncDatabases.mockResolvedValue({});
  });

  test("rejects stale database activation even when projects resolve after invalidation", async () => {
    const store = createStore();
    const name = "instances/prod/databases/main";
    const stale = create(DatabaseSchema$, {
      name,
      project: "projects/app",
      instanceResource: { activation: true },
    });
    const current = create(DatabaseSchema$, {
      name,
      instanceResource: { activation: false },
    });
    const projects = Promise.withResolvers<void>();
    mocks.getDatabase.mockResolvedValueOnce(stale);
    mocks.batchFetchProjects.mockReturnValueOnce(projects.promise);
    const previous = store.getOrFetchDatabaseByName(name);
    await Promise.resolve();
    expect(mocks.batchFetchProjects).toHaveBeenCalledOnce();
    store.activationRevision++;
    store.resetDatabases();
    mocks.getDatabase.mockResolvedValueOnce(current);
    expect(await store.getOrFetchDatabaseByName(name)).toBe(current);
    projects.resolve();
    expect(await previous).not.toBe(stale);
    expect(store.getDatabaseByName(name)).toBe(current);
  });

  test("late lists and batch fallbacks cannot overwrite newer database entries or errors", async () => {
    const store = createStore();
    const name = "instances/prod/databases/main";
    const current = create(DatabaseSchema$, { name });
    const stale = create(DatabaseSchema$, {
      name,
      instanceResource: { activation: true },
    });
    mocks.listDatabases.mockResolvedValueOnce({
      databases: [stale],
      nextPageToken: "stale",
    });
    mocks.batchGetDatabases.mockRejectedValueOnce(
      new ConnectError("missing", Code.NotFound)
    );
    mocks.getDatabase.mockRejectedValueOnce(new Error("missing"));
    const batch = store.batchFetchDatabases([name]);
    await Promise.resolve();
    expect(mocks.getDatabase).toHaveBeenCalledOnce();
    const list = store.fetchDatabases({
      parent: "instances/prod",
      pageSize: 10,
    });
    store.activationRevision++;
    store.resetDatabases();
    store.databasesByName = { [name]: current };
    expect(await batch).toEqual([]);
    expect(await list).toEqual({ databases: [], nextPageToken: "" });
    expect(store.databaseErrorsByName).toEqual({});
    expect(store.getDatabaseByName(name)).toBe(current);
    expect(mocks.removeDatabaseMetadataCache).not.toHaveBeenCalled();
  });

  test("uses the cross-parent wildcard for batch schema sync", async () => {
    const store = createStore();

    await store.batchSyncDatabases([
      "projects/app/instances/prod/databases/main",
    ]);

    const request = mocks.batchSyncDatabases.mock
      .calls[0][0] as BatchSyncDatabasesRequest;
    expect(request.parent).toBe("-");
  });

  test("updates only databases under the canonical project instance", () => {
    const store = createStore();
    store.databasesByName = {
      "projects/app/instances/prod/databases/main": create(DatabaseSchema$, {
        name: "projects/app/instances/prod/databases/main",
      }),
      "instances/prod/databases/main": create(DatabaseSchema$, {
        name: "instances/prod/databases/main",
      }),
    };

    const instance = create(InstanceSchema, {
      name: "projects/app/instances/prod",
      title: "Project production",
    });
    Object.assign(store, { instancesByName: { [instance.name]: instance } });
    store.updateDatabaseInstance(instance);
    store.updateDatabaseInstance({
      ...instance,
      title: "Stale",
      activation: true,
    });

    expect(
      store.databasesByName["projects/app/instances/prod/databases/main"]
        .instanceResource?.title
    ).toBe("Project production");
    expect(
      store.databasesByName["instances/prod/databases/main"].instanceResource
    ).toBeUndefined();
  });
});
