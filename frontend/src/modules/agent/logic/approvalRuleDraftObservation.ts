import { ExprType } from "@/modules/cel/types";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { isSavedApprovalRuleTarget } from "./approvalPageContext";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";
import { getCurrentTurnToolCalls } from "./toolObservations";
import type { Message } from "./types";

const toolName = "get_approval_rule_draft";

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isSnapshot(
  value: unknown,
  chatId: string
): value is ApprovalRuleDraftEditorSnapshot {
  if (!isRecord(value)) return false;
  return (
    typeof value.sessionId === "string" &&
    !!value.sessionId.trim() &&
    value.sessionId.length <= 200 &&
    typeof value.revision === "string" &&
    !!value.revision.trim() &&
    (value.mode === "create" || value.mode === "edit") &&
    (value.mode === "create"
      ? value.savedRule === undefined
      : isSavedApprovalRuleTarget(value.savedRule)) &&
    typeof value.source === "number" &&
    [
      Source.SOURCE_UNSPECIFIED,
      Source.CHANGE_DATABASE,
      Source.CREATE_DATABASE,
      Source.REQUEST_ROLE,
      Source.REQUEST_ACCESS,
    ].includes(value.source) &&
    typeof value.title === "string" &&
    typeof value.description === "string" &&
    isRecord(value.condition) &&
    value.condition.type === ExprType.ConditionGroup &&
    (value.condition.operator === "_&&_" ||
      value.condition.operator === "_||_") &&
    Array.isArray(value.condition.args) &&
    typeof value.conditionComplete === "boolean" &&
    Array.isArray(value.roles) &&
    value.roles.every((role) => typeof role === "string") &&
    typeof value.noApprovalRequired === "boolean" &&
    (value.chatId === undefined || value.chatId === chatId) &&
    JSON.stringify(value).length <= 20_000
  );
}

export function getObservedApprovalRuleDraft(
  messages: readonly Message[],
  chatId: string
): ApprovalRuleDraftEditorSnapshot | undefined {
  const lastUser = messages.findLastIndex((message) => message.role === "user");
  if (lastUser < 0) return undefined;
  const latestRead = messages
    .slice(lastUser + 1)
    .findLast(
      (message) =>
        message.role === "assistant" &&
        message.toolCalls?.some((call) => call.name === toolName)
    );
  const call = latestRead?.toolCalls?.findLast(
    (call) => call.name === toolName
  );
  if (!call) return undefined;
  try {
    // Malformed calls are omitted by tool observations, but still invalidate older reads.
    if (
      !isRecord(JSON.parse(call.arguments)) ||
      latestRead?.toolCalls?.filter((other) => other.id === call.id).length !==
        1
    )
      return undefined;
    const observation = getCurrentTurnToolCalls(messages).findLast(
      (observation) => observation.name === toolName
    );
    if (!observation?.result) return undefined;
    const value: unknown = JSON.parse(observation.result);
    if (
      !isRecord(value) ||
      value.status !== "unsaved" ||
      value.provenance !== "local-unsaved" ||
      !isSnapshot(value.draft, chatId)
    )
      return undefined;
    return structuredClone(value.draft);
  } catch {
    return undefined;
  }
}
