// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  silentContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import {
  DataSourceSchema,
  InstanceSchema,
  type ListInstancesRequest,
} from "@/types/proto-es/v1/instance_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { createInstanceSlice, getListInstanceFilter } from "./instance";

const mocks = vi.hoisted(() => ({
  getInstance: vi.fn(),
  listInstances: vi.fn(),
  createInstance: vi.fn(),
  prepareSampleProjectInstance: vi.fn(),
  removeDataSource: vi.fn(),
  batchSyncInstances: vi.fn(),
  batchUpdateInstances: vi.fn(),
  refreshServerInfo: vi.fn(),
  hasWorkspacePermissionV2: vi.fn(() => true),
  hasProjectPermissionV2: vi.fn(() => true),
}));

vi.mock("@/api", () => ({
  instanceServiceClientConnect: {
    getInstance: mocks.getInstance,
    listInstances: mocks.listInstances,
    createInstance: mocks.createInstance,
    prepareSampleProjectInstance: mocks.prepareSampleProjectInstance,
    removeDataSource: mocks.removeDataSource,
    batchSyncInstances: mocks.batchSyncInstances,
    batchUpdateInstances: mocks.batchUpdateInstances,
  },
}));

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
  hasProjectPermissionV2: mocks.hasProjectPermissionV2,
}));

const createStore = () => {
  const state: Record<string, unknown> = {
    refreshServerInfo: mocks.refreshServerInfo,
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
    createInstanceSlice(set as never, get as never, {} as never)
  );
  return state as ReturnType<typeof createInstanceSlice>;
};

