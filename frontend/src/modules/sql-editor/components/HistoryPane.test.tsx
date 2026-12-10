import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { createStore, type StoreApi } from "zustand";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import {
  createQueryHistorySlice,
  selectQueryHistoryEntry,
} from "@/modules/sql-editor/store/queryHistory";
import type { SQLEditorStoreState } from "@/modules/sql-editor/store/types";

interface HistoryTestEntry {
  queryHistories: Array<{
    name: string;
    statement: string;
    createTime: { seconds: bigint; nanos: number } | undefined;
  }>;
  nextPageToken: string | undefined;
}

type HistoryPaneSelectionState = Pick<
  SQLEditorStoreState,
  | "fetchQueryHistoryList"
  | "mergeLatest"
  | "resetPageToken"
  | "linkedQueryHistoryTabId"
  | "setLinkedQueryHistory"
> & {
  linkedQueryHistory:
    | { name: string; statement: string; createTime?: unknown }
    | undefined;
};

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  // Per-test controllable state read by the migrated Zustand hooks.
  currentTabDatabase: "db/test" as string | undefined,
  project: "projects/proj1" as string,
  addTab: vi.fn(),
  // Mutable per-test state for the zustand mock.
  historyEntry: {
    queryHistories: [] as Array<{
      name: string;
      statement: string;
      createTime: { seconds: bigint; nanos: number } | undefined;
    }>,
    nextPageToken: "" as string | undefined,
  },
  fetchQueryHistoryList: vi.fn().mockResolvedValue({ queryHistories: [] }),
  mergeLatest: vi.fn().mockResolvedValue({ queryHistories: [] }),
  searchQueryHistories: vi.fn(),
  resetPageToken: vi.fn(),
  pushNotification: vi.fn(),
  externalUrl: "https://example.com" as string | undefined,
  linkedQueryHistory: undefined as
    | { name: string; statement: string; createTime: unknown }
    | undefined,
  linkedQueryHistoryTabId: "tab1" as string | undefined,
  setLinkedQueryHistory: vi.fn(),
  reactiveHistoryStore: undefined as
    | StoreApi<{ historyEntry: HistoryTestEntry }>
    | undefined,
  queryHistoryStore: undefined as StoreApi<SQLEditorStoreState> | undefined,
}));

vi.mock("@/api", () => ({
  queryHistoryServiceClientConnect: {
    searchQueryHistories: (...args: unknown[]) =>
      mocks.searchQueryHistories(...args),
  },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores/app", () => {
  // `useAppStore` is used both as a selector hook (for
  // `serverInfo.externalUrl`) and via `.getState().notify(...)`. Route
  // `notify` through the same vi.fn the tests asserted against under the
  // legacy `pushNotification` API so the assertion bodies stay readable.
  const state = () => ({
    notify: mocks.pushNotification,
    serverInfo: { externalUrl: mocks.externalUrl },
  });
  const useAppStore = (selector?: (s: ReturnType<typeof state>) => unknown) =>
    selector ? selector(state()) : state();
  useAppStore.getState = state;
  return { useAppStore };
});

vi.mock("@/app/router", () => ({
  router: {
    resolve: ({
      params,
    }: {
      params: { project: string; queryHistory: string };
    }) => ({
      href: `/sql-editor/projects/${params.project}/queryHistories/${params.queryHistory}`,
    }),
  },
}));

vi.mock("@/app/router/handles", () => ({
  SQL_EDITOR_QUERY_HISTORY_MODULE: "sql-editor.query-history",
}));

// Zustand tab store — selector hook + imperative getter.
vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSQLEditorTabState: (
    selector: (s: {
      currentTabId: string;
      tabsById: Map<string, { connection: { database: string | undefined } }>;
    }) => unknown
  ) =>
    selector({
      currentTabId: "tab1",
      tabsById: new Map([
        ["tab1", { connection: { database: mocks.currentTabDatabase } }],
      ]),
    }),
  getSQLEditorTabsState: () => ({
    currentTabId: "tab1",
    tabsById: new Map([["tab1", { connection: {} }]]),
    addTab: mocks.addTab,
  }),
}));

