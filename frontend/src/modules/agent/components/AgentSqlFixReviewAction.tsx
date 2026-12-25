import { ArrowRight, Check, Eye, FilePenLine, X } from "lucide-react";
import {
  lazy,
  type MouseEvent,
  Suspense,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import {
  PROJECT_V1_ROUTE_PLAN_DETAIL,
  PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
} from "@/app/router/handles";
import { Alert, AlertActions, type AlertProps } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import {
  agentControlIconSize,
  controlSize,
} from "@/components/ui/styles.stylex";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  type AgentPageHandoffContext,
  beginAgentPageNavigation,
  captureAgentPageHandoffContext,
  minimizeAgentAfterPageHandoff,
} from "../logic/pageHandoff";
import {
  type AgentSqlFixDraft,
  type AgentSqlFixSource,
  type AgentSqlFixTargetState,
  applyAgentSqlFixToTarget,
  getAgentSqlFixIdentity,
  getAgentSqlFixTargetVersion,
  inspectAgentSqlFixTarget,
  isCurrentAgentSqlFixSource,
  notifyAgentSqlFixTargetChanged,
  revealAgentSqlFixTarget,
  subscribeAgentSqlFixTarget,
} from "../logic/sqlFix";
import type { AgentResponseAction } from "../logic/types";
import { type AgentState, useAgentStore } from "../store/agent";
import { AgentActionGroup, agentDecisionClassName } from "./AgentActionGroup";
import { AgentPrimaryAction } from "./AgentPrimaryAction";
import {
  AgentDialog,
  AgentDialogClose,
  AgentDialogContent,
  AgentDialogDescription,
  AgentDialogTitle,
} from "./ui/AgentDialog";

const DiffMonaco = lazy(() =>
  import("@/components/monaco/DiffMonaco").then((module) => ({
    default: module.DiffMonaco,
  }))
);

const DIFF_OPTIONS = {
  renderSideBySide: true,
  useInlineViewWhenSpaceIsLimited: true,
  renderSideBySideInlineBreakpoint: 640,
  originalEditable: false,
  scrollBeyondLastLine: false,
  minimap: { enabled: false },
} as const;

function ownsDraft(state: AgentState, chatId: string, draft: AgentSqlFixDraft) {
  const chat = state.getChat(chatId);
  return Boolean(
    state.currentChatId === chatId &&
      draft.chatId === chatId &&
      chat?.capability?.kind === "diagnostic" &&
      isCurrentAgentSqlFixSource(draft.source, chat.capability.resource)
  );
}

function chatAvailable(state: AgentState, chatId: string) {
  const chat = state.getChat(chatId);
  return Boolean(
    chat &&
      !chat.archived &&
      chat.status === "idle" &&
      !state.queuedUserMessagesByChatId[chatId] &&
      !state.queuedUserMessageInFlightByChatId[chatId] &&
      !state.remoteBusyChatIds[chatId]
  );
}

function inspectDraft(draft: AgentSqlFixDraft): AgentSqlFixTargetState {
  const target = inspectAgentSqlFixTarget(draft.source);
  return target.status === "ready" && target.currentSql !== draft.source.sql
    ? { status: "stale", staleReason: "sql-mismatch" }
    : target;
}

function originalPlanParams(source: AgentSqlFixSource) {
  const match = /^projects\/([^/]+)\/plans\/([1-9]\d*)$/.exec(source.plan);
  return match ? { projectId: match[1], planId: match[2] } : undefined;
}

function beginSqlFixNavigation(
  source: AgentSqlFixSource,
  context: AgentPageHandoffContext | undefined,
  omitSpec = false
) {
  const params = originalPlanParams(source);
  if (!params) return () => {};
  return beginAgentPageNavigation(
    context,
    router.resolve({
      name: omitSpec
        ? PROJECT_V1_ROUTE_PLAN_DETAIL
        : PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
      params: { ...params, ...(!omitSpec ? { specId: source.specId } : {}) },
    }).fullPath
  );
}

