import type { ConditionGroupExpr } from "@/modules/cel/types";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";

export interface ApprovalRuleEditorSnapshot {
  mode: "create" | "edit";
  source: Source;
  title: string;
  description: string;
  condition: ConditionGroupExpr;
  conditionComplete: boolean;
  roles: string[];
  noApprovalRequired: boolean;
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
