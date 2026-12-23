import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { orgPolicyServiceClientConnect } from "@/api";
import { captureAgentPageSnapshot } from "@/modules/agent/logic/capturePage";
import { useAgentStore } from "@/modules/agent/store/agent";
import { useAppStore } from "@/stores/app";
import type { SQLEditorQueryParams } from "@/types";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import {
  PolicySchema,
  PolicyType,
  QueryDataPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  QueryResponseSchema,
  QueryResultSchema,
} from "@/types/proto-es/v1/sql_service_pb";
import { defaultSQLEditorTab } from "@/utils";
import { useSQLEditorTabsStore } from "../store/tab";
import {
  handoffSqlEditorAction,
  handoffSqlEditorExecution,
} from "./agentHandoff";
import { captureSqlEditorConnection } from "./sqlEditorAgentContext";

vi.mock("./sqlEditorAgentContext", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./sqlEditorAgentContext")>()),
  captureSqlEditorConnection: vi.fn(),
}));

vi.mock("@/modules/agent/logic/capturePage", () => ({
  captureAgentPageSnapshot: vi.fn(),
}));

afterEach(() => vi.restoreAllMocks());

beforeEach(() => {
  localStorage.clear();
  useAppStore.setState(useAppStore.getInitialState(), true);
  useAgentStore.setState(useAgentStore.getInitialState(), true);
  useAgentStore
    .getState()
    .setWorkspaceName("workspaces/demo", "member@example.com");
  useSQLEditorTabsStore.setState(useSQLEditorTabsStore.getInitialState(), true);
  vi.mocked(captureSqlEditorConnection).mockReset();
  vi.mocked(captureAgentPageSnapshot).mockReturnValue({
    path: "/sql-editor",
    title: "SQL Editor",
    sqlEditor: { version: 1, project: "projects/demo" },
  });
});

function executionSetup() {
  useAppStore.setState({
    serverInfo: create(ActuatorInfoSchema, {
      workspace: "workspaces/demo",
      aiEnabled: true,
    }),
    policyMapByName: {
      "workspaces/demo/policies/data_query": create(PolicySchema, {
        name: "workspaces/demo/policies/data_query",
      }),
    },
  });
  const database = create(DatabaseSchema$, {
    name: "instances/demo/databases/app",
    project: "projects/demo",
  });
  const params: SQLEditorQueryParams = {
    connection: { instance: "instances/demo", database: database.name },
    statement: "SELECT missing_column;",
    engine: Engine.POSTGRES,
    explain: false,
    selection: null,
    limit: 100,
  };
  const connection = {
    database: database.name,
    project: database.project,
    engine: Engine.POSTGRES,
  };
  const result = create(QueryResultSchema, {
    statement: params.statement,
    error: "missing column",
  });
  const execution = { id: "execution-1", beginTimestampMS: 1000 };
  const tab = {
    ...defaultSQLEditorTab(),
    id: "tab-1",
    statement: params.statement,
    connection: params.connection,
    databaseQueryContexts: new Map([
      [
        database.name,
        [
          {
            ...execution,
            params,
            status: "DONE" as const,
            resultSet: {
              ...create(QueryResponseSchema, { results: [result] }),
              error: "",
            },
          },
        ],
      ],
    ]),
  };
  useSQLEditorTabsStore.setState({
    currentTabId: tab.id,
    tabsById: new Map([[tab.id, tab]]),
  });
  const editorTarget = {
    actor: "users/member@example.com",
    workspace: "workspaces/demo",
    hostId: "host",
    mountId: "mount",
    project: database.project,
    tabId: tab.id,
    tabMode: "SAVED_QUERY" as const,
    modelUri: "inmemory://editor",
    modelVersion: 1,
    connection,
    selection: { start: 0, end: 0, caret: 0 },
  };
  vi.mocked(captureAgentPageSnapshot).mockReturnValue({
    path: "/sql-editor",
    title: "SQL Editor",
    sqlEditor: {
      version: 1,
      project: database.project,
      tab: { id: tab.id, mode: "SAVED_QUERY" },
      connection,
      editorTarget,
    },
  });
  vi.mocked(captureSqlEditorConnection).mockReturnValue(connection);
  return { database, params, result, execution, tab, connection, editorTarget };
}

