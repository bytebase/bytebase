import { create } from "@bufbuild/protobuf";
import dayjs from "dayjs";
import { head } from "lodash-es";
import { CircleAlert, Eye, EyeOff, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseTargetDisplay } from "@/components/DatabaseTargetDisplay";
import {
  DataExportButton,
  type DataExportRequest,
  type DownloadContent,
} from "@/components/DataExportButton";
import { DatabaseTableView } from "@/components/database";
import {
  type SharePointExportResult,
  toExportedSharePointResult,
  toFailedSharePointExport,
  toNotStartedSharePointExport,
} from "@/components/SharePointExportResultDialog";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import { runWithConcurrency } from "@/lib/concurrency";
import { cn } from "@/lib/utils";
import { RequestExportButton } from "@/modules/sql-editor/components/RequestExportButton";
import { sharePointExportDatabaseLabel } from "@/modules/sql-editor/components/sharePointExportLabel";
import { useExportDestination } from "@/modules/sql-editor/components/useExportDestination";
import { useExportGrantBypass } from "@/modules/sql-editor/components/useExportGrantBypass";
import {
  useSQLEditorDatabasesWithExport,
  useSQLEditorQueryDataPolicy,
} from "@/modules/sql-editor/hooks/useSQLEditorState";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useCurrentSQLEditorTab,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import { ExportDestination, ExportFormat } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { ExportRequestSchema } from "@/types/proto-es/v1/sql_service_pb";
import type { SQLEditorDatabaseQueryContext } from "@/types/sqlEditor/tab";
import { DEFAULT_ENVIRONMENT_COLOR } from "@/types/v1/environment";
import {
  extractDatabaseResourceName,
  getDatabaseEnvironment,
  hexToRgb,
} from "@/utils";
import { ExportGrantLookupStatus } from "../ExportGrantLookupStatus";
import { TabContextMenu } from "./ContextMenu";
import { type CloseTabAction, resultTabEvents } from "./resultTabContext";

const MAX_EXPORT = 20;
// Browsers allow about six connections per origin over HTTP/1.1, so four
// leaves room for the SQL Editor's other requests. Each running export also
// holds its whole result in server memory.
const EXPORT_CONCURRENCY = 4;

type Props = {
  readonly selectedDatabase: Database | undefined;
  readonly onSelectedDatabaseChange: (db: Database | undefined) => void;
};

type BatchQueryItem = {
  database: Database;
  context: SQLEditorDatabaseQueryContext | undefined;
};

type DatabaseExportResult =
  | { download: DownloadContent }
  | { sharepoint: SharePointExportResult };

const isEmptyQueryItem = (item: BatchQueryItem) => {
  if (!item.context) return true;
  if (item.context.resultSet?.error) return false;
  if (item.context.status !== "DONE") return false;
  return (
    item.context.resultSet?.results.every(
      (result) => result.rows.length === 0
    ) ?? true
  );
};

const isDatabaseQueryFailed = (item: BatchQueryItem) =>
  Boolean(
    item.context?.resultSet?.error ||
      item.context?.resultSet?.results.find((result) => result.error)
  );

/**
 * Renders the batch-query tab strip above the result panel: one tab per
 * queried database, with environment-tinted backgrounds, an empty-results
 * toggle, a batch-export drawer, and a right-click context menu (close /
 * close others / close to right / close all).
 */
