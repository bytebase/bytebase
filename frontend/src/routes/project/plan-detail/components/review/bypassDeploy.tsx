// Shared "bypass and deploy" state machine + confirm sheet. Both the review
// readiness footer and the header's Plan status panel surface this manual-deploy
// override, so the gate/warning logic and the confirmation UI live here once
// (BYT-9722). Of the project settings this module gates on, the backend also
// enforces "require issue approval"; "require no failed checks" is enforced
// only here, before allowing a bypass.
import { create } from "@bufbuild/protobuf";
import { CircleX, Loader2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { rolloutServiceClientConnect } from "@/api";
import { PlanCheckSection } from "@/components/plan-check/PlanCheckSection";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  getPlanCheckDisplayWithFallback,
  getPlanCheckSummaryWithFallback,
  type PlanCheckDisplay,
} from "@/lib/plan/check";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  type Issue,
  type ReviewRun,
  ReviewRun_State,
} from "@/types/proto-es/v1/issue_service_pb";
import type { Plan } from "@/types/proto-es/v1/plan_service_pb";
import { CreateRolloutRequestSchema } from "@/types/proto-es/v1/rollout_service_pb";
import { useReviewHold, withReviewRun } from "../../hooks/useSqlReviewV2";
import { focusPlanPhase } from "../../shell/focusPhase";
import { usePlanDetailContext } from "../../shell/PlanDetailContext";
import type { PlanCheckSummary } from "../../utils/phaseSummary";
import { getPlanCheckSummary } from "../../utils/phaseSummary";
import {
  hasReviewableSQL,
  loadedMatchedDatabaseCount,
} from "../../utils/reviewRun";
import { ReviewApprovalFlow } from "./ReviewApprovalFlow";
import {
  type BypassActionWeight,
  computeBypassActionWeight,
  computeReadinessFooterState,
  type ReadinessFooterState,
} from "./readinessFooterState";

export interface BypassDeploy {
  state: ReadinessFooterState;
  checks: PlanCheckSummary;
  weight: BypassActionWeight;
  creating: boolean;
  triggerDeploy: () => void;
  createRollout: () => Promise<void>;
  confirmOpen: boolean;
  setConfirmOpen: (open: boolean) => void;
  acknowledge: boolean;
  setAcknowledge: (value: boolean) => void;
  gates: { label: string; met: boolean }[];
  gatesBlocked: boolean;
  unresolvedThreads: number;
  warnings: string[];
  needAck: boolean;
  confirmDisabled: boolean;
  planCheckSummary: PlanCheckSummary;
  checksDisplay: PlanCheckDisplay;
  reviewRun: ReviewRun | null | undefined;
}