test("execution handoff freezes the selected result and never borrows changed editor SQL", () => {
  const input = executionSetup();
  useSQLEditorTabsStore
    .getState()
    .updateTab(input.tab.id, { statement: "SELECT private_new_query;" });
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(true);
  const state = useAgentStore.getState();
  const page = state.queuedUserMessagesByChatId[state.currentChatId!]?.page;
  expect(page?.sqlEditor?.attachment).toMatchObject({
    kind: "query-error",
    sql: input.params.statement,
    error: { message: input.result.error },
    execution: { ...input.execution, resultIndex: 0, resultCount: 1 },
  });
  expect(page?.sqlEditor?.editorTarget).toBeUndefined();
  expect(JSON.stringify(page)).not.toContain("private_new_query");
});

test("matching execution keeps the original native target for reviewed replacement", () => {
  const input = executionSetup();
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(true);
  const state = useAgentStore.getState();
  expect(
    state.queuedUserMessagesByChatId[state.currentChatId!]?.page?.sqlEditor
      ?.editorTarget
  ).toEqual(input.editorTarget);
});

test("execution connections with absent optional fields match canonical editor targets", () => {
  const input = executionSetup();
  vi.mocked(captureSqlEditorConnection).mockReturnValue({
    ...input.connection,
    querySchema: undefined,
    container: undefined,
    dataSourceId: undefined,
  });
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(true);
  const state = useAgentStore.getState();
  expect(
    state.queuedUserMessagesByChatId[state.currentChatId!]?.page?.sqlEditor
      ?.editorTarget
  ).toEqual(input.editorTarget);
});

test("a changed live connection cannot relabel execution evidence or gain edit authority", () => {
  const input = executionSetup();
  vi.mocked(captureAgentPageSnapshot).mockReturnValue({
    path: "/sql-editor",
    title: "SQL Editor",
    sqlEditor: {
      version: 1,
      project: input.database.project,
      tab: { id: input.tab.id, mode: "SAVED_QUERY" },
      connection: {
        ...input.connection,
        database: "instances/demo/databases/other",
      },
    },
  });
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(true);
  const state = useAgentStore.getState();
  const frozen =
    state.queuedUserMessagesByChatId[state.currentChatId!]?.page?.sqlEditor;
  expect(frozen?.connection).toEqual(input.connection);
  expect(frozen?.editorTarget).toBeUndefined();
});

test("closed executions and mismatched result identities cannot open an Agent handoff", () => {
  const input = executionSetup();
  expect(
    handoffSqlEditorExecution(
      {
        ...input,
        execution: { id: "other-run" },
        kind: "query-error",
        resultIndex: 0,
        resultCount: 1,
      },
      "Diagnose"
    )
  ).toBe(false);
  expect(
    handoffSqlEditorExecution(
      {
        ...input,
        result: create(QueryResultSchema, {
          statement: "SELECT other",
          error: "other",
        }),
        kind: "query-error",
        resultIndex: 0,
        resultCount: 1,
      },
      "Diagnose"
    )
  ).toBe(false);
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 1, resultCount: 2 },
      "Diagnose"
    )
  ).toBe(false);
  expect(useAgentStore.getState().visible).toBe(false);
});

test("public AI readiness allows execution help without reading administrative settings", () => {
  const input = executionSetup();
  const getSetting = vi.spyOn(useAppStore.getState(), "getSettingByName");
  const fetchSetting = vi
    .spyOn(useAppStore.getState(), "getOrFetchSettingByName")
    .mockRejectedValue(new ConnectError("Forbidden", Code.PermissionDenied));
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(true);
  expect(getSetting).not.toHaveBeenCalled();
  expect(fetchSetting).not.toHaveBeenCalled();
});

