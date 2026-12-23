// Shared rendering for issue-comment activity items — the colored action icon
// badge and the human-readable action sentence (including rich plan-spec diff
// rows). Used by both the issue-detail comment list and the plan-detail review
// timeline so their icons, wordings, and detailed styles stay consistent.
import { Loader2, Send } from "lucide-react";
import { Fragment, type ReactNode, type Ref, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  buildPlanRolloutRouteFromPlanName,
  buildSpecDetailRouteFromPlanName,
} from "@/app/router/routeHelpers";
import { AccountTypeBadge } from "@/components/AccountTypeBadge";
import { HumanizeTs, type TimestampLink } from "@/components/HumanizeTs";
import {
  type ActivityIconSpec,
  ICON_BADGE_TONE,
  ISSUE_EVENT_ICON,
  PLAN_CHANGE_ICON,
  REVIEW_DECISION_ICON,
} from "@/components/issue-activity/activityIcons";
import { ReadonlyDiffMonaco } from "@/components/monaco";
import { RouterLink } from "@/components/RouterLink";
import { UserAvatar } from "@/components/UserAvatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { principalLabel, usePrincipal } from "@/hooks/usePrincipal";
import {
  diffEntryKey,
  diffPlanSpecsForEvent,
  type SpecDiffEntry,
} from "@/lib/plan/diffPlanSpecs";
import { shouldStayOnPlanDetailPage } from "@/lib/plan/workflow";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import {
  getIssueCommentType,
  IssueCommentType,
} from "@/stores/app/issueComment";
import { getTimeForPbTimestampProtoEs } from "@/types";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue, IssueComment } from "@/types/proto-es/v1/issue_service_pb";
import {
  Issue_Type,
  IssueComment_Approval_Status,
} from "@/types/proto-es/v1/issue_service_pb";
import type { Plan, Plan_Spec } from "@/types/proto-es/v1/plan_service_pb";
import { extractPlanUID, getSpecDisplayInfo } from "@/utils";
import { hasProjectPermissionV2 } from "@/utils/iam/permission";
import {
  enablePriorBackupOfSpec,
  sheetNameOfSpec,
  targetsOfSpec,
} from "@/utils/v1/issue/plan";
import { getSheetStatement } from "@/utils/v1/sheet";

interface ActivityProps {
  issue?: Issue;
  plan?: Plan;
  comment: IssueComment;
  // When true, plan and rollout references render as plain text in the
  // plan-detail review timeline. Surviving change references still link to
  // their canonical spec detail route.
  linkless?: boolean;
  renderPlanChangeReference?: PlanChangeReferenceRenderer;
  // The comment's own address, where the page gives it one: its timestamp is
  // then this link.
  timestampLink?: TimestampLink;
}

export type PlanChangeReferenceRenderer = ({
  siblings,
  spec,
}: {
  siblings: Plan_Spec[];
  spec: Plan_Spec;
}) => ReactNode;

// A DONE issue-update that created the rollout for a database-change plan — the
// timeline renders this as a "review done, rollout created" line rather than a
// plain "resolved issue".
function isDoneRolloutComment(
  issue: Issue | undefined,
  plan: Plan | undefined,
  comment: IssueComment
): boolean {
  if (comment.event.case !== "issueUpdate") {
    return false;
  }
  const { fromStatus, toStatus } = comment.event.value;
  return (
    issue?.type === Issue_Type.DATABASE_CHANGE &&
    plan?.hasRollout === true &&
    getIssueCommentType(comment) === IssueCommentType.ISSUE_UPDATE &&
    fromStatus !== undefined &&
    fromStatus !== IssueStatus.DONE &&
    toStatus === IssueStatus.DONE
  );
}

// Whether the current user may edit a comment: only user comments and approval
// decisions that carry a note are editable, and only with the update
// permission. A review result's text is its reviewer's, which the server
// refuses to edit. Shared so every activity surface gates edits alike.
export function canEditIssueComment(
  comment: IssueComment,
  project: Parameters<typeof hasProjectPermissionV2>[0] | undefined
): boolean {
  if (!project || comment.reviewMetadata) {
    return false;
  }
  const type = getIssueCommentType(comment);
  const editable =
    type === IssueCommentType.USER_COMMENT ||
    (type === IssueCommentType.APPROVAL && comment.comment !== "");
  if (!editable) {
    return false;
  }
  // Edits go through UpdateIssueComment, which the server gates on the update
  // permission alone; authorship grants nothing there.
  return hasProjectPermissionV2(project, "bb.issueComments.update");
}