// Zustand editor store — active project read.
vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (selector: (s: { project: string }) => unknown) =>
    selector({ project: mocks.project }),
}));

vi.mock("@/modules/sql-editor/store", async () => {
  const { useStore } = await vi.importActual<typeof import("zustand")>("zustand");
  const { selectQueryHistoryEntry } = await vi.importActual<
    typeof import("@/modules/sql-editor/store/queryHistory")
  >("@/modules/sql-editor/store/queryHistory");
  return {
    selectQueryHistoryEntry: (
      filter: Parameters<typeof selectQueryHistoryEntry>[0]
    ) =>
      mocks.queryHistoryStore
        ? selectQueryHistoryEntry(filter)
        : (state: { historyEntry: HistoryTestEntry }) => state.historyEntry,
    useSQLEditorStore: (
      selector: (s: HistoryPaneSelectionState) => unknown
    ) => {
      if (mocks.queryHistoryStore) {
        return useStore(mocks.queryHistoryStore, selector);
      }
      const historyEntry = mocks.reactiveHistoryStore
        ? useStore(mocks.reactiveHistoryStore, (state) => state.historyEntry)
        : mocks.historyEntry;
      const state = {
        historyEntry,
        fetchQueryHistoryList: mocks.fetchQueryHistoryList,
        mergeLatest: mocks.mergeLatest,
        resetPageToken: mocks.resetPageToken,
        linkedQueryHistory: mocks.linkedQueryHistory,
        linkedQueryHistoryTabId: mocks.linkedQueryHistoryTabId,
        setLinkedQueryHistory: mocks.setLinkedQueryHistory,
      };
      return selector(state);
    },
  };
});

vi.mock("@/types", () => ({
  DEBOUNCE_SEARCH_DELAY: 300,
  getTimeForPbTimestampProtoEs: () => new Date("2024-01-15T10:30:00Z").getTime(),
}));

vi.mock("@/utils", () => ({
  extractDatabaseResourceName: (name: string) => {
    const match = name.match(/^instances\/(.+)\/databases\/(.+)$/);
    return { instanceName: match?.[1], databaseName: match?.[2] };
  },
  isNullOrUndefined: (value: unknown) => value === null || value === undefined,
  extractProjectResourceName: (name: string) =>
    name.match(/(?:^|\/)projects\/([^/]+)(?:$|\/)/)?.[1] ?? "",
  extractQueryHistoryUID: (name: string) =>
    name.match(/(?:^|\/)queryHistories\/([^/]+)(?:$|\/)/)?.[1] ?? "-1",
}));

// The real HighlightLabelText pulls in `@/utils/util` (DOMPurify + i18n init);
// stub it to render the text so textContent assertions still hold.
vi.mock("@/components/HighlightLabelText", () => ({
  HighlightLabelText: ({
    text,
    className,
  }: {
    text: string;
    className?: string;
  }) => <span className={className}>{text}</span>,
}));

vi.mock("dayjs", () => {
  const mockDayjs = vi.fn(() => ({
    format: vi.fn(() => "2024-01-15 10:30:00"),
  }));
  return { default: mockDayjs };
});

