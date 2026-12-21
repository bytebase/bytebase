// Plan detail — AIO Review section (the whole sub-area in one file).
//
// Covers the issue-backed review workflow that now lives inline on Plan Detail
// (spec: docs/superpowers/specs/2026-06-12-aio-plan-review-section-design.md).
// Per the e2e convention (AGENTS.md: one <feature>.spec.ts per sub-area, never
// split by fixture), every facet of the Review section lives here as its own
// describe block — review actions, the rollout-readiness footer, and the
// adaptive approval-flow renderer:
//
//   Review actions / recovery / composer / timeline
//   - Approval flow + Review action render while PENDING (CUJ A)
//   - Approve via the Review popover → node green, action gone, rollout
//     auto-creates (CUJ B)
//   - Reject requires a comment; rejection banner + in-stream decision (CUJ C)
//   - Creator re-requests review without changes (CUJ D)
//   - Comment composer: draft survives collapse, post appends + re-collapses (CUJ E)
//   - Long-history timeline fold (torn separator + Show all) (CUJ J)
//   - Non-candidate sees no Review action but can still comment (permission boundary)
//   - A step whose role only a service account holds lists it as the reviewer,
//     and names it once it approves through the API
//   - BYT-9746 guard: "(edited)" marker shows in place after an inline edit
//   - Inline comment threads: seeded thread in editor + timeline, a wide
//     excerpt's pinned gutter, gutter creation, reply / resolve / reopen,
//     View in Statement (CUJ K)
//
//   Rollout-readiness footer + bypass (readinessFooterState.ts)
//   - Approved/skipped + failed checks → "Bypass and deploy" → confirm sheet →
//     rollout created (CUJ F)
//   - Waiting-review bypass link gated by requireIssueApproval (G1 mandatory
//     hides it / G2 optional shows the muted link)
//   - A mandatory project gate (requirePlanCheckNoError) hard-blocks the
//     confirm-sheet Deploy (cannot be acknowledged away)
//   - BYT-9745 guard: confirm-sheet REVIEW box shows the skip note for
//     skipped-approval issues
//
//   Approval-flow renderer (approvalFlowLayout.ts)
//   - Long 5-step flow: constrained width folds approved/pending into chips
//     while the current step stays named; narrow width renders the full
//     vertical stepper with no chips (CUJ I)
//
// Each describe configures the project/workspace settings IT needs in its own
// beforeAll (approval rule, plan-check gate, review config), so the blocks are
// order-independent despite sharing the workspace-level WORKSPACE_APPROVAL
// setting. The file-level beforeAll only snapshots the originals + opens the
// shared browser; the file-level afterAll restores them.

import {
  test,
  expect,
  type Locator,
  type Page,
  type BrowserContext,
} from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { loadTestEnv, type TestEnv } from "../framework/env";
import { BytebaseApiClient, type IamPolicy } from "../framework/api-client";
import { signInBrowserAs } from "../framework/sign-in";
import {
  createDatabaseChangePlanViaUI,
  submitDraftForReviewViaUI,
} from "../framework/ui-create-plan";
import { PlanDetailPage } from "./plan-detail.page";
import {
  authorMayApprove,
  seedReviewPlan,
  waitForApprovalStatus,
  waitForRollout,
} from "./plan-helpers";

test.setTimeout(180_000);

let env: TestEnv & { api: BytebaseApiClient };
let projectId: string;

let sharedContext: BrowserContext;
let page: Page;
let planPage: PlanDetailPage;

let originalProjectSettings: {
  requireIssueApproval?: boolean;
  requirePlanCheckNoError?: boolean;
  allowSelfApproval?: boolean;
  allowLastPlanEditorApproval?: boolean;
} = {};
let originalApproval: unknown = null;
const createdReviewConfigs: string[] = [];

const ONE_STEP_RULE = {
  source: "CHANGE_DATABASE",
  condition: { expression: "true" },
  template: {
    flow: { roles: ["roles/workspaceAdmin"] },
    title: "E2E Review One-Step",
    description: "Single-step workspaceAdmin approval",
  },
};

const FIVE_STEP_RULE = {
  source: "CHANGE_DATABASE",
  condition: { expression: "true" },
  template: {
    flow: {
      roles: [
        "roles/workspaceAdmin",
        "roles/workspaceDBA",
        "roles/projectOwner",
        "roles/projectDeveloper",
        "roles/projectReleaser",
      ],
    },
    title: "E2E Five-Step",
    description: "Five-step approval flow",
  },
};

async function goReview(planId: string): Promise<void> {
  await planPage.goto(projectId, planId);
  await planPage.dismissModals();
  await planPage.expandSection("Review");
}

// Configure a mandatory single/multi-step approval flow (the common case for
// the review-action + flow describes). Clears any review-config tag first so a
// prior describe's ERROR rule can't leak in. authorMayApprove lets demo@ (the
// issue creator and last plan editor) approve their own issue.
async function setupApproval(rule: object): Promise<void> {
  await env.api.deletePolicy(env.project, "tag").catch(() => {});
  await env.api.updateProjectSettings(env.project, {
    requireIssueApproval: true,
    requirePlanCheckNoError: false,
    ...authorMayApprove(true),
  });
  await env.api.upsertSetting(
    "WORKSPACE_APPROVAL",
    { workspaceApproval: { rules: [rule] } },
    "value.workspace_approval",
  );
}

// Attach a single ERROR-level COLUMN_NO_NULL rule to the project so a nullable
// column trips it. Tracked in createdReviewConfigs for afterAll cleanup; each
// footer describe that uses it clears the tag in its own beforeAll first.
async function attachErrorConfig(): Promise<void> {
  const id = `e2e-review-err-${Date.now()}`;
  const cfg = await env.api.upsertReviewConfig(id, "E2E Review ERROR", [
    { type: "COLUMN_NO_NULL", level: "ERROR", engine: "POSTGRES" },
  ]);
  createdReviewConfigs.push(cfg.name);
  await env.api.upsertReviewConfigTag(env.project, cfg.name);
}

test.beforeAll(async ({ browser }) => {
  env = loadTestEnv();
  projectId = env.project.split("/").pop()!;
  await env.api.login(env.adminEmail, env.adminPassword);

  const project = await env.api.getProject(env.project);
  originalProjectSettings = {
    requireIssueApproval: !!project.requireIssueApproval,
    requirePlanCheckNoError: !!project.requirePlanCheckNoError,
    allowSelfApproval: !!project.allowSelfApproval,
    allowLastPlanEditorApproval: !!project.allowLastPlanEditorApproval,
  };
  originalApproval = (await env.api.getSetting("WORKSPACE_APPROVAL"))?.value ?? null;

  sharedContext = await browser.newContext({
    storageState: ".auth/state.json",
  });
  page = await sharedContext.newPage();
  planPage = new PlanDetailPage(page, env.baseURL);
});

test.afterAll(async () => {
  await env.api.deletePolicy(env.project, "tag").catch(() => {});
  for (const name of createdReviewConfigs) {
    await env.api.deleteReviewConfig(name).catch(() => {});
  }
  await env.api
    .updateProjectSettings(env.project, originalProjectSettings)
    .catch(() => {});
  await env.api
    .upsertSetting(
      "WORKSPACE_APPROVAL",
      originalApproval ?? { workspaceApproval: { rules: [] } },
      "value.workspace_approval",
    )
    .catch(() => {});
  await sharedContext?.close();
});

test.describe("Review action and approval flow (CUJ A)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review A",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_a_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("renders the approval flow with the current step and Review action", async () => {
    await expect(planPage.reviewBadge("Under review")).toBeVisible({
      timeout: 15_000,
    });
    // The current step: role name + a "Current" badge (never folds).
    await expect(page.getByText("Workspace Admin").first()).toBeVisible();
    await expect(page.getByText("Current", { exact: true })).toBeVisible();
    // The header Review action is offered to the candidate (admin).
    await expect(planPage.reviewButton).toBeVisible();
  });
});

test.describe("Approve via the Review popover (CUJ B)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review B",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_b_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("approving turns the badge to Approved and removes the Review action", async () => {
    await expect(planPage.reviewButton).toBeVisible({ timeout: 15_000 });
    await planPage.submitReview("Approve");
    // patchState updates the issue inline — badge flips, action disappears.
    await expect(planPage.reviewBadge("Approved")).toBeVisible({
      timeout: 15_000,
    });
    await expect(planPage.reviewButton).not.toBeVisible();
    // The reviewer's step turned green ("Approved by …").
    await planPage.expandSection("Review");
    await expect(page.getByText(/^Approved by /).first()).toBeVisible({
      timeout: 15_000,
    });
  });
});

test.describe("Reject requires a comment; banner + in-stream decision (CUJ C)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review C",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_c_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("reject is disabled until a comment is entered, then pins the rejection banner", async () => {
    const reason = "Add a default value before this can ship";
    await planPage.reviewButton.click();
    await page.getByText("Submit feedback and request changes").waitFor();
    await page.locator('label:has-text("Reject")').click();
    // Reject requires a non-empty comment.
    await expect(planPage.reviewSubmitButton).toBeDisabled();
    await planPage.reviewPopoverEditor.fill(reason);
    await expect(planPage.reviewSubmitButton).toBeEnabled();
    await planPage.reviewSubmitButton.click();

    // The rejection banner pins above the timeline with the reason.
    await expect(planPage.rejectionBanner).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(reason).first()).toBeVisible();
    // The decision also lands in-stream as a permanent timeline row.
    await expect(page.getByText("rejected issue").first()).toBeVisible();
    // Badge flips, action disappears, footer announces the block.
    await expect(planPage.reviewBadge("Rejected")).toBeVisible();
    await expect(planPage.reviewButton).not.toBeVisible();
    await expect(
      page.getByText("Blocked by the rejected review", { exact: false }),
    ).toBeVisible();
  });
});

test.describe("Creator re-requests review without changes (CUJ D)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review D",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_d_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    // Reach the rejected state via API (setup), then verify recovery via UI.
    await env.api.rejectIssue(seeded.issueName, "Please address the feedback");
    planId = seeded.planId;
    await goReview(planId);
  });

  test("inline re-request restarts review and restores the Review action", async () => {
    await expect(planPage.rejectionBanner).toBeVisible({ timeout: 15_000 });
    await planPage.reRequestButton.click();
    // Banner clears, status returns to under-review, the action comes back.
    await expect(planPage.rejectionBanner).toBeHidden({ timeout: 15_000 });
    await expect(planPage.reviewBadge("Under review")).toBeVisible();
    await expect(planPage.reviewButton).toBeVisible();
  });
});

test.describe("Comment composer: draft persistence + post (CUJ E)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review E",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_e_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("draft survives collapse; posting appends the comment and re-collapses", async () => {
    const draft = "Draft that should survive collapse";
    const final = "Looks good — ready to ship";

    await planPage.composerTrigger.click();
    await expect(planPage.composerEditor).toBeVisible();
    await planPage.composerEditor.fill(draft);

    // Collapse via the composer's Cancel, then re-expand → draft restored.
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(planPage.composerTrigger).toBeVisible();
    await planPage.composerTrigger.click();
    await expect(planPage.composerEditor).toHaveValue(draft);

    // Replace and post.
    await planPage.composerEditor.fill(final);
    await planPage.composerSubmitButton.click();

    await expect(page.getByText(final).first()).toBeVisible({ timeout: 15_000 });
    // Composer re-collapses to its trigger after posting.
    await expect(planPage.composerTrigger).toBeVisible();
  });
});

test.describe("Long-history timeline fold (CUJ J)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review J",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_j_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    // 12 comments + 2 synthetic head rows = 14 entries → folds (head 3 + tail 3,
    // 8 hidden). NOTE: the shipped fold hides ALL middle rows including user
    // comments (foldTimeline.test.ts) — the design doc's "comments stay visible
    // as islands" was not implemented; this test locks the shipped behavior.
    for (let i = 1; i <= 12; i++) {
      await env.api.createIssueComment(seeded.issueName, `Timeline comment ${i}`);
    }
    planId = seeded.planId;
    await goReview(planId);
  });

  test("middle entries collapse behind a torn separator until Show all", async () => {
    // Head shows comment 1; tail shows comment 12; middle (comment 5) hidden.
    await expect(page.getByText("Timeline comment 1", { exact: true })).toBeVisible({
      timeout: 15_000,
    });
    await expect(
      page.getByText("Timeline comment 12", { exact: true }),
    ).toBeVisible();
    await expect(page.getByText(/\d+ hidden events?/)).toBeVisible();
    await expect(
      page.getByText("Timeline comment 5", { exact: true }),
    ).toBeHidden();

    await page.getByText("Show all").click();
    await expect(
      page.getByText("Timeline comment 5", { exact: true }),
    ).toBeVisible();
  });
});

