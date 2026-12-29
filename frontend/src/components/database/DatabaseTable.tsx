import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { useListScrollRestorationLoadMore } from "@/app/router/NavigationScrollRestoration";
import { ListResults } from "@/components/ListFeedback";
import {
  PagedTableFooter,
  type PageRequest,
  usePagedData,
} from "@/hooks/usePagedData";
import type { DatabaseFilter } from "@/lib/databaseFilter";
import { useAppStore } from "@/stores/app";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { autoDatabaseRoute } from "@/utils";
import {
  type DatabaseTableMode,
  type DatabaseTableSort,
  DatabaseTableView,
} from "./DatabaseTableView";

export interface DatabaseTableProps {
  filter: DatabaseFilter;
  parent?: string;
  mode?: DatabaseTableMode;
  /** Row click selects instead of navigating to the database page. */
  selectOnRowClick?: boolean;
  onOpenDatabase?: () => void;
  selectedNames?: Set<string>;
  onSelectedNamesChange?: (names: Set<string>) => void;
  /**
   * Fires when the visible-page database list changes. Lets a caller
   * compute "all selected on this page" for an external selection toolbar.
   *
   * Pass a stable callback reference (e.g. `setVisibleDatabases` directly,
   * not `(d) => setVisibleDatabases(d)` inline) — the effect that fires
   * this depends on the function identity, so an inline arrow recreates
   * it every render and re-fires the effect on every parent re-render.
   */
  onDatabasesChange?: (databases: Database[]) => void;
  onLoadingChange?: (loading: boolean) => void;
  refreshToken?: number;
  onUnavailableChange?: (unavailable: boolean) => void;
  emptyPlaceholder?: React.ReactNode;
  selectionColumnIntroTarget?: string;
}

function databaseFilterKey(filter: DatabaseFilter | string | undefined) {
  if (!filter) return "";
  if (typeof filter === "string") return filter;
  return JSON.stringify({
    project: filter.project ?? "",
    instance: filter.instance ?? "",
    environment: filter.environment ?? "",
    query: filter.query ?? "",
    showDeleted: filter.showDeleted ?? false,
    excludeUnassigned: filter.excludeUnassigned ?? false,
    labels: filter.labels ?? [],
    engines: filter.engines ?? [],
    excludeEngines: filter.excludeEngines ?? [],
    table: filter.table ?? "",
  });
}

/**
 * Server-fetching wrapper around `DatabaseTableView`. Owns paging,
 * filter, sort, and the workspace-resource scope; renders the pure view
 * for layout. Used by settings/project pages that don't already have a
 * pre-fetched database list — callers that do should compose
 * `DatabaseTableView` directly.
 */
export function DatabaseTable({
  filter,
  parent,
  mode = "ALL",
  selectOnRowClick = false,
  onOpenDatabase,
  selectedNames,
  onSelectedNamesChange,
  onDatabasesChange,
  onLoadingChange,
  onUnavailableChange,
  refreshToken,
  emptyPlaceholder,
  selectionColumnIntroTarget,
}: DatabaseTableProps) {
  const { t } = useTranslation();
  const [sort, setSort] = useState<DatabaseTableSort | null>(null);
  const orderBy = sort ? `${sort.key} ${sort.order}` : "";
  const filterRef = useRef(filter);
  filterRef.current = filter;
  const filterKey = useMemo(() => databaseFilterKey(filter), [filter]);

  const workspaceResourceName = useAppStore((s) => s.workspaceResourceName());

  const label = t("common.databases");
  const fetchList = useCallback(
    async ({ pageToken, pageSize }: PageRequest) => {
      const { databases, nextPageToken } = await useAppStore
        .getState()
        .fetchDatabases({
          pageToken,
          pageSize,
          parent: parent || workspaceResourceName,
          filter: filterRef.current,
          orderBy,
          skipCacheRemoval: !!pageToken,
          report: { byCaller: true },
        });
      return { list: databases, nextPageToken };
    },
    [filterKey, orderBy, parent, workspaceResourceName]
  );
  const {
    dataList: databases,
    isLoading: loading,
    failure,
    retry,
    refresh,
    hasMore,
    isFetchingMore,
    loadMore,
    pageSize,
    pageSizeOptions,
    onPageSizeChange,
  } = usePagedData({
    sessionKey: "bb.databases-table",
    fetchList,
    loadMoreErrorMessage: t("list.append-failed", { resource: label }),
  });
  const unavailable = failure === "initial" || failure === "denied";
  useEffect(() => {
    onUnavailableChange?.(unavailable);
    if (
      unavailable &&
      selectedNames?.size &&
      (!selectOnRowClick || failure === "denied")
    ) {
      onSelectedNamesChange?.(new Set());
    }
  }, [
    unavailable,
    failure,
    selectedNames,
    selectOnRowClick,
    onSelectedNamesChange,
    onUnavailableChange,
  ]);

  // Support external refresh trigger
  const prevRefreshToken = useRef(refreshToken);
  useEffect(() => {
    if (
      refreshToken !== undefined &&
      refreshToken !== prevRefreshToken.current
    ) {
      prevRefreshToken.current = refreshToken;
      void refresh();
    }
  }, [refreshToken, refresh]);

  useListScrollRestorationLoadMore({
    dataList: databases,
    hasMore: !selectOnRowClick && hasMore && !failure,
    isFetchingMore,
    isLoading: loading,
    loadMore,
  });

  // Notify caller whenever the visible-page database list changes.
  useEffect(() => {
    onDatabasesChange?.(databases);
  }, [databases, onDatabasesChange]);
  useEffect(() => {
    onLoadingChange?.(loading);
  }, [loading, onLoadingChange]);

  const handleRowClick = useCallback(
    (db: Database, e: React.MouseEvent) => {
      const url = router.resolve(autoDatabaseRoute(db)).fullPath;
      if (e.ctrlKey || e.metaKey) {
        window.open(url, "_blank");
      } else {
        onOpenDatabase?.();
        router.push(url);
      }
    },
    [onOpenDatabase]
  );

  return (
    <ListResults resource={{ label }} failure={failure} onRetry={retry}>
      <DatabaseTableView
        databases={databases}
        mode={mode}
        loading={loading}
        emptyPlaceholder={
          !loading && databases.length === 0 && !hasMore
            ? emptyPlaceholder
            : undefined
        }
        selectedNames={selectedNames}
        onSelectedNamesChange={onSelectedNamesChange}
        sort={sort}
        onSortChange={setSort}
        onRowClick={selectOnRowClick ? undefined : handleRowClick}
        selectOnRowClick={selectOnRowClick}
        selectionColumnIntroTarget={selectionColumnIntroTarget}
      />
      <div className="mt-4 mx-2">
        <PagedTableFooter
          pageSize={pageSize}
          pageSizeOptions={pageSizeOptions}
          onPageSizeChange={onPageSizeChange}
          hasMore={hasMore}
          isFetchingMore={isFetchingMore}
          onLoadMore={loadMore}
        />
      </div>
    </ListResults>
  );
}
