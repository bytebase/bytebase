import type { JsonObject } from "@bufbuild/protobuf";
import type { DeniedQueryRequestDraft } from "@/modules/sql-editor/model/accessGrantDraft";
import type { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import type { AgentMaskingPageResource } from "./chatContext";
import type { MaskingSkillSection } from "./skills";
import type {
  AgentSqlActionProvenance,
  AgentSqlEditorSnapshot,
} from "./sqlEditorContext";

export interface ToolDefinition {
  name: string;
  description: string;
  parametersSchema: Record<string, unknown>;
}

export interface ToolCall {
  id: string;
  name: string;
  arguments: string; // JSON-encoded
  metadata?: string; // Opaque provider-specific data (e.g., Gemini thought_signature)
  origin?: "runtime";
}

export interface Message {
  role: "system" | "user" | "assistant" | "tool";
  content?: string;
  toolCalls?: ToolCall[];
  toolCallId?: string;
}

export type AgentChatStatus =
  | "idle"
  | "running"
  | "awaiting_user"
  | "paused"
  | "error";

export type AgentInterruptionReason = "user" | "unexpected";

export type AgentRunMode = "default" | "read-only";

export interface AgentModelCallUsage {
  attemptId?: string;
  purpose: "agent" | "follow-up";
  toolNames: string[];
  totalTokens?: number;
  inputTokens?: number;
  outputTokens?: number;
  cachedInputTokens?: number;
}

export interface AgentRunBudget {
  version: 1;
  runId: string;
  limit: number;
  totalTokensUsed: number;
  hasUnreportedUsage: boolean;
  providerAttemptCount: number;
  revision: number;
}

export interface AgentRunBindings {
  page: AgentChatSnapshot;
  pageToolPath?: string;
  context?: string;
  references: AgentResourceReference[];
  runMode: AgentRunMode;
  capability?: AgentDiagnosticCapability;
  instanceName?: string;
  maskingPage?: AgentMaskingPageResource;
  executionOrigin?: {
    kind: "sql-response";
    messageId: string;
    blockIndex: number;
    sourceHash: string;
  };
}

export interface AgentRunCheckpoint {
  version: 1;
  runId: string;
  suspension: "token-limit" | "awaiting-user" | "interrupted";
  rootUserMessageId: string;
  throughMessageId: string;
  bindings: AgentRunBindings;
  pageToolPath?: string;
  maskingSections: MaskingSkillSection[];
  phase: "working" | "finalizing";
  startupComplete?: boolean;
  referencePreflightPending?: boolean;
  finalizationText?: string;
}

export interface AgentModelAttempt {
  attemptId: string;
  runId: string;
  ordinal: number;
  outcome: "response" | "error" | "aborted";
  usage?: AgentModelCallUsage;
}

export type AgentAttemptReservation =
  | { kind: "allowed"; attemptId: string; ordinal: number }
  | { kind: "token-limit" }
  | { kind: "attempt-limit" }
  | { kind: "superseded" }
  | { kind: "storage-unavailable" };

export interface AgentStoragePressure {
  reason: "budget" | "quota" | "unavailable";
  phase: "admission" | "saving";
  bytes: number;
  limitBytes: number;
  otherScopeBytes?: number;
}

export interface AgentChatSnapshot {
  path: string;
  title: string;
  sqlEditor?: AgentSqlEditorSnapshot;
}

export type AgentEvidenceReference =
  | {
      kind: "issue";
      name: string;
      title: string;
    }
  | {
      kind: "plan";
      name: string;
      title: string;
    }
  | {
      kind: "database";
      name: string;
    };

export interface AgentEvidence {
  project?: string;
  workspace?: string;
  references: AgentEvidenceReference[];
}

export type AgentAnswerEvidence = AgentEvidence | AgentEvidence[];

export type AgentHandoff =
  | { kind: "open-global-masking" }
  | { kind: "open-semantic-types" }
  | { kind: "open-data-classification" }
  | { kind: "open-project-masking-exemptions"; project: string }
  | { kind: "open-database-catalog"; project: string; database: string }
  | { kind: "review-workspace-issues"; workspace: string }
  | {
      kind:
        | "review-project-issues"
        | "review-database-changes"
        | "open-project-instances"
        | "transfer-project-databases"
        | "connect-project-instance"
        | "create-project-database";
      project: string;
    }
  | { kind: "view-failed-tasks"; plan: string }
  | { kind: "open-issue"; issue: string }
  | { kind: "review-issue-plan"; plan: string }
  | { kind: "view-failed-task"; task: string };

export type AgentResponseAction =
  | { kind: "sql-editor-block"; blockIndex: number }
  | { kind: "open"; target: AgentHandoff }
  | { kind: "draft-plan"; project: string; database: string }
  | { kind: "draft-issue-comment"; issue: string; comment: string }
  | { kind: "draft-masking-rule"; draftId: string }
  | { kind: "draft-masking-exemption"; draftId: string }
  | { kind: "draft-semantic-type"; draftId: string }
  | { kind: "draft-approval-rule"; draftId: string }
  | { kind: "review-sql-fix"; draftId: string }
  | { kind: "continue"; prompt: string };

export interface AgentResourceReference {
  kind: "project" | "database" | "issue" | "plan";
  name: string;
  project: string;
  label: string;
}

// This snapshot permits a suggestion, not configuration; clicked workflows recheck access.
export interface AgentQueryMaskingEligibility {
  database: string;
  allowed: boolean;
}

export type AgentDiagnosticCapability = {
  kind: "diagnostic";
  resource: AgentResourceReference;
};

export interface AgentMentionRange {
  start: number;
  end: number;
}

export interface AgentResourceMention {
  resource: AgentResourceReference;
  range: AgentMentionRange;
}

export interface AgentDraft {
  text: string;
  /** Frozen queued SQL origin; null keeps an invalid saved origin blocked until edited. */
  queuedSqlPage?: AgentChatSnapshot | null;
  followUpSourceId?: string;
  mentions?: AgentResourceMention[];
  project?: {
    name: string;
    title: string;
  };
  resource?: AgentResourceReference;
  mention?: AgentMentionRange;
}

export interface AgentSubmittedAccessGrant {
  grant: JsonObject;
  submittedAt: number;
}

export type AgentActionStatus =
  | "SAVED"
  | "MATCHING"
  | "CHANGED"
  | "NOT_FOUND"
  | "UNAVAILABLE"
  | "PENDING"
  | "ACTIVE"
  | "EXPIRED"
  | "REVOKED"
  | "REJECTED"
  | "CANCELED"
  | "UNKNOWN";

export interface AgentActionObservation {
  status: AgentActionStatus;
  observedAt: number;
  revision?: number;
  grant?: JsonObject;
  issue?: JsonObject;
}

interface AgentActionReceiptBase {
  savedAt: number;
  observation?: AgentActionObservation;
}

export type AgentActionReceipt = AgentActionReceiptBase &
  (
    | { kind: "access-grant"; grant: JsonObject }
    | {
        kind: "approval-rule";
        workspaceName: string;
        draftId: string;
        rule: JsonObject;
      }
    | {
        kind: "masking-rule";
        draftId: string;
        policy: string;
        rule: JsonObject;
      }
    | {
        kind: "masking-exemption";
        draftId: string;
        saveId?: string;
        policy: string;
        exemption: JsonObject;
      }
  );

export interface AgentActionOrigin {
  workspaceName: string;
  userEmail: string;
}

export interface AgentMessageMetadata {
  legacySqlStatus?: "DONE" | "FAILED" | "LOADING";
  // An invalid persisted origin stays passive instead of becoming a model prompt.
  sqlExecutionAction?: AgentRunBindings["executionOrigin"] | true;
  sqlEditor?: AgentSqlEditorSnapshot;
  sqlActionProvenance?: AgentSqlActionProvenance;
  // Keep a malformed historical SQL turn distinct from a turn without SQL context.
  sqlEditorContextInvalid?: true;
  apiAttemptId?: string;
  // Lookup provenance only; the source answer grants no authority for this turn.
  followUpSourceId?: string;
  queryResultRetention?: { version: 1; level: "omitted" };
  runPreflight?: true;
  route?: string;
  pending?: boolean;
  hidden?: boolean;
  error?: string;
  runId?: string;
  interruptionReason?: AgentInterruptionReason;
  evidence?: AgentAnswerEvidence;
  handoff?: AgentHandoff;
  actions?: AgentResponseAction[];
  queryMaskingEligibility?: AgentQueryMaskingEligibility;
  maskingRuleDraftHandoff?: {
    draftId: string;
    outcome: "opened" | "applied";
  };
  approvalRuleDraftHandoff?: {
    draftId: string;
    outcome: "opened" | "applied";
  };
  maskingExemptionDraftHandoff?: {
    draftId: string;
    outcome: "opened" | "applied";
    created?: true;
  };
  accessRequestDraft?: DeniedQueryRequestDraft;
  submittedAccessGrants?: AgentSubmittedAccessGrant[];
  actionReceipts?: AgentActionReceipt[];
  semanticTypeDraftHandoff?: {
    draftId: string;
    outcome: "opened";
    created?: true;
  };
  resourceReference?: AgentResourceReference;
  resourceReferences?: AgentResourceReference[];
}

export interface AgentMessage extends Message {
  id: string;
  chatId: string;
  createdTs: number;
  metadata?: AgentMessageMetadata;
}

export interface ApprovalReviewerFlow {
  source: WorkspaceApprovalSetting_Rule_Source;
  title: string;
  roles: string[];
}

export interface AgentChat {
  approvalReviewerLookup?: true;
  approvalReviewerFlow?: ApprovalReviewerFlow | null;
  legacySqlImport?: {
    sourceId: string;
    instance: string;
    database: string;
  } & ({ version: 1; readOnly: true } | { version: 2; readOnly: false });
  apiAttempts?: import("./apiAttempt").AgentApiAttempt[];
  id: string;
  title: string;
  context?: string;
  workspaceName?: string;
  createdTs: number;
  updatedTs: number;
  status: AgentChatStatus;
  totalTokensUsed: number;
  runBudget?: AgentRunBudget;
  runCheckpoint?: AgentRunCheckpoint;
  modelAttempts?: AgentModelAttempt[];
  legacyUsage?: { totalTokensUsed: number; hasUnreportedUsage: boolean };
  lastRunUsage?: {
    runId: string;
    calls: AgentModelCallUsage[];
  };
  hasUnreportedUsage?: boolean;
  page?: AgentChatSnapshot;
  archived: boolean;
  lastError?: string | null;
  requiresAIConfiguration?: boolean;
  interrupted?: boolean;
  interruptionReason?: AgentInterruptionReason;
  runId?: string | null;
  runMode?: AgentRunMode;
  capability?: AgentDiagnosticCapability;
}

export type AgentAskUserKind = "input" | "confirm" | "choose";

export interface AgentAskUserOption {
  label: string;
  value: string;
  description?: string;
  kind?: "custom-input";
  placeholder?: string;
}

export interface AgentPendingAsk {
  toolCallId: string;
  prompt: string;
  kind: AgentAskUserKind;
  inputResourceKind?: "project";
  resourceProject?: string;
  apiPermission?: {
    actionId: string;
    operationId: string;
    expiresAt?: number;
  };
  defaultValue?: string;
  defaultResource?: AgentResourceReference;
  confirmLabel?: string;
  cancelLabel?: string;
  options?: AgentAskUserOption[];
}

export type AgentAskUserResponse =
  | {
      kind: "input";
      answer: string;
    }
  | {
      kind: "confirm";
      answer: string;
      confirmed: boolean;
    }
  | {
      kind: "choose";
      answer: string;
      value: string;
      input?: string;
    };

export type ToolExecutionResult =
  | {
      kind: "tool_result";
      result: string;
    }
  | {
      kind: "done";
      text: string;
      success: boolean;
      handoff?: AgentHandoff;
      actions?: AgentResponseAction[];
    }
  | {
      kind: "ask_user";
      ask: AgentPendingAsk;
    };

interface AgentLoopUsage {
  totalTokensUsed?: number;
}

export type AgentLoopOutcome =
  | ({
      kind: "stopped";
      reason: "provider-attempt-limit";
    } & AgentLoopUsage)
  | ({
      kind: "paused";
      reason: "token-limit";
      phase: "working" | "finalizing";
      finalizationText?: string;
    } & AgentLoopUsage)
  | ({
      kind: "completed";
      text: string;
      success: boolean;
      handoff?: AgentHandoff;
      actions?: AgentResponseAction[];
    } & AgentLoopUsage)
  | ({
      kind: "awaiting_user";
      ask: AgentPendingAsk;
    } & AgentLoopUsage)
  | ({
      kind: "aborted";
    } & AgentLoopUsage)
  | ({
      kind: "error";
      error: Error;
    } & AgentLoopUsage);

export type ToolExecutor = (
  name: string,
  args: Record<string, unknown>,
  toolCallId: string
) => Promise<ToolExecutionResult>;