// The timeline row frame shared by every activity item: the connector line
// and the left icon gutter around an arbitrary body.
export function ActivityRowFrame({
  children,
  compact = false,
  icon,
  id,
  isLast,
}: {
  children: ReactNode;
  compact?: boolean;
  icon: ReactNode;
  id?: string;
  isLast: boolean;
}) {
  return (
    <li>
      <div className="relative pb-4" id={id}>
        {!isLast && (
          <span
            aria-hidden="true"
            className="absolute left-4 -ml-px h-full w-0.5 bg-block-border"
          />
        )}
        <div className="relative flex items-start">
          <div className={cn(!compact && "pt-1.5")}>{icon}</div>
          <div className="min-w-0 flex-1">{children}</div>
        </div>
      </div>
    </li>
  );
}

// The timeline row shell shared by every activity item: the frame plus a
// body that is a bordered card when present or a borderless inline header
// when absent. This is the single source of the activity-item layout for
// both the issue-detail list and the review timeline.
export function ActivityRowShell({
  body,
  header,
  icon,
  id,
  isLast,
  linked = false,
  rowRef,
  subjectSuffix,
}: {
  body?: ReactNode;
  header: ReactNode;
  icon: ReactNode;
  id?: string;
  isLast: boolean;
  // The page's address names this row, which is then outlined.
  linked?: boolean;
  rowRef?: Ref<HTMLDivElement>;
  subjectSuffix?: ReactNode;
}) {
  return (
    <ActivityRowFrame compact={!body} icon={icon} id={id} isLast={isLast}>
      <div
        aria-current={linked || undefined}
        className={cn(
          "overflow-hidden rounded-sm border",
          body
            ? "ml-3 border-block-border bg-background"
            : "ml-1 border-transparent",
          // Positioned, so the outline is drawn over the white ring of the
          // row's icon beside it and not under it.
          linked ? "relative outline-2 outline-accent" : "outline-hidden",
          // A one-line row is outlined around its words, not the whole width.
          linked && !body && "w-fit max-w-full"
        )}
        data-linked={linked || undefined}
        ref={rowRef}
      >
        <div
          className={cn(
            "px-3",
            body ? "flex flex-col gap-y-2 py-2" : "flex min-h-7 items-center"
          )}
        >
          <div
            className={cn(
              "flex items-center justify-between gap-x-2",
              body && "min-h-6"
            )}
          >
            <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-sm">
              {header}
            </div>
            {subjectSuffix}
          </div>
          {body && (
            <div className="wrap-break-word text-control text-sm">{body}</div>
          )}
        </div>
      </div>
    </ActivityRowFrame>
  );
}

// Who acted, by `users/{email}`: a person, a service account, or a workload
// identity, the last two marked as such.
export function CommentCreator({ creator }: { creator: string }) {
  const principal = usePrincipal(creator);
  return (
    <>
      <span className="font-medium text-main">{principalLabel(principal)}</span>
      <AccountTypeBadge compact email={principal?.email} />
    </>
  );
}

// Header line for a comment-backed activity item: creator, action sentence,
// timestamp, and an "(edited)" marker for edited user comments.
function IssueCommentHeader({
  comment,
  issue,
  linkless,
  plan,
  renderPlanChangeReference,
  similarCount,
  timestampLink,
}: ActivityProps & { similarCount?: number }) {
  const { t } = useTranslation();
  const createdTs = getTimeForPbTimestampProtoEs(comment.createTime);
  const updatedTs = getTimeForPbTimestampProtoEs(comment.updateTime);
  const isEdited =
    createdTs !== updatedTs &&
    getIssueCommentType(comment) === IssueCommentType.USER_COMMENT;

  return (
    <>
      <CommentCreator creator={comment.creator} />
      <IssueCommentActionSentence
        comment={comment}
        issue={issue}
        linkless={linkless}
        plan={plan}
        renderPlanChangeReference={renderPlanChangeReference}
      />
      {similarCount !== undefined && similarCount > 1 && (
        <Badge className="px-2 text-xs" variant="default">
          {t("activity.n-similar-activities", { count: similarCount })}
        </Badge>
      )}
      <HumanizeTs
        className="text-xs text-control-light"
        link={timestampLink}
        tsMs={createdTs}
      />
      {isEdited && (
        <span className="text-control-light text-xs">
          ({t("common.edited")})
        </span>
      )}
    </>
  );
}

