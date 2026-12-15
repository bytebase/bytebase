import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { WORKSPACE_ROUTE_CUSTOM_APPROVAL } from "@/app/router/handles";
import { approvalSourceText } from "@/components/CustomApproval/utils";
import { Alert } from "@/components/ui/alert";
import { useAppStore } from "@/stores/app";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { displayRoleTitle } from "@/utils";
import {
  consumeApprovalRuleDraft,
  getApprovalRuleDraft,
  getApprovalRuleDraftSource,
  revalidateApprovalRuleDraft,
} from "../logic/approvalRuleDraft";
import {
  applyApprovalRuleDraftInEditor,
  isApprovalRuleDraftTargetReady,
  openApprovalRuleDraftInEditor,
} from "../logic/approvalRuleDraftTarget";
import {
  assertCurrentContext,
  assertCurrentTarget,
  waitForTarget,
} from "../logic/draftHandoff";
import { DraftHandoffBlockedError } from "../logic/draftHandoffError";
import {
  captureAgentPageHandoffContext,
  minimizeAgentAfterPageHandoff,
} from "../logic/pageHandoff";
import { useAgentStore } from "../store/agent";
import { AgentDraftAction } from "./AgentDraftAction";
import {
  ApprovalRuleDraftComparison,
  changedApprovalFields,
} from "./ApprovalRuleDraftComparison";
import { useAgentDraftFailure } from "./useAgentDraftFailure";

