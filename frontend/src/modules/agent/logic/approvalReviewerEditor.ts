import { useAppStore } from "@/stores/app";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { APPROVAL_REVIEWER_PERMISSIONS } from "./approvalReviewerHelp";
import {
  type ApprovalRuleDraftEditorSnapshot,
  getApprovalRuleEditorSnapshot,
} from "./approvalRuleDraftTarget";
import type { ApprovalRuleHelpContext } from "./approvalRuleHelp";

export interface ApprovalReviewerEditorRef {
  sessionId: string;
  revision: string;
}

export async function getApprovalReviewerEditorSnapshot(
  context: ApprovalRuleHelpContext,
  expected: ApprovalReviewerEditorRef,
  isCurrent: () => boolean
): Promise<ApprovalRuleDraftEditorSnapshot> {
  const reference = { ...expected };
  const assertCurrent = () => {
    const app = useAppStore.getState();
    if (
      !reference.sessionId ||
      reference.sessionId.length > 200 ||
      !reference.revision ||
      reference.revision.length > 20_000 ||
      !isCurrent() ||
      app.workspace?.name !== context.workspaceName ||
      app.workspaceResourceName() !== context.workspaceName ||
      app.serverInfo?.workspace !== context.workspaceName ||
      app.currentUser?.workspace !== context.workspaceName ||
      app.currentUser?.name !== context.userName ||
      !app.currentUser.email ||
      !APPROVAL_REVIEWER_PERMISSIONS.every(app.hasWorkspacePermission) ||
      !app.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
    ) {
      throw new Error(
        'The approval rule preview is unavailable. Check your access and click "Who can review?" again from the current form.'
      );
    }
  };
  assertCurrent();
  const snapshot = await getApprovalRuleEditorSnapshot(context);
  assertCurrent();
  if (
    !snapshot ||
    snapshot.sessionId !== reference.sessionId ||
    snapshot.revision !== reference.revision ||
    snapshot.noApprovalRequired ||
    !snapshot.roles.length ||
    snapshot.roles.some(
      (role) => role.length > 200 || !/^roles\/[A-Za-z0-9_.-]+$/.test(role)
    )
  ) {
    throw new Error(
      'The approval rule form changed or is unavailable. Click "Who can review?" again from the current form.'
    );
  }
  return snapshot;
}
