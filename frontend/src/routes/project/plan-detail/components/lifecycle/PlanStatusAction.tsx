// The header's read-only "Plan status" control, shown when the current user does
// not own the next action (observer, not-your-turn) or the plan is in a pre-deploy
// blocker state. The trigger names the blocker; clicking opens a details panel
// styled after GitHub's merge box — gate rows, each a status icon + headline +
// subtext: Review, then Plan checks, or under SQL Review V2 the same gates the
// Deploy waiting list shows (Automated review, Discussion). Review expands to
// the (compact) approval flow; the other rows link to their details. The
// footer shows at most one state-dependent action: re-request review when
// rejected (mirroring the section's rejection banner), otherwise the demoted
// bypass-and-deploy override (BYT-9722).
import { create } from "@bufbuild/protobuf";
import {
  ChevronDown,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  CircleSlash,
  CircleX,
  Clock3,
  Loader2,
  MessagesSquare,
  TriangleAlert,
} from "lucide-react";
import { type ReactNode, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { issueServiceClientConnect } from "@/api";
import {
  PlanCheckDisplayIcon,
  usePlanCheckDisplayText,
} from "@/components/plan-check/PlanCheckDisplayLabel";
import { PlanCheckResultsDrawer } from "@/components/plan-check/PlanCheckSection";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { useCurrentUser } from "@/hooks/useAppState";
import { principalLabel, usePrincipal } from "@/hooks/usePrincipal";
import type { PlanCheckDisplay } from "@/lib/plan/check";
import { displayRoleTitleFromList } from "@/lib/role";
import { cn } from "@/lib/utils";
import { AgentDiagnosticHelpButton } from "@/modules/agent/components/AgentDiagnosticHelpButton";
import { getPlanCheckDiagnosticContext } from "@/modules/agent/logic/planCheckDiagnostics";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { userNamePrefix } from "@/stores/modules/v1/common";
import { ApprovalStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import { RequestIssueRequestSchema } from "@/types/proto-es/v1/issue_service_pb";
import {
  type PlanReviewState,
  usePlanReviewState,
} from "../../hooks/usePlanReviewState";
import { focusPlanPhase } from "../../shell/focusPhase";
import { usePlanDetailContext } from "../../shell/PlanDetailContext";
import { rowNeedsAttention } from "../../utils/planGates";
import { reviewerLabel, reviewSummaryPart } from "../../utils/reviewLabels";
import { BypassAndDeploySheet, useBypassDeploy } from "../review/bypassDeploy";
import { deriveSteps, ReviewApprovalFlow } from "../review/ReviewApprovalFlow";
import { ReviewGateLabel } from "../review/ReviewGateLabel";
import type { PlanStatusReason } from "./planLifecycleHeaderState";
import { getPlanStatusTone, type PlanStatusTone } from "./planStatusLabel";

const TONE_TRIGGER: Record<PlanStatusTone, string> = {
  neutral: "border-control-border text-control",
  error: "border-error/40 text-error",
};

export function PlanStatusAction({
  issue,
  reason,
}: {
  issue: Issue;
  reason: PlanStatusReason;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const [open, setOpen] = useState(false);
  const [checksDrawerOpen, setChecksDrawerOpen] = useState(false);
  const bypass = useBypassDeploy(issue, page.plan);
  const reviewState = usePlanReviewState();
  const tone = getPlanStatusTone(reason);
  // Only the Review gate expands (to the approval flow); Checks is a static row
  // with a View Details link. Open Review by default when it is the active gate.
  const [reviewOpen, setReviewOpen] = useState(
    reason === "in-review" || reason === "rejected"
  );

  // Literal t() calls (not t(dynamicKey)) so the i18n usage scanner sees them.
  const labelText = ((): ReactNode => {
    switch (reason) {
      case "checking":
        return t("plan.lifecycle.checking");
      case "in-review":
        // Reuse the shared review-status label so the header matches the plan
        // list / issue surfaces ("Under review"), not a header-only "In review".
        return t("common.under-review");
      case "rejected":
        return t("plan.lifecycle.rejected");
      case "checks-failing":
        return t("plan.lifecycle.checks-failing");
      case "threads-open": {
        // Name what holds the rollout, from the same gates Deploy lists.
        const gate = reviewState?.gates.find(
          (candidate) =>
            candidate.kind === "review" || candidate.kind === "discussion"
        );
        if (gate?.kind === "review") {
          return <ReviewGateLabel row={gate.row} />;
        }
        if (gate?.kind === "discussion") {
          return t("plan.deploy-waiting.open-discussions", {
            count: gate.open,
          });
        }
        return t("plan.summary.n-unresolved-threads", {
          count: bypass.unresolvedThreads,
        });
      }
    }
  })();

  return (
    <>
      <Popover onOpenChange={setOpen} open={open}>
        <PopoverTrigger
          render={
            <Button
              appearance="secondary"
              size="md"
              className={cn(
                "inline-flex shrink-0 items-center gap-x-1 rounded-full border text-sm hover:bg-control-bg/40",
                TONE_TRIGGER[tone]
              )}
              type="button"
            />
          }
        >
          {labelText}
          <ChevronDown className="size-4" />
        </PopoverTrigger>
        <PopoverContent
          align="end"
          className="w-[min(30rem,calc(100vw-2rem))] p-0"
        >
          <div className="flex max-h-[70vh] flex-col divide-y overflow-y-auto">
            <ReviewGateRow
              issue={issue}
              onToggle={() => setReviewOpen((v) => !v)}
              open={reviewOpen}
            />
            {reviewState ? (
              <>
                <AutomatedReviewGateRow
                  onViewDetails={() => {
                    setOpen(false);
                    focusPlanPhase("review", page.expandPhase);
                  }}
                  state={reviewState}
                />
                <DiscussionGateRow count={reviewState.openDiscussions} />
              </>
            ) : (
              <ChecksGateRow
                onViewDetails={() => {
                  setOpen(false);
                  setChecksDrawerOpen(true);
                }}
                display={bypass.checksDisplay}
              />
            )}
          </div>
          <PlanStatusFooter
            bypass={bypass}
            issue={issue}
            onBypass={() => {
              setOpen(false);
              bypass.triggerDeploy();
            }}
            reason={reason}
          />
        </PopoverContent>
      </Popover>
      <BypassAndDeploySheet bypass={bypass} issue={issue} />
      {/* Rendered outside the popover so it survives the popover closing. */}
      <PlanCheckResultsDrawer
        includeRunFailure
        onOpenChange={setChecksDrawerOpen}
        open={checksDrawerOpen}
        planCheckRuns={page.planCheckRuns}
        renderResultAction={(result) => {
          const sourceId = `${page.plan.name}/planCheckRun`;
          if (
            page.isCreating ||
            page.planCheckRuns.length !== 1 ||
            page.planCheckRuns[0].name !== sourceId
          )
            return null;
          const context = getPlanCheckDiagnosticContext({
            resource: {
              kind: "plan",
              name: page.plan.name,
              project: `projects/${page.projectId}`,
              label: page.plan.name,
            },
            result,
            sourceId,
          });
          return context ? (
            <AgentDiagnosticHelpButton context={context} />
          ) : null;
        }}
      />
    </>
  );
}

/* --------------------------- gate row shell ----------------------------- */

// Shared icon-adjacent label for the gate rows: a title with an optional
// subtitle beneath it.
function GateLabel({
  title,
  subtitle,
}: {
  title: ReactNode;
  subtitle: string;
}) {
  return (
    <span className="min-w-0 flex-1">
      <span className="block break-words text-sm font-medium leading-tight text-main">
        {title}
      </span>
      {subtitle && (
        <span className="mt-0.5 block truncate text-xs leading-tight text-control-light">
          {subtitle}
        </span>
      )}
    </span>
  );
}

function GateRow({
  icon,
  title,
  subtitle,
  open,
  onToggle,
  children,
}: {
  icon: ReactNode;
  title: string;
  subtitle: string;
  open: boolean;
  onToggle: () => void;
  children: ReactNode;
}) {
  return (
    <div>
      <Button
        appearance="secondary"
        size="md"
        className="h-auto w-full items-center justify-start gap-3 px-4 py-3 text-left whitespace-normal hover:bg-control-bg/40"
        onClick={onToggle}
        type="button"
      >
        {icon}
        <GateLabel subtitle={subtitle} title={title} />
        <ChevronDown
          className={cn(
            "size-4 shrink-0 text-control-light transition-transform",
            open && "rotate-180"
          )}
        />
      </Button>
      {open && <div className="border-t bg-control-bg/20">{children}</div>}
    </div>
  );
}

/* ------------------------- review gate (ours) --------------------------- */

function ReviewGateRow({
  issue,
  open,
  onToggle,
}: {
  issue: Issue;
  open: boolean;
  onToggle: () => void;
}) {
  const { t } = useTranslation();
  const roleList = useAppStore((state) => state.roleList);
  const steps = useMemo(() => deriveSteps(issue), [issue]);
  const rejectedStep = steps.find((step) => step.status === "rejected");
  const currentStep = steps.find((step) => step.status === "current");
  const rejecter = usePrincipal(rejectedStep?.approver);
  const approvedCount = steps.filter(
    (step) => step.status === "approved"
  ).length;

  let icon: ReactNode;
  let title: string;
  let subtitle: string;
  if (issue.approvalStatus === ApprovalStatus.REJECTED) {
    icon = <CircleX className="size-5 shrink-0 text-error" />;
    title = t("plan.lifecycle.gate-review-rejected");
    subtitle = t("plan.review.approval-flow.rejected-by", {
      user: principalLabel(rejecter),
    });
  } else if (issue.approvalStatus === ApprovalStatus.APPROVED) {
    icon = <CircleCheck className="size-5 shrink-0 text-success" />;
    title = t("plan.lifecycle.gate-review-approved");
    subtitle = t("plan.summary.n-of-m-approved", {
      n: approvedCount,
      m: steps.length,
    });
  } else if (issue.approvalStatus === ApprovalStatus.SKIPPED) {
    icon = <CircleCheck className="size-5 shrink-0 text-success" />;
    title = t("custom-approval.approval-flow.skip");
    subtitle = "";
  } else {
    icon = <Clock3 className="size-5 shrink-0 text-control-light" />;
    title = t("plan.lifecycle.gate-review-pending");
    subtitle = currentStep
      ? t("plan.lifecycle.review-waiting", {
          role: displayRoleTitleFromList(currentStep.role, roleList),
        })
      : t("plan.summary.n-of-m-approved", {
          n: approvedCount,
          m: steps.length,
        });
  }

  return (
    <GateRow
      icon={icon}
      onToggle={onToggle}
      open={open}
      subtitle={subtitle}
      title={title}
    >
      <ReviewApprovalFlow compact issue={issue} />
    </GateRow>
  );
}

/* -------------------------- checks gate (ours) -------------------------- */

// Static (non-expandable) row: the header already summarizes the checks, so the
// only affordance is a View Details link into the full drawer.
function ChecksGateRow({
  display,
  onViewDetails,
}: {
  display: PlanCheckDisplay;
  onViewDetails: () => void;
}) {
  const { t } = useTranslation();
  const text = usePlanCheckDisplayText(display);
  const hasDetails = display.state !== "none";

  return (
    <div
      className="flex items-center gap-3 px-4 py-3"
      data-testid="checks-gate-row"
    >
      <PlanCheckDisplayIcon className="size-5" display={display} />
      <GateLabel subtitle={text} title={t("plan.checks.self")} />
      {hasDetails && (
        <Button
          appearance="secondary"
          size="xs"
          className="inline-flex shrink-0 items-center gap-1 text-xs text-accent hover:underline"
          onClick={onViewDetails}
          type="button"
        >
          {t("common.view-details")}
          <ChevronRight className="size-3.5" />
        </Button>
      )}
    </div>
  );
}

/* --------------------------- footer (one action) ------------------------ */

function PlanStatusFooter({
  reason,
  issue,
  bypass,
  onBypass,
}: {
  reason: PlanStatusReason;
  issue: Issue;
  bypass: ReturnType<typeof useBypassDeploy>;
  onBypass: () => void;
}) {
  const { t } = useTranslation();
  if (reason === "rejected") {
    return (
      <div className="border-t px-4 py-2.5">
        <ReRequestGuidance issue={issue} />
      </div>
    );
  }
  if (bypass.weight === "none") {
    return null;
  }
  // Two-state note: the rollout either auto-creates once review approves (nothing
  // else blocking) or it wasn't created automatically (checks block it).
  const note =
    bypass.state.kind === "waiting-review" && bypass.checks.error === 0
      ? t("plan.review.footer.rollout-auto-creates")
      : t("plan.review.footer.rollout-not-created");
  return (
    <div className="flex items-center gap-x-3 border-t px-4 py-2.5">
      <span className="flex-1 text-xs text-control-placeholder">{note}</span>
      <BypassAction bypass={bypass} onClick={onBypass} />
    </div>
  );
}

// Mirrors ReviewRejectionBanner: guidance-prefix + accent inline link + suffix,
// gated on the issue creator (non-readonly); plain text otherwise.
function ReRequestGuidance({ issue }: { issue: Issue }) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const currentUser = useCurrentUser();
  const [reRequesting, setReRequesting] = useState(false);
  const canReRequest =
    issue.creator === `${userNamePrefix}${currentUser?.email ?? ""}` &&
    !page.readonly;

  const handleReRequest = async () => {
    if (reRequesting) return;
    try {
      setReRequesting(true);
      const response = await issueServiceClientConnect.requestIssue(
        create(RequestIssueRequestSchema, { name: issue.name })
      );
      page.patchState({ issue: response });
      await page.refreshState();
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
        description: String(error),
      });
    } finally {
      setReRequesting(false);
    }
  };

  return (
    <span className="text-xs leading-relaxed text-control-light">
      {t("plan.review.rejection.guidance-prefix")}{" "}
      {canReRequest ? (
        <Button
          appearance="secondary"
          size="xs"
          className="font-medium text-accent hover:underline disabled:opacity-60"
          disabled={reRequesting}
          onClick={() => void handleReRequest()}
          type="button"
        >
          {t("plan.review.rejection.re-request-review")}
        </Button>
      ) : (
        <span>{t("plan.review.rejection.re-request-review")}</span>
      )}{" "}
      {t("plan.review.rejection.guidance-suffix")}
    </span>
  );
}

