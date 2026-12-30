import { toJsonString } from "@bufbuild/protobuf";
import { AnySchema } from "@bufbuild/protobuf/wkt";
import { StatusSchema } from "@/types/proto-es/google/rpc/status_pb";
import {
  type AuditLog,
  AuditLog_Severity,
} from "@/types/proto-es/v1/audit_log_service_pb";
import { protobufJsonRegistry } from "@/types/protobufJsonRegistry";

const ACRONYMS = new Set([
  "SQL",
  "IAM",
  "SSO",
  "IDP",
  "MCP",
  "VCS",
  "URL",
  "API",
  "DB",
  "DML",
  "DDL",
  "CSV",
  "JSON",
  "XLSX",
  "TLS",
  "SSL",
  "SSH",
  "MFA",
  "JIT",
  "UI",
  "ID",
]);

/**
 * Derives a human-readable action name from an RPC method string without a
 * hardcoded lookup table.
 * Examples:
 * - "/bytebase.v1.PlanService/CreatePlan" -> "Create plan"
 * - "/bytebase.v1.SQLService/Query" -> "Query"
 * - "/bytebase.v1.SQLReviewService/GetSQLReviewConfig" -> "Get SQL review config"
 */
export function formatAuditAction(method: string): string {
  if (!method) return "-";
  const slashIdx = method.lastIndexOf("/");
  const raw = slashIdx >= 0 ? method.slice(slashIdx + 1) : method;
  if (!raw) return method;

  // Handle dot/underscore/hyphen separated non-RPC method names (e.g. bb.project.repository.push)
  if (raw.includes(".") || raw.includes("_") || raw.includes("-")) {
    const parts = raw.split(/[._-]+/).filter(Boolean);
    if (parts.length === 0) return raw;
    return parts
      .map((part, i) => {
        const upper = part.toUpperCase();
        if (ACRONYMS.has(upper)) return upper;
        const lower = part.toLowerCase();
        return i === 0 ? lower[0].toUpperCase() + lower.slice(1) : lower;
      })
      .join(" ");
  }

  // Split PascalCase into words while keeping acronyms intact.
  const words = raw
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1 $2")
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .split(/\s+/)
    .filter(Boolean);

  if (words.length === 0) return raw;
  return words
    .map((word, idx) => {
      if (ACRONYMS.has(word)) return word;
      const lower = word.toLowerCase();
      return idx === 0 ? lower[0].toUpperCase() + lower.slice(1) : lower;
    })
    .join(" ");
}

export interface ParsedAuditTarget {
  typeLabel?: string;
  primary: string;
  secondary?: string;
  rawResource?: string;
  projectId?: string;
}

const COLLECTION_LABELS: Record<string, string> = {
  databases: "Database",
  instances: "Instance",
  projects: "Project",
  plans: "Plan",
  issues: "Issue",
  releases: "Release",
  rollouts: "Rollout",
  users: "User",
  groups: "Group",
  roles: "Role",
  environments: "Environment",
  settings: "Setting",
  webhooks: "Webhook",
  serviceAccounts: "Service account",
  workloadIdentities: "Workload identity",
  identityProviders: "Identity provider",
  databaseGroups: "Database group",
  changelists: "Changelist",
  sheets: "Sheet",
  policies: "Policy",
  accessGrants: "Access grant",
  maskingExemptions: "Masking exemption",
  auditLogs: "Audit log",
};

function parseJsonSafe(raw: string): Record<string, unknown> | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

function extractRecordedTitle(
  request: Record<string, unknown> | null,
  response: Record<string, unknown> | null
): string | undefined {
  const candidates: unknown[] = [
    response?.title,
    request?.title,
    (request?.plan as Record<string, unknown> | undefined)?.title,
    (request?.issue as Record<string, unknown> | undefined)?.title,
    (request?.release as Record<string, unknown> | undefined)?.title,
    (request?.project as Record<string, unknown> | undefined)?.title,
    (request?.instance as Record<string, unknown> | undefined)?.title,
    (request?.role as Record<string, unknown> | undefined)?.title,
    (request?.group as Record<string, unknown> | undefined)?.title,
    (request?.environment as Record<string, unknown> | undefined)?.title,
  ];
  for (const candidate of candidates) {
    if (typeof candidate === "string" && candidate.trim().length > 0) {
      return candidate.trim();
    }
  }
  return undefined;
}