test.describe("Permission boundary: non-candidate cannot review but can comment", () => {
  test.describe.configure({ mode: "serial" });
  let dbaContext: BrowserContext;
  let dbaPage: Page;
  let dbaPlanPage: PlanDetailPage;
  let planId: string;

  test.beforeAll(async ({ browser }) => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review Perm",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_perm_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;

    // dba1 is workspaceDBA — NOT a candidate of the workspaceAdmin step.
    await signInBrowserAs(
      browser,
      env.baseURL,
      "dba1@example.com",
      "12345678",
      ".auth/dba-review.json",
    );
    dbaContext = await browser.newContext({
      storageState: ".auth/dba-review.json",
    });
    dbaPage = await dbaContext.newPage();
    dbaPlanPage = new PlanDetailPage(dbaPage, env.baseURL);
    await dbaPlanPage.goto(projectId, planId);
    await dbaPlanPage.dismissModals();
    await dbaPlanPage.expandSection("Review");
  });

  test.afterAll(async () => {
    await dbaContext?.close();
  });

  test("a non-candidate sees no Review action but the composer is available", async () => {
    await expect(dbaPlanPage.reviewBadge("Under review")).toBeVisible({
      timeout: 15_000,
    });
    await expect(dbaPlanPage.reviewButton).not.toBeVisible();
    await expect(dbaPlanPage.composerTrigger).toBeVisible();
  });
});

// A new project denies approval by the last person who changed the plan
// (allow_last_plan_editor_approval=false). Every other describe turns the
// option on through authorMayApprove so the single admin can approve its own
// plans; this one keeps it off and checks the rule from both sides of the
// boundary: the editor (a candidate of the step) sees Approve disabled with
// the reason and is refused by the API, can still reject, and a second admin
// who never touched the plan approves as usual.
test.describe("Last plan editor cannot approve while the project option is off", () => {
  test.describe.configure({ mode: "serial" });
  // The second workspace admin provisioned at server startup; it never edits
  // a plan, so it is the approver this rule leaves.
  const APPROVER_EMAIL = "approver1@example.com";
  const APPROVER_PASSWORD = "12345678"; // NOSONAR: e2e fixture
  let planId: string;
  let issueName: string;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    await env.api.updateProjectSettings(env.project, {
      allowSelfApproval: true,
      allowLastPlanEditorApproval: false,
    });
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review LastEditor",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_le_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    issueName = seeded.issueName;
    await goReview(planId);
  });

  test("the editor is a candidate, but Approve is disabled with the reason and the API refuses", async () => {
    await expect(planPage.reviewBadge("Under review")).toBeVisible({
      timeout: 15_000,
    });
    // The approval flow names the blocked candidate under the step.
    await expect(
      page.getByText("Can't approve — last changed this plan", { exact: false }),
    ).toBeVisible();
    // The Review action is still offered: the editor can comment or reject.
    await planPage.reviewButton.click();
    await page.getByText("Submit feedback and request changes").waitFor();
    const approve = page.getByRole("radio", { name: /^Approve/ });
    await expect(approve).toBeDisabled();
    await page.getByText("Approve", { exact: true }).hover();
    await expect(
      page.getByText(
        "You can't approve this issue because you were the last person to change its plan",
        { exact: false },
      ),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    // The server enforces the same rule.
    await expect(env.api.approveIssue(issueName)).rejects.toThrow(
      /last Plan editor/,
    );
  });

  test("a second admin who never edited the plan approves it", async ({ browser }) => {
    await signInBrowserAs(
      browser,
      env.baseURL,
      APPROVER_EMAIL,
      APPROVER_PASSWORD,
      ".auth/approver-review.json",
    );
    const approverContext = await browser.newContext({
      storageState: ".auth/approver-review.json",
    });
    try {
      const approverPage = new PlanDetailPage(
        await approverContext.newPage(),
        env.baseURL,
      );
      await approverPage.goto(projectId, planId);
      await approverPage.dismissModals();
      await approverPage.expandSection("Review");
      await expect(approverPage.reviewButton).toBeVisible({ timeout: 15_000 });
      await approverPage.submitReview("Approve");
      await expect(approverPage.reviewBadge("Approved")).toBeVisible({
        timeout: 15_000,
      });
    } finally {
      await approverContext.close();
    }
  });

  test("the editor can still reject", async () => {
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review LastEditor Reject",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_ler_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    await goReview(seeded.planId);
    await planPage.submitReview("Reject", "Add a default value before this can ship");
    await expect(planPage.reviewBadge("Rejected")).toBeVisible({ timeout: 15_000 });
    await expect(planPage.rejectionBanner).toBeVisible();
  });
});

// An integration approves through the API as a service account that holds a
// custom role (design doc: docs/design/approval-step-non-human-approvers.md).
// The step used to read "No reviewers".
test.describe("A step held only by a service account", () => {
  test.describe.configure({ mode: "serial" });
  const suffix = Date.now();
  const role = `roles/e2e-integration-approver-${suffix}`;
  const serviceAccountTitle = `E2E Integration ${suffix}`;
  let serviceAccount: { email: string; serviceKey: string };
  let originalProjectPolicy: IamPolicy;
  let planId: string;
  let issueName: string;

  test.beforeAll(async () => {
    await env.api.createRole(role.split("/")[1], "E2E Integration Approver", [
      "bb.projects.get",
      "bb.issues.get",
      "bb.plans.get",
    ]);
    const { workspace } = await env.api.getActuatorInfo();
    serviceAccount = await env.api.createServiceAccount(
      workspace,
      `e2e-integration-${suffix}`,
      serviceAccountTitle,
    );
    originalProjectPolicy = await env.api.getProjectIamPolicy(env.project);
    await env.api.appendProjectBinding(env.project, role, [
      `serviceAccount:${serviceAccount.email}`,
    ]);
    await setupApproval({
      source: "CHANGE_DATABASE",
      condition: { expression: "true" },
      template: {
        flow: { roles: [role] },
        title: "E2E Integration Approval",
        description: "One step, held only by a service account",
      },
    });
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review SA",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_sa_${suffix} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    issueName = seeded.issueName;
    await goReview(planId);
  });

  test.afterAll(async () => {
    const current = await env.api.getProjectIamPolicy(env.project);
    await env.api
      .setProjectIamPolicy(env.project, {
        ...originalProjectPolicy,
        etag: current.etag,
      })
      .catch(() => {});
    await env.api.deleteServiceAccount(serviceAccount.email);
    await env.api.deleteRole(role);
  });

  test("the step lists the service account as its reviewer, marked as one", async () => {
    await expect(planPage.reviewBadge("Under review")).toBeVisible({
      timeout: 15_000,
    });
    const reviewers = page.getByText("1 reviewer", { exact: true });
    await expect(reviewers).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("No reviewers")).toHaveCount(0);
    // The signed-in admin does not hold the role, so there is nothing to review.
    await expect(planPage.reviewButton).not.toBeVisible();

    await reviewers.click();
    await expect(page.getByText(serviceAccountTitle)).toBeVisible();
    await expect(page.getByText(serviceAccount.email)).toBeVisible();
    await expect(
      page.getByText("Service Account", { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: `Copy email for ${serviceAccountTitle}` }),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByText(serviceAccount.email)).toBeHidden();
    await expect(
      page.getByRole("button", { name: /1 reviewer/ }),
    ).toBeFocused();
  });

  test("the header status popover opens the reviewer list, and Escape closes only the list", async () => {
    await planPage.headerStatusPill("Under review").click();
    const statusPopover = page
      .getByRole("dialog")
      .filter({ hasText: "Review in progress" });
    await expect(statusPopover).toBeVisible({ timeout: 10_000 });

    await statusPopover.getByRole("button", { name: /1 reviewer/ }).click();
    await expect(page.getByText(serviceAccount.email)).toBeVisible();

    await page
      .getByRole("button", { name: `Copy email for ${serviceAccountTitle}` })
      .click();
    await expect(page.getByText(serviceAccount.email)).toBeVisible();
    await expect(statusPopover).toBeVisible();

    await page.keyboard.press("Escape");
    await expect(page.getByText(serviceAccount.email)).toBeHidden();
    await expect(statusPopover).toBeVisible();
  });

  test("once it approves through the API, the step and the activity name it", async () => {
    const integration = new BytebaseApiClient({ baseURL: env.baseURL });
    await integration.login(serviceAccount.email, serviceAccount.serviceKey);
    await integration.approveIssue(issueName);
    await waitForApprovalStatus(env.api, issueName, ["APPROVED"]);
    await waitForRollout(env.api, `${env.project}/plans/${planId}`);

    await goReview(planId);
    await expect(planPage.reviewBadge("Approved")).toBeVisible({
      timeout: 15_000,
    });
    const review = page.locator("#plan-phase-review");
    await expect(
      review.getByText(`Approved by ${serviceAccountTitle}`),
    ).toBeVisible({ timeout: 15_000 });
    // One mark beside the step, one beside the approval in the activity.
    await expect(
      review.getByText("Service Account", { exact: true }),
    ).toHaveCount(2);
    await expect(
      review.getByText(serviceAccountTitle, { exact: true }),
    ).toBeVisible();
  });
});

