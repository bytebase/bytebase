import { beforeEach, expect, test, vi } from "vitest";
import { createStore } from "zustand/vanilla";
import {
  silentContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import { createDatabaseCatalogSlice } from "./databaseCatalog";
import { createIamSlice } from "./iam";
import type { AppStoreState } from "./types";

const api = vi.hoisted(() => ({
  getDatabaseCatalog: vi.fn(),
  getIamPolicy: vi.fn(),
  setIamPolicy: vi.fn(),
}));

vi.mock("@/api", () => ({
  databaseCatalogServiceClientConnect: {
    getDatabaseCatalog: api.getDatabaseCatalog,
  },
  workspaceServiceClientConnect: {
    getIamPolicy: api.getIamPolicy,
    setIamPolicy: api.setIamPolicy,
  },
}));

function setup() {
  return createStore<AppStoreState>()(
    (set, get, store) =>
      ({
        ...createDatabaseCatalogSlice(set, get, store),
        ...createIamSlice(set, get, store),
      }) as AppStoreState
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

test("pending catalog reads share a request only within their reporting mode", async () => {
  const store = setup();
  const database = "instances/demo/databases/demo";
  const report = { byCaller: true };
  api.getDatabaseCatalog.mockRejectedValue(new Error("unavailable"));
  const { getOrFetchDatabaseCatalog } = store.getState();
  const results = await Promise.allSettled([
    getOrFetchDatabaseCatalog({ database, report }),
    getOrFetchDatabaseCatalog({ database }),
    getOrFetchDatabaseCatalog({ database, report }),
    getOrFetchDatabaseCatalog({ database }),
  ]);
  expect(results.every((result) => result.status === "rejected")).toBe(true);
  expect(api.getDatabaseCatalog).toHaveBeenCalledTimes(2);
  const [inline, ordinary] = api.getDatabaseCatalog.mock.calls;
  expect(inline[1].contextValues.get(skipErrorNotificationContextKey)).toBe(
    true
  );
  expect(inline[1].contextValues.get(silentContextKey)).toBe(false);
  expect(ordinary[1].contextValues.get(skipErrorNotificationContextKey)).toBe(
    false
  );
  expect(store.getState().catalogRequests).toEqual({});
});

test.each([false, true])(
  "an uncached workspace policy uses the write's error reporter: byCaller=%s",
  async (byCaller) => {
    const store = setup();
    api.getIamPolicy.mockRejectedValueOnce(new Error("unavailable"));
    await expect(
      store
        .getState()
        .patchWorkspaceIamPolicy(
          [{ member: "user:member@example.com", roles: [] }],
          byCaller ? { byCaller } : undefined
        )
    ).rejects.toThrow("unavailable");
    expect(api.setIamPolicy).not.toHaveBeenCalled();
    const [, options] = api.getIamPolicy.mock.calls[0];
    expect(options.contextValues.get(skipErrorNotificationContextKey)).toBe(
      byCaller
    );
    expect(options.contextValues.get(silentContextKey)).toBe(false);
  }
);
