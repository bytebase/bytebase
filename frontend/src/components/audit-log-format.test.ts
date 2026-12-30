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
  test("shows database and instance for database resources", () => {
    const log = create(AuditLogSchema, {
      resource: "projects/orders/instances/hr-primary/databases/hr_prod_us",
    });
    expect(extractAuditTarget(log)).toEqual({
      typeLabel: "Database",
      primary: "hr_prod_us",
      secondary: "Instance: hr-primary",
      rawResource: "projects/orders/instances/hr-primary/databases/hr_prod_us",
      projectId: "orders",
    });
  });

  test("uses title recorded in the event payload and falls back to ID", () => {
    const withTitle = create(AuditLogSchema, {
      resource: "projects/orders/plans/112",
      response: JSON.stringify({ title: "Record shipment carrier" }),
    });
    expect(extractAuditTarget(withTitle)).toEqual({
      typeLabel: "Plan",
      primary: "Record shipment carrier",
      secondary: "ID: 112",
      rawResource: "projects/orders/plans/112",
      projectId: "orders",
    });

    const withoutTitle = create(AuditLogSchema, {
      resource: "projects/orders/plans/101",
    });
    expect(extractAuditTarget(withoutTitle)).toEqual({
      typeLabel: "Plan",
      primary: "101",
      rawResource: "projects/orders/plans/101",
      projectId: "orders",
    });
  });
});

describe("extractAuditResult", () => {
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