// Inline comment threads (design doc: Plan Review Comment and Thread UI/UX).
// A thread anchors to whole lines of the spec's saved sheet; it renders as a
// gutter marker + expanded card in the statement editor and as a card with
// its recorded context in the Review Activity timeline.
test.describe("Inline comment threads (CUJ K)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;
  let issueName: string;
  let specId: string;
  let sheetSha256: string;
  const seededRoot = `K seeded root ${Date.now()}`;
  let seededRootName = "";
  const seededReply = `K seeded reply ${Date.now()}`;
  const createdRoot = `K gutter root ${Date.now()}`;
  const typedReply = `K typed reply ${Date.now()}`;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const suffix = Date.now();
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review K",
      sql: [
        `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_k1_${suffix} TEXT;`,
        `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_k2_${suffix} TEXT;`,
        // Wider than any card, so the timeline excerpt scrolls sideways.
        `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_k3_${suffix} TEXT; -- ${"wide ".repeat(60).trimEnd()}`,
        `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_k4_${suffix} TEXT;`,
      ].join("\n"),
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    issueName = seeded.issueName;
    // The anchor names the spec and the content hash embedded in the sheet name.
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    specId = spec?.id ?? "";
    sheetSha256 = spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "";
    expect(specId).not.toBe("");
    expect(sheetSha256).toMatch(/^[0-9a-f]{64}$/);
    const root = await env.api.createIssueComment(issueName, seededRoot, {
      statementAnchor: { spec: specId, sheetSha256, startLine: 2, endLine: 3 },
    });
    seededRootName = root.name;
    await env.api.createIssueComment(issueName, seededReply, { root: root.name });
    await goReview(planId);
    await planPage.expandSection("Changes");
  });

  test("a seeded thread shows as a marker + expanded card in the editor and as an anchored card in the timeline", async () => {
    // Editor: one marker on the last anchored line, the unresolved thread expanded.
    await expect(planPage.threadMarkers).toHaveCount(1, { timeout: 15_000 });
    const editorCard = planPage.threadCardIn("changes", seededRoot);
    await expect(editorCard).toBeVisible();
    await expect(editorCard).toContainText(seededReply);

    // Timeline: the same thread with its recorded context.
    const timelineCard = planPage.threadCardIn("review", seededRoot);
    await expect(timelineCard).toBeVisible();
    await expect(timelineCard).toContainText(seededReply);
    // The recorded statement downloads once the card nears the viewport.
    await timelineCard.scrollIntoViewIfNeeded();
    const bar = timelineCard.getByTestId("thread-bar");
    await expect(bar).toHaveAttribute("data-anchor-state", "CURRENT", { timeout: 15_000 });
    await expect(bar).toContainText("Lines 2–3");
    await expect(bar.getByRole("button", { name: "View in Statement" })).toBeVisible();
    // The excerpt is in the body, under the bar.
    await expect(bar).not.toContainText("e2e_rev_k2_");
    await expect(timelineCard).toContainText("e2e_rev_k2_");
    // The reply never renders as its own timeline row.
    await expect(
      page.locator("#plan-phase-review [data-testid='comment-thread']"),
    ).toHaveCount(1);
  });

  test("a wide excerpt scrolls its code under line numbers and a range bar that stay put, clear of the scrollbar", async () => {
    const card = planPage.threadCardIn("review", seededRoot);
    await card.scrollIntoViewIfNeeded();
    const excerpt = card.locator("pre");
    const lastRow = excerpt.locator("[data-line-number='3']");
    await expect(lastRow).toContainText("e2e_rev_k3_", { timeout: 15_000 });
    const measure = () =>
      lastRow.evaluate((row) => {
        const pre = row.closest("pre") as HTMLElement;
        const gutter = row.querySelector("[data-testid='excerpt-gutter']") as HTMLElement;
        const marker = row.querySelector("[data-testid='excerpt-range-marker']") as HTMLElement;
        const code = row.querySelector("code") as HTMLElement;
        const box = gutter.getBoundingClientRect();
        const atGutter = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
        const content = pre.getBoundingClientRect().top + pre.clientTop + pre.clientHeight;
        return {
          overflow: pre.scrollWidth - pre.clientWidth,
          gutterLeft: box.left,
          markerLeft: marker.getBoundingClientRect().left,
          codeLeft: code.getBoundingClientRect().left,
          gutterOnTop: atGutter !== null && gutter.contains(atGutter),
          gutterBackground: getComputedStyle(gutter).backgroundColor,
          excerptBackground: getComputedStyle(pre).backgroundColor,
          edgeOpacity: getComputedStyle(gutter, "::after").opacity,
          clearance: content - row.getBoundingClientRect().bottom,
        };
      });
    // Two commented lines borrow the one line before them.
    await expect(excerpt.locator("[data-line-number]")).toHaveCount(3);
    await expect(excerpt.locator("[data-selected]")).toHaveCount(2);
    const before = await measure();
    expect(before.overflow).toBeGreaterThan(0);
    expect(before.edgeOpacity).toBe("0");

    await excerpt.evaluate((pre) => {
      pre.scrollLeft = pre.scrollWidth;
    });
    const after = await measure();
    expect(after.codeLeft).toBeLessThan(before.codeLeft);
    expect(after.gutterLeft).toBeCloseTo(before.gutterLeft, 0);
    expect(after.markerLeft).toBeCloseTo(before.markerLeft, 0);
    // The gutter paints over the code on the excerpt's own ground, hiding it.
    expect(after.gutterOnTop).toBe(true);
    expect(after.gutterBackground).toBe(after.excerptBackground);
    // A hairline beside the gutter fades in only while code is under it, and
    // runs the full height of the excerpt, through its padding.
    await expect.poll(async () => (await measure()).edgeOpacity).toBe("1");
    const hairline = await excerpt.evaluate((pre) => {
      const gutters = pre.querySelectorAll("[data-testid='excerpt-gutter']");
      const first = gutters[0] as HTMLElement;
      const last = gutters[gutters.length - 1] as HTMLElement;
      const top = first.getBoundingClientRect().top + Number.parseFloat(getComputedStyle(first, "::after").top);
      const bottom = last.getBoundingClientRect().bottom - Number.parseFloat(getComputedStyle(last, "::after").bottom);
      const contentTop = pre.getBoundingClientRect().top + pre.clientTop;
      return {
        above: top - contentTop,
        below: contentTop + pre.clientHeight - bottom,
        width: getComputedStyle(first, "::after").width,
      };
    });
    expect(hairline.above).toBeCloseTo(0, 0);
    expect(hairline.below).toBeCloseTo(0, 0);
    expect(hairline.width).toBe("1px");
    // An overlay scrollbar reserves no space and covers the bottom 6px of the
    // excerpt, so the last line must end above that band.
    expect(after.clearance).toBeGreaterThanOrEqual(6);
  });

  test("an excerpt's line numbers start on the comment's text column, at desktop and phone widths", async () => {
    const card = planPage.threadCardIn("review", seededRoot);
    const gutter = card.locator("[data-line-number='3'] [data-testid='excerpt-gutter']");
    const numberToTextOffset = async () => {
      await card.scrollIntoViewIfNeeded();
      await expect(gutter).toHaveText("3", { timeout: 15_000 });
      const numberLeft = await gutter.evaluate(
        (el) => el.getBoundingClientRect().left + Number.parseFloat(getComputedStyle(el).paddingLeft),
      );
      const textLeft = (await card.getByText(seededRoot).boundingBox())?.x ?? Number.NaN;
      return numberLeft - textLeft;
    };
    expect(await numberToTextOffset()).toBeCloseTo(0, 0);
    // Below the sm breakpoint the comment's inset shrinks, and the gutter's with it.
    await page.setViewportSize({ width: 390, height: 844 });
    try {
      expect(await numberToTextOffset()).toBeCloseTo(0, 0);
    } finally {
      await page.setViewportSize({ width: 1280, height: 720 });
    }
  });

  // One journey: create a thread from the gutter, then reply, resolve,
  // reopen, and jump back into the editor. The final assertion, that the
  // gutter-created thread collapses when View in Statement expands the
  // seeded one, depends on the created thread being open, so the steps stay
  // in one test.
  test("a gutter-created thread, then reply, resolve, reopen, and View in Statement round-trip between the surfaces", async () => {
    await planPage.hoverStatementLine(1);
    await planPage.clickAddThreadGlyph();
    await expect(planPage.inlineComposer).toBeVisible();
    await expect(planPage.inlineComposer).toContainText("Add a comment on line 1");
    await planPage.inlineComposerEditor.fill(createdRoot);
    await planPage.inlineComposerPublishButton.click();

    // The composer closes; the new thread expands in place of the seeded one
    // and both markers now sit in the gutter.
    await expect(planPage.inlineComposer).not.toBeVisible({ timeout: 15_000 });
    await expect(planPage.threadCardIn("changes", createdRoot)).toBeVisible();
    await expect(planPage.threadMarkers).toHaveCount(2);
    const createdCard = planPage.threadCardIn("review", createdRoot);
    await expect(createdCard).toBeVisible({ timeout: 15_000 });
    await expect(createdCard.getByTestId("thread-bar")).toContainText("Line 1");
    // The recorded statement downloads once the card nears the viewport.
    await createdCard.scrollIntoViewIfNeeded();
    await expect(createdCard).toContainText("e2e_rev_k1_", { timeout: 15_000 });

    const timelineCard = planPage.threadCardIn("review", seededRoot);
    await timelineCard.scrollIntoViewIfNeeded();
    await timelineCard.getByRole("button", { name: "Reply..." }).click();
    await timelineCard.locator("textarea[placeholder='Reply...']").fill(typedReply);
    await timelineCard.getByRole("button", { name: "Reply", exact: true }).click();
    await expect(timelineCard).toContainText(typedReply, { timeout: 15_000 });

    // Resolving folds the timeline card to its title bar.
    await timelineCard.getByRole("button", { name: "Resolve", exact: true }).click();
    const resolvedCard = planPage.threadCardOf("review", seededRootName);
    const fold = planPage.cardFoldControl(resolvedCard);
    await expect(resolvedCard).toHaveAttribute("data-thread-state", "resolved", { timeout: 15_000 });
    await expect(fold).toHaveAttribute("aria-expanded", "false");
    await expect(resolvedCard.getByTestId("thread-bar")).toContainText("Resolved");
    await expect(resolvedCard.getByTestId("thread-bar")).toContainText("Lines 2–3");
    await expect(resolvedCard).not.toContainText(seededRoot);
    await expect(resolvedCard.getByTestId("thread-comment")).toHaveCount(0);

    // Unfolding keeps it resolved and offers Reopen; reopening keeps it open.
    await fold.click();
    await expect(resolvedCard).toContainText(seededRoot);
    await resolvedCard.getByRole("button", { name: "Reopen", exact: true }).click();
    const reopened = planPage.threadCardOf("review", seededRootName);
    await expect(reopened.getByRole("button", { name: "Resolve", exact: true })).toBeVisible({
      timeout: 15_000,
    });
    await expect(fold).toHaveAttribute("aria-expanded", "true");

    // An open thread folds too, and unfolds again.
    await fold.click();
    await expect(reopened.getByTestId("thread-comment")).toHaveCount(0);
    await fold.click();
    await expect(reopened).toContainText(seededRoot);

    // View in Statement lands on the anchored lines with the seeded thread
    // expanded. Threads expand independently (#21543), so the thread created
    // above stays open beside it.
    await reopened.getByRole("button", { name: "View in Statement" }).click();
    const editorCard = planPage.threadCardIn("changes", seededRoot);
    await expect(editorCard).toBeVisible({ timeout: 15_000 });
    await expect(editorCard).toContainText(typedReply);
    await expect(planPage.threadCardIn("changes", createdRoot)).toBeVisible();
  });
});

// Regression guard for BYT-9746 (was finding O7): editing your own comment
// inline must show the "(edited)" marker immediately, not only after a reload.
// The original bug: stores/app/issueComment.ts updateIssueComment() patched
// { ...comment, comment } and discarded the server response, so updateTime was
// never bumped and isEdited (createdTs !== updatedTs) stayed false until a
// refetch. Fixed on main by #20649 (updateIssueComment now stores the RPC
// response). This was a test.fail() lock until the fix landed; it now runs as
// a normal passing guard so a re-regression fails loudly.
test.describe("inline comment edit shows the edited marker in place (BYT-9746)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;
  const original = `O7 edit me ${Date.now()}`;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review O7",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_o7_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    await env.api.createIssueComment(seeded.issueName, original);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("(edited) marker appears immediately after an inline edit", async () => {
    const edited = `${original} (edited inline)`;
    const row = page.locator("li", { hasText: original });
    await expect(row).toBeVisible({ timeout: 15_000 });
    // Edit is in the comment's menu.
    await row.getByRole("button", { name: /^Actions for / }).click();
    await page.getByRole("menuitem", { name: "Edit" }).click();
    const editor = page.locator("textarea[placeholder='Leave a comment...']");
    await editor.fill(edited);
    await page.getByRole("button", { name: "Save", exact: true }).click();

    // Save succeeded once the new text renders — proves the assertion below
    // discriminates the marker, not an unfinished save.
    await expect(page.getByText(edited).first()).toBeVisible({ timeout: 15_000 });
    // Post-fix (#20649): the "(edited)" marker appears immediately, in place.
    await expect(page.getByText("(edited)").first()).toBeVisible({
      timeout: 5_000,
    });
  });
});

test.describe("Bypass when approved but checks failed (CUJ F)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await env.api.deletePolicy(env.project, "tag").catch(() => {});
    await env.api.updateProjectSettings(env.project, {
      requireIssueApproval: false,
      requirePlanCheckNoError: false,
      ...authorMayApprove(true),
    });
    await env.api.upsertSetting(
      "WORKSPACE_APPROVAL",
      { workspaceApproval: { rules: [] } },
      "value.workspace_approval",
    );
    await attachErrorConfig();
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review F",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_f_${Date.now()} TEXT;`,
      runChecks: true,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["SKIPPED"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("footer is the primary action; confirm sheet → deploy creates the rollout", async () => {
    await expect(
      page.getByText("Review approved, but plan checks failed"),
    ).toBeVisible({ timeout: 15_000 });
    await expect(planPage.bypassAndDeployAction).toBeVisible();

    await planPage.bypassAndDeployAction.click();
    const sheet = page.getByRole("dialog");
    await expect(sheet).toBeVisible();
    // A soft (non-mandatory) failed-check warning must be acknowledged.
    await sheet.getByRole("checkbox").check();
    await sheet.getByRole("button", { name: "Deploy", exact: true }).click();

    // Rollout created → the footer (only shown while !hasRollout) disappears.
    await expect(
      page.getByText("Review approved, but plan checks failed"),
    ).toBeHidden({ timeout: 20_000 });
    await expect(planPage.deploySection).toBeVisible();
  });
});

test.describe("Waiting-review bypass link is gated by requireIssueApproval (CUJ G1/G2)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await env.api.deletePolicy(env.project, "tag").catch(() => {});
    await env.api.updateProjectSettings(env.project, {
      requireIssueApproval: true,
      requirePlanCheckNoError: false,
      ...authorMayApprove(true),
    });
    await env.api.upsertSetting(
      "WORKSPACE_APPROVAL",
      { workspaceApproval: { rules: [ONE_STEP_RULE] } },
      "value.workspace_approval",
    );
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review G",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_g_${Date.now()} TEXT;`,
      runChecks: true,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("mandatory approval hides the link; optional approval shows it (same plan)", async () => {
    // G1 — requireIssueApproval=true: footer waits, NO bypass link.
    await expect(page.getByText("Waiting on review")).toBeVisible({
      timeout: 15_000,
    });
    await expect(planPage.bypassAndDeployAction).not.toBeVisible();

    // G2 — flip the project to optional approval; the muted link appears.
    await env.api.updateProjectSettings(env.project, {
      requireIssueApproval: false,
    });
    await goReview(planId);
    await expect(page.getByText("Waiting on review")).toBeVisible({
      timeout: 15_000,
    });
    await expect(planPage.bypassAndDeployAction).toBeVisible();
  });
});

test.describe("A mandatory project gate hard-blocks the bypass confirm", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await env.api.deletePolicy(env.project, "tag").catch(() => {});
    await env.api.updateProjectSettings(env.project, {
      requireIssueApproval: false,
      requirePlanCheckNoError: true,
      ...authorMayApprove(true),
    });
    await env.api.upsertSetting(
      "WORKSPACE_APPROVAL",
      { workspaceApproval: { rules: [] } },
      "value.workspace_approval",
    );
    await attachErrorConfig();
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review Gate",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_gate_${Date.now()} TEXT;`,
      runChecks: true,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["SKIPPED"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("confirm sheet reports the unmet gate and Deploy stays disabled", async () => {
    await expect(planPage.bypassAndDeployAction).toBeVisible({ timeout: 15_000 });
    await planPage.bypassAndDeployAction.click();
    const sheet = page.getByRole("dialog");
    await expect(sheet).toBeVisible();
    await expect(
      sheet.getByText("Required project gates are not met", { exact: false }),
    ).toBeVisible();
    // The mandatory gate cannot be acknowledged away — Deploy is disabled.
    await expect(
      sheet.getByRole("button", { name: "Deploy", exact: true }),
    ).toBeDisabled();
  });
});

