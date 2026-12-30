import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import { StatusSchema } from "@/types/proto-es/google/rpc/status_pb";
import {
  AuditLog_Severity,
  AuditLogSchema,
} from "@/types/proto-es/v1/audit_log_service_pb";
import {
  extractAuditResult,
  extractAuditTarget,
  formatAuditAction,
  formatPrettyJson,
} from "./audit-log-format";

describe("formatAuditAction", () => {
  test("converts PascalCase RPC method names into readable actions", () => {
    expect(formatAuditAction("/bytebase.v1.PlanService/CreatePlan")).toBe(
      "Create plan"
    );
    expect(formatAuditAction("/bytebase.v1.SQLService/Query")).toBe("Query");
    expect(
      formatAuditAction("/bytebase.v1.IssueService/CreateIssueComment")
    ).toBe("Create issue comment");
    expect(
      formatAuditAction("/bytebase.v1.SQLReviewService/GetSQLReviewConfig")
    ).toBe("Get SQL review config");
  });

  test("handles dot-separated non-RPC method names", () => {
    expect(formatAuditAction("bb.project.repository.push")).toBe(
      "Bb project repository push"
    );
  });
});

describe("extractAuditTarget", () => {
  test("returns structured database and instance metadata", () => {
    const log = create(AuditLogSchema, {
      resource: "projects/orders/instances/hr-primary/databases/hr_prod_us",
    });
    expect(extractAuditTarget(log)).toEqual({
      typeKey: "audit-log.target.type.database",
      fallbackTypeLabel: undefined,
      primary: "hr_prod_us",
      secondary: { kind: "instance", value: "hr-primary" },
      rawResource: "projects/orders/instances/hr-primary/databases/hr_prod_us",
      projectId: "orders",
    });
  });

  test("resolves created child resource from response.name over parent project resource", () => {
    const createdPlan = create(AuditLogSchema, {
      resource: "projects/orders",
      response: JSON.stringify({
        name: "projects/orders/plans/112",
        title: "Record shipment carrier",
      }),
    });
    expect(extractAuditTarget(createdPlan)).toEqual({
      typeKey: "audit-log.target.type.plan",
      fallbackTypeLabel: undefined,
      primary: "Record shipment carrier",
      secondary: { kind: "id", value: "112" },
      rawResource: "projects/orders/plans/112",
      projectId: "orders",
    });
  });

  test("doesn't label a parent project with the requested plan title", () => {
    const log = create(AuditLogSchema, {
      resource: "projects/orders",
      request: JSON.stringify({ plan: { title: "Add carrier" } }),
      status: create(StatusSchema, { code: 7 }),
    });
    expect(extractAuditTarget(log)).toMatchObject({
      typeKey: "audit-log.target.type.project",
      primary: "orders",
    });
  });

  test("resolves the project and matching request title when only the response identifies the child", () => {
    const log = create(AuditLogSchema, {
      name: "projects/-/auditLogs/1",
      response: JSON.stringify({ name: "projects/orders/issues/1" }),
      request: JSON.stringify({ issue: { title: "Add carrier" } }),
    });
    expect(extractAuditTarget(log)).toMatchObject({
      typeKey: "audit-log.target.type.issue",
      primary: "Add carrier",
      projectId: "orders",
    });
  });

  test("falls back to ID when no title was recorded", () => {
    const withoutTitle = create(AuditLogSchema, {
      resource: "projects/orders/plans/101",
    });
    expect(extractAuditTarget(withoutTitle)).toEqual({
      typeKey: "audit-log.target.type.plan",
      fallbackTypeLabel: undefined,
      primary: "101",
      rawResource: "projects/orders/plans/101",
      projectId: "orders",
    });
  });
});

describe("extractAuditResult", () => {
  test.each(["postgresError", "syntaxError", "commandError"])(
    "recognizes %s without a text error and prioritizes denial",
    (key) => {
      const result = { [key]: { message: "query failed" } };
      const log = create(AuditLogSchema, {
        response: JSON.stringify({ results: [{}, result] }),
      });
      expect(extractAuditResult(log)).toBe("error");
      log.response = JSON.stringify({
        results: [result, { permissionDenied: {} }],
      });
      expect(extractAuditResult(log)).toBe("denied");
    }
  );

  test("detects denied from gRPC status code 7 or SQL response permissionDenied", () => {
    const grpcDenied = create(AuditLogSchema, {
      status: create(StatusSchema, { code: 7, message: "permission denied" }),
    });
    expect(extractAuditResult(grpcDenied)).toBe("denied");

    const sqlDenied = create(AuditLogSchema, {
      response: JSON.stringify({
        results: [
          { permissionDenied: { requiredPermissions: ["bb.sql.select"] } },
        ],
      }),
    });
    expect(extractAuditResult(sqlDenied)).toBe("denied");
  });

  test("treats non-denial SQL result errors and response errors as error", () => {
    const sqlSyntaxError = create(AuditLogSchema, {
      severity: AuditLog_Severity.INFO,
      response: JSON.stringify({
        results: [{ error: 'syntax error at or near "FORM"' }],
      }),
    });
    expect(extractAuditResult(sqlSyntaxError)).toBe("error");

    const topLevelError = create(AuditLogSchema, {
      severity: AuditLog_Severity.INFO,
      response: JSON.stringify({ error: "connection timeout" }),
    });
    expect(extractAuditResult(topLevelError)).toBe("error");
  });

  test("detects error from non-zero status or error severity and defaults to ok", () => {
    const failed = create(AuditLogSchema, {
      severity: AuditLog_Severity.ERROR,
    });
    expect(extractAuditResult(failed)).toBe("error");

    const ok = create(AuditLogSchema, {
      severity: AuditLog_Severity.INFO,
    });
    expect(extractAuditResult(ok)).toBe("ok");
  });
});

describe("formatPrettyJson", () => {
  test("formats valid JSON and preserves raw text for non-JSON", () => {
    expect(formatPrettyJson('{"a":1}')).toBe('{\n  "a": 1\n}');
    expect(formatPrettyJson("not-json")).toBe("not-json");
  });
});
