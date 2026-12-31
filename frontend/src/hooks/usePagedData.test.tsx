import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, render, renderHook, waitFor } from "@testing-library/react";
import { act, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { pushNotification } from "@/lib/toast";
import {
  clearPagedDataCache,
  invalidatePagedDataCacheScope,
  readPagedDataCache,
  writePagedDataCache,
} from "./pagedDataCache";
import { PagedTableFooter, usePagedData } from "./usePagedData";

const pageSizeState = vi.hoisted(() => ({ value: 50 }));
vi.mock("@/lib/toast", () => ({ pushNotification: vi.fn() }));

vi.mock("@/hooks/useSessionPageSize", () => ({
  getPageSizeOptions: () => [50, 100],
  useSessionPageSize: () => [pageSizeState.value, vi.fn()],
}));

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

type Item = {
  name: string;
};

type FetchList = (params: {
  pageSize: number;
  pageToken: string;
}) => Promise<{ list: Item[]; nextPageToken?: string }>;

function Harness({ fetchList }: { fetchList: FetchList }) {
  const paged = usePagedData<Item>({
    sessionKey: "test-use-paged-data",
    fetchList,
  });

  if (paged.isLoading) {
    return <div data-state="loading">loading</div>;
  }
  if (paged.dataList.length === 0) {
    return <div data-state="empty">empty</div>;
  }
  return <div data-state="data">{paged.dataList[0].name}</div>;
}

function CacheHarness({
  cacheKey,
  cacheScope,
  cacheRestoreToken,
  fetchList,
}: {
  cacheKey: string;
  cacheScope?: string;
  cacheRestoreToken?: string;
  fetchList: FetchList;
}) {
  const paged = usePagedData<Item>({
    sessionKey: "test-cached-paged-data",
    cacheKey,
    cacheScope,
    cacheRestoreToken,
    fetchList,
  });

  return (
    <div>
      <div data-state={paged.isLoading ? "loading" : "ready"}>
        {paged.dataList.map((item) => item.name).join(",")}
      </div>
      <button type="button" onClick={paged.loadMore}>
        load more
      </button>
    </div>
  );
}

describe("usePagedData", () => {
  let root: Root | undefined;
  let container: HTMLDivElement | undefined;

  afterEach(() => {
    vi.mocked(pushNotification).mockClear();
    pageSizeState.value = 50;
    vi.useRealTimers();
    sessionStorage.clear();
    clearPagedDataCache();
    act(() => {
      root?.unmount();
    });
    root = undefined;
    container = undefined;
    document.body.innerHTML = "";
  });

  test("one notification leaves Load more ready to request the failed page and deduplicate overlap", async () => {
    const a = { name: "a" };
    const b = { name: "b" };
    const fetchList = vi.fn<FetchList>()
      .mockResolvedValueOnce({ list: [a], nextPageToken: "second" })
      .mockRejectedValueOnce(new Error("unavailable"))
      .mockResolvedValueOnce({ list: [a, b], nextPageToken: "third" });
    const view = renderHook(() => usePagedData({ sessionKey: "test", cacheKey: "issues", fetchList, loadMoreErrorMessage: "Could not load more issues." }));
    await waitFor(() => expect(view.result.current.hasMore).toBe(true));
    act(() => view.result.current.loadMore());
    await waitFor(() => expect(view.result.current.failure).toBe("append"));
    expect(pushNotification).toHaveBeenCalledTimes(1);
    expect(pushNotification).toHaveBeenCalledWith({module:"bytebase", style:"CRITICAL", title:"Could not load more issues."});
    expect(view.result.current.hasMore).toBe(true);
    expect(view.result.current.isFetchingMore).toBe(false);
    expect(view.result.current.dataList).toEqual([a]);
    expect(readPagedDataCache("issues:page-size=50")?.nextPageToken).toBe("second");
    act(() => view.result.current.loadMore());
    await waitFor(() => expect(view.result.current.dataList).toEqual([a, b]));
    expect(view.result.current.failure).toBeUndefined();
    expect(fetchList.mock.calls.map(([p]) => p.pageToken)).toEqual(["", "second", "second"]);
    expect(readPagedDataCache("issues:page-size=50")?.nextPageToken).toBe("third");
    expect(pushNotification).toHaveBeenCalledTimes(1);
    view.unmount();
  });

  test("denied continuation clears results instead of reporting a transient load failure", async () => {
    const fetchList = vi.fn<FetchList>()
      .mockResolvedValueOnce({ list: [{name:"a"}], nextPageToken: "second" })
      .mockRejectedValueOnce(new ConnectError("denied", Code.PermissionDenied));
    const view = renderHook(() => usePagedData({ sessionKey: "test", fetchList, loadMoreErrorMessage: "Could not load more issues." }));
    await waitFor(() => expect(view.result.current.hasMore).toBe(true));
    act(() => view.result.current.loadMore());
    await waitFor(() => expect(view.result.current.failure).toBe("denied"));
    expect(view.result.current.dataList).toEqual([]);
    expect(view.result.current.hasMore).toBe(false);
    expect(pushNotification).not.toHaveBeenCalled();
    view.unmount();
  });

  test("refresh preserves rows on a transient failure but drops them and the cached continuation on denial", async () => {
    const page = { list: [{ name: "a" }], nextPageToken: "next" };
    const fetchList = vi.fn<FetchList>()
      .mockResolvedValueOnce(page)
      .mockRejectedValueOnce(new ConnectError("offline", Code.Unavailable))
      .mockResolvedValueOnce(page)
      .mockRejectedValueOnce(new ConnectError("denied", Code.PermissionDenied));
    const view = renderHook(() => usePagedData({sessionKey: "test", cacheKey: "issues", fetchList}));
    await waitFor(() => expect(view.result.current.hasMore).toBe(true));
    await act(() => view.result.current.refresh());
    expect(view.result.current.failure).toBe("refresh");
    expect(view.result.current.dataList).toEqual(page.list);
    await act(async () => { await view.result.current.retry(); });
    expect(fetchList.mock.calls[2][0].pageToken).toBe("");
    expect(readPagedDataCache("issues:page-size=50")).toBeDefined();
    act(() => view.result.current.loadMore());
    await waitFor(() => expect(view.result.current.failure).toBe("denied"));
    expect(view.result.current.dataList).toEqual([]);
    expect(view.result.current.hasMore).toBe(false);
    expect(readPagedDataCache("issues:page-size=50")).toBeUndefined();
    view.unmount();
  });

  test("an uncached query discards old rows, continuation and late results even when its first page fails", async () => {
    const delayed = Promise.withResolvers<{list: Item[]}>();
    const previous = vi.fn<FetchList>()
      .mockResolvedValueOnce({list:[{name:"old"}], nextPageToken:"more"})
      .mockReturnValueOnce(delayed.promise);
    const current = vi.fn<FetchList>()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({list:[{name:"current"}], nextPageToken:"next"})
      .mockRejectedValueOnce(new Error("offline"));
    const view = renderHook((fetchList: FetchList) => usePagedData({sessionKey:"test",fetchList}), { initialProps: previous });
    await waitFor(() => expect(view.result.current.hasMore).toBe(true));
    act(() => view.result.current.loadMore());
    view.rerender(current);
    expect(view.result.current.dataList).toEqual([]);
    expect(view.result.current.hasMore).toBe(false);
    await waitFor(() => expect(view.result.current.failure).toBe("initial"));
    await act(async () => delayed.resolve({list:[{name:"late"}]}));
    expect(view.result.current.failure).toBe("initial");
    expect(view.result.current.dataList).toEqual([]);
    await act(async () => {await view.result.current.retry();});
    expect(view.result.current.dataList).toEqual([{name:"current"}]);
    pageSizeState.value = 100;
    view.rerender(current);
    await waitFor(() => expect(view.result.current.failure).toBe("initial"));
    expect(view.result.current.dataList).toEqual([]);
    expect(current.mock.calls.map(([p])=>[p.pageSize,p.pageToken])).toEqual([[50,""],[50,""],[100,""]]);
    view.unmount();
  });

  test("refreshes immediately when the fetch function changes", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    const emptyFetch = vi.fn<FetchList>(async () => ({ list: [] }));
    const dataFetch = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/1" }],
    }));

    await act(async () => {
      root!.render(<Harness fetchList={emptyFetch} />);
      await Promise.resolve();
    });

    expect(container.querySelector("[data-state]")?.textContent).toBe("empty");

    await act(async () => {
      root!.render(<Harness fetchList={dataFetch} />);
      await Promise.resolve();
    });

    expect(dataFetch).toHaveBeenCalledOnce();
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/1"
    );
  });

  test("restores every loaded page and cached token for history POP", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    const initialFetch = vi
      .fn<FetchList>()
      .mockResolvedValueOnce({
        list: [{ name: "items/1" }],
        nextPageToken: "page-2",
      })
      .mockResolvedValueOnce({
        list: [{ name: "items/2" }],
        nextPageToken: "page-3",
      });

    await act(async () => {
      root!.render(
        <CacheHarness cacheKey="issues" fetchList={initialFetch} />
      );
      await Promise.resolve();
    });
    await act(async () => {
      container!.querySelector("button")?.click();
      await Promise.resolve();
    });
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/1,items/2"
    );

    act(() => root?.unmount());
    root = createRoot(container);
    const resumedFetch = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/3" }],
    }));

    act(() => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={resumedFetch}
        />
      );
    });
    expect(
      container.querySelector("[data-state]")?.getAttribute("data-state")
    ).toBe("ready");
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/1,items/2"
    );
    expect(resumedFetch).not.toHaveBeenCalled();

    await act(async () => {
      container!.querySelector("button")?.click();
      await Promise.resolve();
    });
    expect(resumedFetch).toHaveBeenCalledWith({
      signal: expect.any(AbortSignal),
      pageSize: 50,
      pageToken: "page-3",
    });
  });

  test("does not refresh a hydrated history view during Strict Mode effect replay", async () => {
    vi.useFakeTimers();
    writePagedDataCache("issues:page-size=50", {
      dataList: [{ name: "items/cached" }],
      hasMore: false,
      nextPageToken: "",
    });
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    const fetchList = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/refreshed" }],
    }));

    await act(async () => {
      root!.render(
        <StrictMode>
          <CacheHarness
            cacheKey="issues"
            cacheRestoreToken="entry-1"
            fetchList={fetchList}
          />
        </StrictMode>
      );
      await Promise.resolve();
    });

    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/cached"
    );
    expect(fetchList).not.toHaveBeenCalled();

    await act(async () => {
      vi.advanceTimersByTime(300);
      await Promise.resolve();
    });

    expect(fetchList).not.toHaveBeenCalled();
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/cached"
    );
  });

  test("fetches current data for a push-style remount", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    const initialFetch = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/cached" }],
    }));
    await act(async () => {
      root!.render(
        <CacheHarness cacheKey="issues" fetchList={initialFetch} />
      );
      await Promise.resolve();
    });

    act(() => root?.unmount());
    root = createRoot(container);
    const currentFetch = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/current" }],
    }));
    await act(async () => {
      root!.render(
        <CacheHarness cacheKey="issues" fetchList={currentFetch} />
      );
      await Promise.resolve();
    });

    expect(currentFetch).toHaveBeenCalledOnce();
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/current"
    );
  });

  test("persists the cache scope used for later invalidation", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    const fetchList = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/1" }],
    }));

    await act(async () => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheScope="project-a-issues"
          fetchList={fetchList}
        />
      );
      await Promise.resolve();
    });
    expect(readPagedDataCache("issues:page-size=50")).toBeDefined();

    invalidatePagedDataCacheScope("project-a-issues");

    expect(readPagedDataCache("issues:page-size=50")).toBeUndefined();
  });

  test("restores an entry again after the mounted page visits another view", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    const fetchList = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/entry-1" }],
    }));

    await act(async () => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={fetchList}
        />
      );
      await Promise.resolve();
    });
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/entry-1"
    );

    act(() => {
      root!.render(<CacheHarness cacheKey="plans" fetchList={fetchList} />);
    });
    act(() => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={fetchList}
        />
      );
    });

    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/entry-1"
    );
    expect(fetchList).toHaveBeenCalledTimes(2);
  });

  test("consumes cache restoration once per history entry", async () => {
    vi.useFakeTimers();
    writePagedDataCache("issues:page-size=50", {
      dataList: [{ name: "items/cached-50" }],
      hasMore: false,
      nextPageToken: "",
    });
    writePagedDataCache("issues:page-size=100", {
      dataList: [{ name: "items/cached-100" }],
      hasMore: false,
      nextPageToken: "",
    });
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    const fetchList = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/current-100" }],
    }));

    act(() => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={fetchList}
        />
      );
    });
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/cached-50"
    );

    pageSizeState.value = 100;
    await act(async () => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={fetchList}
        />
      );
      await Promise.resolve();
    });
    expect(container.querySelector("[data-state]")?.textContent).not.toBe(
      "items/cached-100"
    );

    expect(fetchList).toHaveBeenCalledWith({ pageSize: 100, pageToken: "", signal: expect.any(AbortSignal) });
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/current-100"
    );
  });

  test("does not extend absolute expiry when a history view is hydrated", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-07-20T00:00:00Z"));
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    const initialFetch = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/cached" }],
    }));
    await act(async () => {
      root!.render(
        <CacheHarness cacheKey="issues" fetchList={initialFetch} />
      );
      await Promise.resolve();
    });
    act(() => root?.unmount());

    act(() => vi.advanceTimersByTime(4 * 60 * 1000));
    root = createRoot(container);
    const warmFetch = vi.fn<FetchList>(async () => ({ list: [] }));
    act(() => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={warmFetch}
        />
      );
    });
    expect(warmFetch).not.toHaveBeenCalled();
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/cached"
    );
    act(() => root?.unmount());

    act(() => vi.advanceTimersByTime(60 * 1000 + 1));
    root = createRoot(container);
    const expiredFetch = vi.fn<FetchList>(async () => ({
      list: [{ name: "items/current" }],
    }));
    await act(async () => {
      root!.render(
        <CacheHarness
          cacheKey="issues"
          cacheRestoreToken="entry-1"
          fetchList={expiredFetch}
        />
      );
      await Promise.resolve();
    });

    expect(expiredFetch).toHaveBeenCalledOnce();
    expect(container.querySelector("[data-state]")?.textContent).toBe(
      "items/current"
    );
  });
});

