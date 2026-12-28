// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  silentContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import {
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
    activationRevision: 0,
    workspaceRevision: 0,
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
  return state as ReturnType<typeof createInstanceSlice> & {
    activationRevision: number;
    workspaceRevision: number;
  };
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

  test.each(["success", "failure"])(
    "a stale %s cannot replace a pending instance read after an activation change",
    async (outcome) => {
      const store = createStore();
      const name = "instances/prod";
      const stale = create(InstanceSchema, { name, activation: true });
      const current = create(InstanceSchema, { name, activation: false });
      const pending = Promise.withResolvers<typeof current>();
      if (outcome === "success") mocks.getInstance.mockResolvedValueOnce(stale);
      else mocks.getInstance.mockRejectedValueOnce(new Error("stale"));
      const previous = store.fetchInstance(name);
      store.activationRevision++;
      store.resetInstances();
      mocks.getInstance.mockReturnValueOnce(pending.promise);
      const next = store.fetchInstance(name);
      await Promise.resolve();
      expect(store.instanceRequests[name]).toBeDefined();
      expect(store.instanceErrorsByName[name]).toBeUndefined();
      expect(store.instancesByName[name]).toBeUndefined();
      pending.resolve(current);
      expect(await next).toBe(current);
      expect(await previous).toBe(outcome === "success" ? current : undefined);
      expect(mocks.getInstance).toHaveBeenCalledTimes(2);
      expect(store.instancesByName[name]).toBe(current);
    }
  );

  test("a retried direct instance lookup keeps its silent and rejection behavior", async () => {
    const store = createStore();
    const name = "instances/prod";
    const missing = new ConnectError("missing", Code.NotFound);
    mocks.getInstance
      .mockResolvedValueOnce(create(InstanceSchema, { name, activation: true }))
      .mockRejectedValueOnce(missing);
    const read = store.getOrFetchInstanceByName(name, true);
    store.activationRevision++;
    store.resetInstances();
    await expect(read).rejects.toBe(missing);
    expect(mocks.getInstance).toHaveBeenCalledTimes(2);
    expect(
      mocks.getInstance.mock.calls[1][1].contextValues.get(silentContextKey)
    ).toBe(true);
    expect(store.instancesByName).toEqual({});
  });

  test("does not retry an instance read after a plain cache reset", async () => {
    const store = createStore();
    const name = "instances/prod";
    mocks.getInstance.mockResolvedValueOnce(create(InstanceSchema, { name }));
    const read = store.fetchInstance(name);
    store.resetInstances();
    expect(await read).toBeUndefined();
    expect(mocks.getInstance).toHaveBeenCalledOnce();
    expect(store.instancesByName).toEqual({});
  });

  test("retries the same instance page after activation changes", async () => {
    const store = createStore();
    const name = "projects/app/instances/prod";
    const fresh = create(InstanceSchema, { name, activation: false });
    mocks.listInstances
      .mockResolvedValueOnce({
        instances: [create(InstanceSchema, { name, activation: true })],
        nextPageToken: "old",
      })
      .mockResolvedValue({ instances: [fresh], nextPageToken: "next" });
    const list = store.fetchInstanceList({
      parent: "projects/app",
      pageToken: "page-2",
      pageSize: 10,
      filter: { query: "prod" },
    });
    store.activationRevision++;
    expect(await list).toEqual({ instances: [fresh], nextPageToken: "next" });
    expect(store.instancesByName[name]).toBe(fresh);
    expect(mocks.listInstances).toHaveBeenCalledTimes(2);
    expect(mocks.listInstances.mock.calls[1][0]).toEqual(
      mocks.listInstances.mock.calls[0][0]
    );
  });

  test("a late lookup, list or mutation cannot follow a workspace switch", async () => {
    const store = createStore();
    const name = "instances/prod";
    const instance = create(InstanceSchema, { name, activation: true });
    mocks.getInstance.mockResolvedValueOnce(instance);
    mocks.listInstances.mockResolvedValueOnce({
      instances: [instance],
      nextPageToken: "stale",
    });
    mocks.batchUpdateInstances.mockResolvedValueOnce({ instances: [instance] });
    mocks.createInstance.mockResolvedValueOnce(instance);
    const lookup = store.getOrFetchInstanceByName(name);
    const list = store.fetchInstanceList({});
    const write = store.batchUpdateInstances([]);
    const creation = store.createInstance(instance);
    store.activationRevision++;
    store.workspaceRevision = store.activationRevision;
    store.resetInstances();
    expect(await lookup).not.toBe(instance);
    expect(await list).toEqual({ instances: [], nextPageToken: "" });
    expect(mocks.listInstances).toHaveBeenCalledOnce();
    expect(await write).toEqual([instance]);
    expect(await creation).toBe(instance);
    expect(store.instancesByName).toEqual({});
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

  test("validation alone never caches an instance or refreshes counts", async () => {
    const store = createStore();
    await store.createInstance(
      create(InstanceSchema, { name: "instances/prod" }),
      true
    );
    expect(store.instancesByName).toEqual({});
    expect(mocks.refreshServerInfo).not.toHaveBeenCalled();
  });

  test("forwards the project parent when creating an instance", async () => {
    const store = createStore();
    const instance = create(InstanceSchema, {
      name: "projects/app/instances/prod",
      title: "Prod",
    });

    await store.createInstance(instance, false, {
      parent: "projects/app",
      report: { byCaller: true },
    });
    const options = mocks.createInstance.mock.calls[0][1];
    expect(options.contextValues.get(skipErrorNotificationContextKey)).toBe(
      true
    );
    expect(options.contextValues.get(silentContextKey)).toBe(false);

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