export function useBypassDeploy(issue: Issue, plan: Plan): BypassDeploy {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const [creating, setCreating] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [acknowledge, setAcknowledge] = useState(false);

  const sqlReview = useReviewHold();
  const review = sqlReview?.review;
  const reviewRun = review?.run;
  const dbGroupsByName = useAppStore((state) => state.dbGroupsByName);
  const dbGroupViewByName = useAppStore((state) => state.dbGroupViewByName);
  const reviewsSQL = hasReviewableSQL(
    plan,
    loadedMatchedDatabaseCount({ dbGroupsByName, dbGroupViewByName })
  );
  // The review is unknown when this page cannot read it (still loading,
  // failed to load, no permission, or not read since the plan changed), or
  // when it never ran on a plan with SQL to review: the server may still be
  // running it, or start it before an automatic rollout.
  const reviewUnknown =
    !!sqlReview?.reviewHolds &&
    (!review ||
      review.run === undefined ||
      (review.run === null && reviewsSQL) ||
      review.loadFailed ||
      review.stale);
  const unresolvedThreads = sqlReview?.unresolvedThreads ?? 0;
  const threadsUnknown = !!sqlReview && !sqlReview.threadsLoaded;
  const checks = useMemo(
    () => withReviewRun(getPlanCheckSummary(plan), reviewRun),
    [plan, reviewRun]
  );
  const state = useMemo(
    () =>
      computeReadinessFooterState({
        hasRollout: plan.hasRollout,
        issueStatus: issue.status,
        approvalStatus: issue.approvalStatus,
        checks,
        unresolvedThreads,
      }),
    [
      checks,
      issue.approvalStatus,
      issue.status,
      plan.hasRollout,
      unresolvedThreads,
    ]
  );
  const weight = computeBypassActionWeight({
    state: state.kind,
    canCreateRollout: page.projectCanCreateRollout && !page.readonly,
    requireIssueApproval: page.projectRequireIssueApproval,
  });
  const planCheckSummary = useMemo(
    () =>
      withReviewRun(
        getPlanCheckSummaryWithFallback(
          page.planCheckRuns,
          plan.planCheckRunStatusCount
        ),
        reviewRun
      ),
    [page.planCheckRuns, plan.planCheckRunStatusCount, reviewRun]
  );

  const checksDisplay = useMemo(
    () =>
      getPlanCheckDisplayWithFallback(
        page.planCheckRuns,
        plan.planCheckRunStatusCount
      ),
    [page.planCheckRuns, plan.planCheckRunStatusCount]
  );

  const openConfirm = () => {
    setAcknowledge(false);
    setConfirmOpen(true);
  };

  // When the review has passed and every plan check is green there is nothing to
  // bypass or confirm — deploy straight away. Any other case (failed/running
  // checks, or bypassing review) opens the confirm sheet.
  const triggerDeploy = () => {
    if (
      state.kind === "all-gates-passed" &&
      checks.running === 0 &&
      !reviewUnknown &&
      !threadsUnknown
    ) {
      void createRollout();
    } else {
      openConfirm();
    }
  };

  const createRollout = async () => {
    if (creating) return;
    try {
      setCreating(true);
      await rolloutServiceClientConnect.createRollout(
        create(CreateRolloutRequestSchema, { parent: plan.name })
      );
      setConfirmOpen(false);
      await page.refreshState();
      // Land the user on the freshly created rollout.
      focusPlanPhase("deploy", page.expandPhase);
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
        description: String(error),
      });
    } finally {
      setCreating(false);
    }
  };

  // The project's enforced gates and whether each is satisfied. Enforced gates
  // are HARD: if any is unmet, bypass-and-deploy is blocked entirely — you can
  // only bypass the project's *optional* requirements, never its mandatory ones.
  const reviewApproved =
    state.kind === "all-gates-passed" ||
    state.kind === "approved-checks-failed" ||
    state.kind === "approved-threads-open";
  const gates: { label: string; met: boolean }[] = [];
  if (page.projectRequireIssueApproval) {
    gates.push({
      label: t("plan.review.footer.gate-approval"),
      met: reviewApproved,
    });
  }
  if (page.projectRequirePlanCheckNoError) {
    gates.push({
      label: t("plan.review.footer.gate-no-failed-checks"),
      met: checks.error === 0,
    });
  }
  const gatesBlocked = gates.some((gate) => !gate.met);

  // Soft items this bypass would skip (NOT enforced by project policy) — shown
  // as warnings the user must acknowledge. Moot when a hard gate blocks deploy.
  const warnings: string[] = [];
  if (!page.projectRequireIssueApproval) {
    if (state.kind === "rejected") {
      warnings.push(t("plan.review.footer.confirm-review-rejected"));
    } else if (state.kind === "waiting-review") {
      warnings.push(t("plan.review.footer.confirm-review-not-approved"));
    }
  }
  if (!page.projectRequirePlanCheckNoError && checks.error > 0) {
    warnings.push(
      t("plan.review.footer.confirm-checks-failed", { count: checks.error })
    );
  }
  if (checks.running > 0) {
    warnings.push(t("plan.review.footer.confirm-checks-running"));
  }
  if (reviewUnknown) {
    warnings.push(t("plan.review.footer.confirm-rule-review-unknown"));
  }
  if (unresolvedThreads > 0) {
    warnings.push(
      t("plan.review.footer.confirm-unresolved-threads", {
        count: unresolvedThreads,
      })
    );
  }
  if (threadsUnknown) {
    warnings.push(t("plan.review.footer.confirm-threads-unknown"));
  }
  const needAck = warnings.length > 0;
  const confirmDisabled = creating || gatesBlocked || (needAck && !acknowledge);

  return {
    state,
    checks,
    weight,
    creating,
    triggerDeploy,
    createRollout,
    confirmOpen,
    setConfirmOpen,
    acknowledge,
    setAcknowledge,
    gates,
    gatesBlocked,
    unresolvedThreads,
    warnings,
    needAck,
    confirmDisabled,
    planCheckSummary,
    checksDisplay,
    reviewRun,
  };
}