// The bypass override — always a quiet, muted link (a deliberate, demoted escape
// hatch). The confirm sheet still enforces mandatory project gates.
function BypassAction({
  bypass,
  onClick,
}: {
  bypass: ReturnType<typeof useBypassDeploy>;
  onClick: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Button
      appearance="secondary"
      size="xs"
      className="inline-flex shrink-0 items-center gap-x-1 text-xs text-control-placeholder underline hover:text-control disabled:opacity-60"
      disabled={bypass.creating}
      onClick={onClick}
      type="button"
    >
      {bypass.creating && <Loader2 className="size-3 animate-spin" />}
      {t("plan.review.footer.bypass-and-deploy")}
    </Button>
  );
}

/* ---------------------- SQL Review V2 gates (ours) ---------------------- */

// The machine reviewers as one gate: what holds the rollout, or that they
// passed. Details leads to the Automated review rows.
function AutomatedReviewGateRow({
  state,
  onViewDetails,
}: {
  state: PlanReviewState;
  onViewDetails: () => void;
}) {
  const { t } = useTranslation();
  const held = state.rows.filter((row) => row.holdsRollout);
  const overridden = state.rows.find((row) => row.findings.overridden > 0);
  // With nothing held, what the rows found still sets the icon: an open row
  // (a rule-based P1), then a SQL review that reviewed nothing.
  const open = state.rows.find((row) => row.conclusion === "open");
  const unsupported = state.rows.find(
    (row) => row.conclusion === "unsupported"
  );
  const attention = state.rows.filter(rowNeedsAttention).length;
  let icon: ReactNode;
  if (held.some((row) => row.conclusion === "failed")) {
    icon = <CircleX className="size-5 shrink-0 text-error" />;
  } else if (held.some((row) => row.findings.p0 > 0)) {
    icon = <CircleAlert className="size-5 shrink-0 text-error" />;
  } else if (
    held.length > 0 &&
    held.every((row) => row.conclusion === "running")
  ) {
    icon = (
      <Loader2 className="size-5 shrink-0 animate-spin text-control-light" />
    );
  } else if (held.length > 0) {
    icon = <CircleAlert className="size-5 shrink-0 text-warning" />;
  } else if (overridden) {
    icon = <TriangleAlert className="size-5 shrink-0 text-warning" />;
  } else if (open) {
    icon = <CircleAlert className="size-5 shrink-0 text-warning" />;
  } else if (unsupported) {
    icon = <CircleSlash className="size-5 shrink-0 text-control-light" />;
  } else {
    icon = <CircleCheck className="size-5 shrink-0 text-success" />;
  }
  let title: ReactNode;
  if (held.length > 0) {
    title = <ReviewGateLabel row={held[0]} />;
  } else if (overridden) {
    title = t("plan.deploy-waiting.overridden", {
      count: overridden.findings.overridden,
      reviewer: reviewerLabel(t, overridden.reviewer),
    });
  } else if (open) {
    title = <ReviewGateLabel row={open} />;
  } else if (unsupported) {
    title = reviewSummaryPart(t, unsupported) as string;
  } else {
    title = t("plan.lifecycle.gate-automated-review-passed");
  }
  return (
    <div
      className="flex items-center gap-3 px-4 py-3"
      data-testid="automated-review-gate-row"
    >
      {icon}
      <GateLabel
        subtitle={
          held.length > 0 && overridden
            ? t("plan.deploy-waiting.overridden", {
                count: overridden.findings.overridden,
                reviewer: reviewerLabel(t, overridden.reviewer),
              })
            : attention > 0
              ? t("plan.automated-review.needs-attention", {
                  count: attention,
                  total: state.rows.length,
                })
              : ""
        }
        title={title}
      />
      <Button
        appearance="secondary"
        size="xs"
        className="inline-flex shrink-0 items-center gap-1 text-xs text-accent hover:underline"
        onClick={onViewDetails}
        type="button"
      >
        {t("common.view-details")}
        <ChevronRight className="size-3.5" />
      </Button>
    </div>
  );
}

// Open threads people started; each holds the rollout.
function DiscussionGateRow({ count }: { count: number }) {
  const { t } = useTranslation();
  return (
    <div className="flex items-center gap-3 px-4 py-3">
      {count > 0 ? (
        <MessagesSquare className="size-5 shrink-0 text-warning" />
      ) : (
        <CircleCheck className="size-5 shrink-0 text-success" />
      )}
      <GateLabel
        subtitle={count > 0 ? t("plan.lifecycle.gate-threads-open-sub") : ""}
        title={
          count > 0
            ? t("plan.deploy-waiting.open-discussions", { count })
            : t("plan.lifecycle.gate-no-open-discussions")
        }
      />
    </div>
  );
}
