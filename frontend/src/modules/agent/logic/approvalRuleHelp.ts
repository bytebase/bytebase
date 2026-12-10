import { router } from "@/app/router";
import { useAppStore } from "@/stores/app";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { type AgentState, useAgentStore } from "../store/agent";
import { getAgentAIConfigurationEnabled } from "./aiConfiguration";
import { isSavedApprovalRuleTarget } from "./approvalPageContext";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";

export interface ApprovalRuleHelpContext {
  workspaceName: string;
  userName: string;
}

function ownsWorkspace(context: ApprovalRuleHelpContext, state: AgentState) {
  const app = useAppStore.getState();
  return (
    /^workspaces\/[A-Za-z0-9_-]+$/.test(context.workspaceName) &&
    /^users\/.+$/.test(context.userName) &&
    app.currentUser?.name === context.userName &&
    app.currentUser.workspace === context.workspaceName &&
    !!app.currentUser.email &&
    app.workspace?.name === context.workspaceName &&
    app.serverInfo?.workspace === context.workspaceName &&
    app.workspaceResourceName() === context.workspaceName &&
    state.workspaceName === context.workspaceName &&
    state.userEmail === app.currentUser.email &&
    app.hasWorkspacePermission("bb.settings.get") &&
    app.hasWorkspacePermission("bb.settings.set") &&
    app.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW) &&
    app.serverInfo.aiEnabled !== false &&
    getAgentAIConfigurationEnabled(app.settingsByName["settings/AI"]) !== false
  );
}

export function canStartApprovalRuleHelp(
  context: ApprovalRuleHelpContext,
  chatId?: string,
  state = useAgentStore.getState()
): boolean {
  try {
    if (!ownsWorkspace(context, state)) return false;
    if (chatId === undefined) return true;
    const chat = state.chats.find((item) => item.id === chatId);
    if (
      !chat ||
      chat.workspaceName !== context.workspaceName ||
      chat.context !== context.workspaceName ||
      chat.archived ||
      chat.status !== "idle" ||
      chat.capability ||
      chat.legacySqlImport ||
      chat.runCheckpoint ||
      (chat.runMode !== undefined && chat.runMode !== "default") ||
      state.remoteBusyChatIds[chatId] ||
      state.pendingAskByChatId[chatId] ||
      state.queuedUserMessagesByChatId[chatId] ||
      state.queuedUserMessageInFlightByChatId[chatId] ||
      state.abortControllersByChatId[chatId] ||
      state.followUpQueuesByChatId[chatId]?.messages.length ||
      state.followUpDrainChatIds[chatId]
    )
      return false;
    const draft = state.draftsByChatId[chatId];
    return !(
      draft &&
      (draft.text.trim() ||
        draft.resource ||
        draft.project ||
        draft.mention ||
        draft.mentions?.length ||
        draft.followUpSourceId !== undefined ||
        draft.queuedSqlPage !== undefined)
    );
  } catch {
    return false;
  }
}

export function startApprovalRuleHelp(options: {
  context: ApprovalRuleHelpContext;
  editor: ApprovalRuleDraftEditorSnapshot;
  prompt: string;
  isCurrent: () => boolean;
  bindChat: (chatId: string) => boolean;
}): boolean {
  const { context, editor, prompt, isCurrent, bindChat } = options;
  const source = editor.source;
  const mode = editor.mode;
  const savedRule = editor.savedRule ? { ...editor.savedRule } : undefined;
  const sessionId = editor.sessionId;
  const revision = editor.revision;
  if (
    (mode !== "create" && mode !== "edit") ||
    (mode === "edit"
      ? !isSavedApprovalRuleTarget(savedRule)
      : savedRule !== undefined) ||
    !sessionId?.trim() ||
    !revision?.trim() ||
    ![
      Source.SOURCE_UNSPECIFIED,
      Source.CHANGE_DATABASE,
      Source.CREATE_DATABASE,
      Source.REQUEST_ROLE,
      Source.REQUEST_ACCESS,
    ].includes(source) ||
    !prompt.trim() ||
    prompt.length > 20_000 ||
    prompt.includes("\0")
  )
    return false;
  const page = {
    path: router.currentRoute.value.fullPath,
    title: document.title,
  };
  const current = () =>
    isCurrent() &&
    editor.mode === mode &&
    editor.savedRule?.index === savedRule?.index &&
    editor.savedRule?.baselineHash === savedRule?.baselineHash &&
    editor.source === source &&
    editor.sessionId === sessionId &&
    editor.revision === revision &&
    router.currentRoute.value.fullPath === page.path &&
    ownsWorkspace(context, useAgentStore.getState());
  try {
    if (!current() || !useAgentStore.getState().syncState() || !current())
      return false;
    if (!canStartApprovalRuleHelp(context, editor.chatId)) return false;
    const chatId =
      editor.chatId ??
      useAgentStore.getState().createChat({
        context: context.workspaceName,
        workspaceName: context.workspaceName,
        page,
        select: false,
      }).id;
    // The first queued turn must observe the native editor's assigned chat.
    if (
      !current() ||
      !canStartApprovalRuleHelp(context, chatId) ||
      !bindChat(chatId) ||
      !current() ||
      !canStartApprovalRuleHelp(context, chatId)
    )
      return false;
    useAgentStore.getState().setCurrentChat(chatId);
    if (
      !current() ||
      useAgentStore.getState().currentChatId !== chatId ||
      !canStartApprovalRuleHelp(context, chatId)
    )
      return false;
    useAgentStore.getState().queueUserMessage({
      chatId,
      text: prompt.trim(),
      page,
      runMode: "default",
    });
    const state = useAgentStore.getState();
    const chat = state.getChat(chatId);
    const queued = state.queuedUserMessagesByChatId[chatId];
    if (
      !current() ||
      state.currentChatId !== chatId ||
      chat?.workspaceName !== context.workspaceName ||
      chat.context !== context.workspaceName ||
      !queued?.id ||
      queued.text !== prompt.trim() ||
      queued.runMode !== "default" ||
      queued.page.path !== page.path ||
      queued.page.title !== page.title ||
      queued.resourceReference ||
      queued.resourceReferences?.length
    )
      return false;
    state.open();
    return true;
  } catch {
    return false;
  }
}