export function BypassAndDeploySheet({
  issue,
  bypass,
}: {
  issue: Issue;
  bypass: BypassDeploy;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const {
    gates,
    gatesBlocked,
    warnings,
    needAck,
    acknowledge,
    setAcknowledge,
    confirmOpen,
    setConfirmOpen,
    confirmDisabled,
    creating,
    checksDisplay,
    reviewRun,
  } = bypass;

  return (
    <Sheet
      onOpenChange={(open) => {
        setConfirmOpen(open);
        if (!open) setAcknowledge(false);
      }}
      open={confirmOpen}
    >
      <SheetContent width="narrow">
        <SheetHeader>
          <SheetTitle>{t("plan.review.footer.bypass-and-deploy")}</SheetTitle>
        </SheetHeader>
        <SheetBody className="gap-y-4">
          {gatesBlocked ? (
            <Alert
              description={
                <ul className="list-inside list-disc text-sm">
                  {gates
                    .filter((gate) => !gate.met)
                    .map((gate) => (
                      <li key={gate.label}>{gate.label}</li>
                    ))}
                </ul>
              }
              title={t("plan.review.footer.gates-blocked")}
              variant="error"
            />
          ) : (
            needAck && (
              <Alert
                variant="warning"
                description={
                  <ul className="list-inside list-disc text-sm">
                    {warnings.map((warning) => (
                      <li key={warning}>{warning}</li>
                    ))}
                  </ul>
                }
                title={t("plan.review.footer.confirm-bypass-title")}
              />
            )
          )}

          <div className="flex flex-col gap-y-1">
            <h3 className="text-xs font-medium text-control uppercase">
              {t("plan.navigator.review")}
            </h3>
            <div className="rounded-sm border">
              <ReviewApprovalFlow issue={issue} />
            </div>
          </div>

          <PlanCheckSection
            canRun={false}
            includeRunFailure
            isRunning={false}
            onRun={() => {}}
            planCheckRuns={page.planCheckRuns}
            display={checksDisplay}
          />
          {(reviewRun?.state === ReviewRun_State.RUNNING ||
            reviewRun?.state === ReviewRun_State.FAILED) && (
            <div className="flex items-center gap-x-1.5 text-sm text-control">
              {reviewRun.state === ReviewRun_State.RUNNING ? (
                <Loader2 className="size-4 shrink-0 animate-spin text-control-light" />
              ) : (
                <CircleX className="size-4 shrink-0 text-error" />
              )}
              {t("plan.automated-review.summary-part", {
                reviewer: t("plan.automated-review.self"),
                status:
                  reviewRun.state === ReviewRun_State.RUNNING
                    ? t("plan.automated-review.reviewing")
                    : t("plan.automated-review.failed"),
              })}
            </div>
          )}
        </SheetBody>
        <SheetFooter className="justify-between">
          {!gatesBlocked && needAck ? (
            <label className="flex items-center gap-x-2 text-sm text-control">
              <Checkbox
                checked={acknowledge}
                disabled={creating}
                onCheckedChange={setAcknowledge}
              />
              <span>{t("plan.review.footer.confirm-acknowledge")}</span>
            </label>
          ) : (
            <div />
          )}
          <div className="flex items-center gap-x-2">
            <Button
              onClick={() => setConfirmOpen(false)}
              appearance="secondary"
            >
              {t("common.cancel")}
            </Button>
            <Button
              disabled={confirmDisabled}
              onClick={() => void bypass.createRollout()}
            >
              {creating && <Loader2 className="size-4 animate-spin" />}
              {t("plan.navigator.deploy")}
            </Button>
          </div>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