function recoveryFor(
  draft: AgentSqlFixDraft,
  target: AgentSqlFixTargetState
): "current" | "original" | undefined {
  if (
    target.status === "unavailable" ||
    (target.status === "stale" &&
      (target.staleReason === "context-mismatch" ||
        target.staleReason === "spec-mismatch"))
  )
    return originalPlanParams(draft.source) ? "original" : undefined;
  return target.status === "stale" ? "current" : undefined;
}

function SqlFixNotice({
  visible,
  ...props
}: AlertProps & { visible: boolean }) {
  const progress = props.variant === "info";
  const notice = visible && <Alert {...props} />;
  return (
    <>
      <div role="status" className="empty:sr-only">
        {progress && notice}
      </div>
      {!progress && notice}
    </>
  );
}

export function AgentSqlFixReviewAction({
  action,
  chatId,
}: {
  action: Extract<AgentResponseAction, { kind: "review-sql-fix" }>;
  chatId: string;
}) {
  const { t } = useTranslation();
  const state = useAgentStore();
  useAppStore(() => getAgentSqlFixIdentity());
  useSyncExternalStore(subscribeAgentSqlFixTarget, getAgentSqlFixTargetVersion);
  const [open, setOpen] = useState(false);
  const [revealing, setRevealing] = useState(false);
  const [rejected, setRejected] = useState(false);
  const [openFailed, setOpenFailed] = useState(false);
  const [previewOnly, setPreviewOnly] = useState(false);
  const applied = useRef(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const entryRoot = useRef<HTMLDivElement>(null);
  const disabledReasonId = useId();
  const candidate = state.sqlFixDraftsById[action.draftId];
  const draft =
    candidate && ownsDraft(state, chatId, candidate) ? candidate : undefined;
  const available = chatAvailable(state, chatId);
  const target = draft ? inspectDraft(draft) : undefined;
  const currentStatus = target?.status;
  const status = !draft
    ? "original-unavailable"
    : !available
      ? "busy"
      : openFailed
        ? "open-failed"
        : rejected
          ? "apply-failed"
          : (currentStatus ?? "unavailable");
  const ready = status === "ready" && target?.currentSql === draft?.source.sql;
  const canApply = ready && !previewOnly;
  const recovery = draft && target ? recoveryFor(draft, target) : undefined;
  const recoveryLabel =
    recovery === "original"
      ? t("agent.sql-fix.open-original")
      : t("agent.sql-fix.review-current");
  const entryAction = recovery
    ? "recover"
    : currentStatus === "ready" || currentStatus === "loading"
      ? "review"
      : "view";
  const viewingOnly =
    previewOnly ||
    !["ready", "loading", "busy", "apply-failed"].includes(status);
  const staleReason = target?.staleReason;
  const showEntryReason = status !== "ready" && status !== "loading";
  const entryReasonId = `${disabledReasonId}-entry`;
  const dialogReasonId = `${disabledReasonId}-dialog`;
  const staleMessages = {
    "context-mismatch": t("agent.sql-fix.stale-reasons.context-mismatch"),
    "spec-mismatch": t("agent.sql-fix.stale-reasons.spec-mismatch"),
    "revision-mismatch": t("agent.sql-fix.stale-reasons.revision-mismatch"),
    "targets-mismatch": t("agent.sql-fix.stale-reasons.targets-mismatch"),
    "sql-mismatch": t("agent.sql-fix.stale-reasons.sql-mismatch"),
  };
  const statusMessage = {
    ready: "",
    "original-unavailable": t("agent.sql-fix.original-unavailable"),
    busy: t("agent.sql-fix.busy"),
    "apply-failed": t("agent.sql-fix.apply-failed"),
    "open-failed": t("agent.sql-fix.open-failed"),
    stale: staleReason ? staleMessages[staleReason] : t("agent.sql-fix.stale"),
    loading: t("agent.sql-fix.loading"),
    readonly: t("agent.sql-fix.readonly"),
    "permission-denied": t("agent.sql-fix.permission-denied"),
    unavailable: t("agent.sql-fix.unavailable"),
  }[status];
  const inProgress = status === "busy" || status === "loading";
  const statusVariant = inProgress
    ? "info"
    : status === "open-failed" || status === "apply-failed"
      ? "error"
      : "warning";

  const currentDraft = () => {
    const latest = useAgentStore.getState();
    const current = latest.sqlFixDraftsById[action.draftId];
    return current &&
      ownsDraft(latest, chatId, current) &&
      chatAvailable(latest, chatId)
      ? current
      : undefined;
  };

  const viewSuggestion = (event?: MouseEvent<HTMLButtonElement>) => {
    if (!currentDraft()) return;
    if (event) trigger.current = event.currentTarget;
    applied.current = false;
    setRejected(false);
    setOpenFailed(false);
    setPreviewOnly(true);
    setOpen(true);
  };

  const review = (event?: MouseEvent<HTMLButtonElement>) => {
    const current = currentDraft();
    if (!current) return;
    if (event) trigger.current = event.currentTarget;
    const freshTarget = inspectDraft(current);
    if (!["ready", "loading"].includes(freshTarget.status)) {
      viewSuggestion();
      return;
    }
    applied.current = false;
    setRejected(false);
    setOpenFailed(false);
    const wasOpen = open;
    setOpen(false);
    const identity = getAgentSqlFixIdentity();
    const stillCurrent = () =>
      identity === getAgentSqlFixIdentity() && currentDraft() === current;
    const showReview = () => {
      if (!stillCurrent()) return;
      setPreviewOnly(
        !["ready", "loading"].includes(inspectDraft(current).status)
      );
      setOpen(true);
    };
    const failReview = () => {
      if (!stillCurrent()) return;
      setOpenFailed(true);
      setPreviewOnly(true);
      if (wasOpen) setOpen(true);
    };
    const finishNavigation = beginSqlFixNavigation(
      current.source,
      captureAgentPageHandoffContext(chatId)
    );
    try {
      const reveal = revealAgentSqlFixTarget(current.source);
      if (reveal instanceof Promise) {
        setRevealing(true);
        void reveal
          .then((revealed) => {
            if (revealed !== false) showReview();
          })
          .catch(failReview)
          .finally(() => {
            finishNavigation();
            setRevealing(false);
          });
      } else {
        finishNavigation();
        if (reveal !== false) showReview();
      }
    } catch {
      finishNavigation();
      failReview();
    }
  };

  const apply = () => {
    if (previewOnly) return;
    const latest = useAgentStore.getState();
    const currentDraft = latest.sqlFixDraftsById[action.draftId];
    if (
      !currentDraft ||
      !ownsDraft(latest, chatId, currentDraft) ||
      !chatAvailable(latest, chatId)
    ) {
      setRejected(true);
      return;
    }
    const currentTarget = inspectAgentSqlFixTarget(currentDraft.source);
    if (
      currentTarget.status !== "ready" ||
      currentTarget.currentSql !== currentDraft.source.sql
    ) {
      setRejected(false);
      notifyAgentSqlFixTargetChanged();
      return;
    }
    const handoff = captureAgentPageHandoffContext(chatId);
    if (!applyAgentSqlFixToTarget(currentDraft.source, currentDraft.sql)) {
      setRejected(true);
      return;
    }
    applied.current = true;
    setOpen(false);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("agent.sql-fix.applied"),
    });
    minimizeAgentAfterPageHandoff(handoff);
  };

  const recover = async (event?: MouseEvent<HTMLButtonElement>) => {
    const current = currentDraft();
    if (!current) return;
    if (event) trigger.current = event.currentTarget;
    const freshTarget = inspectDraft(current);
    const freshRecovery = recoveryFor(current, freshTarget);
    if (!freshRecovery && !["ready", "loading"].includes(freshTarget.status)) {
      viewSuggestion();
      return;
    }
    const wasOpen = open;
    const identity = getAgentSqlFixIdentity();
    const stillCurrent = () =>
      identity === getAgentSqlFixIdentity() && currentDraft() === current;
    const handoff = captureAgentPageHandoffContext(chatId);
    applied.current = false;
    setOpenFailed(false);
    setRejected(false);
    setRevealing(true);
    setOpen(false);
    const finishNavigation = beginSqlFixNavigation(
      current.source,
      handoff,
      freshRecovery === "original" &&
        freshTarget.staleReason === "spec-mismatch"
    );
    try {
      let revealed = false;
      if (freshRecovery === "original") {
        const params = originalPlanParams(current.source)!;
        const specId =
          freshTarget.staleReason === "spec-mismatch"
            ? undefined
            : current.source.specId;
        const routeName = specId
          ? PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL
          : PROJECT_V1_ROUTE_PLAN_DETAIL;
        await router.push({
          name: routeName,
          params: { ...params, ...(specId ? { specId } : {}) },
        });
        if (!stillCurrent()) return;
        const destination = router.currentRoute.value;
        revealed =
          destination.name === routeName &&
          destination.params.projectId === params.projectId &&
          destination.params.planId === params.planId &&
          (!specId || destination.params.specId === specId);
      } else {
        revealed = (await revealAgentSqlFixTarget(current.source)) === true;
      }
      if (revealed && stillCurrent()) {
        applied.current = true;
        minimizeAgentAfterPageHandoff(handoff);
      }
    } catch {
      if (stillCurrent()) {
        setOpenFailed(true);
        setPreviewOnly(true);
        if (wasOpen) setOpen(true);
      }
    } finally {
      finishNavigation();
      setRevealing(false);
    }
  };

  if (state.getChat(chatId)?.capability?.kind !== "diagnostic") return null;

  const entryCommands = draft ? (
    <>
      {(recovery || openFailed || rejected) && entryAction !== "view" && (
        <Button
          appearance="outline"
          size="sm"
          className="h-auto min-h-7 min-w-0 max-w-full gap-1.5 py-1 whitespace-normal wrap-anywhere"
          data-agent-action-view-sql-fix
          disabled={!available || revealing}
          onClick={viewSuggestion}
        >
          {t("agent.sql-fix.view-suggestion")}
          <Eye size={agentControlIconSize.compactLabel} className="shrink-0" />
        </Button>
      )}
      <AgentPrimaryAction
        actionKind={entryAction === "view" ? "view" : "open"}
        aria-describedby={showEntryReason ? entryReasonId : undefined}
        data-agent-action-review-sql-fix={entryAction === "review" || undefined}
        data-agent-action-recover-sql-fix={
          entryAction === "recover" || undefined
        }
        data-agent-action-view-sql-fix={entryAction === "view" || undefined}
        disabled={!available}
        loading={revealing}
        onClick={
          entryAction === "recover"
            ? recover
            : entryAction === "view"
              ? viewSuggestion
              : review
        }
      >
        {entryAction === "recover"
          ? recoveryLabel
          : entryAction === "view"
            ? t("agent.sql-fix.view-suggestion")
            : t("agent.sql-fix.review")}
      </AgentPrimaryAction>
    </>
  ) : null;

  return (
    <>
      <div ref={entryRoot} className="flex w-full min-w-0 flex-col gap-2">
        <SqlFixNotice
          visible={showEntryReason}
          variant={statusVariant}
          actions={
            entryCommands && <AlertActions>{entryCommands}</AlertActions>
          }
        >
          <span id={entryReasonId}>{statusMessage}</span>
        </SqlFixNotice>
        {!showEntryReason && entryCommands && (
          <AgentActionGroup align="start">{entryCommands}</AgentActionGroup>
        )}
      </div>
      <AgentDialog onOpenChange={setOpen} open={open}>
        <AgentDialogContent
          className="w-[calc(100vw-2rem)] max-w-5xl 2xl:max-w-5xl max-h-[calc(100dvh-2rem)]"
          finalFocus={() => {
            if (applied.current) return false;
            if (trigger.current?.isConnected && !trigger.current.disabled)
              return trigger.current;
            return (
              entryRoot.current?.querySelector<HTMLButtonElement>(
                "[data-agent-primary-action]:not(:disabled)"
              ) ?? false
            );
          }}
        >
          <div className="flex items-start justify-between gap-4 border-b border-block-border p-6">
            <div className="flex min-w-0 flex-col gap-1">
              <AgentDialogTitle>
                {t(
                  viewingOnly
                    ? "agent.sql-fix.view-suggestion"
                    : "agent.sql-fix.review"
                )}
              </AgentDialogTitle>
              {draft && (
                <AgentDialogDescription className="wrap-anywhere">
                  {`${draft.source.plan} · ${draft.source.specId}`}
                </AgentDialogDescription>
              )}
              {draft && (
                <span className="wrap-anywhere text-xs text-control-light">
                  {draft.source.targets.join(", ")}
                </span>
              )}
            </div>
            <AgentDialogClose
              render={
                <IconButton
                  appearance="secondary"
                  icon={X}
                  aria-label={t("common.close")}
                  size="sm"
                />
              }
            />
          </div>
          <div className="flex min-w-0 flex-col gap-4 p-6">
            <SqlFixNotice
              visible={status !== "ready"}
              id={dialogReasonId}
              variant={statusVariant}
            >
              {statusMessage}
            </SqlFixNotice>
            {draft && (
              <div className="min-w-0">
                <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs text-control">
                  <span>
                    {t("agent.sql-fix.checked-sql")} · SHA256{" "}
                    {draft.source.sha256.slice(0, 12)}
                  </span>
                  <span>{t("agent.sql-fix.proposed-sql")}</span>
                </div>
                <Suspense
                  fallback={
                    <div className="min-h-48 text-sm text-control-light">
                      {t("common.loading")}
                    </div>
                  }
                >
                  <DiffMonaco
                    min={180}
                    max={360}
                    original={draft.source.sql}
                    modified={draft.sql}
                    options={DIFF_OPTIONS}
                    readOnly
                  />
                </Suspense>
              </div>
            )}
          </div>
          <div className="flex min-w-0 flex-col gap-4 border-t border-block-border p-6">
            <span className="flex min-w-0 items-start gap-1.5 text-xs text-control-light">
              {viewingOnly ? (
                <Eye className="size-4 shrink-0" />
              ) : (
                <FilePenLine className="size-4 shrink-0" />
              )}
              {viewingOnly
                ? t("agent.sql-fix.read-only-suggestion")
                : t("agent.sql-fix.unsaved-only")}
            </span>
            <AgentActionGroup>
              <AgentDialogClose
                render={
                  <Button
                    appearance="outline"
                    className={agentDecisionClassName}
                  />
                }
              >
                {t(canApply ? "common.cancel" : "common.close")}
              </AgentDialogClose>
              {canApply ? (
                <Button className={agentDecisionClassName} onClick={apply}>
                  <Check size={controlSize.md.iconSize} />
                  {t("agent.sql-fix.apply")}
                </Button>
              ) : recovery ? (
                <Button
                  aria-describedby={
                    status !== "ready" ? dialogReasonId : undefined
                  }
                  className={agentDecisionClassName}
                  disabled={!available || revealing}
                  onClick={() => {
                    void recover();
                  }}
                >
                  {recoveryLabel}
                  <ArrowRight size={controlSize.md.iconSize} />
                </Button>
              ) : draft &&
                (currentStatus === "ready" ||
                  status === "apply-failed" ||
                  status === "open-failed") ? (
                <Button
                  className={agentDecisionClassName}
                  disabled={!available || revealing}
                  onClick={() => review()}
                >
                  {t("agent.sql-fix.review")}
                </Button>
              ) : null}
            </AgentActionGroup>
          </div>
        </AgentDialogContent>
      </AgentDialog>
    </>
  );
}
