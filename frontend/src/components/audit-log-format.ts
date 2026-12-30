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

export const AUDIT_TARGET_COLLECTION_KEYS = {
  databases: "audit-log.target.type.database",
  instances: "audit-log.target.type.instance",
  projects: "audit-log.target.type.project",
  plans: "audit-log.target.type.plan",
  issues: "audit-log.target.type.issue",
  releases: "audit-log.target.type.release",
  rollouts: "audit-log.target.type.rollout",
  users: "audit-log.target.type.user",
  groups: "audit-log.target.type.group",
  roles: "audit-log.target.type.role",
  environments: "audit-log.target.type.environment",
  settings: "audit-log.target.type.setting",
  webhooks: "audit-log.target.type.webhook",
  serviceAccounts: "audit-log.target.type.service-account",
  workloadIdentities: "audit-log.target.type.workload-identity",
  identityProviders: "audit-log.target.type.identity-provider",
  databaseGroups: "audit-log.target.type.database-group",
  changelists: "audit-log.target.type.changelist",
  sheets: "audit-log.target.type.sheet",
  policies: "audit-log.target.type.policy",
  accessGrants: "audit-log.target.type.access-grant",
  maskingExemptions: "audit-log.target.type.masking-exemption",
  auditLogs: "audit-log.target.type.audit-log",
} as const;

export type AuditTargetTypeKey =
  (typeof AUDIT_TARGET_COLLECTION_KEYS)[keyof typeof AUDIT_TARGET_COLLECTION_KEYS];

export interface ParsedAuditTarget {
  typeKey?: AuditTargetTypeKey;
  fallbackTypeLabel?: string;
  primary: string;
  secondary?: { kind: "instance" | "id"; value: string };
  rawResource?: string;
  projectId?: string;
}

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

function resolveRawResource(
  log: AuditLog,
  request: Record<string, unknown> | null,
  response: Record<string, unknown> | null
): string {
  const responseName =
    typeof response?.name === "string" ? response.name.trim() : "";
  const requestName =
    typeof request?.name === "string" ? request.name.trim() : "";

  // For Create* RPCs, the backend records the parent project as log.resource
  // while response.name holds the created child resource path.
  if (
    responseName &&
    (!log.resource || responseName.startsWith(`${log.resource}/`))
  ) {
    return responseName;
  }
  return log.resource || responseName || requestName;
}

/**
 * Extracts target display metadata strictly from the audit log event itself
 * (resource path + its own request/response payload). Never fetches live
 * resource names.
 */
export function extractAuditTarget(log: AuditLog): ParsedAuditTarget {
  const request = parseJsonSafe(log.request);
  const response = parseJsonSafe(log.response);

  const rawResource = resolveRawResource(log, request, response);
  const projectId = extractProjectIdFromAuditLog(log);
  if (!rawResource) {
    return { primary: "-", projectId };
  }

  const segments = rawResource.split("/").filter(Boolean);
  if (segments.length >= 2) {
    const id = segments[segments.length - 1];
    const collection = segments[segments.length - 2];
    const typeKey =
      collection in AUDIT_TARGET_COLLECTION_KEYS
        ? AUDIT_TARGET_COLLECTION_KEYS[
            collection as keyof typeof AUDIT_TARGET_COLLECTION_KEYS
          ]
        : undefined;
    const fallbackTypeLabel = typeKey
      ? undefined
      : collection.charAt(0).toUpperCase() + collection.slice(1);
    const recordedTitle = extractRecordedTitle(request, response);

    const instIdx = segments.indexOf("instances");
    const instanceId =
      instIdx >= 0 && instIdx + 1 < segments.length
        ? segments[instIdx + 1]
        : undefined;

    if (collection === "databases" && instanceId) {
      return {
        typeKey,
        fallbackTypeLabel,
        primary: id,
        secondary: { kind: "instance", value: instanceId },
        rawResource,
        projectId,
      };
    }

    if (recordedTitle && recordedTitle !== id) {
      return {
        typeKey,
        fallbackTypeLabel,
        primary: recordedTitle,
        secondary: { kind: "id", value: id },
        rawResource,
        projectId,
      };
    }

    return {
      typeKey,
      fallbackTypeLabel,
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

      const hasResultError = response.results.some(
        (item) =>
          item &&
          typeof item === "object" &&
          typeof (item as Record<string, unknown>).error === "string" &&
          ((item as Record<string, unknown>).error as string).trim().length > 0
      );
      if (hasResultError) return "error";
    }
    if (
      typeof response.error === "string" &&
      response.error.trim().length > 0
    ) {
      return /permission denied/i.test(response.error) ? "denied" : "error";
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