export function BatchQuerySelect({
  selectedDatabase,
  onSelectedDatabaseChange,
}: Props) {
  const { t } = useTranslation();
  const getDatabaseByName = useAppStore((s) => s.getDatabaseByName);
  const exportData = useAppStore((s) => s.exportData);
  const currentTab = useCurrentSQLEditorTab();
  const project = useSQLEditorEditorState((s) => s.project);
  const queryDataPolicy = useSQLEditorQueryDataPolicy(project);
  const exportDestination = useExportDestination(project);

  const [showEmpty, setShowEmpty] = useState(true);
  const [selectedDatabaseNames, setSelectedDatabaseNames] = useState<
    Set<string>
  >(new Set());

  // Subscribe to the current tab's `databaseQueryContexts` Map. Immer
  // produces a fresh Map (and inner arrays) on every mutation, so the
  // selector re-runs whenever `preExecute` adds a context or `runQuery`
  // flips a status / writes a resultSet.
  const databaseQueryContexts = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.databaseQueryContexts
  );

  const queriedDatabaseNames = useMemo(
    () => Array.from(databaseQueryContexts?.keys() || []),
    [databaseQueryContexts]
  );

  const contextsByDatabase = useMemo(() => {
    const map = new Map<string, SQLEditorDatabaseQueryContext | undefined>();
    if (!databaseQueryContexts) return map;
    for (const name of databaseQueryContexts.keys()) {
      map.set(name, head(databaseQueryContexts.get(name)));
    }
    return map;
  }, [databaseQueryContexts]);

  const items = useMemo<BatchQueryItem[]>(() => {
    return queriedDatabaseNames.map((name) => ({
      database: getDatabaseByName(name),
      context: contextsByDatabase.get(name),
    }));
  }, [queriedDatabaseNames, contextsByDatabase, getDatabaseByName]);

  const showEmptySwitch = useMemo(
    () => items.length > 1 && items.some((item) => isEmptyQueryItem(item)),
    [items]
  );

  const filteredItems = useMemo(() => {
    if (showEmpty || !showEmptySwitch) return items;
    return items.filter((item) => !isEmptyQueryItem(item));
  }, [items, showEmpty, showEmptySwitch]);

  // Auto-select a proper database when the items list changes.
  useEffect(() => {
    if (
      !selectedDatabase ||
      !filteredItems.find((item) => item.database === selectedDatabase)
    ) {
      onSelectedDatabaseChange(head(filteredItems)?.database);
    }
  }, [filteredItems, selectedDatabase, onSelectedDatabaseChange]);

  const supportFormats = useMemo(
    () => [
      ExportFormat.CSV,
      ExportFormat.JSON,
      ExportFormat.SQL,
      ExportFormat.XLSX,
    ],
    []
  );

  // The batch was run from a single user-typed statement against many
  // databases — pull it from any one context (they all carry the same
  // params.statement). Used as the request-export drawer seed when the
  // user lacks bb.sql.export.
  const batchStatement = useMemo(() => {
    for (const context of contextsByDatabase.values()) {
      if (context?.params.statement) return context.params.statement;
    }
    return "";
  }, [contextsByDatabase]);

  const queriedDatabases = useMemo(
    () => items.map((item) => item.database),
    [items]
  );
  const databasesWithExport = useSQLEditorDatabasesWithExport(queriedDatabases);

  // Per-DB grant lookup for the queried DBs without bb.sql.export from a
  // role. The hook reports which of them are covered by an active export
  // grant (matched) and which are not (unmatched). Both lists feed the
  // partial-coverage UX: Export operates on the authorized set only,
  // Request Export pre-seeds the unmatched set.
  const grantTargets = queriedDatabaseNames.flatMap((database) => {
    if (databasesWithExport.has(database)) return [];
    const params = contextsByDatabase.get(database)?.params;
    return params?.statement
      ? [
          {
            database,
            statement: params.statement,
            schema: params.connection.schema ?? "",
            container: params.connection.table ?? "",
          },
        ]
      : [];
  });
  const {
    matchedDatabases,
    unmatchedDatabases,
    tooltip: exportTooltip,
    loading: grantLoading,
    failedDatabases,
    retry,
  } = useExportGrantBypass({
    enabled: grantTargets.length > 0,
    project,
    targets: grantTargets,
  });

  // A queried DB is authorized by bb.sql.export from a role or by a
  // matching grant. The Export drawer's `DatabaseTableView` is filtered
  // to this list so users can't physically pick an unauthorized DB —
  // eliminating the partial-failure toast storm.
  const exportableDatabaseNames = useMemo(
    () =>
      queriedDatabaseNames.filter(
        (name) =>
          databasesWithExport.has(name) || matchedDatabases.includes(name)
      ),
    [queriedDatabaseNames, databasesWithExport, matchedDatabases]
  );
  const exportableDatabaseList = useMemo(
    () => exportableDatabaseNames.map((name) => getDatabaseByName(name)),
    [exportableDatabaseNames, getDatabaseByName]
  );
  const hasDestination = exportDestination.destinations.length > 0;
  // With no destination offered, Export stays visible but disabled.
  const showExport = exportableDatabaseNames.length > 0;
  // Visible alongside Export in the partial-coverage case (e.g. 2 of 5
  // covered) so users can request grants for the missing ones without
  // losing the immediate export of the covered set. A grant never adds a
  // destination, so this hides when no destination is offered.
  const showRequestExport = hasDestination && unmatchedDatabases.length > 0;
  // Partial-coverage flag: some matched, some not. Drives the Export
  // button label change from "Batch export" to "Partial batch export"
  // so the user knows up-front the action operates on a strict subset.
  const isPartialExport =
    showExport && exportableDatabaseNames.length < queriedDatabaseNames.length;

  const handleCloseSingleResultView = (item: BatchQueryItem) => {
    const contexts = currentTab?.databaseQueryContexts?.get(item.database.name);
    if (!contexts) return;
    for (const context of contexts) {
      context.abortController?.abort();
    }
    getSQLEditorTabsState().deleteDatabaseQueryContext(item.database.name);
  };

  // Subscribe to context-menu close-tab events.
  useEffect(() => {
    const unsubscribe = resultTabEvents.on(
      "close-tab",
      ({
        data: { index, action },
      }: {
        data: { index: number; action: CloseTabAction };
      }) => {
        const max = items.length - 1;
        switch (action) {
          case "CLOSE":
            handleCloseSingleResultView(items[index]);
            return;
          case "CLOSE_OTHERS":
            for (let i = max; i > index; i--) {
              handleCloseSingleResultView(items[i]);
            }
            for (let i = index - 1; i >= 0; i--) {
              handleCloseSingleResultView(items[i]);
            }
            return;
          case "CLOSE_TO_THE_RIGHT":
            for (let i = max; i > index; i--) {
              handleCloseSingleResultView(items[i]);
            }
            return;
          case "CLOSE_ALL":
            for (let i = max; i >= 0; i--) {
              handleCloseSingleResultView(items[i]);
            }
            return;
        }
      }
    );
    return () => {
      unsubscribe();
    };
    // `tab` reactivity is captured by `items`; including it explicitly
    // re-creates the listener on every reactive tick.
  }, [items]);

  const validateExport = () =>
    selectedDatabaseNames.size > 0 && selectedDatabaseNames.size <= MAX_EXPORT;

  const handleExport = ({
    options,
    databases,
    resolve,
    signal,
    onProgress,
  }: DataExportRequest) => {
    void (async () => {
      // === Prod path: per-database backend Export RPC ===
      const toSharePoint = options.destination === ExportDestination.SHAREPOINT;
      const tabsState = getSQLEditorTabsState();
      const tab = tabsState.tabsById.get(tabsState.currentTabId);
      // Defensive intersect — the drawer already filters to authorized
      // DBs, but if a stale name lingers in `selectedDatabaseNames` we skip it here rather
      // than firing a doomed backend call.
      const exportableSet = new Set(exportableDatabaseNames);
      const targets = (databases ?? Array.from(selectedDatabaseNames)).filter(
        (name) => exportableSet.has(name)
      );
      const exportDatabase = async (
        databaseName: string
      ): Promise<DatabaseExportResult | undefined> => {
        const database = getDatabaseByName(databaseName);
        const { databaseName: shortName } = extractDatabaseResourceName(
          database.name
        );
        const target = {
          name: databaseName,
          label: sharePointExportDatabaseLabel(database),
        };
        const context = head(tab?.databaseQueryContexts?.get(databaseName));
        if (!context) return undefined;
        try {
          const { content, uri } = await exportData(
            create(ExportRequestSchema, {
              name: databaseName,
              ...(context.params.connection.dataSourceId
                ? { dataSourceId: context.params.connection.dataSourceId }
                : {}),
              format: options.format,
              statement: context.params.statement,
              limit: options.limit,
              admin: tab?.mode === "ADMIN",
              password: options.password,
              schema: context.params.connection.schema,
              container: context.params.connection.table,
              destination: options.destination,
            }),
            signal
          );
          if (toSharePoint) {
            return {
              sharepoint: toExportedSharePointResult(
                target,
                uri,
                exportDestination.sharepointUrl ?? ""
              ),
            };
          }
          return {
            download: {
              content,
              filename: `${shortName}.${dayjs(new Date()).format("YYYY-MM-DDTHH-mm-ss")}.zip`,
            },
          };
        } catch (e) {
          if (toSharePoint) {
            return { sharepoint: toFailedSharePointExport(target, e) };
          }
          if (signal.aborted) {
            return undefined;
          }
          useAppStore.getState().notify({
            module: "bytebase",
            style: "CRITICAL",
            title: t("sql-editor.batch-export.failed-for-db", {
              db: databaseName,
            }),
            description: String(e),
          });
          return undefined;
        }
      };

      let done = 0;
      onProgress?.(done, targets.length);
      // Results keep the selection order whatever order the exports finish in.
      // Once canceled, the remaining databases are not started.
      const results = await runWithConcurrency(
        targets,
        EXPORT_CONCURRENCY,
        async (databaseName): Promise<DatabaseExportResult | undefined> => {
          if (signal.aborted) {
            return toSharePoint
              ? {
                  sharepoint: toNotStartedSharePointExport({
                    name: databaseName,
                    label: sharePointExportDatabaseLabel(
                      getDatabaseByName(databaseName)
                    ),
                  }),
                }
              : undefined;
          }
          try {
            return await exportDatabase(databaseName);
          } finally {
            onProgress?.(++done, targets.length);
          }
        }
      );
      resolve(
        toSharePoint
          ? {
              sharepoint: results.flatMap((result) =>
                result && "sharepoint" in result ? [result.sharepoint] : []
              ),
            }
          : results.flatMap((result) =>
              result && "download" in result ? [result.download] : []
            )
      );
      if (!databases) {
        setSelectedDatabaseNames(new Set());
      }
    })();
  };

  if (queriedDatabaseNames.length <= 1) {
    return null;
  }

  const lookupFailed = !grantLoading && failedDatabases.length > 0;
  const lookupStatus = (
    <ExportGrantLookupStatus
      batch
      loading={grantLoading}
      failed={lookupFailed}
      onRetry={retry}
    />
  );

  return (
    <div
      className={cn(
        "w-full flex items-center px-2 pt-2 gap-x-2 shrink-0",
        lookupFailed && "flex-wrap"
      )}
    >
      {showEmptySwitch && (
        <Tooltip
          content={t("sql-editor.batch-query.show-or-hide-empty-query-results")}
          side="bottom"
        >
          <Button
            appearance={showEmpty ? "selected" : "secondary"}
            aria-pressed={showEmpty}
            size="sm"
            className="mb-2"
            onClick={() => setShowEmpty(!showEmpty)}
            aria-label={t(
              "sql-editor.batch-query.show-or-hide-empty-query-results"
            )}
          >
            {showEmpty ? (
              <Eye className="size-4" />
            ) : (
              <EyeOff className="size-4" />
            )}
          </Button>
        </Tooltip>
      )}

      {/*
        Partial-coverage UX: when the user lacks bb.sql.export and only a
        subset of the queried DBs has an active grant, both buttons can
        appear — Export operates on the covered set, Request Export
        pre-seeds the uncovered set so the user can extend coverage
        without losing the immediate export.
      */}
      <div className="mb-2 flex flex-row flex-wrap items-center gap-2 empty:hidden">
        {!lookupFailed && lookupStatus}
        {showExport && (
          <DataExportButton
            size="sm"
            viewMode="DRAWER"
            supportFormats={supportFormats}
            supportPassword
            text={
              isPartialExport
                ? t("sql-editor.batch-export.partial")
                : t("sql-editor.batch-export.self")
            }
            // Surface the grant explanation when one matched; otherwise keep
            // the long-standing "select at most N databases" hint.
            tooltip={
              exportTooltip ??
              t("sql-editor.batch-export.tooltip", { max: MAX_EXPORT })
            }
            validate={validateExport}
            maximumExportCount={queryDataPolicy.maximumResultRows}
            destinations={exportDestination.destinations}
            sharepointUrl={exportDestination.sharepointUrl}
            onExport={handleExport}
            formContent={
              <div className="w-full flex flex-col gap-y-2">
                <div>
                  <p className="text-sm font-medium text-control">
                    {t("database.select")}
                    <span className="text-error ml-0.5">*</span>
                  </p>
                  <span className="text-xs text-control-light">
                    {t("sql-editor.batch-export.tooltip", { max: MAX_EXPORT })}
                  </span>
                </div>
                {/*
                  Filtered to `exportableDatabaseList` so users can only check authorized DBs.
                  Unauthorized ones are routed to the Request Export button
                  next to this one.
                */}
                <DatabaseTableView
                  databases={exportableDatabaseList}
                  mode="PROJECT"
                  selectedNames={selectedDatabaseNames}
                  onSelectedNamesChange={setSelectedDatabaseNames}
                />
              </div>
            }
          />
        )}
        {showRequestExport && (
          <RequestExportButton
            statement={batchStatement}
            // Pre-seed only the uncovered DBs so approvers see the
            // minimum new blast radius (matched DBs already have a
            // grant — no need to duplicate).
            targets={unmatchedDatabases}
          />
        )}
      </div>

      <div
        className={cn(
          "overflow-x-auto pb-2 flex-1",
          lookupFailed && "basis-36"
        )}
      >
        <div className="flex flex-row justify-start items-center gap-2">
          {filteredItems.map((item) => (
            <TabContextMenu
              key={item.database.name}
              index={items.indexOf(item)}
            >
              <TabButton
                item={item}
                isSelected={selectedDatabase === item.database}
                onSelect={() => onSelectedDatabaseChange(item.database)}
                onClose={() => handleCloseSingleResultView(item)}
                isFailed={isDatabaseQueryFailed(item)}
                isEmpty={isEmptyQueryItem(item)}
              />
            </TabContextMenu>
          ))}
        </div>
      </div>
      {lookupFailed && <div className="mb-2 w-full">{lookupStatus}</div>}
    </div>
  );
}