describe("PagedTableFooter", () => {
  test("reserves the longer localized label and blocks repeated loads", () => {
    const onLoadMore = vi.fn();
    const footer = (loading: boolean) => (
      <PagedTableFooter
        pageSize={10}
        pageSizeOptions={[10, 20]}
        onPageSizeChange={vi.fn()}
        hasMore
        isFetchingMore={loading}
        onLoadMore={onLoadMore}
      />
    );
    const view = render(footer(false));
    const button = view.getByRole("button", { name: "common.load-more" });
    expect(button).toHaveClass("text-xs");
    for (const key of ["common.load-more", "common.loading"]) {
      const label = view.getByText(key);
      expect(label).toHaveClass("col-start-1", "row-start-1");
      expect(label).not.toHaveClass("text-sm");
    }
    fireEvent.click(button);
    view.rerender(footer(true));
    expect(button).toHaveAccessibleName("common.loading");
    expect(button).toBeDisabled();
    fireEvent.click(button);
    expect(onLoadMore).toHaveBeenCalledTimes(1);
    view.rerender(footer(false));
    expect(button).toHaveAccessibleName("common.load-more");
    expect(button).toBeEnabled();
  });

  afterEach(() => {
    document.body.innerHTML = "";
  });

  test("uses the shared select trigger for page size", async () => {
    const container = document.createElement("div");
    document.body.appendChild(container);
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <PagedTableFooter
          pageSize={10}
          pageSizeOptions={[10, 20]}
          onPageSizeChange={vi.fn()}
          hasMore={false}
          isFetchingMore={false}
          onLoadMore={vi.fn()}
        />
      );
    });

    expect(container.querySelector("select")).toBeNull();
    expect(container.querySelector("button")?.className).toContain(
      "cursor-pointer"
    );
    expect(
      container.querySelector('[role="combobox"]')?.getAttribute("aria-label")
    ).toBe("common.rows-per-page");

    await act(async () => {
      root.unmount();
    });
  });
});
