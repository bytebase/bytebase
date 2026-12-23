// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import {
  GroupSchema,
  type SearchGroupsRequest,
} from "@/types/proto-es/v1/group_service_pb";
import { buildGroupFilter, createGroupSlice } from "./group";

const mocks = vi.hoisted(() => ({
  searchGroups: vi.fn(),
  getGroup: vi.fn(),
}));

vi.mock("@/api", () => ({
  groupServiceClientConnect: {
    searchGroups: mocks.searchGroups,
    getGroup: mocks.getGroup,
  },
}));

const QUOTED = 'SELECT * FROM "users"';
const ESCAPED = 'SELECT * FROM \\"users\\"';

const createStore = () => {
  const state = {} as ReturnType<typeof createGroupSlice>;
  const set = (updater: (value: typeof state) => object) =>
    Object.assign(state, updater(state));
  Object.assign(
    state,
    createGroupSlice(set as never, (() => state) as never, {} as never)
  );
  return state;
};

describe("buildGroupFilter", () => {
  test("escapes a quote in the free-text query", () => {
    const filter = buildGroupFilter({ query: QUOTED }).toLowerCase();
    expect(filter).not.toContain(QUOTED.toLowerCase());
    expect(filter).toContain(ESCAPED.toLowerCase());
  });
});

describe("batchFetchGroups", () => {
  beforeEach(() => {
    vi.resetAllMocks();
  });

  const names = (count: number) =>
    Array.from({ length: count }, (_, i) => `groups/team${i}@example.com`);
  // Answers like the server: what the caller can read, and nothing about the rest.
  const serve = (readable: string[]) =>
    mocks.searchGroups.mockImplementation(
      async ({ filter, pageSize }: SearchGroupsRequest) => ({
        groups: readable
          .filter((name) => filter.includes(`"${name}"`))
          .slice(0, pageSize)
          .map((name) => create(GroupSchema, { name })),
      })
    );

  test("asks for the exact names, once each", async () => {
    serve([]);
    await createStore().batchFetchGroups([
      "group:team0@example.com",
      "groups/team0@example.com",
      "groups/some-id",
    ]);
    const [request, options] = mocks.searchGroups.mock.calls[0];
    expect(request).toMatchObject({
      filter: 'name in ["groups/team0@example.com", "groups/some-id"]',
      pageSize: 2,
    });
    expect(options.contextValues.get(silentContextKey)).toBe(true);
  });

  test.each([
    { total: 100, missing: 0, requests: 1 },
    { total: 100, missing: 1, requests: 1 },
    { total: 100, missing: 100, requests: 1 },
    { total: 1000, missing: 1, requests: 5 },
  ])(
    "reads $total names with $missing missing in $requests requests",
    async ({ total, missing, requests }) => {
      const store = createStore();
      const readable = names(total).slice(missing);
      serve(readable);
      const groups = await store.batchFetchGroups(names(total));
      expect(groups.map((group) => group.name)).toEqual(readable);
      expect(Object.keys(store.groupsByName)).toEqual(readable);
      expect(
        names(total).filter((name) => store.groupErrorsByName[name])
      ).toEqual(names(missing));
      for (const name of names(missing)) {
        expect(store.groupErrorsByName[name]).toMatchObject({
          code: Code.NotFound,
        });
      }
      expect(mocks.searchGroups).toHaveBeenCalledTimes(requests);
      expect(mocks.getGroup).not.toHaveBeenCalled();
    }
  );

  test("clears the error of a group that can be read again", async () => {
    const store = createStore();
    const [name] = names(1);
    serve([]);
    await store.batchFetchGroups([name]);
    expect(store.groupErrorsByName[name]).toBeDefined();
    serve([name]);
    await store.batchFetchGroups([name]);
    expect(store.groupErrorsByName[name]).toBeUndefined();
  });

  test("reports a failed request without retrying it or blaming a group", async () => {
    const store = createStore();
    const failure = new ConnectError("unavailable", Code.Unavailable);
    mocks.searchGroups.mockRejectedValue(failure);
    await expect(store.batchFetchGroups(names(3))).rejects.toBe(failure);
    expect(mocks.searchGroups).toHaveBeenCalledOnce();
    expect(mocks.getGroup).not.toHaveBeenCalled();
    expect(store.groupErrorsByName).toEqual({});
  });
});
