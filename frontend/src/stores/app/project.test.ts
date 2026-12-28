// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import {
  clearPagedDataCache,
  readPagedDataCache,
  writePagedDataCache,
} from "@/hooks/pagedDataCache";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  ProjectSchema,
  type SearchProjectsRequest,
} from "@/types/proto-es/v1/project_service_pb";
import { createProjectSlice, getListProjectFilter } from "./project";

const QUOTED = 'SELECT * FROM "users"';
const ESCAPED = 'SELECT * FROM \\"users\\"';

describe("getListProjectFilter", () => {
  test("escapes a quote in the free-text query", () => {
    const filter = getListProjectFilter({ query: QUOTED }).toLowerCase();
    expect(filter).not.toContain(QUOTED.toLowerCase());
    expect(filter).toContain(ESCAPED.toLowerCase());
  });

  test("filters by resource name", () => {
    expect(getListProjectFilter({ names: ["projects/a"] })).toBe(
      'resource_id in ["a"]'
    );
  });
});

const mocks = vi.hoisted(() => ({
  getProject: vi.fn(),
  updateProject: vi.fn(),
  deleteProject: vi.fn(),
  undeleteProject: vi.fn(),
  batchDeleteProjects: vi.fn(),
  listProjects: vi.fn(),
  searchProjects: vi.fn(),
  hasWorkspacePermissionV2: vi.fn(() => false),
}));

vi.mock("@/api", () => ({
  projectServiceClientConnect: {
    getProject: mocks.getProject,
    updateProject: mocks.updateProject,
    deleteProject: mocks.deleteProject,
    undeleteProject: mocks.undeleteProject,
    batchDeleteProjects: mocks.batchDeleteProjects,
    listProjects: mocks.listProjects,
    searchProjects: mocks.searchProjects,
  },
}));

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

const createStore = () => {
  const state: Record<string, unknown> = {};
  const set = (updater: unknown) => {
    Object.assign(
      state,
      typeof updater === "function" ? updater(state) : updater
    );
  };
  Object.assign(
    state,
    createProjectSlice(set as never, (() => state) as never, {} as never)
  );
  return state as ReturnType<typeof createProjectSlice>;
};

const project = (id: string) =>
  create(ProjectSchema, { name: `projects/${id}` });

describe("settings write verification", () => {
  beforeEach(() => vi.resetAllMocks());
  test("reads through a cached project after a lost response and compares only submitted fields", async () => {
    const store = createStore();
    const draft = project("app");
    draft.allowSelfApproval = true;
    store.updateProjectCache(project("app"));
    const saved = { ...draft, title: "New title" };
    mocks.updateProject.mockRejectedValueOnce(
      new ConnectError("timeout", Code.DeadlineExceeded)
    );
    mocks.getProject.mockResolvedValueOnce(saved);
    await expect(
      store.updateProject(draft, ["allow_self_approval"], {
        byCaller: true,
        verify: true,
      })
    ).resolves.toEqual(saved);
    expect(mocks.updateProject).toHaveBeenCalledOnce();
    expect(mocks.getProject).toHaveBeenCalledOnce();
    expect(store.getProjectByName(draft.name)).toEqual(saved);
  });
  test.each(["different", "unavailable", "rejected"])(
    "does not repeat or confirm a %s write",
    async (scenario) => {
      const store = createStore();
      const draft = project("app");
      draft.title = "New";
      const error = new ConnectError(
        "failure",
        scenario === "rejected" ? Code.InvalidArgument : Code.Unavailable
      );
      mocks.updateProject.mockRejectedValueOnce(error);
      if (scenario === "unavailable")
        mocks.getProject.mockRejectedValueOnce(new Error("read failed"));
      else mocks.getProject.mockResolvedValueOnce(project("app"));
      await expect(
        store.updateProject(draft, ["title"], { byCaller: true, verify: true })
      ).rejects.toBe(error);
      expect(mocks.updateProject).toHaveBeenCalledOnce();
      expect(mocks.getProject).toHaveBeenCalledTimes(
        scenario === "rejected" ? 0 : 1
      );
    }
  );
});

