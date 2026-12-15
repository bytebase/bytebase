import { create } from "@bufbuild/protobuf";
import { beforeEach, expect, test, vi } from "vitest";
import { createStore } from "zustand/vanilla";
import { skipErrorNotificationContextKey } from "@/api/context-key";
import { SavedQuerySchema } from "@/types/proto-es/v1/saved_query_service_pb";
import { createSavedQuerySlice } from "./savedQuery";
import type { AppStoreState } from "./types";

const api = vi.hoisted(() => ({
  getSavedQuery: vi.fn(),
  getSavedQueryPolicy: vi.fn(),
  searchSavedQueries: vi.fn(),
  searchSavedQueryFolders: vi.fn(),
}));

vi.mock("@/api", () => ({ savedQueryServiceClientConnect: api }));
vi.mock("@/types", () => ({ UNKNOWN_ID: "-1" }));
vi.mock("@/types/v1/database", () => ({
  isValidDatabaseName: (name: string) => name.includes("/databases/"),
}));
vi.mock("@/utils/v1/savedQuery", () => ({
  extractSavedQueryID: (name: string) =>
    name.split("/savedQueries/")[1] ?? "-1",
}));

const query = create(SavedQuerySchema, {
  name: "projects/example/savedQueries/one",
  project: "projects/example",
  database: "instances/example/databases/example",
  creator: "users/other@example.com",
  content: new TextEncoder().encode("SELECT 1;"),
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

function setup() {
  const related = {
    batchFetchProjects: vi.fn(async () => []),
    batchFetchDatabases: vi.fn(async () => []),
    batchGetOrFetchUsers: vi.fn(async () => []),
  };
  const store = createStore<AppStoreState>()(
    (set, get, api) =>
      ({
        currentUser: { email: "owner@example.com", groups: [] },
        ...related,
        ...createSavedQuerySlice(set, get, api),
      }) as unknown as AppStoreState
  );
  return { store, related };
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getSavedQuery.mockResolvedValue(query);
  api.getSavedQueryPolicy.mockResolvedValue({ bindings: [] });
});

test("verification refresh owns folder and root page errors without suppressing ordinary reads", async () => {
  const { store } = setup();
  const { searchSavedQueryFolders, fetchSavedQueryList } = store.getState();
  api.searchSavedQueryFolders.mockResolvedValue({ folders: [] });
  api.searchSavedQueries.mockResolvedValue({
    savedQueries: [],
    nextPageToken: "",
  });
  await searchSavedQueryFolders(query.project, "", { byCaller: true });
  await fetchSavedQueryList(query.project, "", { report: { byCaller: true } });
  await searchSavedQueryFolders(query.project, "");
  await fetchSavedQueryList(query.project, "");
  for (const read of [api.searchSavedQueryFolders, api.searchSavedQueries]) {
    expect(
      read.mock.calls[0][1].contextValues.get(skipErrorNotificationContextKey)
    ).toBe(true);
    expect(read.mock.calls[1][1]).toBeUndefined();
  }
});

test("canceled worksheet reads do not start related reads or cache an unhydrated result", async () => {
  const { store, related } = setup();
  const response = deferred<typeof query>();
  api.getSavedQuery.mockReturnValueOnce(response.promise);
  let current = true;
  const result = store
    .getState()
    .getOrFetchSavedQueryByName(query.name, true, () => current);
  current = false;
  response.resolve(query);
  expect(await result).toBeUndefined();
  for (const fetch of Object.values(related))
    expect(fetch).not.toHaveBeenCalled();
  expect(api.getSavedQueryPolicy).not.toHaveBeenCalled();
  expect(
    store.getState().getSavedQueryByName(query.name, "FULL")
  ).toBeUndefined();
  expect(store.getState().savedQueryRequests).toEqual({});
  expect(await store.getState().getOrFetchSavedQueryByName(query.name)).toEqual(
    query
  );
  expect(api.getSavedQuery).toHaveBeenCalledTimes(2);
  for (const fetch of Object.values(related))
    expect(fetch).toHaveBeenCalledTimes(1);
  expect(api.getSavedQueryPolicy).toHaveBeenCalledTimes(1);
});

test.each(["guarded", "default"])(
  "a canceled consumer does not cancel a deduplicated %s consumer",
  async (kind) => {
    const { store, related } = setup();
    const response = deferred<typeof query>();
    api.getSavedQuery.mockReturnValueOnce(response.promise);
    let current = true;
    const canceled = store
      .getState()
      .getOrFetchSavedQueryByName(query.name, true, () => current);
    const live = store
      .getState()
      .getOrFetchSavedQueryByName(
        query.name,
        false,
        kind === "guarded" ? () => true : undefined
      );
    current = false;
    response.resolve(query);
    expect(await canceled).toBeUndefined();
    expect(await live).toEqual(query);
    expect(api.getSavedQuery).toHaveBeenCalledTimes(1);
    for (const fetch of Object.values(related))
      expect(fetch).toHaveBeenCalledTimes(1);
    expect(api.getSavedQueryPolicy).toHaveBeenCalledTimes(1);
    expect(store.getState().getSavedQueryByName(query.name, "FULL")).toEqual(
      query
    );
  }
);

test("cancellation during related hydration prevents a later policy read and cache write", async () => {
  const { store, related } = setup();
  const hydration = deferred<never[]>();
  related.batchFetchDatabases.mockReturnValueOnce(hydration.promise);
  let current = true;
  const result = store
    .getState()
    .getOrFetchSavedQueryByName(query.name, true, () => current);
  await vi.waitFor(() =>
    expect(related.batchFetchDatabases).toHaveBeenCalledTimes(1)
  );
  current = false;
  hydration.resolve([]);
  expect(await result).toBeUndefined();
  expect(api.getSavedQueryPolicy).not.toHaveBeenCalled();
  expect(
    store.getState().getSavedQueryByName(query.name, "FULL")
  ).toBeUndefined();
});

test("an already canceled consumer does not start a request", async () => {
  const { store } = setup();
  expect(
    await store
      .getState()
      .getOrFetchSavedQueryByName(query.name, true, () => false)
  ).toBeUndefined();
  expect(api.getSavedQuery).not.toHaveBeenCalled();
});

test("a failed request releases its consumers and permits a later ordinary read", async () => {
  const { store } = setup();
  api.getSavedQuery.mockRejectedValueOnce(new Error("unavailable"));
  expect(
    await store
      .getState()
      .getOrFetchSavedQueryByName(query.name, true, () => true)
  ).toBeUndefined();
  expect(store.getState().savedQueryRequests).toEqual({});
  expect(await store.getState().getOrFetchSavedQueryByName(query.name)).toEqual(
    query
  );
  expect(api.getSavedQuery).toHaveBeenCalledTimes(2);
});
