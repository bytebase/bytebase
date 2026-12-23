// @vitest-environment node
import { beforeEach, describe, expect, test, vi } from "vitest";
import { create, type StoreApi } from "zustand";
import {
  createQueryHistorySlice,
  getQueryHistoryCacheKey,
  selectQueryHistoryEntry,
} from "./queryHistory";
import type {
  QueryHistoryFilter,
  SavedQuerySaveSlice,
  SQLEditorStoreState,
  TreeSlice,
  UIStateSlice,
  WebTerminalSlice,
} from "./types";

const searchQueryHistoriesMock = vi.fn();

// Stub the connect client so the slice's `mergeLatest` /
// `fetchQueryHistoryList` calls hit a deterministic in-memory fake.
vi.mock("@/api", () => ({
  queryHistoryServiceClientConnect: {
    searchQueryHistories: (...args: unknown[]) =>
      searchQueryHistoriesMock(...args),
  },
}));

// Stub the UIState half so the composed store satisfies the
// `SQLEditorStoreState` shape without dragging in the real uiState
// slice (which reads localStorage on creation).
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

const stubSavedQuerySaveSlice = (): SavedQuerySaveSlice => ({
  autoSaveController: null,
  setAutoSaveController: vi.fn(),
  abortAutoSave: vi.fn(),
  maybeSwitchProject: vi.fn(async () => undefined),
  maybeUpdateSavedQuery: vi.fn(async () => undefined),
  createSavedQuery: vi.fn(async () => undefined),
});

const makeStore = (): StoreApi<SQLEditorStoreState> =>
  create<SQLEditorStoreState>()((...args) => ({
    ...stubUIStateSlice(),
    ...stubTreeSlice(),
    ...stubWebTerminalSlice(),
    ...stubSavedQuerySaveSlice(),
    ...createQueryHistorySlice(...args),
  }));

const filter: QueryHistoryFilter = {
  project: "projects/p1",
  database: "instances/inst1/databases/db1",
};

const history = (name: string) => ({
  name,
  statement: `-- ${name}`,
  createTime: undefined,
});

const deferredPage = () => {
  type Page = {
    queryHistories: ReturnType<typeof history>[];
    nextPageToken: string;
  };
  let resolve!: (page: Page) => void;
  const promise = new Promise<Page>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
};

beforeEach(() => {
  searchQueryHistoriesMock.mockReset();
});

describe("getQueryHistoryCacheKey", () => {
  test("composes project, database, and statement as a structured tuple", () => {
    expect(
      getQueryHistoryCacheKey({
        project: "projects/p1",
        database: "instances/i/databases/d",
      })
    ).toBe('["projects/p1","instances/i/databases/d",""]');
  });

  test("omits invalid resource segments", () => {
    expect(getQueryHistoryCacheKey({ project: "p1", database: "" })).toBe(
      '[null,null,""]'
    );
  });

  test("normalizes whitespace while retaining statement case", () => {
    expect(
      getQueryHistoryCacheKey({ ...filter, statement: " \tSELECT\r\n id  " })
    ).toBe(getQueryHistoryCacheKey({ ...filter, statement: "SELECT id" }));
    expect(
      getQueryHistoryCacheKey({ ...filter, statement: "SELECT id" })
    ).not.toBe(getQueryHistoryCacheKey({ ...filter, statement: "select id" }));
  });
});

describe("queryHistory slice — request parent scoping", () => {
  test("passes the project as parent and keeps project out of the CEL filter", async () => {
    searchQueryHistoriesMock.mockResolvedValue({
      queryHistories: [],
      nextPageToken: "",
    });
    const store = makeStore();
    await store.getState().fetchQueryHistoryList(filter);
    await store.getState().mergeLatest(filter);
    expect(searchQueryHistoriesMock).toHaveBeenCalledTimes(2);
    for (const call of searchQueryHistoriesMock.mock.calls) {
      const request = call[0] as { parent: string; filter: string };
      expect(request.parent).toBe("projects/p1");
      expect(request.filter).not.toContain("project ==");
    }
  });

  test("skips the request entirely without a valid project", async () => {
    const store = makeStore();
    const emptyFilter: QueryHistoryFilter = { project: "", database: "" };
    const fetchResp = await store.getState().fetchQueryHistoryList(emptyFilter);
    const mergeResp = await store.getState().mergeLatest(emptyFilter);
    expect(searchQueryHistoriesMock).not.toHaveBeenCalled();
    expect(fetchResp.queryHistories).toEqual([]);
    expect(mergeResp.queryHistories).toEqual([]);
    const entry = selectQueryHistoryEntry(emptyFilter)(store.getState());
    expect(entry.queryHistories).toEqual([]);
  });
});