test.each([undefined, false])(
  "AI readiness %s blocks the execution transfer",
  (aiEnabled) => {
    const input = executionSetup();
    useAppStore.setState({
      serverInfo:
        aiEnabled === undefined
          ? undefined
          : create(ActuatorInfoSchema, {
              workspace: "workspaces/demo",
              aiEnabled,
            }),
    });
    expect(
      handoffSqlEditorExecution(
        { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
        "Diagnose"
      )
    ).toBe(false);
    expect(useAgentStore.getState().visible).toBe(false);
  }
);

test.each(["workspaces/demo", "environments/prod"])(
  "unknown, pending, and newly restrictive %s copy policy block the execution transfer",
  (parent) => {
    const input = executionSetup();
    input.database.effectiveEnvironment = "environments/prod";
    const key = `${parent}/policies/data_query`;
    useAppStore.setState({
      policyMapByName:
        parent === "workspaces/demo"
          ? {}
          : useAppStore.getState().policyMapByName,
    });
    const request = {
      ...input,
      kind: "query-error" as const,
      resultIndex: 0,
      resultCount: 1,
    };
    expect(handoffSqlEditorExecution(request, "Diagnose")).toBe(false);
    useAppStore.setState((state) => ({
      policyMapByName: {
        ...state.policyMapByName,
        "workspaces/demo/policies/data_query": create(PolicySchema, {
          name: "workspaces/demo/policies/data_query",
        }),
        "environments/prod/policies/data_query": create(PolicySchema, {
          name: "environments/prod/policies/data_query",
        }),
      },
      policyRequests: { [key]: Promise.resolve(undefined) },
    }));
    expect(handoffSqlEditorExecution(request, "Diagnose")).toBe(false);
    useAppStore.setState((state) => ({
      policyRequests: {},
      policyMapByName: {
        ...state.policyMapByName,
        [key]: create(PolicySchema, {
          name: key,
          type: PolicyType.DATA_QUERY,
          policy: {
            case: "queryDataPolicy",
            value: create(QueryDataPolicySchema, { disableCopyData: true }),
          },
        }),
      },
    }));
    expect(handoffSqlEditorExecution(request, "Diagnose")).toBe(false);
    expect(useAgentStore.getState().visible).toBe(false);
  }
);

test("project-only copy restrictions retain existing workspace policy semantics", () => {
  const input = executionSetup();
  useAppStore.setState((state) => ({
    policyMapByName: {
      ...state.policyMapByName,
      "projects/demo/policies/data_query": create(PolicySchema, {
        name: "projects/demo/policies/data_query",
        type: PolicyType.DATA_QUERY,
        policy: {
          case: "queryDataPolicy",
          value: create(QueryDataPolicySchema, { disableCopyData: true }),
        },
      }),
    },
  }));
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(true);
});

test("a forbidden workspace policy refresh cannot reuse cached allowance to transfer evidence", async () => {
  const input = executionSetup();
  vi.spyOn(orgPolicyServiceClientConnect, "getPolicy").mockRejectedValueOnce(
    new ConnectError("Forbidden", Code.PermissionDenied)
  );
  await useAppStore.getState().getOrFetchPolicyByParentAndType({
    parentPath: "workspaces/demo",
    policyType: PolicyType.DATA_QUERY,
    refresh: true,
  });
  expect(
    handoffSqlEditorExecution(
      { ...input, kind: "query-error", resultIndex: 0, resultCount: 1 },
      "Diagnose"
    )
  ).toBe(false);
  expect(useAgentStore.getState().visible).toBe(false);
});

test("a copy restriction added after admission blocks the next handoff", () => {
  const input = executionSetup();
  const request = {
    ...input,
    kind: "query-error" as const,
    resultIndex: 0,
    resultCount: 1,
  };
  expect(handoffSqlEditorExecution(request, "Diagnose")).toBe(true);
  const firstChatId = useAgentStore.getState().currentChatId;
  useAppStore.setState({
    policyMapByName: {
      "workspaces/demo/policies/data_query": create(PolicySchema, {
        name: "workspaces/demo/policies/data_query",
        type: PolicyType.DATA_QUERY,
        policy: {
          case: "queryDataPolicy",
          value: create(QueryDataPolicySchema, { disableCopyData: true }),
        },
      }),
    },
  });
  expect(handoffSqlEditorExecution(request, "Diagnose")).toBe(false);
  expect(useAgentStore.getState().currentChatId).toBe(firstChatId);
});

test("a second action leaves the queued prompt intact and opens another normal chat", () => {
  expect(handoffSqlEditorAction("explain-code", "SELECT 1", "Explain")).toBe(
    true
  );
  const first = useAgentStore.getState().currentChatId!;
  expect(handoffSqlEditorAction("find-problems", "SELECT 2", "Check")).toBe(
    true
  );
  const store = useAgentStore.getState();
  const second = store.currentChatId!;
  expect(second).not.toBe(first);
  expect(store.queuedUserMessagesByChatId[first]?.text).toBe("Explain");
  expect(store.queuedUserMessagesByChatId[second]?.text).toBe("Check");
  expect(store.getChat(second)?.capability).toBeUndefined();
});

test.each(["explain-code", "find-problems"] as const)(
  "queues %s with only explicit SQL on the source page",
  (action) => {
    expect(handoffSqlEditorAction(action, "SELECT 1;", "Check statement")).toBe(
      true
    );
    const store = useAgentStore.getState();
    const id = store.currentChatId!;
    expect(store.getChat(id)?.context).toBe("projects/demo");
    expect(store.queuedUserMessagesByChatId[id]).toMatchObject({
      text: "Check statement",
      page: {
        sqlEditor: {
          attachment: {
            kind: action === "explain-code" ? "explain" : "find-problems",
            sql: "SELECT 1;",
          },
        },
      },
    });
    expect(store.visible).toBe(true);
  }
);

test("new-chat selection starts a new normal chat even if the current conversation is idle", () => {
  const store = useAgentStore.getState();
  const previous = store.createChat({
    context: "projects/demo",
    workspaceName: "workspaces/demo",
  });
  store.addMessage({
    chatId: previous.id,
    role: "user",
    content: "Earlier question",
  });
  expect(handoffSqlEditorAction("new-chat", "SELECT 7", "")).toBe(true);
  const next = useAgentStore.getState().currentChatId!;
  expect(next).not.toBe(previous.id);
  expect(store.getDraft(previous.id).text).toBe("");
  expect(store.getMessages(next)).toHaveLength(0);
});

test("selection starts a frozen unsent draft and preserves an existing draft", () => {
  expect(handoffSqlEditorAction("new-chat", "SELECT 1", "")).toBe(true);
  const first = useAgentStore.getState().currentChatId!;
  expect(handoffSqlEditorAction("new-chat", "SELECT 2", "")).toBe(true);
  const store = useAgentStore.getState();
  const second = store.currentChatId!;
  expect(second).not.toBe(first);
  expect(store.getDraft(first).text).toBe("SELECT 1");
  expect(store.getDraft(second)).toMatchObject({
    text: "SELECT 2",
    queuedSqlPage: {
      sqlEditor: { attachment: { kind: "selection", sql: "SELECT 2" } },
    },
  });
  expect(Object.keys(store.queuedUserMessagesByChatId)).toHaveLength(0);
});

test("rejects oversized UTF-8 SQL and pending context before opening a pane", () => {
  expect(
    handoffSqlEditorAction("explain-code", "字".repeat(11000), "Explain")
  ).toBe(false);
  vi.mocked(captureAgentPageSnapshot).mockReturnValue(undefined);
  expect(handoffSqlEditorAction("find-problems", "SELECT 2", "Check")).toBe(
    false
  );
  expect(useAgentStore.getState().visible).toBe(false);
});
