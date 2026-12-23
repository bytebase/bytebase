import { describe, expect, test } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  getAgentSourceSqlEditorContext,
  isAgentSqlExecutionAttachment,
  normalizeAgentChatSnapshot,
  normalizeAgentSqlEditorSnapshot,
} from "./sqlEditorContext";
import type { AgentMessage } from "./types";

const project = "projects/example";
const tab = { id: "tab-1", mode: "SAVED_QUERY" as const };
const connection = {
  database: "instances/demo/databases/example",
  project,
  engine: Engine.POSTGRES,
  querySchema: "public",
  container: "items",
  dataSourceId: "read",
};
const page = { path: "/sql-editor", title: "SQL Editor" };

describe("SQL context from a source answer", () => {
  const user: AgentMessage = {
    id: "u",
    chatId: "chat",
    role: "user",
    createdTs: 1,
    content: "What is a join?",
  };
  const answer: AgentMessage = {
    ...user,
    id: "a",
    role: "assistant",
    content: "A join combines rows.",
  };
  const snapshot = { version: 1 as const, project, connection };
  const metadata = { sqlEditor: snapshot };

  test("distinguishes a valid legacy answer from a shared normalized SQL snapshot", () => {
    expect(
      getAgentSourceSqlEditorContext([user, answer], answer.id)
    ).toBeUndefined();
    expect(
      getAgentSourceSqlEditorContext(
        [
          { ...user, metadata },
          { ...answer, metadata },
        ],
        answer.id
      )
    ).toEqual({ kind: "ready", snapshot });
  });

  test.each([
    [user, { ...answer, metadata }],
    [{ ...user, metadata }, answer],
    [user, answer, answer],
    [answer],
    [user, { ...answer, chatId: "foreign" }],
    [user, { ...answer, metadata: { pending: true } }],
    [
      user,
      {
        ...answer,
        content: undefined,
        toolCalls: [{ id: "c", name: "get_skill", arguments: "{}" }],
      },
    ],
  ])(
    "never turns an inconsistent or incomplete source into ordinary Workspace context: %j",
    (...messages) => {
      expect(getAgentSourceSqlEditorContext(messages, answer.id)).toEqual({
        kind: "pending",
      });
    }
  );
});

