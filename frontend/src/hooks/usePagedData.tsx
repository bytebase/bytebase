import { Code, ConnectError } from "@connectrpc/connect";
import { uniqBy } from "lodash-es";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useReducer,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  getPageSizeOptions,
  useSessionPageSize,
} from "@/hooks/useSessionPageSize";
import { pushNotification } from "@/lib/toast";
import {
  deletePagedDataCache,
  invalidatePagedDataCacheScope,
  type PagedDataCacheSnapshot,
  readPagedDataCache,
  writePagedDataCache,
} from "./pagedDataCache";

// ============================================================
// usePagedData hook
// ============================================================

type Reconcile<T> = (rows: T[]) => T[];

export type PagedDataResult<T> = {
  dataList: T[];
  failure?: ListFailure;
  retry: () => void;
  isLoading: boolean;
  isFetchingMore: boolean;
  hasMore: boolean;
  loadMore: () => void;
  refresh: (options?: { reconcile: Reconcile<T> }) => Promise<void>;
  updateCache: (items: T[]) => void;
  removeCache: (item: T) => void;
  pageSize: number;
  pageSizeOptions: number[];
  onPageSizeChange: (size: number) => void;
};

type FetchMode = "refresh" | "append";
export type ListFailure = "initial" | "refresh" | "append" | "denied";
export type PageRequest = {
  pageSize: number;
  pageToken: string;
  signal: AbortSignal;
};

type PagedDataState<T> = {
  cacheKey?: string;
  cacheWriteState: "clean" | "dirty";
  dataList: T[];
  status: "idle" | "loading" | "ready" | "loadingMore";
  failure?: ListFailure;
  hasMore: boolean;
};

type PagedDataAction<T> =
  | {
      type: "restore-cache";
      cacheKey?: string;
      snapshot?: PagedDataCacheSnapshot<T>;
    }
  | {
      type: "fetch-start";
      mode: FetchMode;
      cacheKey?: string;
      reconcile?: Reconcile<T>;
    }
  | {
      type: "fetch-success";
      mode: FetchMode;
      cacheKey?: string;
      list: T[];
      hasMore: boolean;
    }
  | { type: "fetch-error"; mode: FetchMode; denied: boolean }
  | { type: "update-cache"; items: T[] }
  | { type: "remove-cache"; item: T }
  | { type: "cache-persisted"; cacheKey?: string };

const stateFromSnapshot = <T extends { name: string }>(
  cacheKey: string | undefined,
  snapshot?: PagedDataCacheSnapshot<T>
): PagedDataState<T> => ({
  cacheKey,
  cacheWriteState: "clean",
  dataList: snapshot?.dataList ?? [],
  status: snapshot ? "ready" : "idle",
  hasMore: snapshot?.hasMore ?? false,
});

const pagedDataReducer = <T extends { name: string }>(
  state: PagedDataState<T>,
  action: PagedDataAction<T>
): PagedDataState<T> => {
  switch (action.type) {
    case "restore-cache":
      return stateFromSnapshot(action.cacheKey, action.snapshot);
    case "fetch-start":
      return {
        ...state,
        // A failed follow-up read must not undo a confirmed write.
        dataList: action.reconcile
          ? action.reconcile(state.dataList)
          : state.dataList,
        failure: undefined,
        cacheKey: action.cacheKey,
        status: action.mode === "refresh" ? "loading" : "loadingMore",
      };
    case "fetch-success":
      return {
        cacheKey: action.cacheKey,
        cacheWriteState: "dirty",
        // Offset-based pages can overlap when records change between requests.
        dataList:
          action.mode === "refresh"
            ? action.list
            : uniqBy([...state.dataList, ...action.list], "name"),
        status: "ready",
        hasMore: action.hasMore,
      };
    case "fetch-error":
      return {
        ...(action.denied ? stateFromSnapshot<T>(state.cacheKey) : state),
        failure: action.denied
          ? "denied"
          : action.mode === "append"
            ? "append"
            : state.dataList.length
              ? "refresh"
              : "initial",
        cacheWriteState: "clean",
        status: "ready",
      };
    case "update-cache": {
      const dataList = [...state.dataList];
      for (const item of action.items) {
        const index = dataList.findIndex((data) => data.name === item.name);
        if (index >= 0) {
          dataList[index] = item;
        } else {
          dataList.push(item);
        }
      }
      return {
        ...state,
        cacheWriteState: "dirty",
        dataList,
      };
    }
    case "remove-cache":
      return {
        ...state,
        cacheWriteState: "dirty",
        dataList: state.dataList.filter(
          (data) => data.name !== action.item.name
        ),
      };
    case "cache-persisted":
      return action.cacheKey === state.cacheKey
        ? { ...state, cacheWriteState: "clean" }
        : state;
  }
};