describe("queryHistory slice — fetchQueryHistoryList", () => {
  test("isolates out-of-order statement responses and their Load more cursors", async () => {
    const store = makeStore();
    const filterA = { ...filter, statement: "SELECT account_id" };
    const filterB = { ...filter, statement: "SELECT order_id" };
    const pageA = deferredPage();
    const pageB = deferredPage();
    searchQueryHistoriesMock
      .mockReturnValueOnce(pageA.promise)
      .mockReturnValueOnce(pageB.promise);

    const requestA = store.getState().fetchQueryHistoryList(filterA);
    const requestB = store.getState().fetchQueryHistoryList(filterB);
    pageB.resolve({ queryHistories: [history("b1")], nextPageToken: "b-next" });
    await requestB;
    pageA.resolve({ queryHistories: [history("a1")], nextPageToken: "a-next" });
    await requestA;

    expect(selectQueryHistoryEntry(filterA)(store.getState())).toEqual({
      queryHistories: [history("a1")],
      nextPageToken: "a-next",
    });
    expect(selectQueryHistoryEntry(filterB)(store.getState())).toEqual({
      queryHistories: [history("b1")],
      nextPageToken: "b-next",
    });

    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("b2")],
      nextPageToken: "b-last",
    });
    await store.getState().fetchQueryHistoryList(filterB);
    expect(searchQueryHistoriesMock.mock.lastCall?.[0]).toMatchObject({
      pageToken: "b-next",
      filter: expect.stringContaining('statement.contains("SELECT order_id")'),
    });
    expect(selectQueryHistoryEntry(filterB)(store.getState())).toEqual({
      queryHistories: [history("b1"), history("b2")],
      nextPageToken: "b-last",
    });
    expect(selectQueryHistoryEntry(filterA)(store.getState())).toEqual({
      queryHistories: [history("a1")],
      nextPageToken: "a-next",
    });
  });

  test("a search completing after clear cannot replace unfiltered rows or cursor", async () => {
    const store = makeStore();
    const searchFilter = { ...filter, statement: "SELECT account_id" };
    const pendingSearch = deferredPage();
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("recent")],
      nextPageToken: "recent-next",
    });
    await store.getState().fetchQueryHistoryList(filter);

    searchQueryHistoriesMock.mockReturnValueOnce(pendingSearch.promise);
    const request = store.getState().fetchQueryHistoryList(searchFilter);
    store.getState().resetPageToken(filter);
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("cleared")],
      nextPageToken: "cleared-next",
    });
    await store.getState().fetchQueryHistoryList(filter);
    pendingSearch.resolve({
      queryHistories: [history("search")],
      nextPageToken: "search-next",
    });
    await request;

    expect(selectQueryHistoryEntry(filter)(store.getState())).toEqual({
      queryHistories: [history("cleared")],
      nextPageToken: "cleared-next",
    });
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("older")],
      nextPageToken: "",
    });
    await store.getState().fetchQueryHistoryList(filter);
    expect(searchQueryHistoriesMock.mock.lastCall?.[0]).toMatchObject({
      pageToken: "cleared-next",
    });
    expect(
      selectQueryHistoryEntry(filter)(store.getState()).queryHistories
    ).toEqual([history("cleared"), history("older")]);
    expect(selectQueryHistoryEntry(searchFilter)(store.getState())).toEqual({
      queryHistories: [history("search")],
      nextPageToken: "search-next",
    });
  });

  test("separates resource tuples whose delimiter-joined keys collide", async () => {
    const scopeA = {
      project: "projects/p1",
      database: "instances/i/databases/d.part",
      statement: "tail",
    };
    const scopeB = {
      project: "projects/p1",
      database: "instances/i/databases/d",
      statement: "part.tail",
    };
    expect([scopeA.project, scopeA.database, scopeA.statement].join(".")).toBe(
      [scopeB.project, scopeB.database, scopeB.statement].join(".")
    );
    const store = makeStore();
    searchQueryHistoriesMock
      .mockResolvedValueOnce({
        queryHistories: [history("a")],
        nextPageToken: "a-next",
      })
      .mockResolvedValueOnce({
        queryHistories: [history("b")],
        nextPageToken: "b-next",
      });
    await store.getState().fetchQueryHistoryList(scopeA);
    await store.getState().fetchQueryHistoryList(scopeB);
    store.getState().resetPageToken(scopeA);

    expect(selectQueryHistoryEntry(scopeA)(store.getState())).toEqual({
      queryHistories: [],
    });
    expect(selectQueryHistoryEntry(scopeB)(store.getState())).toEqual({
      queryHistories: [history("b")],
      nextPageToken: "b-next",
    });
  });

  test("replaces the list on first page (no pageToken)", async () => {
    searchQueryHistoriesMock.mockResolvedValue({
      queryHistories: [history("a"), history("b")],
      nextPageToken: "tok-1",
    });
    const store = makeStore();
    await store.getState().fetchQueryHistoryList(filter);
    const entry = selectQueryHistoryEntry(filter)(store.getState());
    expect(entry.queryHistories.map((h) => h.name)).toEqual(["a", "b"]);
    expect(entry.nextPageToken).toBe("tok-1");
  });

  test("appends + dedupes by `name` on subsequent pages", async () => {
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("a"), history("b")],
      nextPageToken: "tok-2",
    });
    const store = makeStore();
    await store.getState().fetchQueryHistoryList(filter);

    searchQueryHistoriesMock.mockResolvedValueOnce({
      // `b` is a duplicate (cursor drift) and must be filtered.
      queryHistories: [history("b"), history("c")],
      nextPageToken: "tok-3",
    });
    await store.getState().fetchQueryHistoryList(filter);

    const entry = selectQueryHistoryEntry(filter)(store.getState());
    expect(entry.queryHistories.map((h) => h.name)).toEqual(["a", "b", "c"]);
    expect(entry.nextPageToken).toBe("tok-3");
  });
});

