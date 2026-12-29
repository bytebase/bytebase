import { useCallback, useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { type BeforeEachGuardOptions, router } from "@/app/router";
import {
  type AgentPageHandoffContext,
  minimizeAgentAfterPageHandoff,
  takeAgentPageNavigation,
} from "@/modules/agent/logic/pageHandoff";
import {
  usePlanDetailStore,
  usePlanDetailStoreApi,
} from "../../shared/stores/usePlanDetailStore";
import { decideLeaveAction } from "../leaveGuard";

export function useLeaveGuard() {
  const { t } = useTranslation();
  const storeApi = usePlanDetailStoreApi();
  const pendingAgentHandoff = useRef<AgentPageHandoffContext | undefined>(
    undefined
  );
  const editingScopes = usePlanDetailStore((s) => s.editingScopes);
  const setPendingLeaveTarget = usePlanDetailStore(
    (s) => s.setPendingLeaveTarget
  );
  const setPendingLeaveConfirm = usePlanDetailStore(
    (s) => s.setPendingLeaveConfirm
  );

  const pendingOptions = useRef<BeforeEachGuardOptions | undefined>(undefined);
  const isEditing = Object.keys(editingScopes).length > 0;

  const resolveLeaveConfirm = useCallback(
    (confirmed: boolean) => {
      const state = storeApi.getState();
      const target = confirmed ? state.pendingLeaveTarget : null;
      const options = pendingOptions.current;
      pendingOptions.current = undefined;
      const handoff = pendingAgentHandoff.current;
      pendingAgentHandoff.current = undefined;
      setPendingLeaveTarget(null);
      setPendingLeaveConfirm(false);
      // A thread focus still pending was waiting on the cancelled navigation;
      // left in place, it would fire whenever that spec is next shown.
      if (!confirmed && state.threadFocus) {
        state.clearThreadFocus(state.threadFocus.nonce);
      }
      if (target && options?.onWorkspaceLeave) {
        options.onWorkspaceLeave();
        return;
      }
      if (target) {
        state.bypassLeaveGuardOnce();
        // Replace (not push) so a confirmed-discard navigation doesn't leave
        // an extra entry that lets Back return to the discarded plan. Works
        // correctly whether the original navigation was push, replace, or
        // browser back/forward.
        void router
          .replace(target, { state: options?.state })
          .then(() => {
            if (handoff && router.currentRoute.value.fullPath === target)
              minimizeAgentAfterPageHandoff(handoff);
          })
          .catch(() => undefined);
      }
    },
    [setPendingLeaveConfirm, setPendingLeaveTarget, storeApi]
  );

  useEffect(() => {
    if (!isEditing) {
      // Editing scope ended (e.g. async save completed) while a leave
      // prompt is open — there's nothing unsaved anymore, so navigate to
      // the captured target without further confirmation.
      if (storeApi.getState().pendingLeaveTarget) {
        resolveLeaveConfirm(true);
      }
      return;
    }

    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.returnValue = t("common.leave-without-saving");
      event.preventDefault();
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    const removeGuard = router.beforeEach((to, _from, next, options) => {
      const state = storeApi.getState();
      const decision = decideLeaveAction({
        editingScopes: state.editingScopes,
        isBypassed: state.isLeaveGuardBypassed(),
        targetPath: to.fullPath,
      });
      if (decision.action === "allow") {
        next();
        return;
      }
      // Cancel the navigation synchronously and remember the target so we
      // can re-issue it from resolveLeaveConfirm after the user confirms.
      // Always overwrite the pending target — the latest navigation wins.
      pendingOptions.current = options;
      setPendingLeaveTarget(decision.pendingTarget);
      const handoff = takeAgentPageNavigation(to.fullPath);
      pendingAgentHandoff.current = handoff;
      setPendingLeaveConfirm(true, handoff ? "agent" : "overlay");
      next(false);
    });

    return () => {
      window.removeEventListener("beforeunload", onBeforeUnload);
      removeGuard();
    };
  }, [
    isEditing,
    resolveLeaveConfirm,
    setPendingLeaveConfirm,
    setPendingLeaveTarget,
    storeApi,
    t,
  ]);

  return { resolveLeaveConfirm };
}