export function usePagedData<T extends { name: string }>({
  sessionKey,
  cacheKey,
  cacheScope,
  cacheRestoreToken,
  fetchList,
  loadMoreErrorMessage,
  enabled = true,
}: {
  sessionKey: string;
  cacheKey?: string;
  cacheScope?: string;
  cacheRestoreToken?: string;
  loadMoreErrorMessage?: string;
  fetchList: (
    params: PageRequest
  ) => Promise<{ list: T[]; nextPageToken?: string }>;
  enabled?: boolean;
}): PagedDataResult<T> {
  const [pageSize, setPageSize] = useSessionPageSize(sessionKey);
  const pageSizeOptions = getPageSizeOptions();

  const resolvedCacheKey = cacheKey
    ? `${cacheKey}:page-size=${pageSize}`
    : undefined;
  const [initialCache] = useState(() => {
    const snapshot = cacheRestoreToken
      ? readPagedDataCache<T>(resolvedCacheKey)
      : undefined;
    return {
      key: resolvedCacheKey,
      cacheRestoreToken,
      snapshot,
    };
  });
  const [state, dispatch] = useReducer(
    pagedDataReducer<T>,
    initialCache,
    ({ key, snapshot }) => stateFromSnapshot(key, snapshot)
  );

  const abortRef = useRef<AbortController | null>(null);
  const fetchIdRef = useRef(0);
  const nextPageTokenRef = useRef(initialCache.snapshot?.nextPageToken ?? "");
  const activeCacheKeyRef = useRef(initialCache.key);
  const activeCacheRestoreTokenRef = useRef(initialCache.cacheRestoreToken);
  const consumedCacheRestoreTokenRef = useRef(initialCache.cacheRestoreToken);
  const skipNextFetchRef = useRef(Boolean(initialCache.snapshot));
  const activeFetch = useRef(fetchList);
  const activeSize = useRef(pageSize);

  const doFetch = useCallback(
    async (isRefresh: boolean, reconcile?: Reconcile<T>) => {
      if (
        !enabled ||
        activeFetch.current !== fetchList ||
        activeSize.current !== pageSize
      )
        return;
      const currentFetchId = ++fetchIdRef.current;
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;

      const mode: FetchMode = isRefresh ? "refresh" : "append";
      const activeCacheKey = activeCacheKeyRef.current;
      dispatch({
        type: "fetch-start",
        mode,
        cacheKey: activeCacheKey,
        reconcile,
      });

      try {
        const token = isRefresh ? "" : nextPageTokenRef.current;
        const result = await fetchList({
          pageSize,
          pageToken: token,
          signal: controller.signal,
        });
        if (controller.signal.aborted || currentFetchId !== fetchIdRef.current)
          return;
        nextPageTokenRef.current = result.nextPageToken ?? "";
        dispatch({
          type: "fetch-success",
          mode,
          cacheKey: activeCacheKey,
          list: result.list,
          hasMore: Boolean(result.nextPageToken),
        });
      } catch (e) {
        if (controller.signal.aborted || currentFetchId !== fetchIdRef.current)
          return;
        const denied =
          e instanceof ConnectError &&
          (e.code === Code.PermissionDenied || e.code === Code.Unauthenticated);
        if (denied) {
          nextPageTokenRef.current = "";
          deletePagedDataCache(activeCacheKey);
          if (cacheScope) invalidatePagedDataCacheScope(cacheScope);
        } else if (mode === "append" && loadMoreErrorMessage) {
          pushNotification({
            module: "bytebase",
            style: "CRITICAL",
            title: loadMoreErrorMessage,
          });
        }
        dispatch({ type: "fetch-error", mode, denied });
      }
    },
    [enabled, fetchList, pageSize, cacheScope, loadMoreErrorMessage]
  );

  const loadMore = useCallback(() => {
    if (nextPageTokenRef.current && state.hasMore && state.status === "ready") {
      doFetch(false);
    }
  }, [doFetch, state.hasMore, state.status]);

  const refresh = useCallback(
    (options?: { reconcile: Reconcile<T> }) => {
      deletePagedDataCache(resolvedCacheKey);
      return doFetch(true, options?.reconcile);
    },
    [doFetch, resolvedCacheKey]
  );

  const updateCache = useCallback((items: T[]) => {
    dispatch({ type: "update-cache", items });
  }, []);

  const removeCache = useCallback((item: T) => {
    dispatch({ type: "remove-cache", item });
  }, []);

  useLayoutEffect(() => {
    // Uncached lists express a new query through their memoized fetch callback.
    const queryChanged =
      activeSize.current !== pageSize ||
      (!resolvedCacheKey && activeFetch.current !== fetchList);
    activeSize.current = pageSize;
    activeFetch.current = fetchList;
    if (
      !queryChanged &&
      activeCacheKeyRef.current === resolvedCacheKey &&
      activeCacheRestoreTokenRef.current === cacheRestoreToken
    ) {
      return;
    }
    fetchIdRef.current++;
    abortRef.current?.abort();
    activeCacheKeyRef.current = resolvedCacheKey;
    activeCacheRestoreTokenRef.current = cacheRestoreToken;

    const shouldRestore =
      cacheRestoreToken !== undefined &&
      consumedCacheRestoreTokenRef.current !== cacheRestoreToken;
    consumedCacheRestoreTokenRef.current = cacheRestoreToken;
    const snapshot = shouldRestore
      ? readPagedDataCache<T>(resolvedCacheKey)
      : undefined;
    nextPageTokenRef.current = snapshot?.nextPageToken ?? "";
    skipNextFetchRef.current = Boolean(snapshot);
    dispatch({
      type: "restore-cache",
      cacheKey: resolvedCacheKey,
      snapshot,
    });
  }, [cacheRestoreToken, resolvedCacheKey, pageSize, fetchList]);

  useEffect(() => {
    if (
      !state.cacheKey ||
      state.cacheWriteState !== "dirty" ||
      state.status !== "ready" ||
      state.cacheKey !== resolvedCacheKey
    ) {
      return;
    }
    writePagedDataCache(
      state.cacheKey,
      {
        dataList: state.dataList,
        hasMore: state.hasMore,
        nextPageToken: nextPageTokenRef.current,
      },
      cacheScope
    );
    dispatch({ type: "cache-persisted", cacheKey: state.cacheKey });
  }, [cacheScope, resolvedCacheKey, state]);

  // Fetch on mount and when fetchList/pageSize changes (handles search text reactivity)
  useEffect(() => {
    if (!enabled) return;
    if (skipNextFetchRef.current) {
      // Keep the guard through React Strict Mode's immediate effect replay.
      const timer = window.setTimeout(() => {
        skipNextFetchRef.current = false;
      });
      return () => {
        window.clearTimeout(timer);
        abortRef.current?.abort();
      };
    }
    doFetch(true);
    return () => abortRef.current?.abort();
  }, [cacheRestoreToken, doFetch, enabled, resolvedCacheKey]);

  return {
    dataList: state.dataList,
    failure: state.failure,
    retry: state.failure === "append" ? loadMore : refresh,
    isLoading:
      enabled && (state.status === "idle" || state.status === "loading"),
    isFetchingMore: state.status === "loadingMore",
    hasMore: state.hasMore,
    loadMore,
    refresh,
    updateCache,
    removeCache,
    pageSize,
    pageSizeOptions,
    onPageSizeChange: setPageSize,
  };
}