// A complete comment-backed activity row: icon + header assembled from the
// shared pieces, with an optional body and edit affordance supplied by the page.
export function IssueCommentRow({
  body,
  comment,
  isLast,
  issue,
  linked,
  linkless,
  plan,
  renderPlanChangeReference,
  rowRef,
  similarCount,
  subjectSuffix,
  timestampLink,
}: ActivityProps & {
  body?: ReactNode;
  isLast: boolean;
  linked?: boolean;
  rowRef?: Ref<HTMLDivElement>;
  similarCount?: number;
  subjectSuffix?: ReactNode;
}) {
  return (
    <ActivityRowShell
      body={body}
      header={
        <IssueCommentHeader
          comment={comment}
          issue={issue}
          linkless={linkless}
          plan={plan}
          renderPlanChangeReference={renderPlanChangeReference}
          similarCount={similarCount}
          timestampLink={timestampLink}
        />
      }
      icon={
        <IssueCommentActionIcon comment={comment} issue={issue} plan={plan} />
      }
      id={comment.name}
      isLast={isLast}
      linked={linked}
      rowRef={rowRef}
      subjectSuffix={subjectSuffix}
    />
  );
}

function IssueCommentActionIcon({ issue, plan, comment }: ActivityProps) {
  const commentType = getIssueCommentType(comment);

  if (
    commentType === IssueCommentType.APPROVAL &&
    comment.event.case === "approval"
  ) {
    const { status } = comment.event.value;
    if (status === IssueComment_Approval_Status.APPROVED) {
      return <ActivityBadge spec={REVIEW_DECISION_ICON.approved} />;
    }
    if (status === IssueComment_Approval_Status.REJECTED) {
      return <ActivityBadge spec={REVIEW_DECISION_ICON.rejected} />;
    }
    if (status === IssueComment_Approval_Status.PENDING) {
      return <ActivityBadge spec={REVIEW_DECISION_ICON.reRequested} />;
    }
  }

  if (
    commentType === IssueCommentType.ISSUE_UPDATE &&
    comment.event.case === "issueUpdate"
  ) {
    if (isDoneRolloutComment(issue, plan, comment)) {
      return <ActivityBadge spec={ISSUE_EVENT_ICON.resolved} />;
    }

    const { fromLabels, toDescription, toLabels, toStatus, toTitle } =
      comment.event.value;
    if (toStatus === IssueStatus.CANCELED) {
      return <ActivityBadge spec={ISSUE_EVENT_ICON.closed} />;
    }
    if (toStatus === IssueStatus.OPEN) {
      return <ActivityBadge spec={ISSUE_EVENT_ICON.reopened} />;
    }
    if (
      toTitle !== undefined ||
      toDescription !== undefined ||
      toLabels.length !== 0 ||
      fromLabels.length !== 0
    ) {
      return <ActivityBadge spec={ISSUE_EVENT_ICON.fieldEdit} />;
    }
  }

  if (
    commentType === IssueCommentType.REVIEW_SUBMISSION &&
    comment.event.case === "reviewSubmission"
  ) {
    return <ReviewSubmissionIcon />;
  }

  if (
    commentType === IssueCommentType.PLAN_UPDATE &&
    comment.event.case === "planUpdate"
  ) {
    const entries = diffPlanSpecsForEvent(comment.event.value);
    const allAdded =
      entries.length > 0 && entries.every((e) => e.kind === "added");
    const allRemoved =
      entries.length > 0 && entries.every((e) => e.kind === "removed");
    if (allAdded) return <ActivityBadge spec={PLAN_CHANGE_ICON.added} />;
    if (allRemoved) return <ActivityBadge spec={PLAN_CHANGE_ICON.deleted} />;
    return <ActivityBadge spec={PLAN_CHANGE_ICON.edited} />;
  }

  return <ActivityUserIcon principal={comment.creator} />;
}

// The avatar badge of a user-authored activity row.
export function ActivityUserIcon({ principal }: { principal: string }) {
  const actor = usePrincipal(principal);
  return (
    <div className="relative pl-0.5">
      <div className="flex size-7 items-center justify-center rounded-full bg-background ring-4 ring-background">
        <UserAvatar
          colorSeed={actor?.email}
          className="font-medium"
          size="sm"
          title={principalLabel(actor)}
        />
      </div>
    </div>
  );
}

