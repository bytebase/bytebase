import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { Alert } from "@/components/ui/alert";
import { useAppStore } from "@/stores/app";
import {
  assertCurrentContext,
  assertCurrentTarget,
  waitForTarget,
} from "../logic/draftHandoff";
import { resolveAgentHandoffRoute } from "../logic/handoff";
import {
  captureAgentPageHandoffContext,
  minimizeAgentAfterPageHandoff,
} from "../logic/pageHandoff";
import {
  consumeSemanticTypeDraft,
  getSemanticTypeDraft,
  getSemanticTypeDraftSource,
  revalidateSemanticTypeDraft,
} from "../logic/semanticTypeDraft";
import {
  isSemanticTypeDraftTargetReady,
  openSemanticTypeDraftInEditor,
} from "../logic/semanticTypeDraftTarget";
import { useAgentStore } from "../store/agent";
import { AgentActionGroup } from "./AgentActionGroup";
import { AgentPrimaryAction } from "./AgentPrimaryAction";

export function SemanticTypeDraftButton({
  draftId,
  chatId,
  messageId,
}: {
  draftId: string;
  chatId: string;
  messageId: string;
}) {
  const { t } = useTranslation();
  const userName = useAppStore((state) => state.currentUser?.name);
  const workspaceName = useAppStore((state) => state.workspaceResourceName());
  const ownsSelectedChat = useAgentStore(
    (state) =>
      state.currentChatId === chatId &&
      state.getChat(chatId)?.workspaceName === workspaceName
  );
  const completed = useAgentStore((state) => {
    if (!ownsSelectedChat || !userName || !workspaceName) return undefined;
    const handoff = state
      .getMessages(chatId)
      .find((message) => message.id === messageId)
      ?.metadata?.semanticTypeDraftHandoff;
    return handoff?.draftId === draftId
      ? handoff.created
        ? "created"
        : handoff.outcome
      : undefined;
  });
  const [loading, setLoading] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  const inFlight = useRef(false);
  const context =
    userName && workspaceName && ownsSelectedChat
      ? { workspaceName, userName, chatId }
      : undefined;
  const draft = context && getSemanticTypeDraft(draftId, context);
  const label =
    completed === "created"
      ? t("agent.semantic-type-draft.created")
      : completed === "opened"
        ? t("agent.semantic-type-draft.opened")
        : t("agent.semantic-type-draft.open");

  const openDraft = async () => {
    if (inFlight.current || completed) return;
    const handoffContext = captureAgentPageHandoffContext(chatId);
    inFlight.current = true;
    setLoading(true);
    setUnavailable(false);
    try {
      if (!context || !getSemanticTypeDraft(draftId, context))
        throw new Error("The semantic type draft is unavailable.");
      assertCurrentContext(context);
      const expected = getSemanticTypeDraftSource(draftId, context);
      const validated = await revalidateSemanticTypeDraft(draftId, context);
      assertCurrentContext(context);
      const target = resolveAgentHandoffRoute({ kind: "open-catalog-tags" });
      if (!target) throw new Error("The semantic type editor is unavailable.");
      const targetPath = router.resolve(target).fullPath;
      if (expected) {
        assertCurrentTarget(targetPath);
      } else if (router.currentRoute.value.fullPath !== targetPath) {
        await router.push(target);
      }
      await waitForTarget(context, targetPath, isSemanticTypeDraftTargetReady);
      assertCurrentContext(context);
      assertCurrentTarget(targetPath);
      await openSemanticTypeDraftInEditor(
        validated,
        context,
        { draftId, messageId },
        expected
      );
      assertCurrentContext(context);
      assertCurrentTarget(targetPath);
      useAgentStore
        .getState()
        .recordSemanticTypeDraftHandoff(chatId, messageId, draftId, "opened");
      consumeSemanticTypeDraft(draftId, context);
      minimizeAgentAfterPageHandoff(handoffContext);
    } catch {
      setUnavailable(true);
    } finally {
      inFlight.current = false;
      setLoading(false);
    }
  };

  return (
    <div className="flex w-full min-w-0 flex-col items-start gap-2">
      {draft && (
        <dl className="flex max-w-full min-w-0 flex-col gap-1 text-xs">
          <div className="flex flex-wrap items-baseline gap-x-2">
            <dt className="text-control-light">{t("common.title")}</dt>
            <dd className="min-w-0 wrap-anywhere">{draft.title}</dd>
          </div>
          {draft.description && (
            <div className="flex flex-wrap items-baseline gap-x-2">
              <dt className="text-control-light">{t("common.description")}</dt>
              <dd className="min-w-0 wrap-anywhere">{draft.description}</dd>
            </div>
          )}
        </dl>
      )}
      <p className="text-xs text-control-light">
        {completed === "created"
          ? t("agent.semantic-type-draft.saved")
          : !draft && !completed && !unavailable
            ? t("agent.semantic-type-draft.inactive")
            : t("agent.semantic-type-draft.unsaved")}
      </p>
      {!completed && unavailable && (
        <Alert appearance="caption" variant="error">
          {t("agent.semantic-type-draft.unavailable")}
        </Alert>
      )}
      <AgentActionGroup align="start">
        <AgentPrimaryAction
          data-agent-action-draft-semantic-type
          loading={loading}
          completed={Boolean(completed)}
          disabled={!draft}
          onClick={() => void openDraft()}
        >
          {label}
        </AgentPrimaryAction>
      </AgentActionGroup>
    </div>
  );
}
