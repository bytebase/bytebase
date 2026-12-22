import { useSyncExternalStore } from "react";
import { getAgentStateKey, useAgentStore } from "../store/agent";
import {
  isAgentRunLeasePending,
  subscribeAgentRunLeases,
} from "./runOwnership";

// An action that needs the chat's run lease is dropped while this tab holds it,
// so a control can use this to stay disabled until then.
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
