// @vitest-environment node
import { describe, expect, test, vi } from "vitest";
import {
  ApprovalStatus,
  IssueStatus,
  State,
} from "@/types/proto-es/v1/common_pb";
import { type Issue } from "@/types/proto-es/v1/issue_service_pb";
import type { Plan } from "@/types/proto-es/v1/plan_service_pb";
import type { Rollout } from "@/types/proto-es/v1/rollout_service_pb";
import { Task_Status } from "@/types/proto-es/v1/rollout_service_pb";
import {
  buildChangesSummary,
  buildDeploySummary,
  buildReviewSummary,
  buildReviewSummaryV2,
  isRolloutExpected,
} from "./phaseSummary";
import { type AutomatedReviewRow, emptyFindings, reviewRow } from "./planGates";

// The summaries name the reviewers as SQL Review V2 does.
vi.mock("@/utils/featureGates", () => ({ sqlReviewV2Enabled: () => true }));

const templates: Record<string, string> = {
  "common.and": "and",
  "plan.summary.last-approved-by": "Last approved by {{name}}",
  "plan.summary.n-changes": "{{n}} changes",
  "plan.summary.n-database-groups": "{{n}} database groups",
  "plan.summary.n-databases": "{{n}} databases",
  "plan.summary.n-of-m-approved": "{{n}} of {{m}} approved",
  "plan.summary.n-of-m-tasks": "{{n}}/{{m}} tasks",
  "plan.summary.checks-couldnt-run": "Checks couldn't run",
  "plan.summary.sql-review-unavailable": "SQL review isn't available",
  "plan.automated-review.no-findings": "No findings",
  "plan.summary.n-unresolved-threads": "{{count}} unresolved threads",
  "plan.summary.approved-by": "Approved by {{names}}",
  "plan.summary.no-approval-required": "No approval required",
  "plan.findings.n-priority": "{{count}} {{priority}}",
  "plan.findings.n-resolved": "{{count}} resolved",
  "plan.findings.n-overridden": "{{count}} P0 resolved without a change",
  "plan.findings.separator": ", ",
  "plan.automated-review.summary-part": "{{reviewer}}: {{status}}",
  "plan.deploy-waiting.open-discussions": "{{count}} open discussions",
  "sql-review.reviewer": "SQL review",
};

const t = (key: string, options?: Record<string, unknown>) => {
  const template = templates[key] ?? key;
  return Object.entries(options ?? {}).reduce(
    (text, [name, value]) => text.replaceAll(`{{${name}}}`, String(value)),
    template
  );
};

describe("plan detail phase summaries", () => {
  test("summarizes changes with targets and check counts", () => {
    const plan = {
      planCheckRunStatusCount: {
        DONE: 1,
        ERROR: 1,
        SUCCESS: 2,
        WARNING: 1,
      },
      specs: [
        {
          config: {
            case: "changeDatabaseConfig",
            value: {
              targets: [
                "projects/p1/instances/i1/databases/db1",
                "projects/p1/databaseGroups/group1",
              ],
            },
          },
        },
        {
          config: {
            case: "changeDatabaseConfig",
            value: {
              targets: ["projects/p1/instances/i2/databases/db2"],
            },
          },
        },
      ],
    } as unknown as Plan;

    expect(buildChangesSummary(plan, t)).toBe(
      "2 changes · 2 databases and 1 database groups · 1 P0, 1 P1"
    );
  });

  test("a release plan's collapsed Changes line names only the targets per stage", () => {
    const plan = {
      specs: [
        {
          config: {
            case: "changeDatabaseConfig",
            value: {
              release: "projects/p1/releases/r1",
              targets: ["instances/i/databases/a"],
            },
          },
        },
      ],
      planCheckRunStatusCount: { SUCCESS: 2 },
      rolloutStageSummaries: [
        {
          stage: "projects/p1/plans/1/rollout/stages/test",
          taskStatusCounts: [{ status: 4, count: 2 }],
        },
        {
          stage: "projects/p1/plans/1/rollout/stages/prod",
          taskStatusCounts: [
            { status: 1, count: 1 },
            { status: 5, count: 2 },
          ],
        },
      ],
    } as unknown as Plan;
    expect(buildChangesSummary(plan, t)).toBe(
      "test: 2 databases → prod: 3 databases"
    );
    const titles: Record<string, string> = { test: "Test", prod: "Production" };
    expect(
      buildChangesSummary(plan, t, {
        stageTitle: (stage) => titles[stage.split("/").at(-1) ?? ""],
      })
    ).toBe("Test: 2 databases → Production: 3 databases");
  });

  test("summarizes review approval progress and last approver", () => {
    const issue = {
      approvalTemplate: {
        flow: {
          roles: ["roles/PROJECT_OWNER", "roles/PROJECT_DBA"],
        },
      },
      approvers: [{ principal: "users/alice@example.com" }],
    } as unknown as Issue;

    expect(buildReviewSummary(issue, t)).toBe(
      "1 of 2 approved · Last approved by alice"
    );
  });

  test("appends the unresolved thread count only when there are any", () => {
    const issue = {
      approvalTemplate: { flow: { roles: ["roles/PROJECT_OWNER"] } },
      approvers: [],
    } as unknown as Issue;

    expect(buildReviewSummary(issue, t, 0)).toBe("0 of 1 approved");
    expect(buildReviewSummary(issue, t, 3)).toBe(
      "0 of 1 approved · 3 unresolved threads"
    );
  });

  test("summarizes deploy task progress", () => {
    const rollout = {
      stages: [
        {
          tasks: [
            { status: Task_Status.DONE },
            { status: Task_Status.SKIPPED },
            { status: Task_Status.NOT_STARTED },
          ],
        },
      ],
    } as unknown as Rollout;

    expect(buildDeploySummary(rollout, t)).toBe("2/3 tasks");
  });
});