export function CommentIconBadge({
  className,
  icon,
}: {
  className: string;
  icon: ReactNode;
}) {
  return (
    <div className="relative pl-0.5">
      <div
        className={cn(
          "flex size-7 items-center justify-center rounded-full ring-4 ring-background",
          className
        )}
      >
        {icon}
      </div>
    </div>
  );
}

export function ReviewSubmissionIcon() {
  return (
    <CommentIconBadge
      className="bg-control-bg text-control"
      icon={<Send className="size-4" />}
    />
  );
}

export function ReviewSubmissionSentence() {
  const { t } = useTranslation();
  return (
    <span className="wrap-break-word min-w-0 text-control-light">
      {t("plan.review.activity.marked-ready-for-review")}
    </span>
  );
}

// Renders an activity badge from a design-module icon spec — the white glyph on
// a tone-colored circle. The single place activity badges are built.
function ActivityBadge({ spec }: { spec: ActivityIconSpec }) {
  const { Icon, tone } = spec;
  return (
    <CommentIconBadge
      className={ICON_BADGE_TONE[tone]}
      icon={<Icon className="size-4" />}
    />
  );
}

function IssueCommentActionSentence({
  issue,
  plan,
  comment,
  linkless,
  renderPlanChangeReference,
}: ActivityProps) {
  const { t } = useTranslation();
  const commentType = getIssueCommentType(comment);

  if (
    commentType === IssueCommentType.APPROVAL &&
    comment.event.case === "approval"
  ) {
    const { status } = comment.event.value;
    if (status === IssueComment_Approval_Status.APPROVED) {
      return (
        <span className="wrap-break-word min-w-0 text-control">
          {t("custom-approval.issue-review.approved-issue")}
        </span>
      );
    }
    if (status === IssueComment_Approval_Status.REJECTED) {
      return (
        <span className="wrap-break-word min-w-0 text-control">
          {t("custom-approval.issue-review.rejected-issue")}
        </span>
      );
    }
    if (status === IssueComment_Approval_Status.PENDING) {
      return (
        <span className="wrap-break-word min-w-0 text-control">
          {t("custom-approval.issue-review.re-requested-review")}
        </span>
      );
    }
  }

  if (
    commentType === IssueCommentType.REVIEW_SUBMISSION &&
    comment.event.case === "reviewSubmission"
  ) {
    return <ReviewSubmissionSentence />;
  }

  if (
    commentType === IssueCommentType.ISSUE_UPDATE &&
    comment.event.case === "issueUpdate"
  ) {
    const {
      fromDescription,
      fromLabels,
      fromStatus,
      fromTitle,
      toDescription,
      toLabels,
      toStatus,
      toTitle,
    } = comment.event.value;
    if (fromTitle !== undefined && toTitle !== undefined) {
      return (
        <span className="wrap-break-word min-w-0 text-control">
          {t("activity.sentence.changed-from-to", {
            name: t("issue.issue-name").toLowerCase(),
            newValue: toTitle,
            oldValue: fromTitle,
          })}
        </span>
      );
    }
    if (fromDescription !== undefined && toDescription !== undefined) {
      return (
        <span className="wrap-break-word min-w-0 text-control">
          {t("activity.sentence.changed-description")}
        </span>
      );
    }
    if (fromStatus !== undefined && toStatus !== undefined) {
      if (toStatus === IssueStatus.DONE) {
        if (isDoneRolloutComment(issue, plan, comment)) {
          // Drop the "for plan #id" link on the plan-detail timeline (linkless),
          // where the rollout is for the plan being viewed, and for a
          // create-database plan, whose rollout lives on Issue Detail itself.
          const linkedPlan =
            !linkless && plan && shouldStayOnPlanDetailPage(plan)
              ? plan
              : undefined;
          const planUID = linkedPlan ? extractPlanUID(linkedPlan.name) : "";
          const planRoute = linkedPlan
            ? buildPlanRolloutRouteFromPlanName(linkedPlan.name)
            : undefined;
          const sentence =
            issue?.approvalStatus === ApprovalStatus.APPROVED
              ? planUID
                ? t("activity.sentence.review-done-rollout-created-for-plan")
                : t("activity.sentence.review-done-rollout-created")
              : planUID
                ? t("activity.sentence.review-skipped-rollout-created-for-plan")
                : t("activity.sentence.review-skipped-rollout-created");

          return (
            <span className="wrap-break-word min-w-0 text-control">
              {sentence}
              {planUID && planRoute && (
                <>
                  {" "}
                  <RouterLink
                    className="font-medium text-accent hover:underline"
                    to={planRoute}
                  >
                    #{planUID}
                  </RouterLink>
                </>
              )}
            </span>
          );
        }
        return (
          <span className="wrap-break-word min-w-0 text-control">
            {t("activity.sentence.resolved-issue")}
          </span>
        );
      }
      if (toStatus === IssueStatus.CANCELED) {
        return (
          <span className="wrap-break-word min-w-0 text-control">
            {t("activity.sentence.canceled-issue")}
          </span>
        );
      }
      if (toStatus === IssueStatus.OPEN) {
        return (
          <span className="wrap-break-word min-w-0 text-control">
            {t("activity.sentence.reopened-issue")}
          </span>
        );
      }
    }
    if (fromLabels.length !== 0 || toLabels.length !== 0) {
      return (
        <span className="wrap-break-word min-w-0 text-control">
          {t("activity.sentence.changed-labels")}
        </span>
      );
    }
  }

  if (
    commentType === IssueCommentType.PLAN_UPDATE &&
    comment.event.case === "planUpdate"
  ) {
    const { fromSpecs, toSpecs } = comment.event.value;
    const entries = diffPlanSpecsForEvent(comment.event.value);
    if (entries.length === 0) return null;
    if (entries.length === 1) {
      return (
        <SpecDiffRow
          entry={entries[0]}
          linkless={linkless}
          multi={false}
          plan={plan}
          referenceSpecs={entries[0].kind === "removed" ? fromSpecs : toSpecs}
          renderPlanChangeReference={renderPlanChangeReference}
        />
      );
    }
    return (
      <div className="flex flex-col gap-1">
        {entries.map((entry) => (
          <SpecDiffRow
            entry={entry}
            key={diffEntryKey(entry)}
            linkless={linkless}
            multi
            plan={plan}
            referenceSpecs={entry.kind === "removed" ? fromSpecs : toSpecs}
            renderPlanChangeReference={renderPlanChangeReference}
          />
        ))}
      </div>
    );
  }

  return null;
}

