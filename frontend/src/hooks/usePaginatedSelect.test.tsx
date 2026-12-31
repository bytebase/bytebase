import { act, renderHook } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { usePaginatedSelect } from "./usePaginatedSelect";

describe("usePaginatedSelect", () => {
  test("retries the requested query or page without dropping prior results", async () => {
    const fetchPage = vi
      .fn()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({
        items: [{ name: "one" }],
        nextPageToken: "next",
      })
      .mockRejectedValueOnce(new Error("timeout"))
      .mockResolvedValueOnce({ items: [{ name: "two" }] });
    const { result } = renderHook(() => usePaginatedSelect({ fetchPage }));
    await act(() => result.current.search("query"));
    expect(result.current.loadError).toBe("search");
    expect(result.current.loading).toBe(false);
    await act(() => result.current.search("query"));
    expect(result.current.loadError).toBeNull();
    await act(() => result.current.loadMore());
    expect(result.current.loadError).toBe("more");
    expect(result.current.items).toEqual([{ name: "one" }]);
    expect(result.current.hasMore).toBe(true);
    await act(() => result.current.loadMore());
    expect(fetchPage).toHaveBeenLastCalledWith(
      "query",
      "next",
      expect.any(AbortSignal)
    );
    expect(result.current.items).toEqual([{ name: "one" }, { name: "two" }]);
    expect(result.current.loadError).toBeNull();
  });

  test("resets on search and appends the next page", async () => {
    const fetchPage = vi
      .fn()
      .mockResolvedValueOnce({
        items: [{ name: "one" }],
        nextPageToken: "page-2",
      })
      .mockResolvedValueOnce({
        items: [{ name: "two" }],
        nextPageToken: "",
      })
      .mockResolvedValueOnce({
        items: [{ name: "search" }],
        nextPageToken: "search-page-2",
      });
    const { result } = renderHook(() => usePaginatedSelect({ fetchPage }));

    await act(() => result.current.search(""));
    expect(result.current.items.map((item) => item.name)).toEqual(["one"]);
    expect(result.current.hasMore).toBe(true);

    await act(() => result.current.loadMore());
    expect(fetchPage).toHaveBeenLastCalledWith(
      "",
      "page-2",
      expect.any(AbortSignal)
    );
    expect(result.current.items.map((item) => item.name)).toEqual([
      "one",
      "two",
    ]);

    await act(() => result.current.search("search"));
    expect(fetchPage).toHaveBeenLastCalledWith(
      "search",
      "",
      expect.any(AbortSignal)
    );
    expect(result.current.items.map((item) => item.name)).toEqual(["search"]);
    expect(result.current.hasMore).toBe(true);
  });

  test("ignores stale first-page responses", async () => {
    let resolveOld: (value: {
      items: { name: string }[];
      nextPageToken: string;
    }) => void = () => {};
    const fetchPage = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveOld = resolve;
          })
      )
      .mockResolvedValueOnce({
        items: [{ name: "new" }],
        nextPageToken: "",
      });
    const { result } = renderHook(() => usePaginatedSelect({ fetchPage }));

    let oldRequest: Promise<void>;
    act(() => {
      oldRequest = result.current.search("old");
    });
    const oldSignal = fetchPage.mock.calls[0][2] as AbortSignal;
    expect(result.current.loading).toBe(true);
    await act(() => result.current.search("new"));
    expect(result.current.loading).toBe(false);
    expect(oldSignal.aborted).toBe(true);
    await act(async () => {
      resolveOld({ items: [{ name: "old" }], nextPageToken: "" });
      await oldRequest;
    });

    expect(result.current.items.map((item) => item.name)).toEqual(["new"]);
  });
  test("starts from the initial page without fetching, and loads more after it", async () => {
    const fetchPage = vi.fn().mockResolvedValueOnce({
      items: [{ name: "two" }],
      nextPageToken: "",
    });
    const { result } = renderHook(() =>
      usePaginatedSelect({
        fetchPage,
        initialPage: { items: [{ name: "one" }], nextPageToken: "page-2" },
      })
    );

    expect(result.current.items).toEqual([{ name: "one" }]);
    expect(result.current.hasMore).toBe(true);
    expect(fetchPage).not.toHaveBeenCalled();

    await act(() => result.current.loadMore());
    expect(fetchPage).toHaveBeenLastCalledWith(
      "",
      "page-2",
      expect.any(AbortSignal)
    );
    expect(result.current.items.map((item) => item.name)).toEqual([
      "one",
      "two",
    ]);
  });

  test("cancels load more on a new search and cancels on unmount", async () => {
    let resolvePage: (value: { items: { name: string }[] }) => void = () => {};
    const fetchPage = vi
      .fn()
      .mockResolvedValueOnce({
        items: [{ name: "first" }],
        nextPageToken: "next",
      })
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolvePage = resolve;
          })
      )
      .mockResolvedValueOnce({ items: [{ name: "replacement" }] });
    const { result, unmount } = renderHook(() =>
      usePaginatedSelect({ fetchPage })
    );
    await act(() => result.current.search("old"));
    let pending: Promise<void>;
    act(() => {
      pending = result.current.loadMore();
    });
    const signal = fetchPage.mock.calls[1][2] as AbortSignal;
    await act(() => result.current.search("new"));
    expect(signal.aborted).toBe(true);
    await act(async () => {
      resolvePage({ items: [{ name: "stale" }] });
      await pending;
    });
    expect(result.current.items).toEqual([{ name: "replacement" }]);
    const currentSignal = fetchPage.mock.calls[2][2] as AbortSignal;
    unmount();
    expect(currentSignal.aborted).toBe(true);
  });
});
