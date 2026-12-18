// The automated reviewers' conclusions and the gates the automatic rollout
// waits on, computed once for the Review section, the Deploy waiting list, the
// header, and the collapsed summaries. Mirrors the server's rollout creator:
// approval passed, plan checks passed, the review done for the current SQL,
// and no open thread.
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { markdownSummary } from "@/components/MarkdownEditor";
import {
  classifyPlanCheckResult,
  isStoppedPlanCheckRun,
  stoppedPlanCheckRunError,
} from "@/lib/plan/check";
import { isThreadRoot } from "@/stores/app/issueComment";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import {
  type Issue,
  type IssueComment,
  IssueComment_ReviewMetadata_Priority,
  IssueComment_ThreadState,
  type ReviewRun,
  ReviewRun_State,
} from "@/types/proto-es/v1/issue_service_pb";
import {
  type PlanCheckRun,
  PlanCheckRun_Result_Type,
  PlanCheckRun_Status,
} from "@/types/proto-es/v1/plan_service_pb";
import { Advice_Level } from "@/types/proto-es/v1/sql_service_pb";

export type AutomatedReviewer = "review" | "policy" | "ghost" | "checks";

export type PlanCheckReviewer = "policy" | "ghost";

// One conclusion per reviewer. "passed" is a run with no findings;
// "resolved" a run whose findings people have all resolved; "off" a review
// the project has switched off, which checked nothing; "unsupported" a SQL
// review whose engines it cannot review, which checked nothing.
export type ReviewConclusion =
  | "loading"
  | "not-run"
  | "running"
  | "outdated"
  | "failed"
  | "open"
  | "resolved"
  | "passed"
  | "off"
  | "unsupported";

// A finding's priority as its reviewer gave it: P0 says the SQL is wrong and
// must change, P1 that a person must accept a real risk, P2 is advice.
export type FindingPriority = "p0" | "p1" | "p2";

// Where a finding stands: open findings by priority, and the resolved
// findings still current, where a P0 resolved without a change stands apart.
// A run supersedes and resolves every earlier finding it does not report
// again, so a resolved finding still current was resolved by a person on SQL
// the latest run still reports.
export type FindingSet =
  | FindingPriority
  | "overridden"
  | "resolved"
  | "earlier";

// What a count or the walker covers: one set, or every open finding.
export type FindingGroup = FindingSet | "open";

// The number of a reviewer's findings in each set.
export interface ReviewerFindings extends Record<FindingSet, number> {
  open: number;
}

export interface AutomatedReviewRow {
  reviewer: AutomatedReviewer;
  conclusion: ReviewConclusion;
  findings: ReviewerFindings;
  holdsRollout: boolean;
  // A failed run's error, or a load failure.
  error?: string;
  // When the run the conclusion comes from finished.
  time?: Timestamp;
  // An unsupported row's databases, which name the engine it cannot review.
  notReviewed?: string[];
}

export type PlanGate =
  | { kind: "submit" }
  | { kind: "approval"; rejected: boolean; role?: string }
  | { kind: "review"; row: AutomatedReviewRow }
  | { kind: "statement-error" }
  | { kind: "discussion"; open: number };

export const findingPriority = (
  priority: IssueComment_ReviewMetadata_Priority
): FindingPriority =>
  priority === IssueComment_ReviewMetadata_Priority.P0
    ? "p0"
    : priority === IssueComment_ReviewMetadata_Priority.P2
      ? "p2"
      : "p1";

// The set a reviewer's finding belongs to; undefined for anything else.
export function findingSetOf(comment: IssueComment): FindingSet | undefined {
  const review = comment.reviewMetadata;
  if (!review || !isThreadRoot(comment)) return undefined;
  const priority = findingPriority(review.priority);
  if (comment.threadState === IssueComment_ThreadState.OPEN) return priority;
  if (review.superseded) return "earlier";
  return priority === "p0" ? "overridden" : "resolved";
}

export function inFindingGroup(
  comment: IssueComment,
  group: FindingGroup
): boolean {
  const set = findingSetOf(comment);
  return group === "open"
    ? set === "p0" || set === "p1" || set === "p2"
    : set === group;
}

// The title of a finding that no standard rule names, as plain text.
export const findingTitle = (comment: IssueComment): string =>
  markdownSummary(comment.reviewMetadata?.title ?? "");

export const emptyFindings = (): ReviewerFindings => ({
  open: 0,
  p0: 0,
  p1: 0,
  p2: 0,
  overridden: 0,
  resolved: 0,
  earlier: 0,
});