export function ApprovalRuleDraftButton({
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
  const canReview = useAppStore(
    (state) =>
      state.hasWorkspacePermission("bb.settings.get") &&
      state.hasWorkspacePermission("bb.settings.set") &&
      state.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
  );
  const ownsSelectedChat = useAgentStore(
    (state) =>
      state.currentChatId === chatId &&
      state.getChat(chatId)?.workspaceName === workspaceName
  );
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useAgentDraftFailure(
    chatId,
    messageId,
    `approval-rule:${draftId}`
  );
  const inFlight = useRef(false);
  const completed = useAgentStore((state) => {
    if (!ownsSelectedChat || !userName || !workspaceName) return undefined;
    const receipt = state
      .getMessages(chatId)
      .find((message) => message.id === messageId)
      ?.metadata?.approvalRuleDraftHandoff;
    return receipt?.draftId === draftId ? receipt.outcome : undefined;
  });
  const context =
    userName && workspaceName && ownsSelectedChat && canReview
      ? { workspaceName, userName, chatId }
      : undefined;
  const draft =
    !completed && failure !== "blocked" && context
      ? getApprovalRuleDraft(draftId, context)
      : undefined;
  const source = context && getApprovalRuleDraftSource(draftId, context);
  const healthCheck = draft?.healthCheck;
  const fields =
    draft?.ruleIndex !== undefined && source?.mode === "edit"
      ? changedApprovalFields(source, draft)
      : undefined;
  const unchanged = fields?.length === 0;
  const label =
    completed === "opened"
      ? t("agent.approval-rule-draft.opened")
      : completed === "applied"
        ? t("agent.approval-rule-draft.applied")
        : source
          ? t("agent.approval-rule-draft.apply")
          : t("agent.approval-rule-draft.open");

  const openDraft = async () => {
    if (inFlight.current || completed || failure === "blocked" || unchanged)
      return;
    const handoffContext = captureAgentPageHandoffContext(chatId);
    const initialPath = router.currentRoute.value.fullPath;
    inFlight.current = true;
    setLoading(true);
    try {
      if (!context || !getApprovalRuleDraft(draftId, context))
        throw new DraftHandoffBlockedError(
          "The approval rule draft is unavailable."
        );
      assertCurrentContext(context);
      const expected = getApprovalRuleDraftSource(draftId, context);
      const validatedDraft = await revalidateApprovalRuleDraft(
        draftId,
        context
      );
      assertCurrentContext(context);
      assertCurrentTarget(initialPath);
      const action = { draftId, messageId };
      if (expected) {
        await applyApprovalRuleDraftInEditor(
          validatedDraft,
          expected,
          context,
          action
        );
      } else {
        const target = { name: WORKSPACE_ROUTE_CUSTOM_APPROVAL };
        const targetPath = router.resolve(target).fullPath;
        await router.push(target);
        await waitForTarget(
          context,
          targetPath,
          isApprovalRuleDraftTargetReady
        );
        assertCurrentContext(context);
        assertCurrentTarget(targetPath);
        await openApprovalRuleDraftInEditor(validatedDraft, context, action);
      }
      assertCurrentContext(context);
      useAgentStore
        .getState()
        .recordApprovalRuleDraftHandoff(
          chatId,
          messageId,
          draftId,
          expected ? "applied" : "opened"
        );
      consumeApprovalRuleDraft(draftId, context);
      setFailure(undefined);
      minimizeAgentAfterPageHandoff(handoffContext);
    } catch (error) {
      setFailure(
        error instanceof DraftHandoffBlockedError ? "blocked" : "retryable"
      );
    } finally {
      inFlight.current = false;
      setLoading(false);
    }
  };

  return (
    <div className="flex w-full min-w-0 flex-col items-start gap-2">
      {draft && source && fields && !unchanged && (
        <ApprovalRuleDraftComparison
          key={draftId}
          current={source}
          draft={draft}
          fields={fields}
        />
      )}
      {draft && !fields && (
        <>
          <dl className="flex max-w-full min-w-0 flex-col gap-1 text-xs">
            <div className="flex flex-wrap items-baseline gap-x-2">
              <dt className="text-control-light">
                {t("agent.approval-rule-draft.source")}
              </dt>
              <dd className="min-w-0 wrap-anywhere">
                {approvalSourceText(draft.source)}
              </dd>
            </div>
            <div className="flex flex-wrap items-baseline gap-x-2">
              <dt className="text-control-light">{t("common.title")}</dt>
              <dd className="min-w-0 wrap-anywhere">{draft.title}</dd>
            </div>
          </dl>
          {!draft.noApprovalRequired && (
            <div className="flex max-w-full min-w-0 flex-col gap-1 text-xs">
              <p className="text-control-light">
                {t("agent.approval-rule-draft.steps")}
              </p>
              <ol className="flex list-decimal flex-col gap-1 pl-4">
                {draft.roles.map((role, index) => (
                  <li key={index} className="wrap-anywhere">
                    {displayRoleTitle(role)}
                  </li>
                ))}
              </ol>
            </div>
          )}
          <code className="max-h-24 max-w-full overflow-y-auto whitespace-pre-wrap text-xs wrap-anywhere">
            {draft.condition}
          </code>
        </>
      )}
      {draft && !unchanged && (
        <>
          {draft.noApprovalRequired && (
            <Alert
              variant="warning"
              title={t("agent.approval-rule-draft.no-approval-title")}
              description={t("agent.approval-rule-draft.no-approval-warning")}
            />
          )}
          {healthCheck && healthCheck.warnings.length > 0 && (
            <Alert
              variant="warning"
              title={t("agent.approval-rule-draft.health-warning-title")}
              description={
                <ul className="flex list-disc flex-col gap-1 pl-4">
                  {healthCheck.warnings.map((warning) => (
                    <li
                      key={`${warning.kind}:${warning.rulePosition}`}
                      className="wrap-anywhere"
                    >
                      {warning.kind === "empty_condition"
                        ? t(
                            "agent.approval-rule-draft.health-empty-condition",
                            {
                              rulePosition: warning.rulePosition,
                              ruleTitle: warning.ruleTitle,
                            }
                          )
                        : warning.kind === "shadowed_by_catch_all"
                          ? t(
                              "agent.approval-rule-draft.health-shadowed-by-catch-all",
                              {
                                rulePosition: warning.rulePosition,
                                ruleTitle: warning.ruleTitle,
                                earlierRulePosition:
                                  warning.earlierRulePosition,
                                earlierRuleTitle: warning.earlierRuleTitle,
                              }
                            )
                          : t(
                              "agent.approval-rule-draft.health-duplicate-condition",
                              {
                                rulePosition: warning.rulePosition,
                                ruleTitle: warning.ruleTitle,
                                earlierRulePosition:
                                  warning.earlierRulePosition,
                                earlierRuleTitle: warning.earlierRuleTitle,
                              }
                            )}
                    </li>
                  ))}
                </ul>
              }
            />
          )}
          {healthCheck &&
            (healthCheck.partial || !healthCheck.candidateChecked) && (
              <Alert
                variant="warning"
                appearance="caption"
                description={
                  <div className="flex min-w-0 flex-col gap-1 wrap-anywhere">
                    {healthCheck.partial && (
                      <p>
                        {t("agent.approval-rule-draft.health-partial", {
                          checkedRules: healthCheck.checkedRules,
                        })}
                      </p>
                    )}
                    {!healthCheck.candidateChecked && (
                      <p>
                        {t(
                          "agent.approval-rule-draft.health-candidate-not-checked"
                        )}
                      </p>
                    )}
                  </div>
                }
              />
            )}
          <p className="text-xs text-control-light">
            {draft.ruleIndex === undefined
              ? t("agent.approval-rule-draft.append-warning")
              : t("agent.approval-rule-draft.edit-note")}
          </p>
        </>
      )}
      {(completed || draft || !failure) && (
        <p className="text-xs text-control-light">
          {completed
            ? t("agent.approval-rule-draft.handoff-note")
            : !draft
              ? t("agent.approval-rule-draft.inactive")
              : unchanged
                ? t("agent.approval-rule-draft.no-changes")
                : draft.ruleIndex === undefined
                  ? t("agent.approval-rule-draft.unsaved")
                  : t("agent.approval-rule-draft.unsaved-edit")}
        </p>
      )}
      <AgentDraftAction
        data-agent-action-draft-approval-rule
        actionKind={source ? "apply" : "open"}
        loading={loading}
        completed={Boolean(completed)}
        disabled={!draft || unchanged}
        failure={failure}
        blockedMessage={t("agent.approval-rule-draft.unavailable")}
        onClick={() => void openDraft()}
      >
        {label}
      </AgentDraftAction>
    </div>
  );
}
