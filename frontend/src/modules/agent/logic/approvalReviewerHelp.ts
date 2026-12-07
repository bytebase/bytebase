import { router } from "@/app/router";
import { WORKSPACE_ROUTE_CUSTOM_APPROVAL } from "@/app/router/handles";
import { useAppStore } from "@/stores/app";
import type { Permission } from "@/types";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { useAgentStore } from "../store/agent";
import { getAgentAIConfigurationEnabled } from "./aiConfiguration";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";
import type { ApprovalRuleHelpContext } from "./approvalRuleHelp";

export const APPROVAL_REVIEWER_PERMISSIONS: Permission[] = [
  "bb.settings.get",
  "bb.workspaces.getIamPolicy",
  "bb.projects.getIamPolicy",
  "bb.users.get",
];

export function canStartApprovalReviewerHelp(context: ApprovalRuleHelpContext) {
  const app = useAppStore.getState();
  const agent = useAgentStore.getState();
  const email = app.currentUser?.email;
  const initialized = Boolean(agent.workspaceName || agent.userEmail);
  return Boolean(
    /^workspaces\/[A-Za-z0-9_-]+$/.test(context.workspaceName) &&
      /^users\/.+$/.test(context.userName) &&
      app.workspace?.name === context.workspaceName &&
      app.workspaceResourceName() === context.workspaceName &&
      app.serverInfo?.workspace === context.workspaceName &&
      app.currentUser?.name === context.userName &&
      app.currentUser.workspace === context.workspaceName &&
      email &&
      APPROVAL_REVIEWER_PERMISSIONS.every(app.hasWorkspacePermission) &&
      app.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW) &&
      app.serverInfo.aiEnabled !== false &&
      getAgentAIConfigurationEnabled(app.settingsByName["settings/AI"]) !==
        false &&
      (!initialized ||
        (agent.workspaceName === context.workspaceName &&
          agent.userEmail === email &&
          !agent.storagePressure)) &&
      agent.initializationFailureIdentity !==
        JSON.stringify([context.workspaceName, email]) &&
      router.currentRoute.value.name === WORKSPACE_ROUTE_CUSTOM_APPROVAL
  );
}

export function startApprovalReviewerHelp(
  context: ApprovalRuleHelpContext,
  prompt: string,
  preview?: {
    editor: ApprovalRuleDraftEditorSnapshot;
    isCurrent: () => boolean;
  }
): boolean {
  if (!prompt.trim() || prompt.length > 20_000 || prompt.includes("\0"))
    return false;
  const editor = preview?.editor;
  if (
    editor &&
    (typeof editor.sessionId !== "string" ||
      !editor.sessionId.trim() ||
      editor.sessionId.length > 200 ||
      typeof editor.revision !== "string" ||
      !editor.revision.trim() ||
      editor.revision.length > 20_000 ||
      editor.noApprovalRequired ||
      !Array.isArray(editor.roles) ||
      !editor.roles.length ||
      editor.roles.some(
        (role) =>
          typeof role !== "string" ||
          role.length > 200 ||
          !/^roles\/[A-Za-z0-9_.-]+$/.test(role)
      ))
  )
    return false;
  const reference = editor && {
    sessionId: editor.sessionId,
    revision: editor.revision,
  };
  const page = {
    path: router.currentRoute.value.fullPath,
    title: document.title,
  };
  const current = () =>
    router.currentRoute.value.fullPath === page.path &&
    canStartApprovalReviewerHelp(context) &&
    (!preview ||
      (preview.isCurrent() &&
        preview.editor.sessionId === reference?.sessionId &&
        preview.editor.revision === reference?.revision));
  try {
    if (!current()) return false;
    const initialAgent = useAgentStore.getState();
    if (
      !initialAgent.workspaceName &&
      !initialAgent.userEmail &&
      !initialAgent.setWorkspaceName(
        context.workspaceName,
        useAppStore.getState().currentUser?.email
      )
    )
      return false;
    if (!current() || !useAgentStore.getState().syncState() || !current())
      return false;
    const chat = useAgentStore.getState().createChat({
      context: context.workspaceName,
      workspaceName: context.workspaceName,
      page,
      select: false,
      approvalReviewerLookup: true,
      ...(reference ? { approvalReviewerEditor: reference } : {}),
    });
    if (!current()) return false;
    useAgentStore.getState().setCurrentChat(chat.id);
    if (!current() || useAgentStore.getState().currentChatId !== chat.id)
      return false;
    useAgentStore.getState().queueUserMessage({
      chatId: chat.id,
      text: prompt.trim(),
      page,
      runMode: "read-only",
    });
    const agent = useAgentStore.getState();
    const queued = agent.queuedUserMessagesByChatId[chat.id];
    if (
      !current() ||
      agent.currentChatId !== chat.id ||
      !agent.getChat(chat.id)?.approvalReviewerLookup ||
      (reference &&
        (agent.getChat(chat.id)?.approvalReviewerEditor?.sessionId !==
          reference.sessionId ||
          agent.getChat(chat.id)?.approvalReviewerEditor?.revision !==
            reference.revision)) ||
      queued?.text !== prompt.trim() ||
      queued.runMode !== "read-only" ||
      queued.page.path !== page.path
    )
      return false;
    agent.open();
    return true;
  } catch {
    return false;
  }
}
