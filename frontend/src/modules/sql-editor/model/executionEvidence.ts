import type {
  AgentSqlExecutionAttachment,
  AgentSqlExecutionRef,
} from "@/modules/agent/logic/sqlEditorContext";
import type { QueryResult } from "@/types/proto-es/v1/sql_service_pb";

export interface SqlEditorExecutionIdentity {
  id: string;
  beginTimestampMS?: number;
}

type EvidenceInput = {
  sql: string;
  execution: AgentSqlExecutionRef;
  result: QueryResult;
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

const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true });
const validText = (value: string) =>
  value.isWellFormed() &&
  !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(value);

function bound(value: string, limit: number) {
  if (!validText(value)) return undefined;
  const bytes = encoder.encode(value);
  if (bytes.length <= limit) return { text: value, truncated: false };
  let end = limit;
  while ((bytes[end] & 0xc0) === 0x80) end--;
  return { text: decoder.decode(bytes.subarray(0, end)), truncated: true };
}

export function createSqlExecutionAttachment(
  input: EvidenceInput
): AgentSqlExecutionAttachment | undefined {
  const { sql, execution, result } = input;
  if (!sql.trim() || !validText(sql) || encoder.encode(sql).length > 32768)
    return undefined;
  const statement =
    result.statement || (execution.resultCount === 1 ? sql : "");
  if (
    !statement.trim() ||
    !validText(statement) ||
    encoder.encode(statement).length > 32768
  )
    return undefined;
  const base = { sql, statement, execution: { ...execution } };
  if (input.kind === "execution-plan") {
    const source = bound(input.plan.source, 32768);
    if (!source?.text.trim()) return undefined;
    return {
      ...base,
      kind: input.kind,
      plan: {
        source: source.text,
        truncated: source.truncated,
        origin: input.plan.origin,
        executed: input.plan.executed,
        ...(input.plan.format ? { format: input.plan.format } : {}),
      },
    };
  }
  if (!result.error || result.detailedError.case === "permissionDenied")
    return undefined;
  const message = bound(result.error, 8192);
  if (!message?.text.trim()) return undefined;
  const error: Extract<
    AgentSqlExecutionAttachment,
    { kind: "query-error" }
  >["error"] = { message: message.text, truncated: message.truncated };
  if (result.detailedError.case === "postgresError") {
    const pg = result.detailedError.value;
    for (const [key, limit] of [
      ["code", 128],
      ["detail", 4096],
      ["hint", 4096],
    ] as const) {
      if (!pg[key]) continue;
      const value = bound(pg[key], limit);
      if (!value) return undefined;
      error[key] = value.text;
      error.truncated ||= value.truncated;
    }
    if (pg.position > 0 && pg.position <= Array.from(statement).length + 1) {
      const prefix = Array.from(statement)
        .slice(0, pg.position - 1)
        .join("")
        .split("\n");
      error.position = {
        line: prefix.length,
        column: prefix.at(-1)!.length + 1,
      };
    }
  } else if (result.detailedError.case === "syntaxError") {
    const position = result.detailedError.value.startPosition;
    if (position && position.line > 0 && position.column > 0)
      error.position = { line: position.line, column: position.column };
  }
  return { ...base, kind: input.kind, error };
}