describe("SQL Editor snapshots", () => {
  test("retains a selected Project without claiming a database", () => {
    const snapshot = { version: 1, project, tab };
    expect(normalizeAgentSqlEditorSnapshot(snapshot)).toEqual(snapshot);
  });

  test("retains verified Workspace context without selecting a Project or database", () => {
    expect(normalizeAgentSqlEditorSnapshot({ version: 1 })).toEqual({
      version: 1,
    });
  });

  test("does not restore a database connection as an unscoped Workspace snapshot", () => {
    const malformed = { version: 1 as const, connection };
    expect(normalizeAgentSqlEditorSnapshot(malformed)).toBeUndefined();
    expect(
      normalizeAgentChatSnapshot({ ...page, sqlEditor: malformed })
    ).toBeUndefined();
    expect(
      getAgentSourceSqlEditorContext(
        [
          {
            id: "user",
            chatId: "chat",
            role: "user",
            createdTs: 1,
            metadata: { sqlEditor: malformed },
          },
          {
            id: "answer",
            chatId: "chat",
            role: "assistant",
            createdTs: 2,
            content: "An answer",
            metadata: { sqlEditor: malformed },
          },
        ],
        "answer"
      )
    ).toEqual({ kind: "pending" });
  });

  test.each([
    "instances/demo/databases/example",
    "projects/example/instances/demo/databases/example",
  ])("preserves the full database name %s", (database) => {
    const snapshot = {
      version: 1,
      project,
      tab,
      connection: { ...connection, database },
      viewerObject: { kind: "table", name: "members", schema: "tenant" },
      batchActive: true,
      rowLimit: 100,
      queryOptions: { explainFormat: 0 },
    };
    expect(normalizeAgentSqlEditorSnapshot(snapshot)).toEqual(snapshot);
  });

  test.each([
    { version: 2 },
    { version: 1, project: "" },
    { version: 1, project: "projects/-" },
    { version: 1, project: "projects/example/extra" },
    { version: 1, tab: { id: "tab", mode: "UNKNOWN" } },
    { version: 1, rowLimit: -1 },
    { version: 1, batchActive: "false" },
    { version: 1, queryOptions: { explainFormat: 999 } },
    { version: 1, connection: { ...connection, engine: 9999 } },
    { version: 1, connection: { ...connection, engine: "POSTGRES" } },
    { version: 1, connection: { ...connection, engine: 0 } },
    { version: 1, connection: { ...connection, database: "example" } },
    {
      version: 1,
      connection: { ...connection, database: "instances/demo/databases/-" },
    },
    { version: 1, project: "projects/other", connection },
    {
      version: 1,
      project,
      connection: {
        ...connection,
        database: "projects/other/instances/demo/databases/example",
      },
    },
  ])("rejects malformed or inconsistent SQL context: %j", (snapshot) => {
    expect(normalizeAgentSqlEditorSnapshot(snapshot)).toBeUndefined();
    expect(
      normalizeAgentChatSnapshot({ ...page, sqlEditor: snapshot })
    ).toBeUndefined();
  });

  test("binds editor target provenance to the exact tab and connection", () => {
    const editorTarget = {
      actor: "users/member@example.com",
      workspace: "workspaces/example",
      hostId: "mount-1",
      mountId: "editor-1",
      project,
      tabId: tab.id,
      tabMode: tab.mode,
      modelUri: "inmemory://sql/example",
      modelVersion: 2,
      connection,
      selection: { start: 10, end: 13, caret: 13 },
    };
    const snapshot = { version: 1, project, tab, connection, editorTarget };
    expect(normalizeAgentSqlEditorSnapshot(snapshot)).toEqual(snapshot);
    for (const patch of [
      { tabId: "tab-2" },
      { tabMode: "ADMIN" },
      { mountId: "" },
      { project: "projects/other" },
      { selection: { start: 10, end: 13, caret: 11 } },
      { modelVersion: 0 },
      { selection: { start: 0.25, end: 13 } },
      { selection: { start: 13, end: 10 } },
      { connection: { ...connection, querySchema: "other" } },
      { connection: { ...connection, container: "other" } },
      {
        connection: {
          ...connection,
          database: "projects/example/instances/demo/databases/example",
        },
      },
    ])
      expect(
        normalizeAgentSqlEditorSnapshot({
          ...snapshot,
          editorTarget: { ...editorTarget, ...patch },
        })
      ).toBeUndefined();
  });

  test("allows a nonexecuting editor target for a disconnected Saved Query", () => {
    const snapshot = {
      version: 1,
      project,
      tab,
      editorTarget: {
        actor: "users/member@example.com",
        workspace: "workspaces/example",
        hostId: "mount-1",
        mountId: "editor-1",
        project,
        tabId: tab.id,
        tabMode: tab.mode,
        modelUri: "inmemory://sql/example",
        modelVersion: 2,
        selection: { start: 0, end: 0, caret: 0 },
      },
    };
    expect(normalizeAgentSqlEditorSnapshot(snapshot)).toEqual(snapshot);
    expect(
      normalizeAgentSqlEditorSnapshot({ ...snapshot, connection })
    ).toBeUndefined();
  });

  test("preserves the exact SQL at the 32,768-byte boundary and rejects larger attachments", () => {
    const sql = " ".concat("\u00e9".repeat(16_382), "\r\n ");
    expect(new TextEncoder().encode(sql)).toHaveLength(32_768);
    const snapshot = {
      version: 1,
      project,
      attachment: { kind: "selection", sql },
    };
    expect(normalizeAgentSqlEditorSnapshot(snapshot)).toEqual(snapshot);
    expect(
      normalizeAgentSqlEditorSnapshot({
        ...snapshot,
        attachment: { ...snapshot.attachment, sql: `${sql} ` },
      })
    ).toBeUndefined();
  });

  test("rejects SQL text with no lossless UTF-8 representation", () => {
    expect(
      normalizeAgentSqlEditorSnapshot({
        version: 1,
        attachment: { kind: "selection", sql: "'\ud800'" },
      })
    ).toBeUndefined();
  });

  test("accepts an old page record without converting a malformed SQL field into one", () => {
    expect(normalizeAgentChatSnapshot({ path: "/", title: "Home" })).toEqual({
      path: "/",
      title: "Home",
    });
    expect(
      normalizeAgentChatSnapshot({ ...page, sqlEditor: null })
    ).toBeUndefined();
  });
});