describe("isRolloutExpected", () => {
  const approvedIssue = {
    approvalStatus: ApprovalStatus.APPROVED,
    draft: false,
    status: IssueStatus.OPEN,
  } as unknown as Issue;
  const planWithSpec = (configCase: string) =>
    ({
      planCheckRunStatusCount: { SUCCESS: 1 },
      specs: [{ config: { case: configCase, value: {} } }],
      state: State.ACTIVE,
    }) as unknown as Plan;

  test("expects automatic rollout for an approved change-database plan", () => {
    expect(
      isRolloutExpected({
        issue: approvedIssue,
        plan: planWithSpec("changeDatabaseConfig"),
      })
    ).toBe(true);
  });

  test.each([
    {
      expected: true,
      issue: {
        ...approvedIssue,
        approvalStatus: ApprovalStatus.SKIPPED,
      },
      name: "skipped approval",
    },
    {
      expected: true,
      issue: {
        ...approvedIssue,
        approvalStatus: ApprovalStatus.PENDING,
        approvalTemplate: { flow: { roles: [] } },
      },
      name: "zero approval roles",
    },
    {
      expected: true,
      issue: {
        ...approvedIssue,
        approvalStatus: ApprovalStatus.PENDING,
        status: IssueStatus.DONE,
      },
      name: "completed issue commitment",
    },
    {
      expected: false,
      issue: {
        ...approvedIssue,
        approvalStatus: ApprovalStatus.CHECKING,
      },
      name: "approval finding",
    },
    {
      expected: false,
      issue: {
        ...approvedIssue,
        approvalStatus: ApprovalStatus.PENDING,
      },
      name: "pending approval",
    },
    {
      expected: false,
      issue: {
        ...approvedIssue,
        draft: true,
      },
      name: "draft issue",
    },
    {
      expected: false,
      issue: {
        ...approvedIssue,
        status: IssueStatus.CANCELED,
      },
      name: "canceled issue",
    },
  ])("returns $expected for $name", ({ expected, issue }) => {
    expect(
      isRolloutExpected({
        issue: issue as unknown as Issue,
        plan: planWithSpec("changeDatabaseConfig"),
      })
    ).toBe(expected);
  });

  test.each([
    { expected: true, name: "no checks", statusCount: {} },
    {
      expected: true,
      name: "successful checks",
      statusCount: { SUCCESS: 2 },
    },
    {
      expected: true,
      name: "warning-only checks",
      statusCount: { WARNING: 1 },
    },
    {
      expected: false,
      name: "queued checks",
      statusCount: { AVAILABLE: 1 },
    },
    {
      expected: false,
      name: "running checks",
      statusCount: { RUNNING: 1 },
    },
    {
      expected: false,
      name: "canceled checks",
      statusCount: { CANCELED: 1 },
    },
    {
      expected: false,
      name: "advice errors",
      statusCount: { ERROR: 1 },
    },
    {
      expected: false,
      name: "failed check runs",
      statusCount: { FAILED: 1 },
    },
  ])("returns $expected with $name", ({ expected, statusCount }) => {
    const plan = {
      ...planWithSpec("changeDatabaseConfig"),
      planCheckRunStatusCount: statusCount,
    } as unknown as Plan;

    expect(isRolloutExpected({ issue: approvedIssue, plan })).toBe(expected);
  });

  test.each(["createDatabaseConfig"])(
    "does not expect automatic rollout for %s",
    (configCase) => {
      expect(
        isRolloutExpected({
          issue: approvedIssue,
          plan: planWithSpec(configCase),
        })
      ).toBe(false);
    }
  );

  test("does not expect rollout when only some specs support it", () => {
    const plan = {
      ...planWithSpec("changeDatabaseConfig"),
      specs: [
        { config: { case: "changeDatabaseConfig", value: {} } },
        { config: { case: "createDatabaseConfig", value: {} } },
      ],
    } as unknown as Plan;

    expect(isRolloutExpected({ issue: approvedIssue, plan })).toBe(false);
  });

  test("does not expect rollout before an issue exists", () => {
    expect(
      isRolloutExpected({
        plan: planWithSpec("changeDatabaseConfig"),
      })
    ).toBe(false);
  });

  test("does not expect automatic rollout for empty or deleted plans", () => {
    const emptyPlan = {
      specs: [],
      state: State.ACTIVE,
    } as unknown as Plan;
    const deletedPlan = {
      ...planWithSpec("changeDatabaseConfig"),
      state: State.DELETED,
    } as unknown as Plan;

    expect(isRolloutExpected({ issue: approvedIssue, plan: emptyPlan })).toBe(
      false
    );
    expect(isRolloutExpected({ issue: approvedIssue, plan: deletedPlan })).toBe(
      false
    );
  });

  test("does not infer a rollout from a done unsupported issue", () => {
    const doneIssue = {
      ...approvedIssue,
      status: IssueStatus.DONE,
    } as unknown as Issue;

    expect(
      isRolloutExpected({
        issue: doneIssue,
        plan: planWithSpec("createDatabaseConfig"),
      })
    ).toBe(false);
  });

  test("keeps polling after rollout commitment regardless of eligibility", () => {
    const plan = {
      ...planWithSpec("createDatabaseConfig"),
      hasRollout: true,
      state: State.DELETED,
    } as unknown as Plan;

    expect(isRolloutExpected({ issue: approvedIssue, plan })).toBe(true);
  });
});

