import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { RotateCw } from "lucide-react";
import { useEffect, useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { queryHistoryServiceClientConnect } from "@/api";
import {
  ignoredCodesContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import { HumanizeTs } from "@/components/HumanizeTs";
import { Alert, AlertActions } from "@/components/ui/alert";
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

export function WelcomeQueries({ project }: { project: Project }) {
  const user = useAppStore((state) => state.currentUser);
  const workspace = useAppStore((state) => state.workspaceResourceName());
  const identity = previewIdentity(project.name, user, workspace);
  return (
    <RecentQueries
      key={identity}
      identity={identity}
      project={project.name}
      email={user?.email ?? ""}
    />
  );
}

function RecentQueries({
  identity,
  project,
  email,
}: {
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
          aria-label={t("sql-editor.landing.view-history")}
          disabled={history.status === "unavailable"}
          onClick={(event) => openSidebar("HISTORY", event.currentTarget)}
        >
          {t("sql-editor.landing.view-history")}
        </Button>
      </div>
      <Separator />
      {history.status === "error" ? (
        <Alert variant="warning" className="mt-3">
          {t("sql-editor.landing.history-error")}
          <AlertActions>
            <Button size="sm" appearance="outline" onClick={history.retry}>
              <RotateCw size={16} />
              {t("common.retry")}
            </Button>
          </AlertActions>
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
        <ul className="min-w-0">
          {history.items.map((item) => {
            const snippet =
              item.statement.trim().replace(/\s+/g, " ").slice(0, 240) ||
              t("common.empty");
            return (
              <li
                key={item.name}
                className="min-w-0 border-b border-block-border"
              >
                <Button
                  appearance="secondary"
                  className="h-auto w-full flex-col items-start justify-start gap-1 rounded-none px-1 py-3 text-left text-main"
                  onClick={() => openHistory(item)}
                >
                  <span
                    className="block max-w-full truncate font-mono"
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
    <span className="flex min-w-0 max-w-full flex-wrap items-center gap-x-2 gap-y-1 text-xs font-normal text-control-light">
      {isValidDatabaseName(database) && (
        <span className="max-w-full truncate" title={database}>
          {databaseName} / {instanceName}
        </span>
      )}
      <HumanizeTs tsMs={timestamp} mode="compact" tooltip={false} />
    </span>
  );
}