let HistoryPane: typeof import("./HistoryPane").HistoryPane;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: (nextElement = element) => {
      act(() => {
        root.render(nextElement);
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

const makeHistory = (
  name: string,
  statement: string
): {
  name: string;
  statement: string;
  createTime: { seconds: bigint; nanos: number } | undefined;
} => ({
  name,
  statement,
  createTime: { seconds: BigInt(1705312200), nanos: 0 },
});

const makeQueryHistoryStore = () =>
  createStore<SQLEditorStoreState>()((...args) => ({
    ...createQueryHistorySlice(...args),
    asidePanelTab: "HISTORY",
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
    treeState: "UNSET",
    treeNodeKeysById: {},
    setTreeState: vi.fn(),
    collectTreeNode: vi.fn(),
    treeNodeKeysByTarget: vi.fn(() => []),
    webTerminalQueryItemsByTabId: {},
    ensureWebTerminalQueryState: vi.fn(),
    clearWebTerminalQueryState: vi.fn(),
    replaceWebTerminalQueryItems: vi.fn(),
    pushWebTerminalQueryItem: vi.fn(),
    updateWebTerminalQueryItem: vi.fn(),
    autoSaveController: null,
    setAutoSaveController: vi.fn(),
    abortAutoSave: vi.fn(),
    maybeSwitchProject: vi.fn(async () => undefined),
    maybeUpdateSavedQuery: vi.fn(async () => undefined),
    createSavedQuery: vi.fn(async () => undefined),
  }));

const searchHistory = async (container: HTMLElement, statement: string) => {
  const input = container.querySelector("input") as HTMLInputElement;
  act(() => {
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value"
    )?.set?.call(input, statement);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => vi.advanceTimersByTime(300));
};

beforeEach(async () => {
  vi.clearAllMocks();
  vi.spyOn(sqlEditorEvents, "emit");

  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });

  mocks.currentTabDatabase = "db/test";
  mocks.project = "projects/proj1";
  mocks.externalUrl = "https://example.com";
  mocks.linkedQueryHistory = undefined;
  mocks.linkedQueryHistoryTabId = "tab1";

  mocks.historyEntry = { queryHistories: [], nextPageToken: "" };
  mocks.reactiveHistoryStore = undefined;
  mocks.queryHistoryStore = undefined;
  mocks.searchQueryHistories.mockReset();
  mocks.resetPageToken.mockReset();
  mocks.fetchQueryHistoryList.mockReset().mockResolvedValue({ queryHistories: [] });

  Object.defineProperty(navigator, "clipboard", {
    value: { writeText: vi.fn().mockResolvedValue(undefined) },
    configurable: true,
    writable: true,
  });

  ({ HistoryPane } = await import("./HistoryPane"));
});

afterEach(() => {
  document.body.innerHTML = "";
  vi.restoreAllMocks();
  sqlEditorEvents.clearListeners();
  vi.useRealTimers();
});

describe("HistoryPane", () => {
  test("post-execute refresh merges matching queries into active search without losing loaded pages", async () => {
    vi.useFakeTimers();
    mocks.currentTabDatabase = "instances/i/databases/d";
    const old = makeHistory("histories/old", "SELECT account_id FROM old");
    const older = makeHistory("histories/older", "SELECT account_id FROM older");
    const latest = makeHistory(
      "histories/latest",
      "SELECT account_id FROM latest"
    );
    const store = makeQueryHistoryStore();
    mocks.queryHistoryStore = store;
    mocks.searchQueryHistories
      .mockResolvedValueOnce({ queryHistories: [], nextPageToken: "" })
      .mockResolvedValueOnce({
        queryHistories: [old],
        nextPageToken: "search-page2",
      })
      .mockResolvedValueOnce({
        queryHistories: [older],
        nextPageToken: "search-page3",
      });
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());
    await searchHistory(container, "SELECT account_id");
    const loadMore = () =>
      [...container.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("common.load-more")
      ) as HTMLButtonElement;
    await act(async () => loadMore().click());

    await act(async () => {
      await sqlEditorEvents.emit("query-executed", {
        project: "projects/another",
        database: mocks.currentTabDatabase as string,
      });
      await sqlEditorEvents.emit("query-executed", {
        project: mocks.project,
        database: "instances/i/databases/another",
      });
    });
    expect(mocks.searchQueryHistories).toHaveBeenCalledTimes(3);

    mocks.searchQueryHistories
      .mockResolvedValueOnce({
        queryHistories: [latest, old],
        nextPageToken: "recent-next",
      })
      .mockResolvedValueOnce({
        queryHistories: [latest, old],
        nextPageToken: "search-new",
      });
    await act(async () => {
      await store.getState().mergeLatest({
        project: mocks.project,
        database: mocks.currentTabDatabase,
      });
      await sqlEditorEvents.emit("query-executed", {
        project: mocks.project,
        database: mocks.currentTabDatabase as string,
      });
    });

    expect(mocks.searchQueryHistories).toHaveBeenCalledTimes(5);
    expect(
      [...container.querySelectorAll("[data-history-row]")].map(
        (row) => row.textContent
      )
    ).toEqual([
      expect.stringContaining("SELECT account_id FROM latest"),
      expect.stringContaining("SELECT account_id FROM old"),
      expect.stringContaining("SELECT account_id FROM older"),
    ]);
    mocks.searchQueryHistories.mockResolvedValueOnce({
      queryHistories: [
        older,
        makeHistory("histories/oldest", "SELECT account_id FROM oldest"),
      ],
      nextPageToken: "",
    });
    await act(async () => loadMore().click());
    expect(mocks.searchQueryHistories.mock.lastCall?.[0]).toMatchObject({
      pageToken: "search-page3",
      filter: expect.stringContaining('statement.contains("SELECT account_id")'),
    });
    expect(container.querySelectorAll("[data-history-row]")).toHaveLength(4);
    expect(container.textContent).toContain("SELECT account_id FROM oldest");
    unmount();
  });

  test("project-wide search refreshes matches executed in any of its databases", async () => {
    vi.useFakeTimers();
    mocks.currentTabDatabase = undefined;
    mocks.queryHistoryStore = makeQueryHistoryStore();
    const old = makeHistory("histories/old", "SELECT account_id FROM old");
    const latest = makeHistory(
      "histories/latest",
      "SELECT account_id FROM latest"
    );
    mocks.searchQueryHistories
      .mockResolvedValueOnce({ queryHistories: [], nextPageToken: "" })
      .mockResolvedValueOnce({ queryHistories: [old], nextPageToken: "search-next" });
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());
    await searchHistory(container, "SELECT account_id");

    mocks.searchQueryHistories.mockResolvedValueOnce({
      queryHistories: [latest, old],
      nextPageToken: "new-next",
    });
    await act(async () => {
      await sqlEditorEvents.emit("query-executed", {
        project: mocks.project,
        database: "instances/i/databases/another",
      });
    });

    expect(container.textContent).toContain("SELECT account_id FROM latest");
    expect(container.querySelectorAll("[data-history-row]")).toHaveLength(2);
    expect(mocks.searchQueryHistories.mock.lastCall?.[0]).toMatchObject({
      parent: "projects/proj1",
      pageToken: "",
      filter: 'type == "QUERY" && statement.contains("SELECT account_id")',
    });
    unmount();
  });

  test("a refresh completing after a search switch leaves the active results and cursor untouched", async () => {
    vi.useFakeTimers();
    mocks.currentTabDatabase = "instances/i/databases/d";
    const store = makeQueryHistoryStore();
    mocks.queryHistoryStore = store;
    const oldA = makeHistory("histories/a", "SELECT account_id FROM old");
    const oldB = makeHistory("histories/b", "SELECT order_id FROM old");
    mocks.searchQueryHistories
      .mockResolvedValueOnce({ queryHistories: [], nextPageToken: "" })
      .mockResolvedValueOnce({ queryHistories: [oldA], nextPageToken: "a-next" });
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());
    await searchHistory(container, "SELECT account_id");

    let resolveRefresh!: (response: {
      queryHistories: ReturnType<typeof makeHistory>[];
      nextPageToken: string;
    }) => void;
    mocks.searchQueryHistories.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveRefresh = resolve;
      })
    );
    let refresh!: Promise<void>;
    await act(async () => {
      refresh = sqlEditorEvents.emit("query-executed", {
        project: mocks.project,
        database: mocks.currentTabDatabase as string,
      });
    });
    mocks.searchQueryHistories.mockResolvedValueOnce({
      queryHistories: [oldB],
      nextPageToken: "b-next",
    });
    await searchHistory(container, "SELECT order_id");
    await act(async () => {
      resolveRefresh({
        queryHistories: [
          makeHistory("histories/new-a", "SELECT account_id FROM latest"),
          oldA,
        ],
        nextPageToken: "new-a-next",
      });
      await refresh;
    });

    expect(container.textContent).toContain("SELECT order_id FROM old");
    expect(container.textContent).not.toContain("SELECT account_id");
    expect(
      selectQueryHistoryEntry({
        project: mocks.project,
        database: mocks.currentTabDatabase,
        statement: "SELECT order_id",
      })(store.getState())
    ).toEqual({ queryHistories: [oldB], nextPageToken: "b-next" });
    expect(
      selectQueryHistoryEntry({
        project: mocks.project,
        database: mocks.currentTabDatabase,
        statement: "SELECT account_id",
      })(store.getState()).queryHistories
    ).toHaveLength(2);
    unmount();
  });

  test("a failed search refresh keeps cached results and pagination usable", async () => {
    vi.useFakeTimers();
    mocks.currentTabDatabase = "instances/i/databases/d";
    const store = makeQueryHistoryStore();
    mocks.queryHistoryStore = store;
    const old = makeHistory("histories/old", "SELECT account_id FROM old");
    mocks.searchQueryHistories
      .mockResolvedValueOnce({ queryHistories: [], nextPageToken: "" })
      .mockResolvedValueOnce({ queryHistories: [old], nextPageToken: "search-next" });
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());
    await searchHistory(container, "SELECT account_id");

    mocks.searchQueryHistories.mockRejectedValueOnce(new Error("refresh failed"));
    await act(async () => {
      await sqlEditorEvents.emit("query-executed", {
        project: mocks.project,
        database: mocks.currentTabDatabase as string,
      });
    });

    expect(container.textContent).toContain("SELECT account_id FROM old");
    expect(container.querySelector(".animate-spin")).toBeNull();
    mocks.searchQueryHistories.mockResolvedValueOnce({
      queryHistories: [makeHistory("histories/older", "SELECT account_id FROM older")],
      nextPageToken: "",
    });
    const loadMore = [...container.querySelectorAll("button")].find((button) =>
      button.textContent?.includes("common.load-more")
    ) as HTMLButtonElement;
    await act(async () => loadMore.click());
    expect(mocks.searchQueryHistories.mock.lastCall?.[0]).toMatchObject({
      pageToken: "search-next",
    });
    expect(container.textContent).toContain("SELECT account_id FROM older");
    expect(container.querySelectorAll("[data-history-row]")).toHaveLength(2);
    unmount();
  });

  test("clearing an uncommitted draft preserves reactive cached pages and cursor", async () => {
    vi.useFakeTimers();
    const entry = {
      queryHistories: [
        makeHistory("histories/page1", "SELECT first_page"),
        makeHistory("histories/page2", "SELECT second_page"),
      ],
      nextPageToken: "page3",
    };
    const store = createStore(() => ({ historyEntry: entry as HistoryTestEntry }));
    mocks.reactiveHistoryStore = store;
    mocks.resetPageToken.mockImplementation(() => {
      store.setState({
        historyEntry: { queryHistories: [], nextPageToken: undefined },
      });
    });
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());
    const input = container.querySelector("input") as HTMLInputElement;
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set?.call(input, "SELECT pending");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => vi.advanceTimersByTime(200));
    await act(async () => {
      (container.querySelector("[data-clear-search]") as HTMLButtonElement).click();
    });
    await act(async () => vi.advanceTimersByTime(600));

    expect(container.textContent).toContain("SELECT first_page");
    expect(container.textContent).toContain("SELECT second_page");
    expect(store.getState().historyEntry).toBe(entry);
    expect(store.getState().historyEntry.nextPageToken).toBe("page3");
    expect(mocks.resetPageToken).not.toHaveBeenCalled();
    expect(mocks.fetchQueryHistoryList).not.toHaveBeenCalled();
    unmount();
  });

  test("an older response does not clear the current search's loading state", async () => {
    vi.useFakeTimers();
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());
    let resolveA!: (result: { queryHistories: never[] }) => void;
    let resolveB!: (result: { queryHistories: never[] }) => void;
    mocks.fetchQueryHistoryList
      .mockImplementationOnce(
        () => new Promise((resolve) => {
          resolveA = resolve;
        })
      )
      .mockImplementationOnce(
        () => new Promise((resolve) => {
          resolveB = resolve;
        })
      );
    const input = container.querySelector("input") as HTMLInputElement;
    for (const text of ["SELECT a", "SELECT b"]) {
      act(() => {
        Object.getOwnPropertyDescriptor(
          HTMLInputElement.prototype,
          "value"
        )?.set?.call(input, text);
        input.dispatchEvent(new Event("input", { bubbles: true }));
      });
      await act(async () => vi.advanceTimersByTime(300));
    }
    await act(async () => resolveA({ queryHistories: [] }));

    expect(container.textContent).not.toContain("sql-editor.no-history-found");
    expect(container.querySelector(".animate-spin")).not.toBeNull();
    await act(async () => resolveB({ queryHistories: [] }));
    expect(container.textContent).toContain("sql-editor.no-history-found");
    unmount();
  });

  test("switching to cached scope does not inherit the old request's loading state", async () => {
    let resolveOld!: (result: { queryHistories: never[] }) => void;
    mocks.fetchQueryHistoryList.mockImplementationOnce(
      () => new Promise((resolve) => {
        resolveOld = resolve;
      })
    );
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();
    mocks.project = "projects/proj2";
    mocks.historyEntry = {
      queryHistories: [makeHistory("histories/cached", "SELECT cached_scope")],
      nextPageToken: "cached-next",
    };
    render(<HistoryPane />);

    const loadMore = [...container.querySelectorAll("button")].find(
      (button) => button.textContent?.includes("common.load-more")
    ) as HTMLButtonElement;
    expect(loadMore.disabled).toBe(false);
    expect(container.querySelector(".animate-spin")).toBeNull();
    await act(async () => resolveOld({ queryHistories: [] }));
    expect(container.textContent).toContain("SELECT cached_scope");
    expect(loadMore.disabled).toBe(false);
    unmount();
  });

  test("empty state — shows no-history-found when empty list and not loading", async () => {
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    await act(async () => render());

    expect(container.textContent).toContain("sql-editor.no-history-found");
    unmount();
  });

  test("rendered history list — both entries visible via statement text", () => {
    mocks.historyEntry = {
      queryHistories: [
        makeHistory("histories/h1", "SELECT * FROM users"),
        makeHistory("histories/h2", "SELECT id FROM orders"),
      ],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    expect(container.textContent).toContain("SELECT * FROM users");
    expect(container.textContent).toContain("SELECT id FROM orders");
    unmount();
  });

  test("search fetches the latest statement after one 300 ms debounce", async () => {
    vi.useFakeTimers();

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();
    await act(async () => vi.advanceTimersByTime(300));
    mocks.fetchQueryHistoryList.mockClear();
    mocks.resetPageToken.mockClear();

    const searchInput = container.querySelector("input") as HTMLInputElement;
    expect(searchInput).not.toBeNull();

    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set?.call(searchInput, "SELECT");
      searchInput.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => vi.advanceTimersByTime(299));
    expect(mocks.fetchQueryHistoryList).not.toHaveBeenCalled();

    await act(async () => vi.advanceTimersByTime(1));
    expect(mocks.fetchQueryHistoryList).toHaveBeenCalledExactlyOnceWith({
      database: "db/test",
      project: "projects/proj1",
      statement: "SELECT",
    });
    expect(mocks.resetPageToken).toHaveBeenCalledExactlyOnceWith({
      database: "db/test",
      project: "projects/proj1",
      statement: "SELECT",
    });
    await act(async () => vi.advanceTimersByTime(300));
    expect(mocks.fetchQueryHistoryList).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("clearing a pending search does not fetch the discarded statement", async () => {
    vi.useFakeTimers();
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();
    await act(async () => vi.advanceTimersByTime(300));
    mocks.fetchQueryHistoryList.mockClear();

    const input = container.querySelector("input") as HTMLInputElement;
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set?.call(input, "SELECT pending");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => vi.advanceTimersByTime(200));
    act(() => {
      (container.querySelector("[data-clear-search]") as HTMLButtonElement).click();
    });

    expect((container.querySelector("input") as HTMLInputElement).value).toBe("");
    await act(async () => vi.advanceTimersByTime(600));
    expect(mocks.fetchQueryHistoryList).not.toHaveBeenCalled();
    unmount();
  });

  test("clearing an applied search resets pagination and restores the unfiltered query", async () => {
    vi.useFakeTimers();
    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();
    await act(async () => vi.advanceTimersByTime(300));

    const input = container.querySelector("input") as HTMLInputElement;
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set?.call(input, "SELECT");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => vi.advanceTimersByTime(300));
    mocks.fetchQueryHistoryList.mockClear();
    mocks.resetPageToken.mockClear();

    await act(async () => {
      (container.querySelector("[data-clear-search]") as HTMLButtonElement).click();
    });

    expect((container.querySelector("input") as HTMLInputElement).value).toBe("");
    expect(mocks.fetchQueryHistoryList).toHaveBeenCalledExactlyOnceWith({
      database: "db/test",
      project: "projects/proj1",
      statement: "",
    });
    expect(mocks.resetPageToken).toHaveBeenCalledExactlyOnceWith({
      database: "db/test",
      project: "projects/proj1",
      statement: "",
    });
    unmount();
  });

  test("click history row → emits append-editor-content event", async () => {
    mocks.historyEntry = {
      queryHistories: [makeHistory("histories/h1", "SELECT * FROM users")],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const historyRow = container.querySelector(
      "[data-history-row]"
    ) as HTMLElement;
    expect(historyRow).not.toBeNull();

    await act(async () => {
      historyRow.click();
    });

    expect(sqlEditorEvents.emit).toHaveBeenCalledWith(
      "append-editor-content",
      { content: "SELECT * FROM users", select: true }
    );
    unmount();
  });

  test("keeps compact Copy actions distinct from the hovered history row", () => {
    mocks.historyEntry = {
      queryHistories: [makeHistory("histories/h1", "SELECT 1")],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const historyRow = container.querySelector("[data-history-row]");
    expect(historyRow).toHaveClass("hover:bg-control-bg");
    const actions = historyRow?.querySelectorAll(
      "[data-copy-btn], [data-copy-link-btn]"
    );
    expect(actions).toHaveLength(2);
    for (const action of actions ?? []) {
      expect(action).toHaveClass("h-6", "hover:bg-control-bg-hover");
      expect(action).not.toHaveClass("hover:bg-control-bg");
      expect(action.querySelector("svg")).toHaveAttribute("width", "14");
    }
    unmount();
  });

  test("click copy button → clipboard writeText and pushNotification called", async () => {
    mocks.historyEntry = {
      queryHistories: [makeHistory("histories/h1", "SELECT * FROM users")],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const copyBtn = container.querySelector(
      "[data-copy-btn]"
    ) as HTMLButtonElement;
    expect(copyBtn).not.toBeNull();

    await act(async () => {
      copyBtn.click();
    });

    expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
      "SELECT * FROM users"
    );
    expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("click copy-link button → clipboard writes the external deep link", async () => {
    mocks.historyEntry = {
      queryHistories: [
        makeHistory("projects/proj1/queryHistories/h1", "SELECT * FROM users"),
      ],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const copyLinkBtn = container.querySelector(
      "[data-copy-link-btn]"
    ) as HTMLButtonElement;
    expect(copyLinkBtn).not.toBeNull();

    await act(async () => {
      copyLinkBtn.click();
    });

    expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
      "https://example.com/sql-editor/projects/proj1/queryHistories/h1"
    );
    expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("copy-link button falls back to window origin when externalUrl unset", async () => {
    mocks.externalUrl = undefined;
    mocks.historyEntry = {
      queryHistories: [
        makeHistory("projects/proj1/queryHistories/h1", "SELECT * FROM users"),
      ],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const copyLinkBtn = container.querySelector(
      "[data-copy-link-btn]"
    ) as HTMLButtonElement;

    await act(async () => {
      copyLinkBtn.click();
    });

    expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
      `${window.location.origin}/sql-editor/projects/proj1/queryHistories/h1`
    );
    unmount();
  });

  test("opened-from-link section renders the linked history and recent header", () => {
    mocks.linkedQueryHistory = makeHistory(
      "projects/proj1/queryHistories/h1",
      "SELECT * FROM salary"
    );
    mocks.historyEntry = {
      queryHistories: [makeHistory("histories/h2", "SELECT * FROM employee")],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const linkedSection = container.querySelector("[data-linked-history]");
    expect(linkedSection).not.toBeNull();
    expect(container.textContent).toContain("sql-editor.opened-from-link");
    expect(container.textContent).toContain("SELECT * FROM salary");
    // Recent header appears because there is a non-linked recent entry.
    expect(container.textContent).toContain("sql-editor.recent");
    expect(container.textContent).toContain("SELECT * FROM employee");
    unmount();
  });

  test("linked history is not duplicated in the recent list", () => {
    mocks.linkedQueryHistory = makeHistory(
      "projects/proj1/queryHistories/h1",
      "SELECT * FROM salary"
    );
    // The recent list also contains the linked entry (same name) plus another.
    mocks.historyEntry = {
      queryHistories: [
        makeHistory("projects/proj1/queryHistories/h1", "SELECT * FROM salary"),
        makeHistory("histories/h2", "SELECT * FROM employee"),
      ],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    // One linked row + one recent row (the duplicate is filtered out).
    expect(container.querySelectorAll("[data-history-row]").length).toBe(2);
    unmount();
  });

  test("opened-from-link section is hidden when another tab is active", () => {
    mocks.linkedQueryHistory = makeHistory(
      "projects/proj1/queryHistories/h1",
      "SELECT * FROM salary"
    );
    // Linked draft tab is not the active tab (active is "tab1").
    mocks.linkedQueryHistoryTabId = "other-tab";
    mocks.historyEntry = {
      queryHistories: [makeHistory("histories/h2", "SELECT * FROM employee")],
      nextPageToken: "",
    };

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    expect(container.querySelector("[data-linked-history]")).toBeNull();
    expect(container.textContent).not.toContain("sql-editor.opened-from-link");
    // Recent header is also hidden — it only pairs with the linked section.
    expect(container.textContent).not.toContain("sql-editor.recent");
    expect(container.textContent).toContain("SELECT * FROM employee");
    unmount();
  });

  test("dismiss button clears the linked history", async () => {
    mocks.linkedQueryHistory = makeHistory(
      "projects/proj1/queryHistories/h1",
      "SELECT * FROM salary"
    );

    const { container, render, unmount } = renderIntoContainer(<HistoryPane />);
    render();

    const dismissBtn = container.querySelector(
      "[data-dismiss-linked-history]"
    ) as HTMLButtonElement;
    expect(dismissBtn).not.toBeNull();

    await act(async () => {
      dismissBtn.click();
    });

    expect(mocks.setLinkedQueryHistory).toHaveBeenCalledWith(undefined);
    unmount();
  });
});
