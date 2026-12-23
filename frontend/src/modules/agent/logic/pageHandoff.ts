import { type AgentState, useAgentStore } from "../store/agent";

export interface AgentPageHandoffContext
  extends Pick<AgentState, "workspaceName" | "userEmail"> {
  chatId: string;
}

// A leave guard captures this context before synchronously canceling navigation.
let pendingNavigation:
  | { context: AgentPageHandoffContext; destination: string }
  | undefined;

export function captureAgentPageHandoffContext(
  chatId?: string
): AgentPageHandoffContext | undefined {
  const state = useAgentStore.getState();
  const sourceId = chatId ?? state.currentChatId;
  if (
    !state.visible ||
    !sourceId ||
    state.currentChatId !== sourceId ||
    !state.getChat(sourceId)
  )
    return undefined;
  return {
    chatId: sourceId,
    workspaceName: state.workspaceName,
    userEmail: state.userEmail,
  };
}

export function beginAgentPageNavigation(
  context: AgentPageHandoffContext | undefined,
  destination: string
): () => void {
  if (!context) return () => {};
  const navigation = { context: { ...context }, destination };
  pendingNavigation = navigation;
  return () => {
    if (pendingNavigation === navigation) pendingNavigation = undefined;
  };
}

export function takeAgentPageNavigation(
  destination: string
): AgentPageHandoffContext | undefined {
  const navigation = pendingNavigation;
  if (!navigation || navigation.destination !== destination) return undefined;
  pendingNavigation = undefined;
  const current = captureAgentPageHandoffContext(navigation.context.chatId);
  return current &&
    current.workspaceName === navigation.context.workspaceName &&
    current.userEmail === navigation.context.userEmail
    ? navigation.context
    : undefined;
}

// Call only after the destination or unsaved form has accepted the handoff.
export function minimizeAgentAfterPageHandoff(
  context: AgentPageHandoffContext | undefined
): void {
  if (!context) return;
  const state = useAgentStore.getState();
  if (
    state.visible &&
    state.currentChatId === context.chatId &&
    state.workspaceName === context.workspaceName &&
    state.userEmail === context.userEmail &&
    state.getChat(context.chatId)
  )
    state.minimize();
}
