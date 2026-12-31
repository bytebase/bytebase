import { create } from "@bufbuild/protobuf";
import { ConnectError } from "@connectrpc/connect";
import dayjs from "dayjs";
import { InfoIcon, LoaderCircle } from "lucide-react";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatPlanShare } from "@/apps/explain-visualizer/plan-model";
import {
  DataExportButton,
  type DataExportRequest,
} from "@/components/DataExportButton";
import {
  toExportedSharePointResult,
  toFailedSharePointExport,
} from "@/components/SharePointExportResultDialog";
import { Button } from "@/components/ui/button";
import { TabScroller } from "@/components/ui/tab-scroller";
import { Tabs, TabsList, TabsPanel, TabsTrigger } from "@/components/ui/tabs";
import { Tooltip } from "@/components/ui/tooltip";
import { isDisallowChangeDatabaseError } from "@/hooks/useExecuteSQL";
import { cn } from "@/lib/utils";
import { RequestExportButton } from "@/modules/sql-editor/components/RequestExportButton";
import { RequestQueryButton } from "@/modules/sql-editor/components/RequestQueryButton";
import { RequestUnmaskButton } from "@/modules/sql-editor/components/RequestUnmaskButton";
import { sharePointExportDatabaseLabel } from "@/modules/sql-editor/components/sharePointExportLabel";
import { useExportDestination } from "@/modules/sql-editor/components/useExportDestination";
import { useExportGrantBypass } from "@/modules/sql-editor/components/useExportGrantBypass";
import { useAccessGrantsAvailable } from "@/modules/sql-editor/hooks/useAccessGrantsAvailable";
import {
  useSQLEditorDatabasesWithExport,
  useSQLEditorQueryDataPolicy,
} from "@/modules/sql-editor/hooks/useSQLEditorState";
import { handoffSqlEditorExecution } from "@/modules/sql-editor/model/agentHandoff";
import type { SqlEditorExecutionIdentity } from "@/modules/sql-editor/model/executionEvidence";
import { canShareSqlExecutionEvidence } from "@/modules/sql-editor/model/executionEvidencePolicy";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import type { SQLEditorQueryParams, SQLResultSetV1 } from "@/types";
import { isValidDatabaseName } from "@/types";
import {
  ExportDestination,
  ExportFormat,
  type PermissionDeniedDetail,
} from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { PolicyType } from "@/types/proto-es/v1/org_policy_service_pb";
import {
  ExportRequestSchema,
  type QueryResult,
} from "@/types/proto-es/v1/sql_service_pb";
import { hasProjectPermissionV2 } from "@/utils/iam/permission";
import {
  extractDatabaseResourceName,
  getDatabaseProject,
  getInstanceResource,
} from "@/utils/v1/database";
import { ExportGrantLookupStatus } from "../ExportGrantLookupStatus";
import { EmptyView } from "./EmptyView";
import { ErrorView } from "./ErrorView";
import { planCostShares } from "./resultPlans";
import { SingleResultView } from "./SingleResultView";
import type { ResultViewPresentation } from "./types";

export interface ResultViewProps {
  executeParams: SQLEditorQueryParams;
  database: Database;
  resultSet?: SQLResultSetV1;
  loading?: boolean;
  // Compact layout (fixed-height result body) for the terminal / admin panel.
  // The saved query panel leaves this false to keep the flex-grow layout.
  compact?: boolean;
  presentation?: ResultViewPresentation;
  execution?: SqlEditorExecutionIdentity;
}

type ViewMode = "SINGLE-RESULT" | "MULTI-RESULT" | "EMPTY" | "ERROR";

/**
 * Top-level wrapper for one database's query result. Routes to a single
 * `SingleResultView`, a multi-tab list of them, an empty placeholder, or
 * a result-set-level error view (with optional access-request /
 * sync-database affordances).
 */