describe("SQL Review V2 summaries", () => {
  const resolvedReview = reviewRow({
    run: null,
    stale: false,
    loadFailed: false,
    findings: { ...emptyFindings(), resolved: 2, overridden: 1 },
    off: false,
  });

  test("names the approvers and each reviewer's conclusion", () => {
    const issue = {
      draft: false,
      approvalStatus: ApprovalStatus.APPROVED,
      approvalTemplate: { flow: { roles: ["roles/a", "roles/b"] } },
      approvers: [
        { principal: "users/alex@example.com" },
        { principal: "users/dana@example.com" },
      ],
    } as unknown as Issue;
    expect(
      buildReviewSummaryV2(
        issue,
        t,
        [{ ...resolvedReview, conclusion: "resolved" }],
        0
      )
    ).toEqual([
      "Approved by alex, dana",
      "SQL review: 2 resolved, 1 P0 resolved without a change",
    ]);
  });

  test("hands over a reviewer with open findings for the page to draw", () => {
    const issue = { draft: true, approvers: [] } as unknown as Issue;
    const openReview: AutomatedReviewRow = {
      reviewer: "review",
      conclusion: "open",
      findings: { ...emptyFindings(), open: 3, p0: 1, p1: 2 },
      holdsRollout: true,
    };
    expect(buildReviewSummaryV2(issue, t, [openReview], 0)).toEqual([
      openReview,
    ]);
  });

  test("says no approval is required and counts open discussions", () => {
    const issue = {
      draft: false,
      approvalStatus: ApprovalStatus.SKIPPED,
      approvers: [],
    } as unknown as Issue;
    expect(buildReviewSummaryV2(issue, t, [], 2)).toEqual([
      "No approval required",
      "2 open discussions",
    ]);
  });

  test("leaves the checks out of the Changes summary on request", () => {
    const plan = {
      planCheckRunStatusCount: { DONE: 1, SUCCESS: 2 },
      specs: [],
    } as unknown as Plan;
    expect(buildChangesSummary(plan, t)).toContain("No findings");
    expect(
      buildChangesSummary(plan, t, { includeChecks: false })
    ).not.toContain("No findings");
  });

  test.each([
    ["no checks", {}, "0 changes"],
    ["running checks", { RUNNING: 1 }, "0 changes"],
    ["queued checks", { AVAILABLE: 1 }, "0 changes"],
    ["clean checks", { DONE: 1, SUCCESS: 3 }, "0 changes · No findings"],
    ["stopped checks", { FAILED: 1 }, "0 changes · Checks couldn't run"],
    [
      "a P1 and passes",
      { DONE: 1, SUCCESS: 3, WARNING: 1 },
      "0 changes · 1 P1",
    ],
  ])(
    "reads %s as the Checks row does, never as passes",
    (_, statusCount, expected) => {
      const plan = {
        planCheckRunStatusCount: statusCount,
        specs: [],
      } as unknown as Plan;
      expect(buildChangesSummary(plan, t)).toBe(expected);
    }
  );

  test("reads the run's display summary when it is loaded", () => {
    const plan = {
      planCheckRunStatusCount: { DONE: 1, SUCCESS: 1 },
      specs: [],
    } as unknown as Plan;
    expect(
      buildChangesSummary(plan, t, {
        checks: {
          state: "done",
          p0: 0,
          p1: 0,
          findings: [],
          clean: [],
          notReviewed: ["instances/ch/databases/events"],
        },
      })
    ).toBe("0 changes · SQL review isn't available");
  });
});
