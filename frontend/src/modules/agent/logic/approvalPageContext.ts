import { SHA256 } from "crypto-js";
import type { ConditionGroupExpr } from "@/modules/cel/types";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import type { ApprovalReviewerFlow } from "./types";

export function normalizeApprovalReviewerFlow(
  value: unknown
): ApprovalReviewerFlow | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const { source, title, roles } = value as Partial<ApprovalReviewerFlow>;
  if (
    typeof source !== "number" ||
    !Number.isInteger(source) ||
    !Source[source] ||
    typeof title !== "string" ||
    !Array.isArray(roles) ||
    !roles.length ||
    roles.some(
      (role) =>
        typeof role !== "string" ||
        role.length > 200 ||
        !/^roles\/[A-Za-z0-9_.-]+$/.test(role)
    )
  )
    return null;
  const flow = { source, title, roles: [...roles] };
  return JSON.stringify(flow).length <= 20_000 ? flow : null;
}

export interface SavedApprovalRuleTarget {
  index: number;
  baselineHash: string;
}

export function approvalRuleBaselineHash(baseline: string): string {
  return SHA256(baseline).toString();
}

export function isSavedApprovalRuleTarget(
  value: unknown
): value is SavedApprovalRuleTarget {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const { index, baselineHash } = value as Partial<SavedApprovalRuleTarget>;
  return (
    typeof index === "number" &&
    Number.isSafeInteger(index) &&
    index >= 0 &&
    typeof baselineHash === "string" &&
    /^[a-f0-9]{64}$/.test(baselineHash)
  );
}

export interface ApprovalRuleEditorSnapshot {
  mode: "create" | "edit";
  source: Source;
  title: string;
  description: string;
  condition: ConditionGroupExpr;
  conditionComplete: boolean;
  roles: string[];
  noApprovalRequired: boolean;
  savedRule?: SavedApprovalRuleTarget;
}

interface EditorScope {
  workspaceName: string;
  userName: string;
}
interface Registration {
  scope: EditorScope;
  getSnapshot: () =>
    | ApprovalRuleEditorSnapshot
    | undefined
    | Promise<ApprovalRuleEditorSnapshot | undefined>;
}
let registration: Registration | undefined;

export function registerApprovalRuleEditor(
  scope: EditorScope,
  getSnapshot: Registration["getSnapshot"]
): () => void {
  const owner = { scope: { ...scope }, getSnapshot };
  registration = owner;
  return () => {
    if (registration === owner) registration = undefined;
  };
}

type ApprovalRuleEditorContext =
  | { status: "not_open" | "unavailable" }
  | (Omit<ApprovalRuleEditorSnapshot, "source"> & {
      status: "available";
      provenance: "local-unsaved";
      source: string;
    });

export async function getApprovalRuleEditorContext(
  scope: EditorScope
): Promise<ApprovalRuleEditorContext> {
  const owner = registration;
  if (
    !owner ||
    owner.scope.userName !== scope.userName ||
    owner.scope.workspaceName !== scope.workspaceName
  ) {
    return { status: "not_open" };
  }
  try {
    const snapshot = await owner.getSnapshot();
    if (registration !== owner || !snapshot) return { status: "unavailable" };
    const serialized = JSON.stringify(snapshot);
    if (serialized.length > 20000) return { status: "unavailable" };
    return {
      ...JSON.parse(serialized),
      source: Source[snapshot.source] ?? "UNKNOWN",
      status: "available",
      provenance: "local-unsaved",
    };
  } catch {
    return { status: "unavailable" };
  }
}