// Regression guard for BYT-9745 (finding O5): the bypass confirm sheet used to
// render an empty bordered box under REVIEW for skipped-approval issues, while
// the main Review section showed "No approval required". Root cause:
// ReviewReadinessFooter rendered <ReviewApprovalFlow> (zero nodes when there
// are no roles) without the skipped-guard PlanReviewSection had. Fixed by
// #20662 — ReviewApprovalFlow now renders the skip note itself. This was a
// test.fail() lock until the fix landed; it now runs as a normal passing guard.
test.describe("confirm sheet shows the skipped state in its review box (BYT-9745)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;

  test.beforeAll(async () => {
    await env.api.deletePolicy(env.project, "tag").catch(() => {});
    await env.api.updateProjectSettings(env.project, {
      requireIssueApproval: false,
      requirePlanCheckNoError: false,
      ...authorMayApprove(true),
    });
    await env.api.upsertSetting(
      "WORKSPACE_APPROVAL",
      { workspaceApproval: { rules: [] } },
      "value.workspace_approval",
    );
    await attachErrorConfig();
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review O5",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_o5_${Date.now()} TEXT;`,
      runChecks: true,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["SKIPPED"]);
    planId = seeded.planId;
    await goReview(planId);
  });

  test("confirm-sheet review box shows the skip note for a skipped approval", async () => {
    await expect(planPage.bypassAndDeployAction).toBeVisible({ timeout: 15_000 });
    await planPage.bypassAndDeployAction.click();
    const sheet = page.getByRole("dialog");
    await expect(sheet).toBeVisible();
    // The main section shows "No approval required"; post-fix (#20662) the
    // confirm sheet's review box shows it too. Scoped to the sheet so the main
    // section behind the scrim doesn't satisfy it. (Pre-fix the box was empty.)
    await expect(
      sheet.getByText("No approval required", { exact: false }),
    ).toBeVisible({ timeout: 5_000 });
  });
});

test.describe("Long approval flow adaptive rendering (CUJ I)", () => {
  test.describe.configure({ mode: "serial" });

  test.beforeAll(async () => {
    await setupApproval(FIVE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review Flow",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_flow_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    // Approve step 1 (workspaceAdmin) as demo, step 2 (workspaceDBA) as dba1 →
    // 2 approved, step 3 (projectOwner) current, steps 4-5 pending.
    await env.api.approveIssue(seeded.issueName);
    const dba = await BytebaseApiClient.asUser(
      env.baseURL,
      "dba1@example.com",
      "12345678",
    );
    await dba.approveIssue(seeded.issueName);
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    await planPage.goto(projectId, seeded.planId);
    await planPage.dismissModals();
    await planPage.expandSection("Review");
  });

  test.afterAll(async () => {
    await page?.setViewportSize({ width: 1280, height: 720 }).catch(() => {});
  });

  test("constrained width folds approved + pending into chips; current stays named", async () => {
    await page.setViewportSize({ width: 900, height: 1100 });
    // Leading approved chip, trailing pending chip, current step named.
    await expect(page.getByText("2 approved")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText("2 pending")).toBeVisible();
    await expect(page.getByText("Project Owner").first()).toBeVisible();
    await expect(page.getByText("Current", { exact: true })).toBeVisible();
  });

  test("narrow width renders the vertical stepper with every node, no chips", async () => {
    await page.setViewportSize({ width: 480, height: 1500 });
    // Every role is named in the vertical stepper.
    for (const role of [
      "Workspace Admin",
      "Workspace DBA",
      "Project Owner",
      "Project Developer",
      "Project Releaser",
    ]) {
      await expect(page.getByText(role).first()).toBeVisible({ timeout: 15_000 });
    }
    // No fold chips in the vertical layout.
    await expect(page.getByText("2 approved")).toBeHidden();
    await expect(page.getByText("2 pending")).toBeHidden();
  });
});

// Inline comment threads, second pass: several composers at once, the
// reply composer's thread-state checkbox, the editor walker, and the
// unresolved counts on the change tab and the Review summary.
test.describe("Inline comment threads: composers, checkbox, walker, counts (CUJ L)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;
  let issueName: string;
  let specId: string;
  let sheetSha256: string;
  const stamp = Date.now();
  const rootA = `L root A line 2 ${stamp}`;
  const rootB = `L root B lines 4-5 ${stamp}`;
  const rootResolved = `L resolved root line 6 ${stamp}`;
  const rootStale = `L stale root ${stamp}`;
  const draftOne = `L draft one ${stamp}`;
  const draftThree = `L draft three ${stamp}`;
  const replyResolving = `L resolving reply ${stamp}`;
  const replyReopening = `L reopening reply ${stamp}`;

  // The phase summary line renders only while the section is collapsed.
  const expectReviewSummary = async (text: string | RegExp) => {
    await planPage.setPhaseExpanded("review", false);
    await expect(planPage.reviewPhase).toContainText(text, { timeout: 15_000 });
    await planPage.setPhaseExpanded("review", true);
  };

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review L",
      sql: [1, 2, 3, 4, 5, 6]
        .map((n) => `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_l${n}_${stamp} TEXT;`)
        .join("\n"),
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    issueName = seeded.issueName;
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    specId = spec?.id ?? "";
    sheetSha256 = spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "";
    expect(specId).not.toBe("");
    expect(sheetSha256).toMatch(/^[0-9a-f]{64}$/);
    const anchor = (startLine: number, endLine: number, sha = sheetSha256) => ({
      statementAnchor: { spec: specId, sheetSha256: sha, startLine, endLine },
    });
    await env.api.createIssueComment(issueName, rootA, anchor(2, 2));
    await env.api.createIssueComment(issueName, rootB, anchor(4, 5));
    const resolved = await env.api.createIssueComment(issueName, rootResolved, anchor(6, 6));
    await env.api.setIssueCommentThreadState(resolved.name, "RESOLVED");
    // Anchored to an earlier statement of this change whose line has no
    // counterpart in the displayed one: unresolved, but not placed here.
    const staleSheet = await env.api.createSheet(env.project, "SELECT 1;\n");
    const staleSha256 = staleSheet.split("/").pop() ?? "";
    expect(staleSha256).toMatch(/^[0-9a-f]{64}$/);
    await env.api.createIssueComment(issueName, rootStale, anchor(1, 1, staleSha256));
    await goReview(planId);
    await planPage.expandSection("Changes");
  });

  test("the change tab counts placed unresolved threads; the Review summary counts all of them", async () => {
    // Placed and unresolved: A and B. The resolved thread and the stale one
    // stay out of the tab and the walker; the stale one still counts for
    // the plan-wide summary.
    await expect(planPage.specUnresolvedCounts).toHaveCount(1, { timeout: 15_000 });
    await expect(planPage.specUnresolvedCounts).toHaveText("2");
    await expectReviewSummary("3 unresolved threads");
    // The walker reads "position/count" (#21543); its explanation is the
    // aria-label of the count's tooltip trigger.
    await expect(planPage.threadWalker).toContainText("/2");
    await expect(
      planPage.threadWalker.locator("[aria-label]").first(),
    ).toHaveAttribute(
      "aria-label",
      "2 unresolved threads on this version · 1 more not shown on this version",
    );
    // Markers: A, B, and the resolved one; the stale thread has none.
    await expect(planPage.threadMarkers).toHaveCount(3);
  });

  test("the walker steps through unresolved threads in editor order and wraps", async () => {
    // The first unresolved thread opens by default.
    await expect(planPage.threadCardIn("changes", rootA)).toBeVisible();
    await planPage.threadWalkerNext.click();
    await expect(planPage.threadCardIn("changes", rootB)).toBeVisible({ timeout: 10_000 });
    // Stepping opens the next thread without closing the previous one (#21543).
    await expect(planPage.threadCardIn("changes", rootA)).toBeVisible();
    await planPage.threadWalkerNext.click();
    await expect(planPage.threadCardIn("changes", rootA)).toBeVisible({ timeout: 10_000 });
    await planPage.threadWalkerPrevious.click();
    await expect(planPage.threadCardIn("changes", rootB)).toBeVisible({ timeout: 10_000 });
    // The resolved thread is never a stop.
    await expect(planPage.threadCardIn("changes", rootResolved)).not.toBeVisible();
  });

  test("a card in the Changes section folds to its title bar, and the reader's Resolve folds it", async () => {
    const foldA = planPage.threadFoldControl("Comment on line 2");
    await expect(planPage.threadCardIn("changes", rootA)).toBeVisible();
    await expect(foldA).toHaveAttribute("aria-expanded", "true");
    await foldA.click();
    // Folded, the card is its bar: the title stays, the comment goes.
    await expect(foldA).toHaveAttribute("aria-expanded", "false");
    await expect(planPage.threadCardIn("changes", rootA)).toHaveCount(0);
    // A click on the bar's title unfolds it too.
    await planPage.threadBar("Comment on line 2").getByText("Comment on line 2", { exact: true }).click();
    await expect(planPage.threadCardIn("changes", rootA)).toBeVisible();

    const foldB = planPage.threadFoldControl("Comment on lines 4–5");
    if ((await foldB.getAttribute("aria-expanded")) === "false") await foldB.click();
    const cardB = planPage.threadCardIn("changes", rootB);
    await cardB.getByRole("button", { name: "Resolve", exact: true }).click();
    await expect(foldB).toHaveAttribute("aria-expanded", "false", { timeout: 15_000 });
    const barB = planPage.threadBar("Comment on lines 4–5");
    await expect(barB).toContainText("Resolved");

    // Leave B open but folded, as its Resolve left it, for the next journeys.
    await foldB.click();
    await cardB.getByRole("button", { name: "Reopen", exact: true }).click();
    await expect(cardB).toHaveAttribute("data-thread-state", "open", { timeout: 15_000 });
    await expect(barB).not.toContainText("Resolved");
    await expect(planPage.specUnresolvedCounts).toHaveText("2");
    await foldB.click();
    await expect(foldB).toHaveAttribute("aria-expanded", "false");
  });

  test("several composers stay open with their own drafts, and each closes on its own", async () => {
    const first = await planPage.openInlineComposerOn(1);
    const firstEditor = first.locator("textarea");
    const firstPublish = first.getByRole("button", { name: "Publish", exact: true });
    await expect(firstPublish).toBeDisabled();
    await firstEditor.fill(draftOne);
    await expect(firstPublish).toBeEnabled();

    // The add tile is gone on a line that already carries a form.
    await planPage.hoverStatementLine(1);
    await expect(planPage.addThreadGlyph).toHaveCount(0);

    const third = await planPage.openInlineComposerOn(3);
    await expect(planPage.inlineComposer).toHaveCount(2);
    await third.locator("textarea").fill(draftThree);
    await expect(firstEditor).toHaveValue(draftOne);

    // Cancel closes only the form it belongs to.
    await third.getByRole("button", { name: "Cancel" }).click();
    await expect(planPage.inlineComposer).toHaveCount(1);
    await expect(firstEditor).toHaveValue(draftOne);

    // Publishing the remaining form creates its thread and opens it.
    await firstPublish.click();
    await expect(planPage.inlineComposer).toHaveCount(0, { timeout: 15_000 });
    await expect(planPage.threadCardIn("changes", draftOne)).toBeVisible();
    await expect(planPage.threadMarkers).toHaveCount(4);
    await expect(planPage.specUnresolvedCounts).toHaveText("3");
    await expect(planPage.threadWalker).toContainText("3");
    await expect(planPage.threadCardIn("review", draftOne)).toBeVisible({ timeout: 15_000 });
  });

  test("the reply composer's checkbox resolves with the reply and reopens again", async () => {
    const card = planPage.threadCardIn("review", rootA);
    await card.scrollIntoViewIfNeeded();
    await card.getByRole("button", { name: "Reply..." }).click();
    const reply = card.getByRole("button", { name: "Reply", exact: true });
    const editor = card.locator("textarea[placeholder='Reply...']");
    await expect(reply).toBeDisabled();

    // An open thread offers Resolve thread, unchecked.
    const resolveBox = planPage.threadStateCheckbox(card, "Resolve thread");
    await expect(resolveBox).toHaveAttribute("aria-checked", "false");
    await editor.fill(replyResolving);
    await resolveBox.click();
    await expect(resolveBox).toHaveAttribute("aria-checked", "true");
    const rootAName = (await card.getAttribute("id")) ?? "";
    await reply.click();

    // Resolving folds the card to its title bar.
    const resolvedCard = planPage.threadCardOf("review", rootAName);
    await expect(resolvedCard).toHaveAttribute("data-thread-state", "resolved", { timeout: 15_000 });
    await expect(planPage.cardFoldControl(resolvedCard)).toHaveAttribute("aria-expanded", "false");
    // The counts follow: A left the placed-unresolved set.
    await expect(planPage.specUnresolvedCounts).toHaveText("2");
    await expect(planPage.threadWalker).toContainText("2");
    await expectReviewSummary("3 unresolved threads");

    // Unfold and reply again: a resolved thread offers Reopen thread,
    // checked by default, so an untouched reply reopens it.
    await planPage.cardFoldControl(resolvedCard).click();
    await expect(resolvedCard).toContainText(replyResolving);
    await resolvedCard.getByRole("button", { name: "Reply..." }).click();
    const reopenBox = planPage.threadStateCheckbox(resolvedCard, "Reopen thread");
    await expect(reopenBox).toHaveAttribute("aria-checked", "true");
    await resolvedCard.locator("textarea[placeholder='Reply...']").fill(replyReopening);
    await resolvedCard.getByRole("button", { name: "Reply", exact: true }).click();
    const reopenedCard = planPage.threadCardOf("review", rootAName);
    await expect(reopenedCard).toHaveAttribute("data-thread-state", "open", { timeout: 15_000 });
    await expect(reopenedCard).toContainText(replyReopening);
    await expect(planPage.specUnresolvedCounts).toHaveText("3");

    // Unticking it keeps the thread resolved.
    await reopenedCard.getByRole("button", { name: "Resolve", exact: true }).click();
    await expect(reopenedCard).toHaveAttribute("data-thread-state", "resolved", { timeout: 15_000 });
    await planPage.cardFoldControl(reopenedCard).click();
    await reopenedCard.getByRole("button", { name: "Reply..." }).click();
    await planPage.threadStateCheckbox(reopenedCard, "Reopen thread").click();
    await reopenedCard.locator("textarea[placeholder='Reply...']").fill(`${replyReopening} still`);
    await reopenedCard.getByRole("button", { name: "Reply", exact: true }).click();
    await expect(reopenedCard).toContainText(`${replyReopening} still`, { timeout: 15_000 });
    await expect(reopenedCard).toHaveAttribute("data-thread-state", "resolved");
    await expect(planPage.specUnresolvedCounts).toHaveText("2");

    // Leave A open for the next journey.
    await reopenedCard.getByRole("button", { name: "Reopen", exact: true }).click();
    await expect(reopenedCard).toHaveAttribute("data-thread-state", "open", {
      timeout: 15_000,
    });
    await expect(planPage.specUnresolvedCounts).toHaveText("3");
  });

  test("a reply sits in the first comment's text column, joined to it by a line", async () => {
    const card = planPage.threadCardIn("review", rootA);
    await card.scrollIntoViewIfNeeded();
    const comments = card.getByTestId("thread-comment");
    await expect(comments).toHaveCount(4);
    const box = async (locator: Locator) => {
      const found = await locator.boundingBox();
      if (!found) throw new Error("no box");
      return found;
    };
    const firstAvatar = await box(comments.first().getByTestId("comment-avatar"));
    const firstText = await box(comments.first().getByTestId("comment-content"));
    const replyAvatar = await box(comments.nth(1).getByTestId("comment-avatar"));
    expect(firstText.x).toBeGreaterThanOrEqual(firstAvatar.x + firstAvatar.width);
    expect(Math.abs(replyAvatar.x - firstText.x)).toBeLessThanOrEqual(1);
    const rail = await box(card.getByTestId("thread-replies-rail"));
    expect(rail.x).toBeGreaterThan(firstAvatar.x);
    expect(rail.x).toBeLessThan(firstAvatar.x + firstAvatar.width);
  });

  test("resolving every placed thread removes the walker and the tab count, and reopening restores them", async () => {
    const names = new Map<string, string>();
    for (const rootText of [rootA, rootB, draftOne]) {
      const byText = planPage.threadCardIn("review", rootText);
      await byText.scrollIntoViewIfNeeded();
      const name = (await byText.getAttribute("id")) ?? "";
      names.set(rootText, name);
      await byText.getByRole("button", { name: "Resolve", exact: true }).click();
      await expect(planPage.threadCardOf("review", name)).toHaveAttribute("data-thread-state", "resolved", {
        timeout: 15_000,
      });
    }
    await expect(planPage.threadWalker).toHaveCount(0);
    await expect(planPage.specUnresolvedCounts).toHaveCount(0);
    // Only the stale thread remains open.
    await expectReviewSummary(/1 unresolved thread(?!s)/);

    const card = planPage.threadCardOf("review", names.get(rootB) ?? "");
    await planPage.cardFoldControl(card).click();
    await card.getByRole("button", { name: "Reopen", exact: true }).click();
    await expect(planPage.threadWalker).toContainText("1", { timeout: 15_000 });
    await expect(planPage.specUnresolvedCounts).toHaveText("1");
    await expectReviewSummary("2 unresolved threads");
  });
});

