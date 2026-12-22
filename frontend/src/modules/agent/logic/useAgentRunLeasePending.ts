import { useSyncExternalStore } from "react";
import { getAgentStateKey, useAgentStore } from "../store/agent";
import {
  isAgentRunLeasePending,
  subscribeAgentRunLeases,
} from "./runOwnership";

// A chat action started while this tab holds the chat's run lease cannot take
// it and is dropped, so controls that start one must wait for this to clear.
export const useAgentRunLeasePending = (chatId: string | null | undefined) => {
  const workspaceName = useAgentStore((s) => s.workspaceName);
  const userEmail = useAgentStore((s) => s.userEmail);
  return useSyncExternalStore(
    subscribeAgentRunLeases,
    () => {
      const key =
        workspaceName && userEmail
          ? getAgentStateKey(workspaceName, userEmail)
          : null;
      return Boolean(key && chatId && isAgentRunLeasePending(key, chatId));
    },
    () => false
  );
};
