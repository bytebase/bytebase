import { Copy, Link2, Loader2, X } from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { SQL_EDITOR_QUERY_HISTORY_MODULE } from "@/app/router/handles";
import { HighlightLabelText } from "@/components/HighlightLabelText";
import { HumanizeTs } from "@/components/HumanizeTs";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { Tooltip } from "@/components/ui/tooltip";
import { writeTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import {
  type SQLEditorEvents,
  sqlEditorEvents,
} from "@/modules/sql-editor/model/events";
import type { QueryHistoryFilter } from "@/modules/sql-editor/store";
import {
  selectQueryHistoryEntry,
  useSQLEditorStore,
} from "@/modules/sql-editor/store";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import { getTimeForPbTimestampProtoEs } from "@/types";
import type { QueryHistory } from "@/types/proto-es/v1/query_history_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";
import { extractProjectResourceName, extractQueryHistoryUID } from "@/utils";
import { queryHistoryTabTitle } from "@/utils/v1/queryHistory";
import { HistorySearchInput } from "./HistorySearchInput";

/**
 * Displays the query history list with search, copy, and click-to-append features.
 */
export function HistoryPane() {
  const { t } = useTranslation();

  const fetchQueryHistoryList = useSQLEditorStore(
    (s) => s.fetchQueryHistoryList
  );
  const resetPageToken = useSQLEditorStore((s) => s.resetPageToken);
  const mergeLatest = useSQLEditorStore((s) => s.mergeLatest);
  const workspaceExternalURL = useAppStore((s) => s.serverInfo?.externalUrl);
  const linkedQueryHistory = useSQLEditorStore((s) => s.linkedQueryHistory);
  const linkedQueryHistoryTabId = useSQLEditorStore(
    (s) => s.linkedQueryHistoryTabId
  );
  const setLinkedQueryHistory = useSQLEditorStore(
    (s) => s.setLinkedQueryHistory
  );
  const currentTabId = useSQLEditorTabState((s) => s.currentTabId);

  const [searchText, setSearchText] = useState("");
  const [loadingQuery, setLoadingQuery] = useState<QueryHistoryFilter>();
  const latestRequestRef = useRef(0);
  const [, bumpRefresh] = useReducer((c: number) => c + 1, 0);

  const currentTabDatabase = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.database
  );
  const project = useSQLEditorEditorState((s) => s.project);

  const historyQuery = useMemo<QueryHistoryFilter>(
    () => ({
      database: currentTabDatabase,
      project: project,
      statement: searchText,
    }),
    [currentTabDatabase, project, searchText]
  );

  const historyData = useSQLEditorStore(selectQueryHistoryEntry(historyQuery));
  const loading = loadingQuery === historyQuery;

  const fetchHistory = useCallback(async () => {
    const requestId = ++latestRequestRef.current;
    setLoadingQuery(historyQuery);
    try {
      await fetchQueryHistoryList(historyQuery);
    } finally {
      if (latestRequestRef.current === requestId) setLoadingQuery(undefined);
    }
  }, [fetchQueryHistoryList, historyQuery]);

  useEffect(
    () => () => {
      latestRequestRef.current++;
    },
    []
  );

  // SearchInput already debounces statement updates; scope changes load immediately.
  useEffect(() => {
    if (historyData.queryHistories.length === 0) {
      void fetchHistory();
    }
  }, [fetchHistory, historyData.queryHistories.length]);

  // Executors refresh only the unfiltered cache. Refresh the active search
  // separately so its matches stay current without discarding loaded pages.
  useEffect(() => {
    const refreshHistory = async ({
      data: { database, project },
    }: {
      data: SQLEditorEvents["query-executed"];
    }) => {
      if (
        project !== historyQuery.project ||
        (isValidDatabaseName(historyQuery.database) &&
          database !== historyQuery.database)
      ) {
        return;
      }
      if (historyQuery.statement) {
        await mergeLatest(historyQuery).catch(() => undefined);
      }
      bumpRefresh();
    };
    sqlEditorEvents.on("query-executed", refreshHistory);
    return () => {
      sqlEditorEvents.off("query-executed", refreshHistory);
    };
  }, [historyQuery, mergeLatest]);

  const onSearchUpdate = useCallback(
    (next: string) => {
      if (next === searchText) return;
      resetPageToken({ ...historyQuery, statement: next });
      setSearchText(next);
    },
    [resetPageToken, historyQuery, searchText]
  );

  const handleHistoryClick = async (history: QueryHistory) => {
    const { statement } = history;
    const tabsState = getSQLEditorTabsState();
    if (tabsState.tabsById.get(tabsState.currentTabId)) {
      await sqlEditorEvents.emit("append-editor-content", {
        content: statement,
        select: true,
      });
    } else {
      tabsState.addTab(
        {
          title: queryHistoryTabTitle(history),
          statement,
        },
        /* beside */ true
      );
    }
  };

  // Builds a shareable deep link to a query history. Opening it loads the
  // statement into a new draft tab — see `SQLEditorRouteShell`.
  const buildHistoryLink = (history: QueryHistory) => {
    const route = router.resolve({
      name: SQL_EDITOR_QUERY_HISTORY_MODULE,
      params: {
        project: extractProjectResourceName(history.name),
        queryHistory: extractQueryHistoryUID(history.name),
      },
    });
    return new URL(
      route.href,
      workspaceExternalURL || globalThis.location.origin
    ).href;
  };

  const handleCopy = async (content: string, notification: string) => {
    if (await writeTextToClipboard(content)) {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "SUCCESS",
        title: notification,
      });
    } else {
      // clipboard not available
    }
  };

  // Only surface the "Opened from link" section while its own draft tab is
  // active — switching to another tab hides it (it reappears on switching back).
  const showLinkedHistory =
    !!linkedQueryHistory && currentTabId === linkedQueryHistoryTabId;

  // When shown, the linked history must not also repeat in the recent list.
  const recentHistories = historyData.queryHistories.filter(
    (h) => !(showLinkedHistory && h.name === linkedQueryHistory?.name)
  );

  // Highlight each whitespace-separated search term independently, so matches
  // show even when the stored statement differs in whitespace/case from the
  // query — mirroring the server's normalized, case-insensitive search.
  const searchKeywords = useMemo(
    () => searchText.trim().split(/\s+/).filter(Boolean),
    [searchText]
  );

  const renderHistoryRow = (history: QueryHistory, highlighted = false) => (
    <div
      key={history.name}
      data-history-row
      className={cn(
        "w-full p-2 gap-y-1 flex flex-col justify-start items-start cursor-pointer",
        highlighted ? "bg-accent/10" : "border-b hover:bg-control-bg"
      )}
      onClick={() => {
        void handleHistoryClick(history);
      }}
    >
      <div className="w-full flex flex-row justify-between items-center">
        <div className="flex items-start gap-x-1">
          <HumanizeTs
            className="text-xs text-control-placeholder"
            mode="compact"
            tsMs={getTimeForPbTimestampProtoEs(history.createTime)}
          />
        </div>
        <div className="flex items-center gap-x-1">
          <Tooltip
            content={t("sql-editor.copy-history-link")}
            render={
              <IconButton
                icon={Link2}
                size="xs"
                className="hover:bg-control-bg-hover"
                data-copy-link-btn
                onClick={(e) => {
                  e.stopPropagation();
                  void handleCopy(
                    buildHistoryLink(history),
                    t("sql-editor.url-copied-to-clipboard")
                  );
                }}
                aria-label={t("sql-editor.copy-history-link")}
              />
            }
          >
            {null}
          </Tooltip>
          <Tooltip
            content={t("common.copy-sql")}
            render={
              <IconButton
                icon={Copy}
                size="xs"
                className="hover:bg-control-bg-hover"
                data-copy-btn
                onClick={(e) => {
                  e.stopPropagation();
                  void handleCopy(history.statement, t("common.copied"));
                }}
                aria-label={t("common.copy-sql")}
              />
            }
          >
            {null}
          </Tooltip>
        </div>
      </div>
      <HighlightLabelText
        text={history.statement}
        keyword={searchKeywords}
        className="max-w-full text-xs wrap-break-word font-mono line-clamp-3"
      />
    </div>
  );

  return (
    <div className="relative w-full h-full flex flex-col justify-start items-start">
      <div className="w-full px-1">
        <HistorySearchInput
          value={searchText}
          onChange={onSearchUpdate}
          placeholder={t("sql-editor.search-history-by-statement")}
        />
      </div>

      <div className="w-full flex flex-col justify-start items-start overflow-y-auto">
        {showLinkedHistory && linkedQueryHistory && (
          <section className="w-full" data-linked-history>
            <div className="w-full flex items-center justify-between px-2 py-1.5 bg-accent/20">
              <div className="flex items-center gap-x-1.5 text-accent">
                <Link2 className="size-3.5" />
                <span className="text-xs font-semibold uppercase tracking-wide">
                  {t("sql-editor.opened-from-link")}
                </span>
              </div>
              <Button
                appearance="secondary"
                size="xs"
                className="w-6 p-0 text-accent hover:bg-accent/10 hover:text-accent"
                data-dismiss-linked-history
                onClick={() => setLinkedQueryHistory(undefined)}
                aria-label={t("common.close")}
              >
                <X className="size-3.5" />
              </Button>
            </div>
            {renderHistoryRow(linkedQueryHistory, /* highlighted */ true)}
          </section>
        )}

        {showLinkedHistory && recentHistories.length > 0 && (
          <div className="w-full flex items-center px-2 py-1.5 bg-control-bg">
            <span className="text-xs font-semibold uppercase tracking-wide text-control-placeholder">
              {t("sql-editor.recent")}
            </span>
          </div>
        )}

        {recentHistories.map((history) => renderHistoryRow(history))}

        {historyData.nextPageToken && (
          <div className="w-full flex flex-col items-center my-2">
            <Button
              appearance="secondary"
              size="sm"
              disabled={loading}
              onClick={() => void fetchHistory()}
            >
              {loading && <Loader2 className="size-4 mr-1 animate-spin" />}
              <span className="textinfolabel">{t("common.load-more")}</span>
            </Button>
          </div>
        )}
      </div>

      {recentHistories.length === 0 &&
        !showLinkedHistory &&
        (loading ? (
          <div className="absolute inset-0 flex items-center justify-center bg-background/75">
            <Loader2 className="size-6 animate-spin text-accent" />
          </div>
        ) : (
          <div className="w-full flex items-center justify-center py-8 textinfolabel">
            {t("sql-editor.no-history-found")}
          </div>
        ))}
    </div>
  );
}
