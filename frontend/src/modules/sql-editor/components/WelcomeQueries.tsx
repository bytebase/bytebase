import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { type ReactNode, useEffect, useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { queryHistoryServiceClientConnect } from "@/api";
import {
  ignoredCodesContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import { HumanizeTs } from "@/components/HumanizeTs";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { getSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { useAppStore } from "@/stores/app";
import { getTimeForPbTimestampProtoEs } from "@/types";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import {
  type QueryHistory,
  QueryHistory_Type,
  SearchQueryHistoriesRequestSchema,
} from "@/types/proto-es/v1/query_history_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import { queryHistoryTabTitle } from "@/utils/v1/queryHistory";
import { useOpenSQLEditorSidebar } from "./SQLEditorSidebarContext";

type HistoryPreview = {
  status: "loading" | "ready" | "error" | "unavailable";
  items: QueryHistory[];
};

const previewReadOptions = () => ({
  contextValues: createContextValues()
    .set(ignoredCodesContextKey, [Code.PermissionDenied])
    .set(skipErrorNotificationContextKey, true),
});

const previewIdentity = (
  project: string,
  user: { name?: string; email?: string; workspace?: string } | undefined,
  workspace: string
) =>
  JSON.stringify([
    project,
    user?.name,
    user?.email,
    user?.workspace,
    workspace,
  ]);

function useRecentQueries(project: string, email: string) {
  const [attempt, setAttempt] = useState(0);
  const [preview, setPreview] = useState<HistoryPreview>({
    status: email ? "loading" : "unavailable",
    items: [],
  });
  useEffect(() => {
    if (!email) {
      setPreview({ status: "unavailable", items: [] });
      return;
    }
    let active = true;
    setPreview({ status: "loading", items: [] });
    void queryHistoryServiceClientConnect
      .searchQueryHistories(
        create(SearchQueryHistoriesRequestSchema, {
          parent: project,
          pageSize: 3,
          filter: 'type == "QUERY"',
        }),
        previewReadOptions()
      )
      .then(
        (response) => {
          if (active)
            setPreview({
              status: "ready",
              items: response.queryHistories
                .filter(
                  (history) =>
                    history.name.startsWith(`${project}/queryHistories/`) &&
                    history.creator === `users/${email}` &&
                    history.type === QueryHistory_Type.QUERY
                )
                .slice(0, 3),
            });
        },
        (error: unknown) => {
          if (active)
            setPreview({
              status:
                ConnectError.from(error).code === Code.PermissionDenied
                  ? "unavailable"
                  : "error",
              items: [],
            });
        }
      );
    return () => {
      active = false;
    };
  }, [project, email, attempt]);
  return { ...preview, retry: () => setAttempt((value) => value + 1) };
}

export function WelcomeQueries({
  project,
  children,
}: {
  project: Project;
  children?: ReactNode;
}) {
  const user = useAppStore((state) => state.currentUser);
  const workspace = useAppStore((state) => state.workspaceResourceName());
  const identity = previewIdentity(project.name, user, workspace);
  return (
    <RecentQueries
      key={identity}
      identity={identity}
      project={project.name}
      email={user?.email ?? ""}
    >
      {children}
    </RecentQueries>
  );
}

function RecentQueries({
  identity,
  project,
  email,
  children,
}: {
  children?: ReactNode;
  identity: string;
  project: string;
  email: string;
}) {
  const { t } = useTranslation();
  const headingId = useId();
  const openSidebar = useOpenSQLEditorSidebar();
  const history = useRecentQueries(project, email);
  const title = t("sql-editor.landing.recent-queries");

  const openHistory = (item: QueryHistory) => {
    const app = useAppStore.getState();
    if (
      previewIdentity(
        getSQLEditorEditorState().project,
        app.currentUser,
        app.workspaceResourceName()
      ) !== identity ||
      `users/${app.currentUser?.email ?? ""}` !== item.creator
    ) {
      return;
    }
    getSQLEditorTabsState().addTab(
      { title: queryHistoryTabTitle(item), statement: item.statement },
      true
    );
  };

  return (
    <section className="min-w-0 w-full" aria-labelledby={headingId}>
      <div className="mb-3 flex min-w-0 flex-wrap items-center justify-between gap-2">
        <h2
          id={headingId}
          className="min-w-0 break-words text-base font-semibold text-main"
        >
          {title}
        </h2>
        <Button
          appearance="secondary"
          size="sm"
          className="touch-ui:hit-area"
          aria-label={t("sql-editor.landing.view-history")}
          disabled={history.status === "unavailable"}
          onClick={(event) => openSidebar("HISTORY", event.currentTarget)}
        >
          {t("sql-editor.landing.view-history")}
        </Button>
      </div>
      {!history.items.length && <Separator />}
      {history.status === "error" ? (
        <Alert
          variant="error"
          className="mt-3"
          actions={
            <AlertActions>
              <AlertRetryButton onClick={history.retry}>
                {t("common.retry")}
              </AlertRetryButton>
            </AlertActions>
          }
        >
          {t("sql-editor.landing.history-error")}
        </Alert>
      ) : history.status === "loading" ||
        history.status === "unavailable" ||
        !history.items.length ? (
        <p
          role={history.status === "loading" ? "status" : undefined}
          className="py-4 text-sm text-control-light"
        >
          {history.status === "loading"
            ? t("common.loading")
            : history.status === "unavailable"
              ? t("sql-editor.landing.unavailable")
              : t("sql-editor.landing.no-recent-queries")}
        </p>
      ) : (
        <ul className="min-w-0 divide-y divide-block-border rounded-sm border border-block-border">
          {history.items.map((item) => {
            const snippet =
              item.statement.trim().replace(/\s+/g, " ").slice(0, 240) ||
              t("common.empty");
            return (
              <li key={item.name} className="min-w-0">
                <Button
                  appearance="secondary"
                  className="h-auto w-full flex-col items-start justify-start gap-1 rounded-xs px-3 py-3 text-left text-main"
                  onClick={() => openHistory(item)}
                >
                  <span
                    className="block max-w-full truncate font-mono font-normal"
                    title={snippet}
                  >
                    {snippet}
                  </span>
                  <QueryMetadata
                    database={item.database}
                    timestamp={getTimeForPbTimestampProtoEs(item.createTime)}
                  />
                </Button>
              </li>
            );
          })}
        </ul>
      )}
      {children}
    </section>
  );
}

function QueryMetadata({
  database,
  timestamp,
}: {
  database: string;
  timestamp: number | undefined;
}) {
  const { databaseName, instanceName } = extractDatabaseResourceName(database);
  return (
    <span className="flex w-full min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1 text-xs font-normal text-control-light">
      {isValidDatabaseName(database) && (
        <span className="max-w-full truncate" title={database}>
          {databaseName} / {instanceName}
        </span>
      )}
      <HumanizeTs tsMs={timestamp} mode="compact" tooltip={false} />
    </span>
  );
}