// ============================================================
// PagedTableFooter
// ============================================================

export function PagedTableFooter({
  pageSize,
  pageSizeOptions,
  onPageSizeChange,
  hasMore,
  isFetchingMore,
  onLoadMore,
}: {
  pageSize: number;
  pageSizeOptions: number[];
  onPageSizeChange: (size: number) => void;
  hasMore: boolean;
  isFetchingMore: boolean;
  onLoadMore: () => void;
}) {
  const { t } = useTranslation();

  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <div className="flex items-center gap-x-2">
        <span className="text-sm text-control-light">
          {t("common.rows-per-page")}
        </span>
        <Select
          value={String(pageSize)}
          onValueChange={(value) => onPageSizeChange(Number(value))}
        >
          <SelectTrigger
            size="sm"
            className="min-w-[5rem] text-control"
            aria-label={t("common.rows-per-page")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {pageSizeOptions.map((opt) => (
              <SelectItem key={opt} value={String(opt)}>
                {opt}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {hasMore && (
        <Button
          appearance="secondary"
          size="sm"
          aria-busy={isFetchingMore}
          disabled={isFetchingMore}
          onClick={onLoadMore}
        >
          <span className="grid text-control-light">
            <span
              className="col-start-1 row-start-1 aria-hidden:invisible"
              aria-hidden={isFetchingMore}
            >
              {t("common.load-more")}
            </span>
            <span
              className="col-start-1 row-start-1 aria-hidden:invisible"
              aria-hidden={!isFetchingMore}
            >
              {t("common.loading")}
            </span>
          </span>
        </Button>
      )}
    </div>
  );
}