export function ResultView({
  executeParams,
  database,
  resultSet,
  loading,
  compact = false,
  presentation = "STANDARD",
  execution,
}: ResultViewProps) {
  const { t } = useTranslation();
  const project = useSQLEditorEditorState((s) => s.project);
  const queryDataPolicy = useSQLEditorQueryDataPolicy(project);
  const accessGrantsAvailable = useAccessGrantsAvailable(project);
  // Env-level data-query policy via the app store. Subscribe to the
  // derived `QueryDataPolicy` directly — the slice returns a stable empty
  // singleton when nothing is cached, so this is safe for
  // `useSyncExternalStore` snapshot comparisons.
  const environment = database.effectiveEnvironment;
  const envQueryDataPolicy = useAppStore((s) =>
    environment ? s.getQueryDataPolicyByParent(environment) : undefined
  );
  const getOrFetchPolicyByParentAndType = useAppStore(
    (s) => s.getOrFetchPolicyByParentAndType
  );
  // Settings pages populate the env policy in the app store, but the SQL
  // editor route doesn't fetch it on its own — self-fetch so the read above
  // resolves to a real policy (not the empty fallback) and copy-disable
  // gates fire even on a fresh editor visit.
  useEffect(() => {
    if (!environment) return;
    void getOrFetchPolicyByParentAndType({
      parentPath: environment,
      policyType: PolicyType.DATA_QUERY,
    });
  }, [environment, getOrFetchPolicyByParentAndType]);

  const permissionDeniedError = useMemo<
    PermissionDeniedDetail | undefined
  >(() => {
    if (!resultSet || isDisallowChangeDatabaseError(resultSet)) {
      return undefined;
    }
    for (const result of resultSet.results) {
      if (result.detailedError.case === "permissionDenied") {
        return result.detailedError.value;
      }
    }
    return undefined;
  }, [resultSet]);

  const viewMode: ViewMode = useMemo(() => {
    if (!resultSet) return "EMPTY";
    if (resultSet.error) return "ERROR";
    const results = resultSet.results ?? [];
    if (results.length === 0) return "EMPTY";
    if (results.length === 1) return "SINGLE-RESULT";
    return "MULTI-RESULT";
  }, [resultSet]);

  const showPlaceholder = useMemo(() => {
    if (viewMode === "ERROR") return false;
    if (!resultSet) return true;
    if (loading) return true;
    return false;
  }, [viewMode, resultSet, loading]);

  const disallowCopyingData = useMemo(() => {
    if (queryDataPolicy?.disableCopyData) return true;
    if (envQueryDataPolicy?.disableCopyData) return true;
    return false;
  }, [queryDataPolicy, envQueryDataPolicy]);

  const isSavedQuery = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.mode === "SAVED_QUERY"
  );
  const canShareExecutionEvidence = useAppStore((s) =>
    canShareSqlExecutionEvidence(s, environment)
  );
  const canOfferExecutionHelp =
    !!execution?.id &&
    !!resultSet?.results.length &&
    !resultSet.error &&
    !disallowCopyingData &&
    canShareExecutionEvidence &&
    isSavedQuery &&
    database.project === project &&
    !compact &&
    !loading &&
    presentation === "STANDARD";
  const aiEnabled = useAppStore((s) => s.serverInfo?.aiEnabled === true);
  const agentExecution =
    canOfferExecutionHelp && aiEnabled ? execution : undefined;

  const diagnoseResult = (result: QueryResult, resultIndex: number) => {
    if (
      !agentExecution ||
      !resultSet ||
      !result.error.trim() ||
      result.detailedError.case === "permissionDenied"
    ) {
      return undefined;
    }
    return () => {
      const opened = handoffSqlEditorExecution(
        {
          kind: "query-error",
          database,
          params: executeParams,
          execution: agentExecution,
          result,
          resultIndex,
          resultCount: resultSet.results.length,
        },
        t("sql-editor.agent.error-prompt")
      );
      if (!opened) {
        useAppStore.getState().notify({
          module: "bytebase",
          style: "WARN",
          title: t("sql-editor.agent.context-unavailable"),
        });
      }
    };
  };

  const exportDatabases = useMemo(() => [database], [database]);
  const allowExport = useSQLEditorDatabasesWithExport(exportDatabases).has(
    database.name
  );

  // Without bb.sql.export from a role, an active export grant for this query
  // enables Export. Export discovery is independent of the grant applied
  // during Query, which may permit unmasking without export.
  const {
    grantName: exportGrantName,
    tooltip: exportTooltip,
    loading: grantLoading,
    failedDatabases,
    retry,
    unmatchedDatabases,
  } = useExportGrantBypass({
    enabled: !allowExport && !!executeParams?.statement,
    project: database.project,
    targets: [
      {
        database: database.name,
        statement: executeParams?.statement ?? "",
        schema: executeParams?.connection.schema ?? "",
        container: executeParams?.connection.table ?? "",
      },
    ],
  });

  // With no destination offered, Export stays visible but disabled to explain
  // why, and Request export hides because a grant never adds a destination.
  const exportDestination = useExportDestination(database.project);
  const hasDestination = exportDestination.destinations.length > 0;
  const showExport = allowExport || !!exportGrantName;

  // When direct export is unavailable, offer a "Request export" affordance that
  // opens the access-grant drawer (pre-filled with this database, statement,
  // and unmask + export checked). The button self-hides when the project
  // doesn't allow just-in-time access.
  const exportSlot =
    grantLoading || failedDatabases.length > 0 ? (
      <ExportGrantLookupStatus
        loading={grantLoading}
        failed={failedDatabases.length > 0}
        onRetry={retry}
      />
    ) : hasDestination && executeParams && unmatchedDatabases.length > 0 ? (
      <RequestExportButton
        statement={executeParams.statement}
        targets={[database.name]}
      />
    ) : null;

  const lookupFailed = !grantLoading && failedDatabases.length > 0;
  const requestExportButton = lookupFailed ? null : exportSlot;
  const exportGrantError = lookupFailed ? (
    <div
      className={cn(
        "mb-2 shrink-0 empty:hidden",
        viewMode === "MULTI-RESULT" && "mt-2"
      )}
    >
      {exportSlot}
    </div>
  ) : null;

  const filteredResults = useMemo(() => {
    if (!resultSet) return [];
    return resultSet.results.filter(
      (r) => !r.statement.trim().toUpperCase().startsWith("SET")
    );
  }, [resultSet]);

  const tabName = (index: number) => `${t("common.query")} #${index + 1}`;

  // Which of several plans is the one to read. Only a run that planned every
  // statement knows the whole script's cost, so most runs show no share.
  const costShares = useMemo(
    () => planCostShares(filteredResults, getInstanceResource(database).engine),
    [filteredResults, database]
  );

  const supportFormats = useMemo(
    () => [
      ExportFormat.CSV,
      ExportFormat.JSON,
      ExportFormat.SQL,
      ExportFormat.XLSX,
    ],
    []
  );

  const handleExport = async (
    req: DataExportRequest & { statement: string }
  ) => {
    const { options, resolve, reject, signal, statement } = req;
    const { databaseName } = extractDatabaseResourceName(database.name);
    const toSharePoint = options.destination === ExportDestination.SHAREPOINT;
    const sharePointTarget = {
      name: database.name,
      label: sharePointExportDatabaseLabel(database),
    };

    // === Prod path: backend Export RPC ===
    const tabsState = getSQLEditorTabsState();
    const admin =
      tabsState.tabsById.get(tabsState.currentTabId)?.mode === "ADMIN";
    try {
      const { content, uri } = await useAppStore.getState().exportData(
        create(ExportRequestSchema, {
          name: database.name,
          ...(executeParams.connection.dataSourceId
            ? { dataSourceId: executeParams.connection.dataSourceId }
            : {}),
          format: options.format,
          statement,
          limit: options.limit,
          admin,
          password: options.password,
          schema: executeParams.connection.schema,
          container: executeParams.connection.table,
          destination: options.destination,
        }),
        signal
      );
      if (toSharePoint) {
        resolve({
          sharepoint: [
            toExportedSharePointResult(
              sharePointTarget,
              uri,
              exportDestination.sharepointUrl ?? ""
            ),
          ],
        });
        return;
      }
      resolve([
        {
          content,
          filename: `${databaseName}.${dayjs(new Date()).format("YYYY-MM-DDTHH-mm-ss")}.zip`,
        },
      ]);
    } catch (e) {
      if (toSharePoint) {
        resolve({
          sharepoint: [toFailedSharePointExport(sharePointTarget, e)],
        });
        return;
      }
      reject(e);
    }
  };

  const recoveryAction = (
    statement: string | undefined,
    result: QueryResult | undefined
  ): ReactNode => {
    if (permissionDeniedError) {
      return (
        <RequestQueryButton
          size="sm"
          statement={statement}
          permissionDeniedDetail={permissionDeniedError}
        />
      );
    }
    if (
      result?.detailedError.case === "maskingRefusal" &&
      result.detailedError.value.databases.length > 0 &&
      accessGrantsAvailable
    ) {
      // The refused statement rather than the script it is in: a grant takes no
      // script that also writes.
      return (
        <RequestUnmaskButton
          statement={result.statement}
          schema={executeParams.connection.schema ?? ""}
          container={executeParams.connection.table ?? ""}
          refusal={result.detailedError.value}
        />
      );
    }
    if (
      viewMode === "ERROR" &&
      resultSet?.error.includes("resource not found")
    ) {
      return <SyncDatabaseButton database={database} />;
    }
    return null;
  };

  const recoveryHint = (result: QueryResult) => {
    if (result.detailedError.case !== "maskingRefusal") return undefined;
    if (accessGrantsAvailable === false) {
      return t("sql-editor.masking-refusal.contact-admin");
    }
    return accessGrantsAvailable &&
      result.detailedError.value.databases.length === 0
      ? t("sql-editor.masking-refusal.run-by-itself")
      : undefined;
  };

  return (
    <div
      className={cn(
        "relative flex flex-col justify-start pb-1 overflow-y-auto h-full w-full",
        "bg-background ph-no-capture"
      )}
    >
      {executeParams && resultSet && !showPlaceholder && (
        <>
          {viewMode === "SINGLE-RESULT" &&
            (resultSet.results[0]?.error ? (
              <ErrorView
                executeParams={executeParams}
                result={resultSet.results[0]}
                recoveryAction={recoveryAction(
                  executeParams.statement,
                  resultSet.results[0]
                )}
                hint={recoveryHint(resultSet.results[0])}
                onDiagnose={diagnoseResult(resultSet.results[0], 0)}
              />
            ) : (
              <SingleResultView
                disallowCopyingData={disallowCopyingData}
                params={executeParams}
                database={database}
                result={resultSet.results[0]}
                execution={agentExecution}
                showExport={showExport}
                exportTooltip={exportTooltip}
                exportDestination={exportDestination}
                maximumExportCount={queryDataPolicy?.maximumResultRows}
                onExport={handleExport}
                requestExportSlot={requestExportButton}
                exportGrantError={exportGrantError}
                compact={compact}
                presentation={presentation}
              />
            ))}

          {viewMode === "MULTI-RESULT" && (
            <Tabs
              defaultValue={tabName(0)}
              className={cn(
                "flex flex-1 flex-col",
                !lookupFailed && "overflow-hidden"
              )}
            >
              <div className="flex items-center justify-between gap-x-2">
                <TabScroller className="flex-1">
                  <TabsList className="w-max min-w-full">
                    {filteredResults.map((result, i) => {
                      const share = costShares?.[i];
                      return (
                        <Tooltip
                          key={i}
                          content={
                            share === undefined ? (
                              result.statement
                            ) : (
                              <span className="flex flex-col gap-1">
                                <span>
                                  {t("sql-editor.plan-cost-share", {
                                    share: formatPlanShare(share),
                                  })}
                                </span>
                                <span>{result.statement}</span>
                              </span>
                            )
                          }
                          popupClassName="ph-no-capture"
                        >
                          <TabsTrigger
                            value={tabName(i)}
                            className="shrink-0 whitespace-nowrap"
                          >
                            <div className="flex items-center gap-x-2 mb-1">
                              <span>{tabName(i)}</span>
                              {share === undefined ? null : (
                                <span className="text-xs text-control-light tabular-nums">
                                  {formatPlanShare(share)}
                                </span>
                              )}
                              {result.error && (
                                <InfoIcon className="size-4 text-warning" />
                              )}
                            </div>
                          </TabsTrigger>
                        </Tooltip>
                      );
                    })}
                  </TabsList>
                </TabScroller>
                <div className="mb-1 flex items-center gap-x-2">
                  {showExport && (
                    <DataExportButton
                      size="sm"
                      disabled={false}
                      supportFormats={supportFormats}
                      viewMode="DRAWER"
                      supportPassword
                      tooltip={exportTooltip}
                      destinations={exportDestination.destinations}
                      sharepointUrl={exportDestination.sharepointUrl}
                      maximumExportCount={queryDataPolicy?.maximumResultRows}
                      onExport={(req) =>
                        handleExport({
                          ...req,
                          statement: executeParams.statement,
                        })
                      }
                    />
                  )}
                  {requestExportButton}
                </div>
              </div>
              {exportGrantError}
              {filteredResults.map((result, i) => (
                <TabsPanel
                  key={i}
                  value={tabName(i)}
                  className={cn(
                    "flex-1 flex flex-col",
                    // Let the surrounding result pane scroll the alert and table together.
                    lookupFailed
                      ? "mt-0"
                      : result.error
                        ? "overflow-y-auto"
                        : "overflow-hidden"
                  )}
                >
                  {result.error ? (
                    <ErrorView
                      executeParams={executeParams}
                      result={result}
                      recoveryAction={recoveryAction(result.statement, result)}
                      hint={recoveryHint(result)}
                      onDiagnose={diagnoseResult(
                        result,
                        resultSet.results.indexOf(result)
                      )}
                    />
                  ) : (
                    <SingleResultView
                      disallowCopyingData={disallowCopyingData}
                      params={executeParams}
                      database={database}
                      result={result}
                      results={resultSet.results}
                      resultIndex={resultSet.results.indexOf(result)}
                      execution={agentExecution}
                      showExport={false}
                      exportGrantErrorInTabs={lookupFailed}
                      maximumExportCount={queryDataPolicy?.maximumResultRows}
                      onExport={handleExport}
                      compact={compact}
                      presentation={presentation}
                    />
                  )}
                </TabsPanel>
              ))}
            </Tabs>
          )}

          {viewMode === "EMPTY" && <EmptyView />}

          {viewMode === "ERROR" && (
            <ErrorView
              error={resultSet.error}
              executeParams={executeParams}
              resultSet={resultSet}
              recoveryAction={recoveryAction(
                resultSet.results[0]?.statement,
                resultSet.results[0]
              )}
            />
          )}
        </>
      )}

      {showPlaceholder && (
        <div
          className={cn(
            "absolute inset-0 flex flex-col justify-center items-center z-10",
            loading && "bg-overlay/50"
          )}
        >
          {loading ? (
            <>
              <LoaderCircle className="size-6 animate-spin text-control-light" />
              {t("sql-editor.loading-data")}
            </>
          ) : !resultSet ? (
            t("sql-editor.table-empty-placeholder")
          ) : null}
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Inline SyncDatabaseButton — only used by the result-set-level
// "resource not found" branch above.
// ---------------------------------------------------------------------------

function SyncDatabaseButton({ database }: { database: Database }) {
  const { t } = useTranslation();
  const [syncing, setSyncing] = useState(false);

  if (!isValidDatabaseName(database.name)) return null;

  const project = getDatabaseProject(database);
  const canSync = hasProjectPermissionV2(project, "bb.databases.sync");
  if (!canSync) return null;

  const handleSync = async () => {
    setSyncing(true);
    const { databaseName } = extractDatabaseResourceName(database.name);
    try {
      const appStore = useAppStore.getState();
      await appStore.syncDatabase(database.name);
      await appStore.getOrFetchDatabaseMetadata({
        database: database.name,
        skipCache: true,
      });
      useAppStore.getState().notify({
        module: "bytebase",
        style: "SUCCESS",
        title: t(
          "db.successfully-synced-schema-for-database-database-value-name",
          { name: databaseName }
        ),
      });
    } catch (error) {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("db.failed-to-sync-schema-for-database-database-value-name", {
          name: databaseName,
        }),
        description:
          error instanceof ConnectError
            ? error.message
            : (error as Error)?.message,
      });
    } finally {
      setSyncing(false);
    }
  };

  return (
    <Button
      size="sm"
      appearance="outline"
      className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
      disabled={syncing}
      onClick={handleSync}
    >
      {syncing && <LoaderCircle className="size-3.5 shrink-0 animate-spin" />}
      {t("database.sync-database")}
    </Button>
  );
}