function SpecDiffRow({
  entry,
  linkless,
  multi,
  plan,
  referenceSpecs,
  renderPlanChangeReference,
}: {
  entry: SpecDiffEntry;
  linkless?: boolean;
  multi?: boolean;
  plan?: Plan;
  referenceSpecs: Plan_Spec[];
  renderPlanChangeReference?: PlanChangeReferenceRenderer;
}) {
  const { t } = useTranslation();
  const planName = plan?.name ?? "";

  if (entry.kind === "added") {
    return (
      <SpecChangeRow
        linkless={linkless}
        plan={plan}
        reference={renderPlanChangeReference?.({
          siblings: referenceSpecs,
          spec: entry.spec,
        })}
        showIndex={multi}
        specRef={specResourceName(planName, entry.spec)}
      >
        {t("activity.sentence.added-spec")}
      </SpecChangeRow>
    );
  }

  if (entry.kind === "removed") {
    return (
      <SpecChangeRow
        linkless={linkless}
        plan={plan}
        reference={renderPlanChangeReference?.({
          siblings: referenceSpecs,
          spec: entry.spec,
        })}
        showIndex={multi}
        specRef={specResourceName(planName, entry.spec)}
      >
        {t("activity.sentence.removed-spec")}
      </SpecChangeRow>
    );
  }

  // updated. The verb fragments ("modified SQL of", "changed targets of")
  // precede the spec chip; the detail for each (SQL diff button, target +/-
  // list) trails *after* the chip so the sentence reads
  // "<verb> Change <detail>" rather than splicing the detail before the noun.
  const fragments: ReactNode[] = [];
  const trailingItems: ReactNode[] = [];
  if (entry.sheetChanged) {
    const fromSheet = sheetNameOfSpec(entry.from);
    const toSheet = sheetNameOfSpec(entry.to);
    fragments.push(
      <span key="sheet">{t("activity.sentence.modified-sql-of")}</span>
    );
    trailingItems.push(
      <IssueStatementUpdateButton
        key="sql"
        newSheet={toSheet}
        oldSheet={fromSheet}
      />
    );
  }
  if (entry.targetsChanged) {
    const fromTargets = targetsOfSpec(entry.from);
    const toTargets = targetsOfSpec(entry.to);
    const fromSet = new Set(fromTargets);
    const toSet = new Set(toTargets);
    const added = toTargets.filter((x) => !fromSet.has(x));
    const removed = fromTargets.filter((x) => !toSet.has(x));
    const diffText = [
      added.length > 0 ? `+${added.join(", ")}` : null,
      removed.length > 0 ? `-${removed.join(", ")}` : null,
    ]
      .filter(Boolean)
      .join("  ");
    fragments.push(
      <span key="targets">{t("activity.sentence.changed-targets-of")}</span>
    );
    // The raw target resource paths are noise on the plan-detail timeline
    // (linkless) — you're already viewing the plan — so only the issue page
    // shows the +/- target diff.
    if (diffText && !linkless) {
      trailingItems.push(
        <span className="text-xs text-control-light" key="targets-diff">
          {diffText}
        </span>
      );
    }
  }
  if (entry.priorBackupChanged) {
    const flipped = enablePriorBackupOfSpec(entry.to);
    fragments.push(
      <span key="backup">
        {flipped
          ? t("activity.sentence.enabled-prior-backup-on")
          : t("activity.sentence.disabled-prior-backup-on")}
      </span>
    );
  }
  if (fragments.length === 0 && entry.otherChanged) {
    // Unknown attribute change — generic fallback with a JSON-diff toggle.
    return (
      <SpecChangeRow
        linkless={linkless}
        plan={plan}
        reference={renderPlanChangeReference?.({
          siblings: referenceSpecs,
          spec: entry.to,
        })}
        showIndex={multi}
        specRef={specResourceName(planName, entry.to)}
      >
        <span>{t("common.updated")}</span>
        <details className="ml-2 text-xs">
          <summary className="cursor-pointer text-control-light">
            {t("common.detail")}
          </summary>
          <pre className="text-compact mt-1 max-h-48 overflow-auto rounded-sm bg-control-bg p-2">
            {JSON.stringify({ from: entry.from, to: entry.to }, null, 2)}
          </pre>
        </details>
      </SpecChangeRow>
    );
  }

  return (
    <SpecChangeRow
      linkless={linkless}
      plan={plan}
      reference={renderPlanChangeReference?.({
        siblings: referenceSpecs,
        spec: entry.to,
      })}
      showIndex={multi}
      specRef={specResourceName(planName, entry.to)}
      trailing={trailingItems.length > 0 ? <>{trailingItems}</> : null}
    >
      {joinFragments(fragments, t("common.and"))}
    </SpecChangeRow>
  );
}