// The latest run's findings people resolved, whatever their priority: what a
// rerun reopens.
export const resolvedByPeople = (findings: ReviewerFindings): number =>
  findings.resolved + findings.overridden;

// Open findings count whatever run posted them, since any open thread holds
// the rollout; resolved ones count while still current.
export function countFindings(
  comments: readonly IssueComment[]
): ReviewerFindings {
  const counts = emptyFindings();
  for (const comment of comments) {
    const set = findingSetOf(comment);
    if (!set) continue;
    counts[set]++;
    if (set === "p0" || set === "p1" || set === "p2") counts.open++;
  }
  return counts;
}

// Open threads people started, as opposed to findings a reviewer posted.
export function countOpenDiscussions(comments: readonly IssueComment[]) {
  return comments.filter(
    (comment) =>
      isThreadRoot(comment) &&
      !comment.reviewMetadata &&
      comment.threadState === IssueComment_ThreadState.OPEN
  ).length;
}

const findingsConclusion = (findings: ReviewerFindings): ReviewConclusion =>
  findings.open > 0
    ? "open"
    : resolvedByPeople(findings) > 0
      ? "resolved"
      : "passed";

const runConclusion = (
  run: ReviewRun,
  findings: ReviewerFindings
): ReviewConclusion => {
  if (run.outdated) return "outdated";
  switch (run.state) {
    case ReviewRun_State.RUNNING:
      return "running";
    case ReviewRun_State.FAILED:
      return "failed";
    case ReviewRun_State.SUCCEEDED:
      return findingsConclusion(findings);
    default:
      return "loading";
  }
};

// Every state but a finished current run holds the rollout: the server starts
// a missing or outdated run before it creates the rollout, and waits for it.
// A review the project has switched off checks nothing, so where it would
// pass or has never run it concludes "off"; findings left from earlier runs
// still show. A run that is running, failed or outdated shows as it is, off
// or not: the server waits for it whatever the switches say.
export function reviewRow(input: {
  run: ReviewRun | null | undefined;
  stale: boolean;
  loadFailed: boolean;
  findings: ReviewerFindings;
  off: boolean;
}): AutomatedReviewRow {
  const { findings, run } = input;
  let conclusion: ReviewConclusion;
  if (input.loadFailed) {
    conclusion = "failed";
  } else if (run === undefined) {
    conclusion = "loading";
  } else if (run === null) {
    conclusion = "not-run";
  } else {
    conclusion = runConclusion(run, findings);
    // A completion the page has not re-read since the SQL changed, or whose
    // findings are still being listed, is not a result yet.
    if (input.stale && conclusion !== "outdated" && conclusion !== "failed") {
      conclusion = "running";
    }
  }
  if (input.off && (conclusion === "passed" || conclusion === "not-run")) {
    const row = findingsRow(findings);
    return row.conclusion === "passed" ? { ...row, conclusion: "off" } : row;
  }
  return {
    reviewer: "review",
    conclusion,
    findings,
    holdsRollout: conclusion !== "passed" && conclusion !== "resolved",
    error: input.loadFailed ? undefined : run?.error?.message || undefined,
    time: run?.endTime,
  };
}

// The review's row from its findings alone, for a reader who cannot read the
// run: only the open ones hold the rollout.
export function findingsRow(findings: ReviewerFindings): AutomatedReviewRow {
  return {
    reviewer: "review",
    conclusion: findingsConclusion(findings),
    findings,
    holdsRollout: findings.open > 0,
  };
}

// A plan with no SQL to review never gets a review run, and the server holds
// nothing for one; a run that exists still counts, since the server restarts
// a stale run whatever the plan holds.
export const reviewApplies = (
  run: ReviewRun | null | undefined,
  reviewsSQL: boolean
): boolean => run !== null || reviewsSQL;

const PLAN_CHECK_TYPE: Record<PlanCheckReviewer, PlanCheckRun_Result_Type> = {
  policy: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
  ghost: PlanCheckRun_Result_Type.GHOST_SYNC,
};

