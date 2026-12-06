import { useCallback } from "react";
import type { DraftHandoffFailure } from "../logic/draftHandoffError";
import { useAgentStore } from "../store/agent";

export function useAgentDraftFailure(
  chatId: string,
  messageId: string,
  proposalIdentity: string
) {
  const key = JSON.stringify([messageId, proposalIdentity]);
  const failure = useAgentStore(
    (state) => state.draftActionFailuresByChatId?.[chatId]?.[key]
  );
  const setFailure = useCallback(
    (next?: DraftHandoffFailure) => {
      useAgentStore.getState().setDraftActionFailure(chatId, key, next);
    },
    [chatId, key]
  );
  return [failure, setFailure] as const;
}