function specResourceName(planName: string, spec: Plan_Spec): string {
  return planName ? `${planName}/specs/${spec.id}` : `specs/${spec.id}`;
}

function SpecChangeRow({
  children,
  linkless,
  plan,
  reference,
  showIndex,
  specRef,
  trailing,
}: {
  children: ReactNode;
  linkless?: boolean;
  plan?: Plan;
  reference?: ReactNode;
  showIndex?: boolean;
  specRef: string;
  trailing?: ReactNode;
}) {
  const { t } = useTranslation();
  const specs = plan?.specs ?? [];
  const specInfo = getSpecDisplayInfo(specs, specRef);
  const specIdFromRef = specRef.match(/\/specs\/([^/]+)$/)?.[1] ?? "";
  const specId = specInfo?.specId ?? specIdFromRef;
  const specIdShort = specId.slice(0, 8);
  // Only link to specs that still exist in the live plan — otherwise the spec
  // view would silently bounce back to specs[0].
  const specRoute =
    plan?.name && specInfo?.specId
      ? buildSpecDetailRouteFromPlanName(plan.name, specInfo.specId)
      : null;

  // On the plan-detail timeline (linkless) we identify the change by its 1-based
  // index in the plan — shown for multi-change and edit events — or mark it
  // "(Deleted)" when the spec no longer exists. The issue page keeps the linked
  // id slice.
  let chipSuffix: ReactNode = null;
  if (linkless) {
    if (specInfo == null) {
      chipSuffix = (
        <span className="text-xs text-control-placeholder">
          ({t("common.deleted")})
        </span>
      );
    } else if (showIndex) {
      chipSuffix = (
        <span className="rounded-xs border border-transparent bg-control-bg px-1.5 py-0.5 text-xs text-main">
          {specInfo.displayIndex}
        </span>
      );
    }
  } else if (specIdShort !== "") {
    chipSuffix = (
      <span className="rounded-xs border border-transparent bg-control-bg px-1.5 py-0.5 text-xs text-main">
        {specIdShort}
      </span>
    );
  }

  const fallbackChip = (
    <span className="inline-flex items-center gap-1">
      {t("plan.spec.change")}
      {chipSuffix}
    </span>
  );
  const chip = reference ? (
    <span className="inline-flex items-center gap-1">
      <span aria-hidden="true">{t("plan.spec.change")}</span>
      {reference}
    </span>
  ) : (
    fallbackChip
  );

  return (
    <span className="inline-flex items-center gap-1 whitespace-nowrap text-control">
      {children}{" "}
      {specRoute != null ? (
        <RouterLink
          className="inline-flex min-w-0 items-center gap-1 text-main no-underline transition-colors hover:text-accent hover:no-underline focus-visible:text-accent"
          to={specRoute}
        >
          {chip}
        </RouterLink>
      ) : (
        <span className="inline-flex min-w-0 items-center gap-1 text-main">
          {chip}
        </span>
      )}
      {trailing != null ? <> {trailing}</> : null}
    </span>
  );
}