type TabButtonProps = {
  item: BatchQueryItem;
  isSelected: boolean;
  onSelect: () => void;
  onClose: () => void;
  isFailed: boolean;
  isEmpty: boolean;
} & Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, "onClick">;

function TabButton({
  item,
  isSelected,
  onSelect,
  onClose,
  isFailed,
  isEmpty,
  ref,
  className,
  style: styleProp,
  ...rest
}: TabButtonProps & { ref?: React.Ref<HTMLButtonElement> }) {
  const { t } = useTranslation();
  const environment = getDatabaseEnvironment(item.database);
  const colorRgb = hexToRgb(
    environment.color || DEFAULT_ENVIRONMENT_COLOR
  ).join(", ");
  const style = {
    backgroundColor: `rgba(${colorRgb}, 0.1)`,
    borderTopColor: `rgb(${colorRgb})`,
    color: `rgb(${colorRgb})`,
    borderTop: isSelected ? "3px solid" : "",
    ...styleProp,
  };
  return (
    <Button
      appearance="secondary"
      size="sm"
      type="button"
      ref={ref}
      style={style}
      onClick={onSelect}
      className={cn(
        "inline-flex shrink-0 items-center gap-x-1 rounded-xs text-xs font-medium",
        "border border-control-border cursor-pointer whitespace-nowrap",
        className
      )}
      {...rest}
    >
      <DatabaseTargetDisplay
        database={item.database}
        showEnvironment
        className="text-xs"
      />
      {isFailed && <CircleAlert className="ml-1 text-error size-4 shrink-0" />}
      {isEmpty && (
        <span className="text-control-placeholder italic ml-1">
          ({t("common.empty")})
        </span>
      )}
      <X
        className="ml-1 text-control-light hover:text-control size-4 shrink-0"
        onClick={(e) => {
          e.stopPropagation();
          onClose();
        }}
      />
    </Button>
  );
}