// A plan check type's row, from its results: the V1 SQL review on engines the
// standard rules do not cover, or the gh-ost dry run. An ERROR is a P0 and a
// WARNING a P1; the server creates no rollout while any result is an ERROR.
// The statement report describes the SQL rather than judging it, so it has no
// row: its estimate, and any error, show beside the SQL. Undefined without a
// result to show.
export function planCheckRow(
  reviewer: PlanCheckReviewer,
  runs: readonly PlanCheckRun[]
): AutomatedReviewRow | undefined {
  const type = PLAN_CHECK_TYPE[reviewer];
  const results = runs.flatMap((run) =>
    run.results.filter((result) => result.type === type)
  );
  if (results.length === 0) return undefined;
  const classes = results.map(classifyPlanCheckResult);
  const p0 = classes.filter((kind) => kind === "p0").length;
  const p1 = classes.filter((kind) => kind === "p1").length;
  const notReviewed = classes.every((kind) => kind === "not-reviewed");
  const conclusion: ReviewConclusion =
    p0 + p1 > 0 ? "open" : notReviewed ? "unsupported" : "passed";
  return {
    reviewer,
    conclusion,
    findings: { ...emptyFindings(), open: p0 + p1, p0, p1 },
    holdsRollout: p0 > 0,
    time: runs[0]?.createTime,
    notReviewed: notReviewed
      ? [...new Set(results.map((result) => result.target))]
      : undefined,
  };
}

// The statement report fails only on a syntax error. It has no reviewer row,
// but the server creates no rollout while any plan check result is an ERROR.
export const statementReportFails = (runs: readonly PlanCheckRun[]): boolean =>
  runs.some((run) =>
    run.results.some(
      (result) =>
        result.type === PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT &&
        result.status === Advice_Level.ERROR
    )
  );

// The plan check run while it has no results to show: queued, running, or
// stopped before producing any, as when its targets cannot be derived. The
// server creates the rollout only once the current run is DONE.
export function planCheckRunRow(
  runs: readonly PlanCheckRun[]
): AutomatedReviewRow | undefined {
  const run = runs.find(
    (candidate) =>
      isStoppedPlanCheckRun(candidate) ||
      (candidate.status !== PlanCheckRun_Status.DONE &&
        candidate.results.length === 0)
  );
  if (!run) return undefined;
  const stopped = isStoppedPlanCheckRun(run);
  return {
    reviewer: "checks",
    conclusion: stopped ? "failed" : "running",
    findings: emptyFindings(),
    holdsRollout: true,
    error: stoppedPlanCheckRunError(run) || undefined,
    time: run.createTime,
  };
}

// An open row needs attention only while it holds the rollout: a rule-based P1
// alone asks nothing of anyone. A P0 resolved without a change does not hold
// the rollout, but an approver should look at it.
export const rowNeedsAttention = (row: AutomatedReviewRow): boolean =>
  (row.conclusion === "open" && row.holdsRollout) ||
  row.conclusion === "failed" ||
  row.conclusion === "outdated" ||
  row.conclusion === "not-run" ||
  row.findings.overridden > 0;

// Every reviewer passed: each row passed, is off, or had its findings resolved,
// and no P0 was resolved without a change.
export const everyReviewerPassed = (
  rows: readonly AutomatedReviewRow[]
): boolean =>
  rows.every(
    (row) =>
      (row.conclusion === "passed" ||
        row.conclusion === "off" ||
        row.conclusion === "resolved") &&
      row.findings.overridden === 0
  );

const approvalPassed = (
  issue: Pick<Issue, "approvalStatus" | "approvalTemplate">
) =>
  issue.approvalStatus === ApprovalStatus.APPROVED ||
  issue.approvalStatus === ApprovalStatus.SKIPPED ||
  issue.approvalTemplate?.flow?.roles.length === 0;

// What the automatic rollout still waits on, in the order a reader acts on
// it. Empty once every gate passes.
export function computePlanGates(input: {
  issue: Pick<
    Issue,
    "draft" | "status" | "approvalStatus" | "approvalTemplate"
  >;
  currentApprovalRole?: string;
  rows: readonly AutomatedReviewRow[];
  statementError?: boolean;
  openDiscussions: number;
}): PlanGate[] {
  const { issue } = input;
  if (issue.status !== IssueStatus.OPEN) return [];
  const gates: PlanGate[] = [];
  if (issue.draft) {
    gates.push({ kind: "submit" });
  } else if (!approvalPassed(issue)) {
    gates.push({
      kind: "approval",
      rejected: issue.approvalStatus === ApprovalStatus.REJECTED,
      role: input.currentApprovalRole,
    });
  }
  for (const row of input.rows) {
    if (row.holdsRollout) gates.push({ kind: "review", row });
  }
  if (input.statementError) gates.push({ kind: "statement-error" });
  if (input.openDiscussions > 0) {
    gates.push({ kind: "discussion", open: input.openDiscussions });
  }
  return gates;
}