function joinFragments(fragments: ReactNode[], separator: string): ReactNode {
  if (fragments.length === 0) return null;
  if (fragments.length === 1) return fragments[0];
  return fragments.map((f, i) => (
    <Fragment key={i}>
      {i > 0 ? <span> {separator} </span> : null}
      {f}
    </Fragment>
  ));
}

function IssueStatementUpdateButton({
  newSheet,
  oldSheet,
}: {
  newSheet: string;
  oldSheet: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [oldStatement, setOldStatement] = useState("");
  const [newStatement, setNewStatement] = useState("");
  const [isLoading, setIsLoading] = useState(false);

  useEffect(() => {
    if (!open) {
      return;
    }
    let canceled = false;
    const load = async () => {
      setIsLoading(true);
      try {
        // One side may be empty when the sheet was attached (no oldSheet)
        // or cleared (no newSheet). Treat that side as empty content
        // rather than fetching by an empty resource name.
        const fetchStatement = async (sheetName: string) => {
          if (!sheetName) return "";
          const sheet = await useAppStore
            .getState()
            .getOrFetchSheetByName(sheetName);
          return sheet ? getSheetStatement(sheet) : "";
        };
        const [oldValue, newValue] = await Promise.all([
          fetchStatement(oldSheet),
          fetchStatement(newSheet),
        ]);
        if (!canceled) {
          setOldStatement(oldValue);
          setNewStatement(newValue);
        }
      } finally {
        if (!canceled) {
          setIsLoading(false);
        }
      }
    };
    void load();
    return () => {
      canceled = true;
    };
  }, [newSheet, oldSheet, open]);

  return (
    <>
      <Button
        appearance="link"
        onClick={() => setOpen(true)}
        size="xs"
        type="button"
      >
        {t("common.view-details")}
      </Button>
      <Dialog onOpenChange={setOpen} open={open}>
        <DialogContent className="max-w-none border-0 p-0 sm:w-[calc(100vw-9rem)] 2xl:max-w-none">
          <div className="px-6 pt-5">
            <DialogTitle>{t("common.detail")}</DialogTitle>
          </div>
          <div className="px-6 pb-6 pt-2">
            {(() => {
              // Fill the dialog instead of letting the editor shrink to
              // content height — short SQL diffs were leaving most of the
              // dialog blank. Cap at a sensible max so very tall viewports
              // don't get an awkwardly-stretched editor.
              const height = Math.min(
                900,
                Math.max(400, window.innerHeight - 240)
              );
              if (isLoading) {
                return (
                  <div
                    className="flex w-full items-center justify-center rounded-sm border"
                    style={{ height }}
                  >
                    <Loader2 className="h-6 w-6 animate-spin text-control-light" />
                  </div>
                );
              }
              return (
                <ReadonlyDiffMonaco
                  className="w-full"
                  max={height}
                  min={height}
                  modified={newStatement}
                  original={oldStatement}
                />
              );
            })()}
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}
