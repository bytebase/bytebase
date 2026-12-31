import { Check, Code2, Loader2, MessageSquareMore, Rocket } from "lucide-react";
import type { CSSProperties, ReactNode } from "react";
import { Fragment, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { MAIN_SCROLL_RESTORATION_ID } from "@/app/router/NavigationScrollRestoration";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import { useOnKeyChange } from "@/hooks/useOnKeyChange";
import { getPlanCheckDisplayWithFallback } from "@/lib/plan/check";
import { cn } from "@/lib/utils";
import { DetailLoadError } from "@/routes/project/DetailLoadError";
import { useAppStore } from "@/stores/app";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import { Task_Status } from "@/types/proto-es/v1/rollout_service_pb";
import { getRolloutStatus } from "@/utils";
import { sqlReviewV2Enabled } from "@/utils/featureGates";
import { useStageTitle } from "../PlanTable";
import { getReviewBadge } from "../utils/reviewBadge";
import { DeployBranch } from "./components/deploy/DeployBranch";
import { PlanDetailChangesBranch } from "./components/PlanDetailChangesBranch";
import { PlanDetailDeployFuture } from "./components/PlanDetailDeployFuture";
import { PlanDetailDeployWaiting } from "./components/PlanDetailDeployWaiting";
import { PlanDetailHeader } from "./components/PlanDetailHeader";
import { PlanDetailHeaderDetails } from "./components/PlanDetailHeaderDetails";
import {
  ReleaseFileViewerDock,
  ReleaseFileViewerProvider,
  VIEWER_DOCK_MIN_WIDTH,
} from "./components/release/ReleaseFileViewer";
import { PlanReviewSection } from "./components/review/PlanReviewSection";
import { ReviewGateLabel } from "./components/review/ReviewGateLabel";
import { useUnresolvedThreadTotal } from "./components/threads/useUnresolvedThreadCounts";
import { useCommentLinkLanding } from "./hooks/useCommentLinkLanding";
import { useIssueCommentThreadsSync } from "./hooks/useIssueCommentThreadsSync";
import { usePlacementSync } from "./hooks/usePlacementSync";
import { usePlanReviewState } from "./hooks/usePlanReviewState";
import { PlanSqlFixTargetProvider } from "./hooks/usePlanSqlFixTarget";
import { PlanReviewProvider } from "./hooks/useSqlReviewV2";
import { PlanDetailStoreProvider } from "./shared/stores/PlanDetailStoreProvider";
import { usePlanDetailStore } from "./shared/stores/usePlanDetailStore";
import { CommentLinkProvider } from "./shell/CommentLinkContext";
import { planPhaseAnchorId } from "./shell/focusPhase";
import { usePlanDetailPage } from "./shell/hooks/usePlanDetailPage";
import {
  PlanDetailProvider,
  usePlanDetailContext,
} from "./shell/PlanDetailContext";
import { getPlanCreateAgentContextQuery } from "./utils/agentContext";
import {
  buildChangesSummary,
  buildDeploySummary,
  buildReviewSummary,
  buildReviewSummaryV2,
} from "./utils/phaseSummary";
import { rowNeedsAttention } from "./utils/planGates";
import type { ReviewSummaryPart } from "./utils/reviewLabels";
import { isReleaseBackedPlan } from "./utils/spec";

type PhaseStatus = "completed" | "closed" | "active" | "future";

export function ProjectPlanDetailPage(props: {
  projectId: string;
  planId: string;
  routeHash?: string;
  routeName?: string;
  routeQuery?: Record<string, unknown>;
  specId?: string;
  stageId?: string;
  taskId?: string;
}) {
  return (
    <PlanDetailStoreProvider key={`${props.projectId}/${props.planId}`}>
      <ProjectPlanDetailPageInner {...props} />
    </PlanDetailStoreProvider>
  );
}

function ProjectPlanDetailPageInner({
  projectId,
  planId,
  routeHash,
  routeName,
  routeQuery,
  specId,
  stageId,
  taskId,
}: {
  projectId: string;
  planId: string;
  routeHash?: string;
  routeName?: string;
  routeQuery?: Record<string, unknown>;
  specId?: string;
  stageId?: string;
  taskId?: string;
}) {
  const leaveConfirmLayer = usePlanDetailStore(
    (state) => state.pendingLeaveConfirmLayer
  );
  const { t } = useTranslation();
  const [pageHost, setPageHost] = useState<HTMLDivElement | null>(null);
  // The sticky title row only shows its bottom border once content scrolls
  // under it (GitHub issue-header pattern) — flat at the top, separated when
  // stuck. The dashboard main pane owns vertical scrolling.
  const [headerStuck, setHeaderStuck] = useState(false);
  useEffect(() => {
    if (!pageHost) return;
    const scrollHost = pageHost.closest<HTMLElement>(
      `[data-scroll-restoration-id="${MAIN_SCROLL_RESTORATION_ID}"]`
    );
    if (!scrollHost) return;
    const onScroll = () => setHeaderStuck(scrollHost.scrollTop > 0);
    onScroll();
    scrollHost.addEventListener("scroll", onScroll, { passive: true });
    return () => scrollHost.removeEventListener("scroll", onScroll);
  }, [pageHost]);
  // The page's width decides whether the file viewer docks as a column (D8);
  // the title row's height and the scroll pane's height place that column.
  const [header, setHeader] = useState<HTMLElement | null>(null);
  const [layoutSize, setLayoutSize] = useState({
    page: 0,
    header: 0,
    pane: 0,
  });
  useEffect(() => {
    if (!pageHost) return;
    const scrollHost = pageHost.closest<HTMLElement>(
      `[data-scroll-restoration-id="${MAIN_SCROLL_RESTORATION_ID}"]`
    );
    const measure = () => {
      const next = {
        page: pageHost.clientWidth,
        header: header?.offsetHeight ?? 0,
        pane: scrollHost?.clientHeight ?? window.innerHeight,
      };
      setLayoutSize((prev) =>
        prev.page === next.page &&
        prev.header === next.header &&
        prev.pane === next.pane
          ? prev
          : next
      );
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(pageHost);
    if (header) observer.observe(header);
    if (scrollHost) observer.observe(scrollHost);
    return () => observer.disconnect();
  }, [pageHost, header]);
  const viewerDocked = layoutSize.page >= VIEWER_DOCK_MIN_WIDTH;
  const [selectedSpecId, setSelectedSpecId] = useState(specId ?? "");
  const page = usePlanDetailPage({
    projectId,
    planId,
    routeHash,
    routeName,
    routeQuery,
    specId,
    stageId,
    taskId,
  });
  useIssueCommentThreadsSync(page.issue);
  const linkedCommentName = useCommentLinkLanding({
    expandPhase: page.expandPhase,
    issueName: page.issue?.name,
    routeHash,
  });
  usePlacementSync({
    issueName: page.issue?.name,
    projectId,
    ready: page.ready,
    specs: page.plan.specs,
  });
  const setViewedPlan = useAppStore((s) => s.setViewedPlan);
  const isReleaseBacked = isReleaseBackedPlan(page.plan.specs);
  useEffect(() => {
    if (!page.ready) return;
    setViewedPlan({ name: page.plan.name, isReleaseBacked });
  }, [page.ready, page.plan.name, isReleaseBacked, setViewedPlan]);
  // Route-driven spec changes reset during render, so the first paint after a
  // Back/Forward or tab navigation already shows the destination spec. The
  // keyed provider remounts this subtree when the plan itself changes.
  useOnKeyChange(`${page.pageKey}:${specId ?? ""}`, () => {
    if (!page.isCreating && specId) {
      setSelectedSpecId(specId);
    }
  });

  // A create route has no persisted spec resource in its URL. Derive the
  // initial selection during render so the first ready paint already shows the
  // first client-local spec, without a placeholder route or a follow-up effect.
  const effectiveSelectedSpecId =
    selectedSpecId || page.plan.specs[0]?.id || "";
  const planCreateRouteQuery = useMemo(
    () =>
      getPlanCreateAgentContextQuery(
        routeQuery ?? {},
        page.plan.specs,
        effectiveSelectedSpecId
      ),
    [effectiveSelectedSpecId, page.plan.specs, routeQuery]
  );
  useEffect(() => {
    if (!page.isCreating || !page.ready || !planCreateRouteQuery) return;
    if (page.isEditing) page.bypassLeaveGuardOnce();
    void router.replace(
      {
        query: planCreateRouteQuery,
        ...(routeHash ? { hash: routeHash } : {}),
      },
      { preventScrollReset: true }
    );
  }, [
    page.bypassLeaveGuardOnce,
    page.isCreating,
    page.isEditing,
    page.ready,
    planCreateRouteQuery,
    routeHash,
  ]);

  if (page.retryInitialLoad) {
    return <DetailLoadError resource="plan" onRetry={page.retryInitialLoad} />;
  }

  return (
    <PlanDetailProvider value={page}>
      <CommentLinkProvider linkedCommentName={linkedCommentName}>
        <PlanSqlFixTargetProvider
          selectedSpecId={effectiveSelectedSpecId}
          onSelectedSpecIdChange={setSelectedSpecId}
        >
          <ReleaseFileViewerProvider docked={viewerDocked}>
            <PlanReviewProvider>
              <div
                ref={setPageHost}
                data-testid="plan-detail-page"
                className="relative min-h-full overflow-x-clip bg-control-bg/50"
              >
                <div
                  style={
                    {
                      "--plan-header-height": `${layoutSize.header}px`,
                    } as CSSProperties
                  }
                  className={cn(
                    "flex min-h-full flex-col",
                    page.ready ? "" : "invisible pointer-events-none"
                  )}
                >
                  {/* Only the title/action row is sticky (GitHub issue-header pattern);
              the description + metadata below scroll away beneath it. The
              dashboard main pane is the scroll container, so top-0 pins to it;
              z-20 keeps it above the phase rail nodes (z-10). The border appears
              only when stuck, so the row is flat at the top. */}
                  <header
                    ref={setHeader}
                    className={cn(
                      "sticky top-0 z-20 shrink-0 bg-background",
                      headerStuck && "border-b"
                    )}
                    data-plan-sticky-header
                  >
                    <PlanDetailHeader />
                  </header>
                  <PlanDetailHeaderDetails />

                  <ReleaseFileViewerDock
                    columnStyle={{
                      top: layoutSize.header,
                      height: Math.max(layoutSize.pane - layoutSize.header, 0),
                    }}
                  >
                    <main className="min-w-0 flex-1">
                      <PlanPhaseRail
                        onSelectedSpecIdChange={setSelectedSpecId}
                        selectedSpecId={effectiveSelectedSpecId}
                      />
                    </main>
                  </ReleaseFileViewerDock>
                </div>

                {!page.ready && (
                  <div className="absolute inset-0 flex flex-col items-center justify-center gap-y-3 bg-background">
                    <Loader2 className="h-8 w-8 animate-spin text-accent" />
                    <div className="text-sm text-control-light">
                      {t("common.loading")}
                    </div>
                  </div>
                )}

                <Dialog
                  open={page.pendingLeaveConfirm}
                  onOpenChange={(open) => {
                    if (!open) {
                      page.resolveLeaveConfirm(false);
                    }
                  }}
                >
                  <DialogContent className="max-w-lg" layer={leaveConfirmLayer}>
                    <DialogTitle>
                      {t("common.leave-without-saving")}
                    </DialogTitle>
                    <DialogFooter>
                      <Button
                        appearance="outline"
                        onClick={() => page.resolveLeaveConfirm(false)}
                      >
                        {t("common.cancel")}
                      </Button>
                      <Button
                        variant="destructive"
                        onClick={() => page.resolveLeaveConfirm(true)}
                      >
                        {t("common.discard-changes")}
                      </Button>
                    </DialogFooter>
                  </DialogContent>
                </Dialog>
              </div>
            </PlanReviewProvider>
          </ReleaseFileViewerProvider>
        </PlanSqlFixTargetProvider>
      </CommentLinkProvider>
    </PlanDetailProvider>
  );
}

// The three phases. Before the rollout exists, Changes and Review form one
// loop and Deploy lists what the rollout waits on; afterwards Deploy leads.
function PlanPhaseRail({
  onSelectedSpecIdChange,
  selectedSpecId,
}: {
  onSelectedSpecIdChange: (specId: string) => void;
  selectedSpecId: string;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const unresolvedThreads = useUnresolvedThreadTotal(page.issue?.name);
  const reviewState = usePlanReviewState();
  const stageTitle = useStageTitle();
  const isGitOpsPlan = useMemo(
    () => isReleaseBackedPlan(page.plan.specs),
    [page.plan.specs]
  );
  // CI/CD UI (sheet-backed) plans always surface the review phase — even
  // before an issue exists it shows as an upcoming step. Only GitOps
  // release-backed plans, which bypass review entirely, hide it.
  const reviewVisible = !isGitOpsPlan;
  const selectPhase = page.expandPhase;
  // The machine reviews run on drafts too, and people can comment on them, so
  // Review is open from the first save of an issue.
  const sqlReviewV2Rows = !!reviewState;

  const phaseConfigs = useMemo(() => {
    const hasIssue = !!page.issue;
    const isDraftIssue = page.issue?.draft === true;
    const hasSubmittedIssue = hasIssue && !isDraftIssue;
    const effectiveRollout = isDraftIssue ? undefined : page.rollout;
    const hasRollout = !!effectiveRollout;
    const isIssueClosed =
      page.issue?.status === IssueStatus.CANCELED ||
      page.issue?.status === IssueStatus.DONE;
    const allTasks =
      effectiveRollout?.stages.flatMap((stage) => stage.tasks) ?? [];
    const allDone =
      allTasks.length > 0 &&
      allTasks.every(
        (task) =>
          task.status === Task_Status.DONE ||
          task.status === Task_Status.SKIPPED
      );

    let review: PhaseStatus = "future";
    if (hasIssue) {
      if (page.issue?.status === IssueStatus.CANCELED) {
        review = "closed";
      } else {
        review = hasRollout || isIssueClosed ? "completed" : "active";
      }
    }

    const changesStatus: PhaseStatus =
      page.isCreating || (reviewVisible && !hasSubmittedIssue && !hasRollout)
        ? "active"
        : "completed";
    const deployStatus: PhaseStatus = hasRollout
      ? allDone
        ? "completed"
        : "active"
      : "future";

    const changesBadge =
      changesStatus === "active" && !page.isCreating
        ? {
            label: page.issue?.draft
              ? t("common.draft")
              : t("plan.lifecycle.incomplete"),
            variant: page.issue?.draft
              ? ("default" as const)
              : ("destructive" as const),
          }
        : undefined;
    const rawReviewBadge = getReviewBadge({
      hasIssue: hasSubmittedIssue,
      issueStatus: page.issue?.status,
      hasRollout,
      approvalStatus: page.issue?.approvalStatus,
    });
    // "Skipped" names the approval outcome, not the review; under SQL Review
    // V2 the summary says "No approval required" instead.
    const reviewBadge =
      rawReviewBadge &&
      !(
        sqlReviewV2Rows && page.issue?.approvalStatus === ApprovalStatus.SKIPPED
      )
        ? {
            label: t(rawReviewBadge.labelKey),
            variant: rawReviewBadge.variant,
          }
        : undefined;
    const deployBadge = (() => {
      if (deployStatus !== "active" || !effectiveRollout) return undefined;
      const rolloutStatus = getRolloutStatus(effectiveRollout);
      if (rolloutStatus === Task_Status.FAILED) {
        return { label: t("common.failed"), variant: "destructive" as const };
      }
      if (
        rolloutStatus === Task_Status.RUNNING ||
        rolloutStatus === Task_Status.PENDING
      ) {
        return {
          label: t("common.in-progress"),
          variant: "secondary" as const,
        };
      }
      if (rolloutStatus === Task_Status.CANCELED) {
        return { label: t("common.canceled"), variant: "default" as const };
      }
      // A NOT_STARTED aggregate can still mean earlier stages already finished
      // (partially deployed) — at the phase level that's progress, not idle.
      if (
        allTasks.some(
          (task) =>
            task.status === Task_Status.DONE ||
            task.status === Task_Status.SKIPPED
        )
      ) {
        return {
          label: t("common.in-progress"),
          variant: "secondary" as const,
        };
      }
      return { label: t("common.not-started"), variant: "default" as const };
    })();

    return {
      changes: { status: changesStatus, badge: changesBadge },
      review: { status: review, badge: reviewBadge },
      deploy: { status: deployStatus, badge: deployBadge },
    };
  }, [
    page.isCreating,
    page.issue,
    page.rollout,
    reviewVisible,
    sqlReviewV2Rows,
    t,
  ]);

  // A small dot on the Review node marks findings or discussions that need
  // someone.
  const reviewNeedsAttention =
    !!reviewState &&
    (reviewState.rows.some(rowNeedsAttention) ||
      reviewState.openDiscussions > 0);
  let reviewSummary: ReactNode;
  if (reviewState) {
    const parts = buildReviewSummaryV2(
      page.issue,
      t,
      reviewState.rows,
      reviewState.openDiscussions
    );
    if (parts.length > 0) reviewSummary = <ReviewSummary parts={parts} />;
  } else {
    reviewSummary = buildReviewSummary(page.issue, t, unresolvedThreads);
  }

  let deployFuture: ReactNode;
  // A closed issue waits on nothing, so Deploy describes the phase instead.
  if (reviewState && page.issue?.status === IssueStatus.OPEN && !isGitOpsPlan) {
    deployFuture = (
      <PlanDetailDeployWaiting
        issue={page.issue}
        plan={page.plan}
        state={reviewState}
      />
    );
  } else if (page.issue?.draft) {
    deployFuture = (
      <p className="mt-0.5 text-sm text-control-light">
        {sqlReviewV2Enabled()
          ? t("plan.phase.deploy-description-v2")
          : t("plan.phase.deploy-description")}
      </p>
    );
  } else {
    deployFuture = <PlanDetailDeployFuture />;
  }

  return (
    // No row gap here: each PhaseSection's pb-6 carries the spacing, which
    // the connector line fills so it stays continuous.
    <div className="flex min-w-0 flex-col px-page pb-6 pt-4">
      <PhaseSection
        anchorId={planPhaseAnchorId("changes")}
        badge={phaseConfigs.changes.badge}
        expanded={page.activePhases.has("changes")}
        icon={<Code2 className="size-3 md:size-4" />}
        keepChildrenMounted={page.isCreating}
        label={t("plan.navigator.changes")}
        onSelect={() => selectPhase("changes")}
        status={phaseConfigs.changes.status}
        onToggle={() => page.togglePhase("changes")}
        summary={buildChangesSummary(page.plan, t, {
          includeChecks: !reviewState,
          checks: getPlanCheckDisplayWithFallback(
            page.planCheckRuns,
            page.plan.planCheckRunStatusCount
          ),
          stageTitle,
        })}
      >
        <PlanDetailChangesBranch
          onSelectedSpecIdChange={onSelectedSpecIdChange}
          selectedSpecId={selectedSpecId}
        />
      </PhaseSection>

      {reviewVisible && (
        <PhaseSection
          anchorId={planPhaseAnchorId("review")}
          attention={reviewNeedsAttention}
          badge={phaseConfigs.review.badge}
          expanded={page.activePhases.has("review")}
          icon={<MessageSquareMore className="size-3 md:size-4" />}
          label={t("plan.navigator.review")}
          onSelect={() => selectPhase("review")}
          status={phaseConfigs.review.status}
          onToggle={() => page.togglePhase("review")}
          summary={reviewSummary}
          future={
            <p className="mt-0.5 text-sm text-control-light">
              {t("plan.phase.review-description")}
            </p>
          }
        >
          <PlanReviewSection />
        </PhaseSection>
      )}

      <PhaseSection
        anchorId={planPhaseAnchorId("deploy")}
        badge={phaseConfigs.deploy.badge}
        expanded={page.activePhases.has("deploy")}
        icon={<Rocket className="size-3 md:size-4" />}
        isLast
        label={t("plan.navigator.deploy")}
        status={phaseConfigs.deploy.status}
        onSelect={() => selectPhase("deploy")}
        onToggle={() => page.togglePhase("deploy")}
        summary={buildDeploySummary(
          page.issue?.draft ? undefined : page.rollout,
          t
        )}
        future={deployFuture}
      >
        <DeployBranch />
      </PhaseSection>
    </div>
  );
}

// The collapsed Review summary on one line of text, with a reviewer's open
// findings drawn by priority.
function ReviewSummary({ parts }: { parts: readonly ReviewSummaryPart[] }) {
  return parts.map((part, index) => (
    <Fragment key={typeof part === "string" ? part : part.reviewer}>
      {index > 0 && " · "}
      {typeof part === "string" ? part : <ReviewGateLabel row={part} />}
    </Fragment>
  ));
}

function PhaseSection({
  attention = false,
  badge,
  label,
  icon,
  future,
  isLast = false,
  expanded,
  keepChildrenMounted = false,
  status,
  summary,
  children,
  onToggle,
  onSelect,
  anchorId,
}: {
  attention?: boolean;
  badge?: {
    label: string;
    variant: "default" | "secondary" | "warning" | "success" | "destructive";
  };
  label: string;
  icon: ReactNode;
  future?: ReactNode;
  isLast?: boolean;
  expanded: boolean;
  keepChildrenMounted?: boolean;
  status: PhaseStatus;
  summary?: ReactNode;
  children: ReactNode;
  onToggle: () => void;
  onSelect: () => void;
  anchorId?: string;
}) {
  const { t } = useTranslation();
  // Finished is quiet, in progress is outlined, and only something that needs
  // a person gets saturated color: the attention dot.
  const dotClass =
    status === "completed"
      ? "bg-control-bg text-control-light"
      : status === "closed"
        ? "bg-control-placeholder text-accent-text"
        : status === "active"
          ? "border-2 border-accent bg-background text-accent"
          : "border-2 border-dashed border-control-border bg-control-bg text-control-light";

  return (
    <div className="flex scroll-mt-(--plan-header-height)" id={anchorId}>
      <div className="flex w-7 shrink-0 flex-col items-center md:w-10">
        <div
          className="relative z-10 mt-0.5 flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center md:h-7 md:w-7"
          onClick={onSelect}
        >
          <div
            className={cn(
              "flex h-5 w-5 items-center justify-center rounded-full md:h-7 md:w-7",
              dotClass
            )}
          >
            {status === "completed" ? (
              <Check className="size-3 md:size-4" />
            ) : (
              icon
            )}
          </div>
          {attention && (
            <span
              aria-hidden="true"
              className="absolute -top-0.5 -right-0.5 size-2.5 rounded-full border-2 border-background bg-warning"
              data-testid="phase-attention"
            />
          )}
        </div>
        {/* -mt-1 tucks the rail under the node so it reads as connected. */}
        {!isLast && (
          <div className="-mt-1 min-h-[20px] w-0.5 flex-1 bg-block-border" />
        )}
      </div>

      <div className="min-w-0 flex-1 pb-6">
        {status === "future" ? (
          <div className="py-0.5">
            <span className="text-xs font-medium uppercase text-control-light">
              {label}
            </span>
            {future ?? (
              <div className="mt-0.5 text-sm text-control-light">{summary}</div>
            )}
          </div>
        ) : (
          <div className="flex flex-col">
            {expanded ? (
              <div className="flex items-center gap-2 py-0.5">
                <span className="text-xs font-medium uppercase text-main">
                  {label}
                </span>
                {badge && <Badge variant={badge.variant}>{badge.label}</Badge>}
                <div className="flex-1" />
                <span
                  className="shrink-0 cursor-pointer text-xs text-control-light hover:text-control"
                  onClick={onToggle}
                >
                  {t("plan.phase.hide-details")}
                </span>
              </div>
            ) : (
              <div className="cursor-pointer py-0.5" onClick={onToggle}>
                <div className="flex items-center gap-2">
                  <span className="text-xs font-medium text-control uppercase">
                    {label}
                  </span>
                  {badge && (
                    <Badge variant={badge.variant}>{badge.label}</Badge>
                  )}
                  <div className="flex-1" />
                  <span className="shrink-0 text-xs text-control-light">
                    {t("plan.phase.show-details")}
                  </span>
                </div>
                {summary && (
                  <div className="mt-0.5 text-sm text-control">{summary}</div>
                )}
              </div>
            )}
            {(expanded || keepChildrenMounted) && (
              <div
                className={cn(
                  "mt-1 overflow-hidden rounded-sm border bg-background",
                  !expanded && "hidden"
                )}
                hidden={!expanded}
              >
                {children}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