describe("SQL Editor execution evidence", () => {
  const snapshot = { version: 1, project, connection };
  const submitted = "  SELECT 1;\r\n\tSELECT label FROM items;  ";
  const execution = {
    id: "run-1",
    resultIndex: 1,
    resultCount: 2,
    beginTimestampMS: 123,
  };
  const plan = {
    source: "Seq Scan\r\n\tFilter: enabled",
    truncated: true,
    origin: "on-demand",
    executed: false,
    format: "text",
  };
  const error = {
    message: "column not found",
    truncated: false,
    code: "42703",
    detail: "Column label does not exist.",
    hint: "Check the column name.",
    position: { line: 1, column: 8 },
  };
  const base = {
    sql: submitted,
    statement: "SELECT label FROM items;",
    execution,
  };
  const planAttachment = { ...base, kind: "execution-plan", plan };
  const errorAttachment = { ...base, kind: "query-error", error };

  test("projects the selected plan without retaining rows or changing the submitted SQL", () => {
    const normalized = normalizeAgentSqlEditorSnapshot({
      ...snapshot,
      results: [{ rows: ["never-send-results"] }],
      attachment: {
        ...planAttachment,
        rows: ["never-send-rows"],
        execution: { ...execution, duration: 123, rows: ["never-send-rows"] },
        plan: { ...plan, rows: ["never-send-rows"] },
      },
    });
    expect(normalized).toEqual({ ...snapshot, attachment: planAttachment });
    expect(isAgentSqlExecutionAttachment(normalized?.attachment)).toBe(true);
  });

  test("projects only the supplied driver error fields and position", () => {
    const normalized = normalizeAgentSqlEditorSnapshot({
      ...snapshot,
      attachment: {
        ...errorAttachment,
        error: {
          ...error,
          stack: "discard this stack",
          position: { ...error.position, offset: 34 },
        },
      },
    });
    expect(normalized).toEqual({ ...snapshot, attachment: errorAttachment });
    expect(isAgentSqlExecutionAttachment(normalized?.attachment)).toBe(true);
  });

  test.each(["explain", "find-problems", "selection"])(
    "leaves the legacy %s attachment compatible without a connection",
    (kind) => {
      const attachment = { kind, sql: submitted };
      const normalized = normalizeAgentSqlEditorSnapshot({
        version: 1,
        attachment: { ...attachment, plan },
      });
      expect(normalized).toEqual({ version: 1, attachment });
      expect(isAgentSqlExecutionAttachment(normalized?.attachment)).toBe(false);
    }
  );

  test.each([
    ["submitted SQL", "sql", 32_768],
    ["driver statement", "statement", 32_768],
    ["plan source", "source", 32_768],
    ["plan format", "format", 64],
    ["error message", "message", 8192],
    ["error detail", "detail", 4096],
    ["error hint", "hint", 4096],
    ["error code", "code", 128],
    ["execution ID", "id", 128],
  ] as const)("retains %s at its UTF-8 byte limit", (_, field, limit) => {
    const makeAttachment = (value: string) => {
      if (field === "source" || field === "format")
        return { ...planAttachment, plan: { ...plan, [field]: value } };
      if (field === "sql" || field === "statement")
        return { ...planAttachment, [field]: value };
      if (field === "id")
        return { ...planAttachment, execution: { ...execution, id: value } };
      return { ...errorAttachment, error: { ...error, [field]: value } };
    };
    const exact = "\u00e9".repeat(limit / 2);
    const attachment = makeAttachment(exact);
    expect(
      normalizeAgentSqlEditorSnapshot({ ...snapshot, attachment })
    ).toEqual({ ...snapshot, attachment });
    expect(
      normalizeAgentSqlEditorSnapshot({
        ...snapshot,
        attachment: makeAttachment(`${exact} `),
      })
    ).toBeUndefined();
  });

  test.each([
    { connection: undefined },
    { connection: { ...connection, engine: Engine.ENGINE_UNSPECIFIED } },
    { project: undefined },
    { project: "projects/other" },
  ])("requires a verified connection and Project: %j", (patch) => {
    expect(
      normalizeAgentSqlEditorSnapshot({
        ...snapshot,
        ...patch,
        attachment: planAttachment,
      })
    ).toBeUndefined();
  });

  test.each([
    { sql: "" },
    { statement: " \r\n\t " },
    { sql: "SELECT '\0'" },
    { sql: "SELECT '\ud800'" },
    { statement: "SELECT '\u001b'" },
    { statement: "SELECT '\udc00'" },
    { execution: { ...execution, id: "" } },
    { execution: { ...execution, id: "\u0085run" } },
    { execution: { ...execution, resultCount: 0 } },
    { execution: { ...execution, resultIndex: 2 } },
    { execution: { ...execution, resultIndex: -1 } },
    { execution: { ...execution, resultIndex: 0.5 } },
    { execution: { ...execution, resultCount: Number.MAX_SAFE_INTEGER + 1 } },
    { execution: { ...execution, beginTimestampMS: Number.POSITIVE_INFINITY } },
    { execution: { ...execution, beginTimestampMS: Number.NEGATIVE_INFINITY } },
    { execution: { ...execution, beginTimestampMS: 1.5 } },
    { execution: { ...execution, beginTimestampMS: -1 } },
    { plan: { ...plan, source: "plan\u007f" } },
    { plan: { ...plan, origin: "inferred" } },
    { plan: { ...plan, executed: "false" } },
    { plan: { ...plan, truncated: undefined } },
    { plan: { ...plan, format: null } },
  ])("rejects malformed execution-plan evidence: %j", (patch) => {
    expect(
      normalizeAgentSqlEditorSnapshot({
        ...snapshot,
        attachment: { ...planAttachment, ...patch },
      })
    ).toBeUndefined();
  });

  test.each([
    { message: undefined },
    { message: "\0message" },
    { truncated: 0 },
    { code: 42_703 },
    { detail: "\udc00" },
    { hint: "hint\u0007" },
    { position: { line: 0, column: 1 } },
    { position: { line: 1, column: 0 } },
    { position: { line: 1.5, column: 1 } },
    { position: { line: 1, column: Number.MAX_SAFE_INTEGER + 1 } },
    { position: { line: 1 } },
  ])("rejects malformed query-error evidence: %j", (patch) => {
    expect(
      normalizeAgentSqlEditorSnapshot({
        ...snapshot,
        attachment: { ...errorAttachment, error: { ...error, ...patch } },
      })
    ).toBeUndefined();
  });

  test("does not invent absent optional diagnostics or execution timestamps", () => {
    const attachment = {
      ...errorAttachment,
      execution: { id: "run-3", resultIndex: 0, resultCount: 1 },
      error: { message: "Unknown operator", truncated: false },
    };
    expect(
      normalizeAgentSqlEditorSnapshot({ ...snapshot, attachment })
    ).toEqual({ ...snapshot, attachment });
  });
});