describe("queryHistory slice — mergeLatest", () => {
  test("unfiltered refresh preserves filtered rows and each entry's cursor", async () => {
    const store = makeStore();
    const searchFilter = { ...filter, statement: "SELECT account_id" };
    searchQueryHistoriesMock
      .mockResolvedValueOnce({
        queryHistories: [history("recent")],
        nextPageToken: "recent-next",
      })
      .mockResolvedValueOnce({
        queryHistories: [history("match")],
        nextPageToken: "match-next",
      })
      .mockResolvedValueOnce({
        queryHistories: [history("new"), history("recent")],
        nextPageToken: "new-next",
      });

    await store.getState().fetchQueryHistoryList(filter);
    await store.getState().fetchQueryHistoryList(searchFilter);
    await store.getState().mergeLatest(filter);

    expect(selectQueryHistoryEntry(filter)(store.getState())).toEqual({
      queryHistories: [history("new"), history("recent")],
      nextPageToken: "recent-next",
    });
    expect(selectQueryHistoryEntry(searchFilter)(store.getState())).toEqual({
      queryHistories: [history("match")],
      nextPageToken: "match-next",
    });
  });

  test("prepends fresh entries and preserves the existing nextPageToken", async () => {
    // Seed page 1.
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("a"), history("b")],
      nextPageToken: "tok-1",
    });
    const store = makeStore();
    await store.getState().fetchQueryHistoryList(filter);

    // mergeLatest returns the just-executed query at the top.
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("z"), history("a")],
      nextPageToken: "tok-fresh",
    });
    await store.getState().mergeLatest(filter);

    const entry = selectQueryHistoryEntry(filter)(store.getState());
    // `z` is new and prepended; `a` is deduped.
    expect(entry.queryHistories.map((h) => h.name)).toEqual(["z", "a", "b"]);
    // Cursor is preserved (existing wins).
    expect(entry.nextPageToken).toBe("tok-1");
  });

  test("falls back to the response cursor when no cached entry exists yet", async () => {
    searchQueryHistoriesMock.mockResolvedValue({
      queryHistories: [history("z")],
      nextPageToken: "tok-from-resp",
    });
    const store = makeStore();
    await store.getState().mergeLatest(filter);
    const entry = selectQueryHistoryEntry(filter)(store.getState());
    expect(entry.nextPageToken).toBe("tok-from-resp");
  });
});

describe("queryHistory slice — resetPageToken", () => {
  test("clears the entry for the given filter only", async () => {
    searchQueryHistoriesMock.mockResolvedValueOnce({
      queryHistories: [history("a")],
      nextPageToken: "tok-1",
    });
    const store = makeStore();
    await store.getState().fetchQueryHistoryList(filter);

    store.getState().resetPageToken(filter);
    const entry = selectQueryHistoryEntry(filter)(store.getState());
    expect(entry.queryHistories).toEqual([]);
    expect(entry.nextPageToken).toBeUndefined();
  });
});

describe("selectQueryHistoryEntry", () => {
  test("returns the same stable empty reference when the entry is missing", () => {
    const store = makeStore();
    const a = selectQueryHistoryEntry(filter)(store.getState());
    const b = selectQueryHistoryEntry(filter)(store.getState());
    // Reference equality — a stable empty default keeps zustand selectors
    // from re-rendering on every store change for unseen filters.
    expect(a).toBe(b);
    expect(a.queryHistories).toEqual([]);
  });
});