describe("project lifecycle", () => {
  const parent = project("app");
  const mutate = {
    archive: () => createStore().archiveProject(parent),
    restore: () => createStore().restoreProject(parent),
    purge: () => createStore().deleteProject(parent.name),
    batchArchive: () => createStore().batchDeleteProjects([parent.name]),
    batchPurge: () => createStore().batchPurgeProjects([parent.name]),
  };

  test.each(Object.entries(mutate))(
    "%s invalidates project and instance snapshots after success",
    async (_, change) => {
      mocks.undeleteProject.mockResolvedValue(parent);
      const snapshot = {
        dataList: [parent],
        hasMore: false,
        nextPageToken: "",
      };
      try {
        for (const scope of ["projects", "instances", "plans"]) {
          writePagedDataCache(scope, snapshot, scope);
        }
        await change();
        expect(readPagedDataCache("projects")).toBeUndefined();
        expect(readPagedDataCache("instances")).toBeUndefined();
        expect(readPagedDataCache("plans")).toEqual(snapshot);
      } finally {
        clearPagedDataCache();
      }
    }
  );
});

describe("fetchProjectList", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
  });

  test("fills short and empty pages and resumes without losing projects", async () => {
    const a = project("a");
    const b = project("b");
    const c = project("c");
    const d = project("d");
    mocks.searchProjects
      .mockResolvedValueOnce({ projects: [a], nextPageToken: "scan-3" })
      .mockResolvedValueOnce({ projects: [], nextPageToken: "scan-6" })
      .mockResolvedValueOnce({ projects: [b, c, d], nextPageToken: "scan-9" })
      .mockResolvedValueOnce({ projects: [project("e")], nextPageToken: "" });
    const store = createStore();
    const params = {
      pageSize: 3,
      filter: { state: State.ACTIVE, query: "app" },
      orderBy: "title asc",
      cache: true,
    };
    const first = await store.fetchProjectList(params);
    expect(first).toEqual({ projects: [a, b, c, d], nextPageToken: "scan-9" });
    expect(Object.values(store.projectsByName)).toEqual([a, b, c, d]);
    expect(
      mocks.searchProjects.mock.calls.map(([request]) => ({
        pageSize: request.pageSize,
        pageToken: request.pageToken,
      }))
    ).toEqual([
      { pageSize: 3, pageToken: "" },
      { pageSize: 3, pageToken: "scan-3" },
      { pageSize: 3, pageToken: "scan-6" },
    ]);
    for (const [request] of mocks.searchProjects.mock.calls) {
      expect(request).toMatchObject({
        filter: getListProjectFilter(params.filter),
        orderBy: "title asc",
        showDeleted: false,
      });
    }
    const second = await store.fetchProjectList({
      ...params,
      pageToken: first.nextPageToken,
    });
    expect(second).toEqual({ projects: [project("e")], nextPageToken: "" });
    expect(mocks.searchProjects.mock.calls[3][0]).toMatchObject({
      pageSize: 3,
      pageToken: "scan-9",
    });
  });

  test.each([undefined, 0, 5000])(
    "uses the API page-size bounds for %s",
    async (pageSize) => {
      mocks.searchProjects.mockResolvedValue({
        projects: [],
        nextPageToken: "",
      });
      await createStore().fetchProjectList({ pageSize });
      expect(mocks.searchProjects.mock.calls[0][0].pageSize).toBe(
        pageSize === 5000 ? 1000 : 10
      );
    }
  );

  test("returns all accumulated rows when the last page is short", async () => {
    mocks.searchProjects
      .mockResolvedValueOnce({
        projects: [project("a")],
        nextPageToken: "next",
      })
      .mockResolvedValueOnce({ projects: [project("b")], nextPageToken: "" });
    expect(await createStore().fetchProjectList({ pageSize: 3 })).toEqual({
      projects: [project("a"), project("b")],
      nextPageToken: "",
    });
  });

  test("stops at exhaustion when no projects are visible", async () => {
    mocks.searchProjects
      .mockResolvedValueOnce({ projects: [], nextPageToken: "next" })
      .mockResolvedValueOnce({ projects: [], nextPageToken: "" });
    expect(await createStore().fetchProjectList({ pageSize: 2 })).toEqual({
      projects: [],
      nextPageToken: "",
    });
    expect(mocks.searchProjects).toHaveBeenCalledTimes(2);
  });

  test("keeps a full workspace list page to one request", async () => {
    mocks.hasWorkspacePermissionV2.mockReturnValue(true);
    mocks.listProjects.mockResolvedValue({
      projects: [project("a"), project("b")],
      nextPageToken: "next",
    });
    const store = createStore();
    expect(await store.fetchProjectList({ pageSize: 2 })).toEqual({
      projects: [project("a"), project("b")],
      nextPageToken: "next",
    });
    expect(mocks.listProjects).toHaveBeenCalledTimes(1);
    expect(mocks.searchProjects).not.toHaveBeenCalled();
    expect(store.projectsByName).toEqual({});
  });

  test.each([true, false])(
    "searches for the projects MCP may reach, when listing is %s",
    async (canList) => {
      mocks.hasWorkspacePermissionV2.mockReturnValue(canList);
      mocks.searchProjects.mockResolvedValue({
        projects: [project("a")],
        nextPageToken: "",
      });
      expect(await createStore().fetchProjectList({ mcpOnly: true })).toEqual({
        projects: [project("a")],
        nextPageToken: "",
      });
      expect(mocks.searchProjects.mock.calls[0][0].mcpOnly).toBe(true);
      expect(mocks.listProjects).not.toHaveBeenCalled();
    }
  );

  test("does not start an already canceled fetch", async () => {
    const controller = new AbortController();
    controller.abort();
    await expect(
      createStore().fetchProjectList({ pageSize: 2, signal: controller.signal })
    ).rejects.toMatchObject({ name: "AbortError" });
    expect(mocks.searchProjects).not.toHaveBeenCalled();
  });

  test.each([false, true])(
    "passes cancellation to the RPC and stops an in-flight fetch (canList=%s)",
    async (canList) => {
      mocks.hasWorkspacePermissionV2.mockReturnValue(canList);
      const rpc = canList ? mocks.listProjects : mocks.searchProjects;
      const controller = new AbortController();
      rpc.mockImplementationOnce((_request, options) => {
        expect(options.signal).toBe(controller.signal);
        return new Promise((_resolve, reject) => {
          options.signal.addEventListener(
            "abort",
            () => reject(options.signal.reason),
            { once: true }
          );
        });
      });
      const store = createStore();
      const pending = store.fetchProjectList({
        pageSize: 2,
        signal: controller.signal,
        cache: true,
      });
      controller.abort();
      await expect(pending).rejects.toMatchObject({ name: "AbortError" });
      expect(rpc).toHaveBeenCalledTimes(1);
      expect(store.projectsByName).toEqual({});
    }
  );

  test.each(["next", ""])(
    "discards a response that arrives after cancellation (token=%s)",
    async (nextPageToken) => {
      const controller = new AbortController();
      mocks.searchProjects.mockImplementationOnce(async () => {
        controller.abort();
        return { projects: [project("a")], nextPageToken };
      });
      const store = createStore();
      await expect(
        store.fetchProjectList({
          pageSize: 2,
          signal: controller.signal,
          cache: true,
        })
      ).rejects.toMatchObject({ name: "AbortError" });
      expect(mocks.searchProjects).toHaveBeenCalledTimes(1);
      expect(store.projectsByName).toEqual({});
    }
  );

  test("propagates a refill failure without caching a partial page", async () => {
    mocks.searchProjects
      .mockResolvedValueOnce({
        projects: [project("a")],
        nextPageToken: "next",
      })
      .mockRejectedValueOnce(new Error("fetch failed"));
    const store = createStore();
    await expect(
      store.fetchProjectList({ pageSize: 2, cache: true })
    ).rejects.toThrow("fetch failed");
    expect(store.projectsByName).toEqual({});
  });
});