// A reader who may reply but not resolve sees neither the standalone
// Resolve action nor the reply composer's state checkbox. No predefined role
// separates the two comment permissions, so the test provisions its own.
test.describe("Inline comment threads as a reply-only reader (CUJ L, restricted)", () => {
  const stamp = Date.now();
  const readerEmail = `e2e-reply-only-${stamp}@example.com`;
  const readerPassword = "12345678";
  const readerAuthFile = ".auth/plan-reply-only.json";
  const roleId = `e2e-reply-only-${stamp}`;
  let roleName = "";
  let readerContext: BrowserContext | undefined;
  let readerPlanPage: PlanDetailPage;
  let planId: string;
  const rootText = `L restricted root ${stamp}`;

  test.beforeAll(async ({ browser }) => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review L restricted",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_lr_${stamp} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    const sheetSha256 = spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "";
    await env.api.createIssueComment(seeded.issueName, rootText, {
      statementAnchor: { spec: spec?.id ?? "", sheetSha256, startLine: 1, endLine: 1 },
    });

    // The viewer role plus what the plan page needs, minus comment update.
    const role = await env.api.createRole(roleId, "E2E reply-only reader", [
      "bb.projects.get",
      "bb.projects.getIamPolicy",
      "bb.databases.get",
      "bb.databases.list",
      "bb.databases.getSchema",
      "bb.instances.get",
      "bb.plans.get",
      "bb.plans.list",
      "bb.planCheckRuns.get",
      "bb.taskRuns.list",
      "bb.rollouts.get",
      "bb.rollouts.list",
      "bb.sheets.get",
      "bb.issues.get",
      "bb.issues.list",
      "bb.issueComments.list",
      "bb.issueComments.create",
    ]);
    roleName = role.name;
    await env.api.createUser(readerEmail, readerPassword, "E2E reply-only reader");
    await env.api.appendProjectBinding(env.project, roleName, [`user:${readerEmail}`]);
    await signInBrowserAs(browser, env.baseURL, readerEmail, readerPassword, readerAuthFile);
    readerContext = await browser.newContext({ storageState: readerAuthFile });
    readerPlanPage = new PlanDetailPage(await readerContext.newPage(), env.baseURL);
  });

  // DeleteRole refuses a role a binding still references, so drop the
  // binding and the reader first; the throwaway workspace must not carry
  // this role or user into later suites.
  test.afterAll(async () => {
    await readerContext?.close();
    if (roleName) {
      const policy = await env.api.getProjectIamPolicy(env.project);
      policy.bindings = policy.bindings.filter((binding) => binding.role !== roleName);
      await env.api.setProjectIamPolicy(env.project, policy);
    }
    await env.api.deleteUser(readerEmail).catch(() => {});
    if (roleName) await env.api.deleteRole(roleName);
  });

  test("the reader can reply but sees no Resolve action and no state checkbox", async () => {
    await readerPlanPage.goto(projectId, planId);
    await readerPlanPage.dismissModals();
    await readerPlanPage.expandSection("Review");
    const card = readerPlanPage.threadCardIn("review", rootText);
    await expect(card).toBeVisible({ timeout: 15_000 });
    await expect(card.getByRole("button", { name: "Resolve", exact: true })).toHaveCount(0);
    await card.getByRole("button", { name: "Reply..." }).click();
    await expect(card.getByRole("checkbox")).toHaveCount(0);
    await expect(card.getByRole("button", { name: "Reply", exact: true })).toBeDisabled();
  });
});

