import { isEqual } from "lodash-es";
import { captureAgentPageSnapshot } from "@/modules/agent/logic/capturePage";
import {
  normalizeAgentChatSnapshot,
  normalizeAgentSqlEditorSnapshot,
} from "@/modules/agent/logic/sqlEditorContext";
import { getRegisteredAgentSqlEditorHost } from "@/modules/agent/logic/sqlEditorHost";
import type { AgentChatSnapshot } from "@/modules/agent/logic/types";
import { useAgentStore } from "@/modules/agent/store/agent";
import { useAppStore } from "@/stores/app";
import type { SQLEditorQueryParams } from "@/types";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import type { QueryResult } from "@/types/proto-es/v1/sql_service_pb";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import { getSQLEditorTabsState } from "../store/tab";
import {
  createSqlExecutionAttachment,
  type SqlEditorExecutionIdentity,
} from "./executionEvidence";
import { canShareSqlExecutionEvidence } from "./executionEvidencePolicy";
import { captureSqlEditorConnection } from "./sqlEditorAgentContext";

export type SqlEditorAgentAction =
  | "explain-code"
  | "find-problems"
  | "new-chat";

export function handoffSqlEditorAction(
  action: SqlEditorAgentAction,
  sql: string,
  prompt: string
) {
  const source = captureSqlHandoffPage();
  if (!source?.sqlEditor) return false;
  const page = normalizeAgentChatSnapshot({
    ...source,
    sqlEditor: {
      ...source.sqlEditor,
      attachment: {
        kind:
          action === "explain-code"
            ? "explain"
            : action === "new-chat"
              ? "selection"
              : "find-problems",
        sql,
      },
    },
  });
  return page
    ? queueSqlHandoff(page, prompt, action === "new-chat" ? sql : undefined)
    : false;
}

export type SqlEditorExecutionRequest = {
  database: Database;
  params: SQLEditorQueryParams;
  execution: SqlEditorExecutionIdentity;
  result: QueryResult;
  resultIndex: number;
  resultCount: number;
} & (
  | { kind: "query-error" }
  | {
      kind: "execution-plan";
      plan: {
        source: string;
        origin: "execution" | "on-demand";
        executed: boolean;
        format?: string;
      };
    }
);

export function handoffSqlEditorExecution(
  input: SqlEditorExecutionRequest,
  prompt: string
): boolean {
  const source = captureSqlHandoffPage();
  const tabs = getSQLEditorTabsState();
  const tab = tabs.tabsById.get(tabs.currentTabId);
  if (
    !source?.sqlEditor ||
    tab?.mode !== "SAVED_QUERY" ||
    source.sqlEditor.tab?.id !== tab.id ||
    source.sqlEditor.project !== input.database.project
  )
    return false;
  const recorded = tab.databaseQueryContexts
    ?.get(input.database.name)
    ?.find((context) => context.id === input.execution.id);
  const results = recorded?.resultSet?.results;
  if (
    !recorded ||
    recorded.status !== "DONE" ||
    recorded.beginTimestampMS !== input.execution.beginTimestampMS ||
    !isEqual(recorded.params, input.params) ||
    results?.length !== input.resultCount ||
    !isEqual(results?.[input.resultIndex], input.result)
  )
    return false;
  const app = useAppStore.getState();
  if (app.serverInfo?.aiEnabled !== true) return false;
  const connection = normalizeAgentSqlEditorSnapshot({
    version: 1,
    project: input.database.project,
    connection: captureSqlEditorConnection(
      {
        ...input.params.connection,
        database: input.database.name,
        instance: extractDatabaseResourceName(input.database.name).instance,
      },
      input.database.project,
      app
    ),
  })?.connection;
  if (!connection) return false;
  const environment =
    app.databasesByName[connection.database]?.effectiveEnvironment ??
    input.database.effectiveEnvironment;
  if (!canShareSqlExecutionEvidence(app, environment)) return false;
  const attachment = createSqlExecutionAttachment({
    ...input,
    sql: recorded.params.statement,
    execution: {
      ...input.execution,
      resultIndex: input.resultIndex,
      resultCount: input.resultCount,
    },
  });
  if (!attachment) return false;
  const target = source.sqlEditor.editorTarget;
  const normalizeSql = (value: string) => value.replace(/\r\n?/g, "\n").trim();
  const sameDocument =
    normalizeSql(tab.statement) === normalizeSql(attachment.sql);
  const selected =
    !sameDocument && target
      ? getRegisteredAgentSqlEditorHost()?.captureSelection?.(target)
      : undefined;
  const canReplace =
    input.resultCount === 1 &&
    !source.sqlEditor.batchActive &&
    isEqual(source.sqlEditor.connection, connection) &&
    (sameDocument ||
      (selected?.status === "ready" &&
        normalizeSql(selected.sql) === normalizeSql(attachment.sql)));
  const page = normalizeAgentChatSnapshot({
    ...source,
    sqlEditor: {
      ...source.sqlEditor,
      connection,
      viewerObject: undefined,
      editorTarget: canReplace ? target : undefined,
      rowLimit: (input.params.limit ?? 0) > 0 ? input.params.limit : undefined,
      queryOptions: input.params.queryOption,
      attachment,
    },
  });
  return page ? queueSqlHandoff(page, prompt) : false;
}

function captureSqlHandoffPage() {
  const initial = useAgentStore.getState();
  initial.syncState();
  const source = captureAgentPageSnapshot();
  const store = useAgentStore.getState();
  const workspaceName = store.workspaceName;
  if (
    !source?.sqlEditor ||
    !workspaceName ||
    !store.userEmail ||
    store.workspaceName !== initial.workspaceName ||
    store.userEmail !== initial.userEmail
  )
    return undefined;
  return source;
}

function queueSqlHandoff(
  page: AgentChatSnapshot,
  prompt: string,
  selection?: string
): boolean {
  const store = useAgentStore.getState();
  const workspaceName = store.workspaceName;
  if (!workspaceName || !page.sqlEditor) return false;
  const context = page.sqlEditor.project ?? workspaceName;
  const fresh = () => store.createChat({ page, context, workspaceName });
  let chat =
    selection !== undefined
      ? fresh()
      : store.selectOrCreateChatForContext(context, undefined, workspaceName);
  if (!chat) return false;
  const live = useAgentStore.getState();
  if (
    live.draftsByChatId[chat.id] ||
    chat.legacySqlImport ||
    chat.interrupted ||
    chat.runCheckpoint ||
    live.isChatRunning(chat.id)
  )
    chat = fresh();
  if (selection !== undefined) {
    store.setDraft(chat.id, { text: selection, queuedSqlPage: page });
    if (!useAgentStore.getState().getDraft(chat.id).queuedSqlPage) return false;
  } else {
    const enqueue = (chatId: string) => {
      store.queueUserMessage({ chatId, text: prompt, page });
      const current = useAgentStore.getState();
      const message = current.queuedUserMessagesByChatId[chatId];
      return (
        current.workspaceName === workspaceName &&
        current.userEmail === store.userEmail &&
        message?.text === prompt &&
        isEqual(message.page, page)
      );
    };
    if (!enqueue(chat.id)) {
      const current = useAgentStore.getState();
      if (
        current.workspaceName !== workspaceName ||
        current.userEmail !== store.userEmail
      )
        return false;
      chat = fresh();
      if (!enqueue(chat.id)) return false;
    }
  }
  store.updateChatPage(chat.id, page);
  store.open();
  return true;
}
