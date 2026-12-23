import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { QueryResultSchema } from "@/types/proto-es/v1/sql_service_pb";
import { createSqlExecutionAttachment } from "./executionEvidence";

const execution = {
  id: "execution-1",
  resultIndex: 0,
  resultCount: 1,
  beginTimestampMS: 1000,
};
const sql = "SELECT emp_no FROM employee LIMIT 5;";

test("plan evidence keeps submitted and selected SQL separate and never includes rows", () => {
  const result = create(QueryResultSchema, {
    statement:
      "WITH result AS (SELECT emp_no FROM employee LIMIT 5) SELECT * FROM result LIMIT 100",
    columnNames: ["private_column"],
    rows: [
      { values: [{ kind: { case: "stringValue", value: "private-value" } }] },
    ],
  });
  const evidence = createSqlExecutionAttachment({
    kind: "execution-plan",
    sql,
    execution,
    result,
    plan: {
      source: "Seq Scan on employee",
      origin: "execution",
      executed: false,
    },
  });
  expect(evidence).toEqual({
    kind: "execution-plan",
    sql,
    statement: result.statement,
    execution,
    plan: {
      source: "Seq Scan on employee",
      origin: "execution",
      executed: false,
      truncated: false,
    },
  });
  expect(JSON.stringify(evidence)).not.toContain("private");
});

test("plan evidence is UTF-8 bounded and declares truncation without cutting SQL", () => {
  const result = create(QueryResultSchema, { statement: sql });
  const evidence = createSqlExecutionAttachment({
    kind: "execution-plan",
    sql,
    execution,
    result,
    plan: { source: "字".repeat(12000), origin: "on-demand", executed: false },
  });
  expect(evidence?.kind).toBe("execution-plan");
  if (evidence?.kind !== "execution-plan")
    throw new Error("Expected plan evidence");
  expect(evidence.plan.truncated).toBe(true);
  expect(evidence.plan.source.isWellFormed()).toBe(true);
  expect(
    new TextEncoder().encode(evidence.plan.source).length
  ).toBeLessThanOrEqual(32768);
  expect(evidence.sql).toBe(sql);
  expect(
    createSqlExecutionAttachment({
      kind: "execution-plan",
      sql: "字".repeat(12000),
      execution,
      result,
      plan: { source: "plan", origin: "execution", executed: false },
    })
  ).toBeUndefined();
});

test("error evidence projects only the selected error and its hint and SQLSTATE", () => {
  const result = create(QueryResultSchema, {
    statement: "SELECT hiredate FROM employee",
    error: 'column "hiredate" does not exist',
    detailedError: {
      case: "postgresError",
      value: {
        code: "42703",
        hint: "Perhaps hire_date",
        detail: "selected detail",
        internalQuery: "not part of the attachment",
      },
    },
  });
  const evidence = createSqlExecutionAttachment({
    kind: "query-error",
    sql,
    execution,
    result,
  });
  expect(evidence).toMatchObject({
    kind: "query-error",
    sql,
    statement: result.statement,
    error: {
      message: result.error,
      code: "42703",
      hint: "Perhaps hire_date",
      detail: "selected detail",
      truncated: false,
    },
  });
  expect(JSON.stringify(evidence)).not.toContain("internalQuery");
});

test("missing plans, permission errors, malformed text, and unidentifiable batch statements are not transferable", () => {
  const result = create(QueryResultSchema, { statement: sql });
  expect(
    createSqlExecutionAttachment({
      kind: "execution-plan",
      sql,
      execution,
      result,
      plan: { source: "", origin: "execution", executed: false },
    })
  ).toBeUndefined();
  expect(
    createSqlExecutionAttachment({
      kind: "query-error",
      sql,
      execution,
      result: create(QueryResultSchema, {
        error: "denied",
        detailedError: { case: "permissionDenied", value: {} },
      }),
    })
  ).toBeUndefined();
  expect(
    createSqlExecutionAttachment({
      kind: "query-error",
      sql,
      execution,
      result: create(QueryResultSchema, { statement: sql, error: "bad\ud800" }),
    })
  ).toBeUndefined();
  expect(
    createSqlExecutionAttachment({
      kind: "query-error",
      sql,
      execution: { ...execution, resultCount: 2 },
      result: create(QueryResultSchema, { error: "bad query" }),
    })
  ).toBeUndefined();
});