// Inline comment threads, third pass: a range selected from the gutter, two
// threads sharing one marker, the walker's announcement and its retreat
// behind the find widget, and a narrow viewport.
test.describe("Inline comment threads: ranges, shared markers, walker details, narrow view (CUJ M)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;
  let issueName: string;
  let specId: string;
  let sheetSha256: string;
  const stamp = Date.now();
  const earlierRoot = `M earlier root lines 4-5 ${stamp}`;
  const laterRoot = `M later root line 5 ${stamp}`;
  const rangeRoot = `M range root lines 2-3 ${stamp}`;

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review M",
      sql: [1, 2, 3, 4, 5, 6]
        .map((n) => `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_m${n}_${stamp} TEXT;`)
        .join("\n"),
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    issueName = seeded.issueName;
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    specId = spec?.id ?? "";
    sheetSha256 = spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "";
    expect(specId).not.toBe("");
    expect(sheetSha256).toMatch(/^[0-9a-f]{64}$/);
    const anchor = (startLine: number, endLine: number) => ({
      statementAnchor: { spec: specId, sheetSha256, startLine, endLine },
    });
    // Both end on line 5, so they share its marker.
    await env.api.createIssueComment(issueName, earlierRoot, anchor(4, 5));
    await env.api.createIssueComment(issueName, laterRoot, anchor(5, 5));
    await goReview(planId);
    await planPage.expandSection("Changes");
  });

  test.afterAll(async () => {
    await page?.setViewportSize({ width: 1280, height: 720 }).catch(() => {});
  });

  test("dragging across line numbers starts a thread on that range", async () => {
    await planPage.selectStatementLines(2, 3);
    const selected = planPage.statementEditor.locator(".bb-thread-line--selecting").first();
    await expect(selected).toBeVisible();
    const gray = await page.evaluate(
      () => `rgba(${getComputedStyle(document.documentElement).getPropertyValue("--color-control-bg-hover").trim().split(/\s+/).join(", ")}, 0.6)`,
    );
    await expect(selected).toHaveCSS("background-color", gray);
    await planPage.clickAddThreadGlyph();
    const composer = planPage.inlineComposer;
    await expect(composer).toBeVisible();
    await expect(composer).toContainText("Add a comment on lines 2 to 3");
    await planPage.inlineComposerEditor.fill(rangeRoot);
    await planPage.inlineComposerPublishButton.click();
    await expect(composer).not.toBeVisible({ timeout: 15_000 });
    await expect(planPage.threadCardIn("changes", rangeRoot)).toBeVisible();
    // One marker on line 3 for the new thread, one shared marker on line 5.
    await expect(planPage.threadMarkers).toHaveCount(2);
    const rangeCard = planPage.threadCardIn("review", rangeRoot);
    await rangeCard.scrollIntoViewIfNeeded();
    await expect(rangeCard.getByTestId("thread-bar")).toContainText("Lines 2–3", { timeout: 15_000 });
    await expect(rangeCard).toContainText(`e2e_rev_m2_${stamp}`);
  });

  test("the statement sits on its gray ground on every line, with or without a thread", async () => {
    const ground = page.locator("#plan-phase-changes [data-testid='statement-ground']").first();
    await expect(ground).toBeVisible();
    // Tailwind computes the token's opacity in its own color space, so the
    // expected value comes from a probe drawn with the same utility.
    const groundColor = await page.evaluate(() => {
      const probe = document.createElement("div");
      probe.className = "bg-control-bg/50";
      document.body.append(probe);
      const color = getComputedStyle(probe).backgroundColor;
      probe.remove();
      return color;
    });
    await expect(ground).toHaveCSS("background-color", groundColor);
    // Monaco's own layers are transparent, so the ground shows behind every
    // line: the commented ones and the rest alike.
    await expect(planPage.statementEditor).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    for (const layer of [".monaco-editor-background", ".margin"]) {
      await expect(planPage.statementEditor.locator(layer).first()).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    }
    await expect(planPage.statementEditor.locator(".view-overlays [class*='bb-thread-line']:not(.bb-thread-line--selecting)")).toHaveCount(0);
  });

  test("an unfolded card is at most 768px wide and ends 16px or more before the editor's right edge", async () => {
    const card = planPage.threadCardIn("changes", rangeRoot);
    await expect(card).toBeVisible();
    await expect(planPage.statementEditor.locator(".view-overlays [class*='bb-thread-line']:not(.bb-thread-line--selecting)")).toHaveCount(0);
    const [cardBox, editorBox] = await Promise.all([card.boundingBox(), planPage.statementEditor.boundingBox()]);
    if (!cardBox || !editorBox) throw new Error("no box");
    expect(cardBox.width).toBeLessThanOrEqual(768);
    expect(editorBox.x + editorBox.width - (cardBox.x + cardBox.width)).toBeGreaterThanOrEqual(16);
  });

  test("two threads ending on one line share a counted marker, and the stack expands either one", async () => {
    const shared = planPage.statementEditor.locator(".bb-thread-glyph--count-2");
    await expect(shared).toHaveCount(1);
    // The marker toggles its own stack (#21543). The stack may already be open
    // from the layer's mount, which expands the first unresolved thread, so
    // open it only when it is not showing.
    const stack = page
      .locator("#plan-phase-changes [data-testid='thread-stack']")
      .filter({ has: page.getByRole("button", { name: "Comment on line 5", exact: true }) });
    if (!(await stack.isVisible().catch(() => false))) {
      await shared.click();
    }
    await expect(stack).toBeVisible();
    // Each folded card is titled by its own range. Each unfolds on its own,
    // and unfolding one leaves the other open: both cards end up visible.
    for (const [title, rootText] of [
      ["Comment on lines 4–5", earlierRoot],
      ["Comment on line 5", laterRoot],
    ]) {
      const fold = planPage.threadFoldControl(title);
      await expect(fold).toHaveCount(1);
      if ((await fold.getAttribute("aria-expanded")) === "false") {
        await expect(planPage.threadCardIn("changes", rootText)).toHaveCount(0);
        await fold.click();
      }
      await expect(fold).toHaveAttribute("aria-expanded", "true");
      await expect(planPage.threadCardIn("changes", rootText)).toBeVisible();
    }
    await expect(planPage.threadCardIn("changes", earlierRoot)).toBeVisible();
    await expect(planPage.threadCardIn("changes", laterRoot)).toBeVisible();
  });

  test("the walker announces its position and yields the corner to the find widget", async () => {
    await expect(planPage.threadWalker).toContainText("3");
    await planPage.threadWalkerNext.click();
    await expect(planPage.threadWalkerAnnouncement).toHaveText(/^Thread [1-3] of 3$/);
    // Monaco's find widget takes the corner while it is open. Focus the
    // editor through its input, since open thread cards cover the lines.
    await planPage.statementEditor.locator("textarea.inputarea").focus();
    await page.keyboard.press("Control+f");
    await expect(planPage.statementEditor.locator(".find-widget.visible")).toBeVisible();
    await expect(planPage.threadWalker).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(planPage.threadWalker).toBeVisible({ timeout: 5_000 });
  });

  test("a narrow viewport keeps the walker inside the editor's top-right corner and composers usable", async () => {
    await page.setViewportSize({ width: 480, height: 1200 });
    await expect(planPage.threadWalker).toBeVisible({ timeout: 10_000 });
    // The walker is a Monaco overlay widget, placed by Monaco's own layout a
    // frame or more after the viewport changes, so wait for the corner.
    await expect
      .poll(
        async () => {
          const editorBox = await planPage.statementEditor.boundingBox();
          const walkerBox = await planPage.threadWalker.boundingBox();
          if (!editorBox || !walkerBox) return "missing box";
          return {
            rightEdgeInside: walkerBox.x + walkerBox.width <= editorBox.x + editorBox.width,
            belowEditorTop: walkerBox.y >= editorBox.y,
            nearEditorTop: walkerBox.y - editorBox.y < 40,
          };
        },
        { timeout: 5_000 },
      )
      .toEqual({ rightEdgeInside: true, belowEditorTop: true, nearEditorTop: true });
    // The walker's last step may have scrolled line 1 above the editor's top.
    await planPage.scrollStatementEditorToTop();
    const composer = await planPage.openInlineComposerOn(1);
    await expect(composer.getByRole("button", { name: "Publish", exact: true })).toBeDisabled();
    await composer.getByRole("button", { name: "Cancel" }).click();
    await expect(planPage.inlineComposer).toHaveCount(0);
  });

  test("on a phone, every part of an Activity card's bar stays inside the card, with nothing overlapping", async () => {
    await page.setViewportSize({ width: 375, height: 1200 });
    const card = planPage.threadCardIn("review", earlierRoot);
    await card.scrollIntoViewIfNeeded();
    const bar = card.getByTestId("thread-bar");
    await expect(bar.getByTestId("thread-bar-lines")).toBeVisible();
    await expect(bar.getByRole("button", { name: "View in Statement" })).toBeVisible();
    await expect
      .poll(
        async () => {
          const cardBox = await card.boundingBox();
          if (!cardBox) return ["no card box"];
          const boxes = [];
          // The title, markers and state labels sit in a box-less wrapper, so measure them too.
          for (const part of await bar.locator(":scope > *, [data-testid='thread-bar-lead'] > *").all()) {
            const box = await part.boundingBox();
            if (box && box.width > 0) boxes.push(box);
          }
          const problems: string[] = [];
          for (const box of boxes) {
            if (box.x + box.width > cardBox.x + cardBox.width + 0.5) problems.push("past the card's edge");
          }
          for (let i = 0; i < boxes.length; i++) {
            for (let j = i + 1; j < boxes.length; j++) {
              const [a, b] = [boxes[i], boxes[j]];
              const sameRow = a.y < b.y + b.height && b.y < a.y + a.height;
              const apart = a.x + a.width <= b.x + 0.5 || b.x + b.width <= a.x + 0.5;
              if (sameRow && !apart) problems.push("parts overlap");
            }
          }
          const barBox = await bar.boundingBox();
          const linesBox = await bar.getByTestId("thread-bar-lines").boundingBox();
          const linkBox = await bar.getByRole("button", { name: "View in Statement" }).boundingBox();
          if (barBox && linesBox && linkBox) {
            if (Math.abs(linesBox.y - linkBox.y) > 4) problems.push("lines and link on different rows");
            if (barBox.x + barBox.width - (linkBox.x + linkBox.width) > 12) problems.push("link not at the right end");
          }
          return problems;
        },
        { timeout: 5_000 },
      )
      .toEqual([]);
    // At desktop width the same bar is one row.
    await page.setViewportSize({ width: 1280, height: 1200 });
    await expect.poll(async () => (await bar.boundingBox())?.height ?? 0, { timeout: 5_000 }).toBeLessThanOrEqual(34);
  });

  test("at desktop width a long title truncates and keeps its bar on one row", async () => {
    await page.setViewportSize({ width: 1280, height: 1200 });
    const changesBar = planPage.threadBar("Comment on lines 4–5");
    await changesBar.scrollIntoViewIfNeeded();
    const title = changesBar.locator("[data-testid='thread-bar-lead'] > *").first();
    // No seeded title is long enough, so lengthen this one in the page.
    await title.evaluate((node) => {
      node.textContent = "Comment on lines 4–5 of a statement with a very long title ".repeat(6);
    });
    await expect.poll(async () => (await changesBar.boundingBox())?.height ?? 0, { timeout: 5_000 }).toBeLessThanOrEqual(34);
    expect(await title.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true);
  });
});

// Inline comment threads, third pass: the editor scroll a walker step makes.
// A thread taller than the editor's viewport used to be revealed twice, by
// the walker and then by its zone, so the editor jumped and jumped back.
test.describe("Inline comment threads: walker scrolls the editor once (CUJ N)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;
  let shortRootName = "";
  const stamp = Date.now();
  const shortRoot = `N short root line 1 ${stamp}`;
  const longRoot = `N long root lines 4-7 ${stamp}`;
  const longBody = [longRoot]
    .concat(
      Array.from({ length: 40 }, (_, i) => `Paragraph ${i + 1} of a review note taller than the editor.`),
    )
    .join("\n\n");

  const expectLineAtTop = async (lineNumber: number) => {
    const offset = await planPage.statementLineOffset(lineNumber);
    expect(offset).toBeGreaterThanOrEqual(0);
    expect(offset).toBeLessThan(24);
  };
  const stepTo = (root: string) => async () => {
    await planPage.threadWalkerNext.click();
    await expect(planPage.threadCardIn("changes", root)).toBeVisible({ timeout: 10_000 });
  };

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review N",
      sql: [1, 2, 3, 4, 5, 6, 7]
        .map((n) => `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_n${n}_${stamp} TEXT;`)
        .join("\n"),
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    const specId = spec?.id ?? "";
    const sheetSha256 = spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "";
    expect(specId).not.toBe("");
    expect(sheetSha256).toMatch(/^[0-9a-f]{64}$/);
    const anchor = (startLine: number, endLine: number) => ({
      statementAnchor: { spec: specId, sheetSha256, startLine, endLine },
    });
    const short = await env.api.createIssueComment(seeded.issueName, shortRoot, anchor(1, 1));
    shortRootName = short.name;
    await env.api.createIssueComment(seeded.issueName, longBody, anchor(4, 7));
    await goReview(planId);
    await planPage.expandSection("Changes");
  });

  test("a step onto a thread taller than the editor scrolls once, to the thread's first line", async () => {
    await expect(planPage.threadCardIn("changes", shortRoot)).toBeVisible({ timeout: 15_000 });
    expect(await planPage.countStatementEditorScrolls(stepTo(longRoot))).toBe(1);
    // Line 4 sits at the top of the viewport with the card below it.
    await expectLineAtTop(4);
    await expect(planPage.statementLineNumber(7)).toBeVisible();
  });

  test("stepping away from a scrolled card and back scrolls once each way", async () => {
    await planPage.scrollStatementEditorPastLine(4);
    expect(await planPage.countStatementEditorScrolls(stepTo(shortRoot))).toBe(1);
    await expect(planPage.statementLineNumber(1)).toBeVisible();
    expect(await planPage.countStatementEditorScrolls(stepTo(longRoot))).toBe(1);
    await expectLineAtTop(4);
  });

  test("stepping onto the only thread scrolls once from the bottom and not at all once in place", async () => {
    await env.api.setIssueCommentThreadState(shortRootName, "RESOLVED");
    await expect(planPage.threadWalker).toContainText("1", { timeout: 15_000 });
    await planPage.scrollStatementEditorPastLine(4);
    expect(await planPage.countStatementEditorScrolls(stepTo(longRoot))).toBe(1);
    await expectLineAtTop(4);
    expect(await planPage.countStatementEditorScrolls(stepTo(longRoot))).toBe(0);
  });
});

// --- Approval by the person who last changed the plan (3.23, #21298/#21315) ---
//
// Last Plan Editor attribution follows accepted Plan.specs mutations; the
// project setting allow_last_plan_editor_approval (false for an API-created
// project such as project-sample) decides whether that user may approve. It is
// separate from and cumulative with allow_self_approval
// (docs/design/last-plan-change-approval.md). dba1 joins the workspaceAdmin
// step for these blocks so the one-step flow has a second candidate; the
// binding and the setting are restored in afterAll.

const LAST_EDITOR_TOOLTIP = enUS.plan.review["last-plan-editor-cannot-approve"];
const LAST_EDITOR_LINE = enUS.plan.review["candidate-last-changed-plan"];
const LAST_EDITOR_SETTING =
  enUS.project.settings["issue-related"]["allow-last-plan-editor-approval"].self;
const DBA_EMAIL = "dba1@example.com";
const DBA_PASSWORD = "12345678"; // NOSONAR: e2e fixture

const approveOption = (p: Page) => p.getByRole("radio", { name: /^Approve/ });
const rejectOption = (p: Page) => p.getByRole("radio", { name: /^Reject/ });

async function openReviewPopover(p: Page, planDetail: PlanDetailPage): Promise<void> {
  await planDetail.reviewButton.click();
  await expect(approveOption(p)).toBeVisible({ timeout: 15_000 });
}

// The candidate line under the approval step, e.g. "Demo: Can't approve — …".
function lastEditorLine(p: Page, displayName: string) {
  return p.locator("#plan-phase-review").getByText(`${displayName}: ${LAST_EDITOR_LINE}`);
}