describe("batchFetchProjects", () => {
  beforeEach(() => {
    vi.resetAllMocks();
  });

  const names = (count: number) =>
    Array.from({ length: count }, (_, i) => `projects/p${i}`);
  // Answers like the server: what the caller can read, and nothing about the rest.
  const serve = (readable: string[]) =>
    mocks.searchProjects.mockImplementation(
      async ({ filter, pageSize }: SearchProjectsRequest) => ({
        projects: readable
          .filter((name) => filter.includes(`"${name.slice(9)}"`))
          .slice(0, pageSize)
          .map((name) => create(ProjectSchema, { name })),
      })
    );

  test("asks for the exact IDs, archived projects included", async () => {
    serve(names(2));
    const store = createStore();
    Object.assign(store, {
      serverInfo: { defaultProject: "projects/default" },
    });
    await store.batchFetchProjects(
      ["projects/p0", "", "projects/default", "projects/p1", "projects/p0"],
      true
    );
    const [request, options] = mocks.searchProjects.mock.calls[0];
    expect(request).toMatchObject({
      filter: 'resource_id in ["p0", "p1"]',
      pageSize: 2,
      showDeleted: true,
    });
    expect(options.contextValues.get(silentContextKey)).toBe(true);
  });

  test("sends nothing when no name can be asked for", async () => {
    expect(await createStore().batchFetchProjects(["", "p0"])).toEqual([]);
    expect(mocks.searchProjects).not.toHaveBeenCalled();
  });

  test.each([
    { total: 100, hidden: 0, requests: 1 },
    { total: 100, hidden: 1, requests: 1 },
    { total: 100, hidden: 100, requests: 1 },
    { total: 1000, hidden: 1, requests: 5 },
  ])(
    "reads $total names with $hidden hidden in $requests requests",
    async ({ total, hidden, requests }) => {
      const store = createStore();
      const hiddenNames = names(hidden);
      const readable = names(total).slice(hidden);
      serve(readable);
      const projects = await store.batchFetchProjects(names(total));
      expect(projects.map((project) => project.name)).toEqual(readable);
      expect(Object.keys(store.projectsByName)).toEqual(readable);
      expect(
        names(total).filter((name) => store.projectErrorsByName[name])
      ).toEqual(hiddenNames);
      for (const name of hiddenNames) {
        expect(store.projectErrorsByName[name]).toMatchObject({
          code: Code.NotFound,
        });
      }
      expect(mocks.searchProjects).toHaveBeenCalledTimes(requests);
      expect(mocks.getProject).not.toHaveBeenCalled();
    }
  );

  test("clears the error of a project that can be read again", async () => {
    const store = createStore();
    const [name] = names(1);
    serve([]);
    await store.batchFetchProjects([name]);
    expect(store.projectErrorsByName[name]).toBeDefined();
    serve([name]);
    await store.batchFetchProjects([name]);
    expect(store.projectErrorsByName[name]).toBeUndefined();
  });

  test("reports a failed request without retrying it or blaming a project", async () => {
    const store = createStore();
    const failure = new ConnectError("unavailable", Code.Unavailable);
    mocks.searchProjects.mockRejectedValue(failure);
    await expect(store.batchFetchProjects(names(3))).rejects.toBe(failure);
    expect(mocks.searchProjects).toHaveBeenCalledOnce();
    expect(mocks.getProject).not.toHaveBeenCalled();
    expect(store.projectErrorsByName).toEqual({});
  });
});
