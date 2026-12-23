import { useAppStore } from "@/stores/app";
import type { AgentActionOrigin } from "./types";

export function createApprovalReadScope(
  origin: AgentActionOrigin | undefined,
  isApiScopeCurrent?: () => boolean
): () => boolean {
  const expected = origin && { ...origin };
  return () => {
    const app = useAppStore.getState();
    return Boolean(
      expected?.workspaceName &&
        expected.userEmail &&
        app.workspace?.name === expected.workspaceName &&
        app.workspaceResourceName() === expected.workspaceName &&
        app.currentUser?.workspace === expected.workspaceName &&
        app.currentUser.email === expected.userEmail &&
        app.currentUser.name &&
        isApiScopeCurrent?.() !== false
    );
  };
}