test.describe("The last plan editor cannot approve by default; another reviewer can (L1)", () => {
  test.describe.configure({ mode: "serial" });
  let workspace: string;
  let originalAllowLastEditor: boolean;
  let dbaContext: BrowserContext;
  let dbaPage: Page;
  let dbaPlanPage: PlanDetailPage;
  let planId: string;
  let issueName: string;

  test.beforeAll(async ({ browser }) => {
    await setupApproval(ONE_STEP_RULE);
    originalAllowLastEditor = !!(await env.api.getProject(env.project)).allowLastPlanEditorApproval;
    // The author may self-approve; only the last-editor rule is in force.
    await env.api.updateProjectSettings(env.project, {
      allowSelfApproval: true,
      allowLastPlanEditorApproval: false,
    });
    workspace = (await env.api.getActuatorInfo()).workspace;
    await env.api.addWorkspaceRoleMember(workspace, DBA_EMAIL, "roles/workspaceAdmin");

    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review L1",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_l1_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    issueName = seeded.issueName;

    await signInBrowserAs(browser, env.baseURL, DBA_EMAIL, DBA_PASSWORD, ".auth/dba-last-editor.json");
    dbaContext = await browser.newContext({ storageState: ".auth/dba-last-editor.json" });
    dbaPage = await dbaContext.newPage();
    dbaPlanPage = new PlanDetailPage(dbaPage, env.baseURL);
  });

  test.afterAll(async () => {
    await dbaContext?.close();
    await env.api
      .removeWorkspaceRoleMember(workspace, DBA_EMAIL, "roles/workspaceAdmin")
      .catch((e) => console.warn("cleanup failed: dba1 admin binding", e));
    await env.api
      .updateProjectSettings(env.project, { allowLastPlanEditorApproval: originalAllowLastEditor })
      .catch((e) => console.warn("cleanup failed: allowLastPlanEditorApproval", e));
  });

  test("the creator, who last changed the plan, sees Approve disabled with the reason; Reject stays open", async () => {
    await goReview(planId);
    await expect(lastEditorLine(page, "Demo")).toBeVisible({ timeout: 15_000 });
    await openReviewPopover(page, planPage);
    await expect(approveOption(page)).toBeDisabled();
    await expect(rejectOption(page)).toBeEnabled();
    await approveOption(page).hover();
    await expect(page.getByText(LAST_EDITOR_TOOLTIP)).toBeVisible();
    await page.keyboard.press("Escape");
  });

  test("the other candidate approves", async () => {
    await dbaPlanPage.goto(projectId, planId);
    await dbaPlanPage.dismissModals();
    await dbaPlanPage.expandSection("Review");
    await openReviewPopover(dbaPage, dbaPlanPage);
    await expect(approveOption(dbaPage)).toBeEnabled();
    await dbaPage.keyboard.press("Escape");
    await dbaPlanPage.submitReview("Approve");
    await expect(dbaPlanPage.reviewBadge("Approved")).toBeVisible({ timeout: 15_000 });
    expect((await env.api.getIssue(issueName)).approvalStatus).toBe("APPROVED");
  });
});

test.describe("The project setting and plan edits move who may approve (L2/L3)", () => {
  test.describe.configure({ mode: "serial" });
  let workspace: string;
  let originalAllowLastEditor: boolean;
  let dbaApi: BytebaseApiClient;
  let dbaContext: BrowserContext;
  let dbaPage: Page;
  let dbaPlanPage: PlanDetailPage;
  let planId: string;
  let planName: string;

  test.beforeAll(async ({ browser }) => {
    await setupApproval(ONE_STEP_RULE);
    originalAllowLastEditor = !!(await env.api.getProject(env.project)).allowLastPlanEditorApproval;
    await env.api.updateProjectSettings(env.project, {
      allowSelfApproval: true,
      allowLastPlanEditorApproval: false,
    });
    workspace = (await env.api.getActuatorInfo()).workspace;
    await env.api.addWorkspaceRoleMember(workspace, DBA_EMAIL, "roles/workspaceAdmin");

    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review L2",
      sql: `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_l2_${Date.now()} TEXT;`,
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    planName = seeded.planName;

    dbaApi = await BytebaseApiClient.asUser(env.baseURL, DBA_EMAIL, DBA_PASSWORD);
    await signInBrowserAs(browser, env.baseURL, DBA_EMAIL, DBA_PASSWORD, ".auth/dba-last-editor.json");
    dbaContext = await browser.newContext({ storageState: ".auth/dba-last-editor.json" });
    dbaPage = await dbaContext.newPage();
    dbaPlanPage = new PlanDetailPage(dbaPage, env.baseURL);
  });

  test.afterAll(async () => {
    await dbaContext?.close();
    await env.api
      .removeWorkspaceRoleMember(workspace, DBA_EMAIL, "roles/workspaceAdmin")
      .catch((e) => console.warn("cleanup failed: dba1 admin binding", e));
    await env.api
      .updateProjectSettings(env.project, { allowLastPlanEditorApproval: originalAllowLastEditor })
      .catch((e) => console.warn("cleanup failed: allowLastPlanEditorApproval", e));
  });

  test("turning the setting on in Project Settings lets the last editor approve (L2)", async () => {
    await page.goto(`${env.baseURL}/projects/${projectId}/settings`);
    // The switch carries no accessible name of its own; it sits beside its
    // label in the same control row.
    const toggle = page
      .getByText(LAST_EDITOR_SETTING, { exact: true })
      .locator("..")
      .getByRole("switch");
    await expect(toggle).toBeVisible({ timeout: 15_000 });
    await expect(toggle).not.toBeChecked();
    await toggle.click();
    await expect(toggle).toBeChecked();
    await page.getByRole("button", { name: enUS.common.update, exact: true }).click();
    await expect
      .poll(async () => !!(await env.api.getProject(env.project)).allowLastPlanEditorApproval, {
        timeout: 10_000,
      })
      .toBe(true);

    await goReview(planId);
    await expect(lastEditorLine(page, "Demo")).toHaveCount(0);
    await openReviewPopover(page, planPage);
    await expect(approveOption(page)).toBeEnabled();
    await page.keyboard.press("Escape");
  });

  test("turning it off again restores the block (L2, inverse)", async () => {
    await env.api.updateProjectSettings(env.project, { allowLastPlanEditorApproval: false });
    await goReview(planId);
    await expect(lastEditorLine(page, "Demo")).toBeVisible({ timeout: 15_000 });
    await openReviewPopover(page, planPage);
    await expect(approveOption(page)).toBeDisabled();
    await page.keyboard.press("Escape");
  });

  test("an accepted specs update by another user moves the block to that user (L3)", async () => {
    await env.api.updateProjectSettings(env.project, { allowLastPlanEditorApproval: false });
    const plan = await env.api.getPlan(planName);
    const sheet = await env.api.createSheet(
      env.project,
      `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_l3_${Date.now()} TEXT;`,
    );
    const specs = (plan.specs ?? []).map((spec) => ({
      ...spec,
      changeDatabaseConfig: { ...spec.changeDatabaseConfig, sheet },
    }));
    const updated = await dbaApi.updatePlanSpecs(planName, specs);
    expect(updated.lastPlanEditor).toBe(`users/${DBA_EMAIL}`);

    // The creator is no longer the last editor and may approve; dba1 is.
    await goReview(planId);
    await expect(lastEditorLine(page, "DBA1")).toBeVisible({ timeout: 15_000 });
    await expect(lastEditorLine(page, "Demo")).toHaveCount(0);
    await openReviewPopover(page, planPage);
    await expect(approveOption(page)).toBeEnabled();
    await page.keyboard.press("Escape");

    await dbaPlanPage.goto(projectId, planId);
    await dbaPlanPage.dismissModals();
    await dbaPlanPage.expandSection("Review");
    await openReviewPopover(dbaPage, dbaPlanPage);
    await expect(approveOption(dbaPage)).toBeDisabled();
    await dbaPage.keyboard.press("Escape");
  });
});

// --- Inline comments: creation gate, plain vs thread, placement across edits ---
// (3.23: #21514 blocks creation before review submission; #21339 keeps general
// comments plain; #21386's placement engine shifts or outdates an anchor when
// the statement changes — the one flow that PR left unverified in a browser.)

// A timeline card's title bar, which carries its anchor state and lines. The
// recorded statement downloads only once the card nears the viewport
// (StatementAnchorContext's useInViewOnce), so the card is scrolled in first;
// until then the anchor reads PENDING.
async function timelineAnchor(rootText: string) {
  const card = planPage.threadCardIn("review", rootText);
  await card.scrollIntoViewIfNeeded();
  return card.getByTestId("thread-bar");
}

// The line the editor's single thread marker sits on, by matching its top edge
// to a line-number cell (Monaco renders only the lines in view).
async function markerLine(): Promise<string> {
  return planPage.statementEditor.evaluate((editor) => {
    const marker = editor.querySelector(".bb-thread-glyph");
    if (!marker) return "";
    const top = marker.getBoundingClientRect().top;
    const cell = Array.from(editor.querySelectorAll(".margin-view-overlays .line-numbers")).find(
      (candidate) => Math.abs(candidate.getBoundingClientRect().top - top) < 4,
    );
    return cell?.textContent?.trim() ?? "?";
  });
}

test.describe("Inline comments open with review submission, plain comments stay plain, anchors follow edits (C1–C3)", () => {
  const stamp = Date.now();
  const lines = [1, 2, 3].map(
    (n) => `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_c${n}_${stamp} TEXT;`,
  );
  const insertedLine = `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_c0_${stamp} TEXT;`;
  const plainText = `C2 plain comment ${stamp}`;
  const rootText = `C2 thread on line 3 ${stamp}`;
  let planId: string;
  let planName: string;

  // Replace the statement through the API (a new sheet in Plan.specs), then
  // reload so the placement engine re-anchors against the current sheet.
  async function replaceStatement(sql: string): Promise<void> {
    const plan = await env.api.getPlan(planName);
    const sheet = await env.api.createSheet(env.project, sql);
    await env.api.updatePlanSpecs(
      planName,
      (plan.specs ?? []).map((spec) => ({
        ...spec,
        changeDatabaseConfig: { ...spec.changeDatabaseConfig, sheet },
      })),
    );
    await page.reload();
    await planPage.dismissModals();
    await planPage.expandSection("Changes");
    await expect(planPage.statementEditor).toBeVisible({ timeout: 15_000 });
  }

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const created = await createDatabaseChangePlanViaUI(page, {
      baseURL: env.baseURL,
      projectId,
      database: env.database,
      title: `E2E Review C ${stamp}`,
      sql: lines.join("\n"),
    });
    planId = created.planId;
    planName = `${env.project}/plans/${planId}`;
    await planPage.dismissModals();
  });

  test("a thread opens with review submission, stays apart from plain comments, and follows statement edits", async () => {
    test.setTimeout(300_000);
    await test.step("a draft offers no way to start a thread; Ready for Review opens it (C1)", async () => {
      await planPage.expandSection("Changes");
      await expect(planPage.statementEditor).toBeVisible();
      await expect(planPage.statementEditor).not.toHaveClass(/bb-thread-creatable/);
      await planPage.hoverStatementLine(2);
      await expect(planPage.addThreadGlyph).toHaveCount(0);
      // General comments are open from the draft onward.
      await expect(planPage.composerTrigger).toBeVisible();

      await submitDraftForReviewViaUI(page);
      await expect(planPage.statementEditor).toHaveClass(/bb-thread-creatable/, { timeout: 15_000 });
      await planPage.hoverStatementLine(2);
      await expect(planPage.addThreadGlyph).toBeVisible();
    });

    await test.step("a general comment renders as a plain row; a gutter comment is a thread (C2)", async () => {
      await planPage.composerTrigger.click();
      await planPage.composerEditor.fill(plainText);
      await planPage.composerSubmitButton.click();
      const timeline = page.locator("#plan-phase-review");
      const plain = timeline.getByRole("listitem").getByText(plainText, { exact: true });
      await expect(plain).toBeVisible({ timeout: 15_000 });
      // Not a thread: no card, and no Reply / Resolve on its row.
      await expect(timeline.getByTestId("comment-thread").filter({ hasText: plainText })).toHaveCount(0);
      await expect(
        plain.locator("xpath=ancestor::li[1]").getByRole("button", { name: /^(Reply|Resolve)/ }),
      ).toHaveCount(0);

      await planPage.openInlineComposerOn(3);
      await planPage.inlineComposerEditor.fill(rootText);
      await planPage.inlineComposerPublishButton.click();
      await expect(planPage.threadMarkers).toHaveCount(1, { timeout: 15_000 });
      expect(await markerLine()).toBe("3");
      const card = planPage.threadCardIn("review", rootText);
      await expect(card).toBeVisible();
      await expect(card.getByRole("button", { name: "Resolve", exact: true })).toBeVisible();
      await expect(card.getByRole("button", { name: /^Reply/ })).toBeVisible();
      const anchor = await timelineAnchor(rootText);
      await expect(anchor).toHaveAttribute("data-anchor-state", "CURRENT", { timeout: 15_000 });
      await expect(anchor).toContainText("Line 3");
    });

    await test.step("an edit above the anchor shifts the marker and keeps the card current (C3)", async () => {
      await replaceStatement([insertedLine, ...lines].join("\n"));
      await expect(planPage.threadMarkers).toHaveCount(1, { timeout: 15_000 });
      await expect.poll(markerLine).toBe("4");
      const anchor = await timelineAnchor(rootText);
      await expect(anchor).toHaveAttribute("data-anchor-state", "CURRENT", { timeout: 15_000 });
      // The card keeps the lines as originally selected.
      await expect(anchor).toContainText("Line 3");
    });

    await test.step("an edit on the anchored line outdates the thread and removes its marker (C3)", async () => {
      await replaceStatement(
        [
          insertedLine,
          lines[0],
          lines[1],
          `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_c3_changed_${stamp} TEXT;`,
        ].join("\n"),
      );
      const anchor = await timelineAnchor(rootText);
      await expect(anchor).toHaveAttribute("data-anchor-state", "OUTDATED", { timeout: 15_000 });
      await expect(anchor).toContainText(enUS.plan.review.thread.anchor.outdated);
      await expect(planPage.threadMarkers).toHaveCount(0);
    });
  });
});