describe("instance store project parent", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.hasWorkspacePermissionV2.mockReturnValue(true);
    mocks.hasProjectPermissionV2.mockReturnValue(true);
    mocks.listInstances.mockResolvedValue({
      instances: [],
      nextPageToken: "",
    });
    mocks.createInstance.mockResolvedValue(
      create(InstanceSchema, {
        name: "projects/app/instances/prod",
        title: "Prod",
      })
    );
    mocks.prepareSampleProjectInstance.mockResolvedValue(
      create(InstanceSchema, {
        name: "projects/app/instances/sample",
        title: "Sample",
      })
    );
    mocks.refreshServerInfo.mockResolvedValue({});
    mocks.batchSyncInstances.mockResolvedValue({});
    mocks.batchUpdateInstances.mockResolvedValue({ instances: [] });
  });

  test("forwards the project parent when listing instances", async () => {
    const store = createStore();

    await store.fetchInstanceList({
      parent: "projects/app",
      pageSize: 10,
    } as Parameters<typeof store.fetchInstanceList>[0]);

    const request = mocks.listInstances.mock
      .calls[0][0] as ListInstancesRequest;
    expect(request.parent).toBe("projects/app");
    expect(request.pageSize).toBe(10);
  });

  test("leaves the parent unset for workspace lists", async () => {
    const store = createStore();

    await store.fetchInstanceList({ pageSize: 10 });

    const request = mocks.listInstances.mock
      .calls[0][0] as ListInstancesRequest;
    expect(request.parent).toBeUndefined();
  });

  test("forwards the project parent when creating an instance", async () => {
    const store = createStore();
    const instance = create(InstanceSchema, {
      name: "projects/app/instances/prod",
      title: "Prod",
    });

    await store.createInstance(instance, false, {
      parent: "projects/app",
    } as Parameters<typeof store.createInstance>[2]);

    expect(mocks.createInstance.mock.calls[0][0]).toMatchObject({
      parent: "projects/app",
    });
    expect(mocks.refreshServerInfo).toHaveBeenCalledOnce();
  });

  test("refreshes sample metadata after preparing a sample instance", async () => {
    const store = createStore();

    const instance = await store.prepareSampleProjectInstance("projects/app");

    expect(mocks.prepareSampleProjectInstance.mock.calls[0][0]).toMatchObject({
      parent: "projects/app",
    });
    expect(mocks.refreshServerInfo).toHaveBeenCalledOnce();
    expect(instance.name).toBe("projects/app/instances/sample");
    expect(store.instancesByName[instance.name]).toBe(instance);
  });

  test("returns the prepared sample when refreshing metadata fails", async () => {
    const store = createStore();
    mocks.refreshServerInfo.mockRejectedValue(new Error("refresh failed"));

    await expect(
      store.prepareSampleProjectInstance("projects/app")
    ).resolves.toMatchObject({
      name: "projects/app/instances/sample",
    });
  });

  test("leaves a failed sample preparation for the caller to report", async () => {
    const store = createStore();
    const error = new ConnectError(
      "Sample Project Instance is not configured",
      Code.FailedPrecondition
    );
    mocks.prepareSampleProjectInstance.mockRejectedValue(error);

    await expect(
      store.prepareSampleProjectInstance("projects/app")
    ).rejects.toBe(error);

    const options = mocks.prepareSampleProjectInstance.mock.calls[0][1];
    expect(options?.contextValues?.get(skipErrorNotificationContextKey)).toBe(
      true
    );
  });

  test("keeps permission and session handling for a failed sample preparation", async () => {
    const store = createStore();

    await store.prepareSampleProjectInstance("projects/app");

    const options = mocks.prepareSampleProjectInstance.mock.calls[0][1];
    expect(options?.contextValues?.get(silentContextKey)).toBe(false);
  });

  test("uses project permission to fetch a nested instance", async () => {
    const store = createStore();
    const project = create(ProjectSchema, { name: "projects/app" });
    const instance = create(InstanceSchema, {
      name: "projects/app/instances/prod",
      title: "Prod",
    });
    Object.assign(store, {
      projectsByName: { [project.name]: project },
    });
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
    mocks.getInstance.mockResolvedValue(instance);

    const result = await store.getOrFetchInstanceByName(instance.name, true);

    expect(result).toBe(instance);
    expect(mocks.hasProjectPermissionV2).toHaveBeenCalledWith(
      project,
      "bb.instances.get"
    );
    expect(mocks.getInstance).toHaveBeenCalledOnce();
  });

  test("forwards the project parent for batch operations", async () => {
    const store = createStore();

    await store.batchSyncInstances(
      ["projects/app/instances/prod"],
      true,
      "projects/app"
    );
    await store.batchUpdateInstances([], "projects/app");

    expect(mocks.batchSyncInstances.mock.calls[0][0]).toMatchObject({
      parent: "projects/app",
    });
    expect(mocks.batchUpdateInstances.mock.calls[0][0]).toMatchObject({
      parent: "projects/app",
    });
  });
});

test("lets the data source confirmation verify a lost reply before reporting failure", async () => {
  const store = createStore();
  const instance = create(InstanceSchema, { name: "instances/reporting" });
  const source = create(DataSourceSchema, { id: "replica" });
  const failure = new ConnectError("reply lost", Code.Unavailable);
  mocks.removeDataSource.mockRejectedValueOnce(failure);

  await expect(store.deleteDataSource(instance, source)).rejects.toBe(failure);

  const [request, options] = mocks.removeDataSource.mock.lastCall!;
  expect(request).toMatchObject({ name: instance.name, dataSource: source });
  expect(options?.contextValues?.get(skipErrorNotificationContextKey)).toBe(
    true
  );
  expect(options?.contextValues?.get(silentContextKey)).toBe(false);
});

describe("getListInstanceFilter", () => {
  const QUOTED = 'SELECT * FROM "users"';
  const ESCAPED = 'SELECT * FROM \\"users\\"';

  test("escapes a quote in the free-text query", () => {
    const filter = getListInstanceFilter({ query: QUOTED }).toLowerCase();
    expect(filter).not.toContain(QUOTED.toLowerCase());
    expect(filter).toContain(ESCAPED.toLowerCase());
  });

  test("escapes a quote in the host and port", () => {
    expect(getListInstanceFilter({ host: 'h"1', port: 'p"2' })).toBe(
      'host.contains("h\\"1") && port.contains("p\\"2")'
    );
  });
});
