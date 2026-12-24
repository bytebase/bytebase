import { useCallback, useEffect, useRef, useState } from "react";

export interface SelectPage<T> {
  items: T[];
  nextPageToken?: string;
}

interface UsePaginatedSelectOptions<T> {
  fetchPage: (
    query: string,
    pageToken: string,
    signal: AbortSignal
  ) => Promise<SelectPage<T>>;
  // The first page of the empty query, when the owner has already loaded it.
  // Read once, on mount.
  initialPage?: SelectPage<T>;
}

export function usePaginatedSelect<T extends { name: string }>({
  fetchPage,
  initialPage,
}: UsePaginatedSelectOptions<T>) {
  const [items, setItems] = useState<T[]>(initialPage?.items ?? []);
  const [nextPageToken, setNextPageToken] = useState(
    initialPage?.nextPageToken ?? ""
  );
  const [loadingMore, setLoadingMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<"search" | "more" | null>(null);
  const queryRef = useRef("");
  const requestGenerationRef = useRef(0);
  const controllerRef = useRef<AbortController | null>(null);
  useEffect(() => () => controllerRef.current?.abort(), []);

  const search = useCallback(
    async (query: string) => {
      controllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      const generation = ++requestGenerationRef.current;
      queryRef.current = query;
      setLoading(true);
      setLoadError(null);
      setNextPageToken("");
      setLoadingMore(false);
      try {
        const response = await fetchPage(query, "", controller.signal);
        if (
          controller.signal.aborted ||
          generation !== requestGenerationRef.current
        )
          return;
        setItems(response.items);
        setNextPageToken(response.nextPageToken ?? "");
      } catch {
        if (!controller.signal.aborted) setLoadError("search");
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    },
    [fetchPage]
  );

  const loadMore = useCallback(async () => {
    if (!nextPageToken || loadingMore) return;
    controllerRef.current?.abort();
    const controller = new AbortController();
    controllerRef.current = controller;
    const generation = requestGenerationRef.current;
    setLoadingMore(true);
    setLoadError(null);
    try {
      const response = await fetchPage(
        queryRef.current,
        nextPageToken,
        controller.signal
      );
      if (
        controller.signal.aborted ||
        generation !== requestGenerationRef.current
      )
        return;
      setItems((previous) => {
        const names = new Set(previous.map((item) => item.name));
        return [
          ...previous,
          ...response.items.filter((item) => !names.has(item.name)),
        ];
      });
      setNextPageToken(response.nextPageToken ?? "");
    } catch {
      if (!controller.signal.aborted) setLoadError("more");
    } finally {
      if (
        !controller.signal.aborted &&
        generation === requestGenerationRef.current
      ) {
        setLoadingMore(false);
      }
    }
  }, [fetchPage, loadingMore, nextPageToken]);

  return {
    items,
    search,
    hasMore: Boolean(nextPageToken),
    loading,
    loadError,
    loadingMore,
    loadMore,
  };
}