// Editing a statement under review keeps the reader's place (3.24: #21547), and
// a Review Activity link lands in the edit editor too (#21543). The read-only
// editor shows thread view zones the edit editor lacks, so a place restored by
// pixels would drift; the tall thread on line 5 makes that drift large.
test.describe("Editing keeps the reading position; Activity links land in the edit editor (C4–C5)", () => {
  test.describe.configure({ mode: "serial" });
  const stamp = Date.now();
  const LINE_COUNT = 60;
  const ACTIVITY_LINE = 50;
  const tallRoot = `C4 tall thread on line 5 ${stamp}`;
  const tallBody = [tallRoot]
    .concat(Array.from({ length: 12 }, (_, i) => `Note ${i + 1} on the column this line adds.`))
    .join("\n\n");
  const farRoot = `C5 thread on line ${ACTIVITY_LINE} ${stamp}`;
  let planId: string;
  let specId: string;

  const changes = () => page.locator("#plan-phase-changes");
  // The statement's own controls show their label; thread cards' are icon buttons.
  const editButton = () =>
    changes().getByRole("button", { name: enUS.common.edit, exact: true }).filter({ hasText: enUS.common.edit });
  const cancelButton = () =>
    changes().getByRole("button", { name: enUS.common.cancel, exact: true }).filter({ hasText: enUS.common.cancel });

  // The first line whose number cell is at or below the editor's top edge.
  async function topVisibleLine(): Promise<number> {
    return planPage.statementEditor.evaluate((editor) => {
      const top = editor.getBoundingClientRect().top;
      const cells = Array.from(editor.querySelectorAll<HTMLElement>(".margin-view-overlays .line-numbers"))
        .map((cell) => ({ line: Number(cell.textContent?.trim()), top: cell.getBoundingClientRect().top }))
        .filter((cell) => cell.top >= top - 1)
        .sort((a, b) => a.top - b.top);
      return cells[0]?.line ?? 0;
    });
  }

  // A line's text, by matching its view line to its number cell.
  async function lineText(lineNumber: number): Promise<string> {
    return planPage.statementEditor.evaluate((editor, wanted) => {
      const cell = Array.from(editor.querySelectorAll(".margin-view-overlays .line-numbers")).find(
        (candidate) => candidate.textContent?.trim() === String(wanted),
      );
      if (!cell) return "";
      const top = cell.getBoundingClientRect().top;
      const line = Array.from(editor.querySelectorAll(".view-lines .view-line")).find(
        (candidate) => Math.abs(candidate.getBoundingClientRect().top - top) < 4,
      );
      return line?.textContent?.replace(/ /g, " ") ?? "";
    }, lineNumber);
  }

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review C4",
      sql: Array.from(
        { length: LINE_COUNT },
        (_, i) => `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_c4_${i + 1}_${stamp} TEXT;`,
      ).join("\n"),
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    specId = spec?.id ?? "";
    const sheetSha256 = spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "";
    expect(specId).not.toBe("");
    const anchor = (line: number) => ({
      statementAnchor: { spec: specId, sheetSha256, startLine: line, endLine: line },
    });
    await env.api.createIssueComment(seeded.issueName, tallBody, anchor(5));
    await env.api.createIssueComment(seeded.issueName, farRoot, anchor(ACTIVITY_LINE));
  });

  test("Edit keeps the top line in view and the cursor where it was (C4)", async () => {
    await goReview(planId);
    await planPage.expandSection("Changes");
    // The first unresolved thread opens by default, so its view zone is in place.
    await expect(planPage.threadCardIn("changes", tallRoot)).toBeVisible({ timeout: 15_000 });
    // Read to the end the way a reviewer can: a click on the anchored line (the
    // thread's zone fills the rest of the view), then Ctrl+End, which scrolls to
    // the last line and puts the cursor there.
    await planPage.statementEditor
      .locator(".view-lines .view-line")
      // Monaco renders spaces as no-break spaces, which \s matches.
      .filter({ hasText: new RegExp(`e2e_rev_c4_5_${stamp}\\s`) })
      .click({ timeout: 10_000 });
    await page.keyboard.press("Control+End");
    await expect.poll(topVisibleLine).toBeGreaterThan(30);
    const top = await topVisibleLine();

    await editButton().click();
    await expect(cancelButton()).toBeVisible();
    await expect.poll(() => planPage.statementLineOffset(top)).toBeGreaterThanOrEqual(0);
    expect(await planPage.statementLineOffset(top)).toBeLessThan(24);
    // Focused with the cursor kept: typing lands at the end of the last line.
    await expect(planPage.statementEditor).toHaveClass(/\bfocused\b/);
    await page.keyboard.type("-- C4");
    await expect.poll(() => lineText(LINE_COUNT)).toMatch(/TEXT;-- C4$/);

    await cancelButton().click();
    await expect(editButton()).toBeVisible();
  });

  // Edit, park the edit editor on line 1, then follow the far thread's link.
  async function followActivityLinkWhileEditing(): Promise<void> {
    await planPage.expandSection("Changes");
    await editButton().click();
    await expect(cancelButton()).toBeVisible();
    await planPage.statementEditor.click({ position: { x: 300, y: 10 } });
    await page.keyboard.press("Control+Home");
    await expect(planPage.statementLineNumber(ACTIVITY_LINE)).toHaveCount(0);

    await planPage.expandSection("Review");
    const card = planPage.threadCardIn("review", farRoot);
    await card.scrollIntoViewIfNeeded();
    await card.getByRole("button", { name: enUS.plan.review.thread.anchor["view-in-statement"] }).click();
  }

  async function expectLineRevealedForTyping(): Promise<void> {
    await expect(page.getByRole("alertdialog")).toHaveCount(0);
    await expect(planPage.statementLineNumber(ACTIVITY_LINE)).toBeInViewport({ timeout: 10_000 });
    await expect(planPage.statementEditor).toHaveClass(/\bfocused\b/);
    await page.keyboard.type("-- C5 ");
    await expect.poll(() => lineText(ACTIVITY_LINE)).toMatch(/^-- C5 ALTER TABLE/);
    await cancelButton().click();
    await expect(editButton()).toBeVisible();
  }

  test("from the spec's URL, an Activity link while editing reveals its line in the edit editor (C5)", async () => {
    await page.goto(`${env.baseURL}/projects/${projectId}/plans/${planId}/specs/${specId}`);
    await planPage.dismissModals();
    await followActivityLinkWhileEditing();
    await expectLineRevealedForTyping();
  });

  test("from the plan's URL, an Activity link while editing does not ask to leave (C5)", async () => {
    // The plan list links here. With no spec in the URL the link pushes the
    // spec's route, which the leave guard must not treat as leaving (BYT-10360).
    await goReview(planId);
    await followActivityLinkWhileEditing();
    await expectLineRevealedForTyping();
  });
});

test.describe("A comment's address (BYT-10604)", () => {
  test.describe.configure({ mode: "serial" });
  let planId: string;
  let planName: string;
  let rootName = "";
  let hiddenReplyName = "";
  const stamp = Date.now();
  const rootText = `Address root ${stamp}`;
  const replyText = (n: number) => `Address reply ${n} ${stamp}`;
  const fragmentOf = (commentName: string) =>
    commentName.split("/").slice(-2).join("/");
  const planUrl = () => `${env.baseURL}/projects/${projectId}/plans/${planId}`;
  const linkedComment = () =>
    page.locator(
      "#plan-phase-review [data-testid='thread-comment'][aria-current='true']",
    );

  test.beforeAll(async () => {
    await setupApproval(ONE_STEP_RULE);
    const seeded = await seedReviewPlan(env, page, {
      prefix: "E2E Review Address",
      sql: [
        `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_addr1_${stamp} TEXT;`,
        `ALTER TABLE employee ADD COLUMN IF NOT EXISTS e2e_rev_addr2_${stamp} TEXT;`,
      ].join("\n"),
    });
    await waitForApprovalStatus(env.api, seeded.issueName, ["PENDING"]);
    planId = seeded.planId;
    planName = seeded.planName;
    const plan = await env.api.getPlan(seeded.planName);
    const spec = plan.specs?.[0];
    const root = await env.api.createIssueComment(seeded.issueName, rootText, {
      statementAnchor: {
        spec: spec?.id ?? "",
        sheetSha256: spec?.changeDatabaseConfig?.sheet?.split("/").pop() ?? "",
        startLine: 1,
        endLine: 2,
      },
    });
    rootName = root.name;
    // Six replies: the card shows the last two and folds the first four away.
    for (let n = 1; n <= 6; n++) {
      const reply = await env.api.createIssueComment(
        seeded.issueName,
        replyText(n),
        { root: root.name },
      );
      if (n === 2) hiddenReplyName = reply.name;
    }
    await env.api.setIssueCommentThreadState(root.name, "RESOLVED");
  });

  test("the address reads back as the comment through the API", async () => {
    // The plan names its issue; the fragment is the rest of the comment's name.
    const plan = await env.api.getPlan(planName);
    const name = `${plan.issue}/${fragmentOf(hiddenReplyName)}`;
    expect(name).toBe(hiddenReplyName);
    const reply = await env.api.getIssueComment(name);
    expect(reply.comment).toBe(replyText(2));
    expect(reply.root).toBe(rootName);
  });

  test("opening a reply's address unfolds its resolved thread, shows the folded replies and marks the reply", async () => {
    await page.goto(`${planUrl()}#${fragmentOf(hiddenReplyName)}`);
    await planPage.dismissModals();
    const linked = linkedComment();
    await expect(linked).toContainText(replyText(2), { timeout: 15_000 });
    await expect(linked).toBeInViewport();
    await expect(linked).toBeFocused();
    const card = planPage.threadCardOf("review", rootName);
    await expect(card.getByTestId("thread-comment")).toHaveCount(7);
    // Showing a comment does not reopen its thread.
    await expect(card).toHaveAttribute("data-thread-state", "resolved");
    expect(new URL(page.url()).hash).toBe(`#${fragmentOf(hiddenReplyName)}`);
    // Only the comment the address names is marked.
    await expect(
      page.locator("#plan-phase-review [aria-current='true']"),
    ).toHaveCount(1);
  });

  test("a timestamp is the comment's link, and following it moves the mark without moving the page", async () => {
    const card = planPage.threadCardOf("review", rootName);
    const rootComment = card.getByTestId("thread-comment").first();
    const timestamp = rootComment.locator("a[href^='#issueComments/']");
    await expect(timestamp).toHaveAttribute("href", `#${fragmentOf(rootName)}`);
    await rootComment.scrollIntoViewIfNeeded();
    const before = await rootComment.boundingBox();
    await timestamp.click();
    await expect(page).toHaveURL(`${planUrl()}#${fragmentOf(rootName)}`);
    await expect(linkedComment()).toContainText(rootText);
    const after = await rootComment.boundingBox();
    expect(Math.abs((after?.y ?? 0) - (before?.y ?? 0))).toBeLessThan(2);
  });

  test("the comment's menu copies its address on the plan's root path", async () => {
    await sharedContext.grantPermissions(["clipboard-read", "clipboard-write"]);
    const card = planPage.threadCardOf("review", rootName);
    const reply = card
      .getByTestId("thread-comment")
      .filter({ hasText: replyText(2) });
    await reply.getByRole("button", { name: /^Actions for / }).click();
    await page.getByRole("menuitem", { name: "Copy link" }).click();
    await expect
      .poll(() => page.evaluate(() => navigator.clipboard.readText()))
      .toBe(`${planUrl()}#${fragmentOf(hiddenReplyName)}`);
  });

  test("an address opens Review when it is collapsed", async () => {
    await page.goto(planUrl());
    await planPage.dismissModals();
    // The header also has a "Review" button, so the toggle is found by its
    // section, not by the word.
    const toggle = page
      .locator("#plan-phase-review")
      .getByText(/Hide details|Show details/)
      .first();
    await toggle.click();
    await expect(toggle).toHaveText(/Show/, { timeout: 5_000 });
    await expect(planPage.threadCardOf("review", rootName)).toHaveCount(0);
    // The same document takes the new fragment, as a pasted link would.
    await page.evaluate((fragment) => {
      window.location.hash = fragment;
    }, fragmentOf(hiddenReplyName));
    await expect(linkedComment()).toContainText(replyText(2), {
      timeout: 15_000,
    });
    await expect(linkedComment()).toBeInViewport();
  });

  test("an address that names no comment opens the plan as it is", async () => {
    // Leave the plan first, so this is a fresh load and not a change of
    // fragment on a page the last test had already unfolded.
    await page.goto("about:blank");
    await page.goto(`${planUrl()}#issueComments/no-such-comment`);
    await planPage.dismissModals();
    await planPage.expandSection("Review");
    const card = planPage.threadCardOf("review", rootName);
    await expect(card).toBeVisible({ timeout: 15_000 });
    // The resolved thread stays folded, and nothing is marked.
    await expect(card.getByTestId("thread-comment")).toHaveCount(0);
    await expect(page.locator("[aria-current='true']")).toHaveCount(0);
  });
});