export function extractProjectIdFromAuditLog(
  log: AuditLog
): string | undefined {
  for (const candidate of [log.resource, log.name]) {
    if (!candidate) continue;
    const match = candidate.match(/^projects\/([^/]+)/);
    if (match && match[1] !== "-") {
      return match[1];
    }
  }
  return undefined;
}

/**
 * Extracts target display info strictly from the audit log event itself
 * (resource path + its own request/response payload). Never fetches live
 * resource names.
 */
export function extractAuditTarget(log: AuditLog): ParsedAuditTarget {
  const request = parseJsonSafe(log.request);
  const response = parseJsonSafe(log.response);

  const rawResource =
    log.resource ||
    (typeof response?.name === "string" ? response.name : "") ||
    (typeof request?.name === "string" ? request.name : "");

  const projectId = extractProjectIdFromAuditLog(log);
  if (!rawResource) {
    return { primary: "-", projectId };
  }

  const segments = rawResource.split("/").filter(Boolean);
  // Find the last collection/id pair.
  if (segments.length >= 2) {
    const id = segments[segments.length - 1];
    const collection = segments[segments.length - 2];
    const typeLabel =
      COLLECTION_LABELS[collection] ??
      collection.charAt(0).toUpperCase() + collection.slice(1);
    const recordedTitle = extractRecordedTitle(request, response);

    // Special case: database path includes instance context.
    const instIdx = segments.indexOf("instances");
    const instanceId =
      instIdx >= 0 && instIdx + 1 < segments.length
        ? segments[instIdx + 1]
        : undefined;

    if (collection === "databases" && instanceId) {
      return {
        typeLabel,
        primary: id,
        secondary: `Instance: ${instanceId}`,
        rawResource,
        projectId,
      };
    }

    if (recordedTitle && recordedTitle !== id) {
      return {
        typeLabel,
        primary: recordedTitle,
        secondary: `ID: ${id}`,
        rawResource,
        projectId,
      };
    }

    return {
      typeLabel,
      primary: id,
      rawResource,
      projectId,
    };
  }

  return {
    primary: rawResource,
    rawResource,
    projectId,
  };
}

export type AuditResultKind = "ok" | "denied" | "error";

export function extractAuditResult(log: AuditLog): AuditResultKind {
  // gRPC PERMISSION_DENIED = 7
  if (log.status?.code === 7) return "denied";

  const response = parseJsonSafe(log.response);
  if (response) {
    if (response.permissionDenied) return "denied";
    if (Array.isArray(response.results)) {
      const hasDenied = response.results.some(
        (item) =>
          item &&
          typeof item === "object" &&
          ("permissionDenied" in item ||
            (typeof (item as Record<string, unknown>).error === "string" &&
              /permission denied/i.test(
                (item as Record<string, unknown>).error as string
              )))
      );
      if (hasDenied) return "denied";
    }
  }

  if (log.status && log.status.code !== 0) return "error";
  if (
    log.severity === AuditLog_Severity.ERROR ||
    log.severity === AuditLog_Severity.CRITICAL ||
    log.severity === AuditLog_Severity.ALERT ||
    log.severity === AuditLog_Severity.EMERGENCY
  ) {
    return "error";
  }

  return "ok";
}

export function formatPrettyJson(raw: string): string {
  if (!raw) return "";
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

export function formatAuditStatusJson(log: AuditLog): string {
  if (!log.status) return "";
  return formatPrettyJson(
    toJsonString(StatusSchema, log.status, {
      registry: protobufJsonRegistry,
    })
  );
}

export function formatAuditServiceDataJson(log: AuditLog): string {
  if (!log.serviceData) return "";
  return formatPrettyJson(
    toJsonString(AnySchema, log.serviceData, {
      registry: protobufJsonRegistry,
    })
  );
}
