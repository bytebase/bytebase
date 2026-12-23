import { writeFileSync } from "node:fs";
import type { Locator, Page, TestInfo } from "@playwright/test";
import {
  answer,
  type DeterministicProvider,
  expect,
} from "../agent-token-budget/token-budget.fixture";
import type { loadTestEnv } from "../framework/env";
import { waitForPlanChecksDone } from "../plan-detail/plan-helpers";
import { PlanDetailPage } from "../plan-detail/plan-detail.page";

type Env = ReturnType<typeof loadTestEnv>;

export async function createSqlFixFixture(
  env: Env,
  options: { targets?: string[] } = {}
) {
  await env.api.login(env.adminEmail, env.adminPassword);
  const id = `sql-fix-layout-${Date.now()}`;
  const table = id.replaceAll("-", "_");
  const sql = ["CREATE TABLE", `public.${table} (`, "v TEXT", ");"].join("\n");
  const replacement = [
    "CREATE TABLE", `public.${table} (`, "v TEXT", "NOT NULL", ");",
  ].join("\n");
  const originalTag = await env.api.getPolicy(`${env.project}/policies/tag`);
  let plan = "";
  let reviewConfig = "";
  const cleanup = async () => {
    const errors: unknown[] = [];
    for (const restore of [
      async () => { if (plan) await env.api.closePlan(plan); },
      async () => {
        if (originalTag) await env.api.upsertPolicy(env.project, "tag", originalTag);
        else await env.api.deletePolicy(env.project, "tag");
      },
      async () => { if (reviewConfig) await env.api.deleteReviewConfig(reviewConfig); },
    ]) {
      try { await restore(); } catch (error) { errors.push(error); }
    }
    if (errors.length)
      throw new AggregateError(errors, "SQL-fix fixture cleanup failed");
  };
  try {
    reviewConfig = (await env.api.upsertReviewConfig(
      id, "SQL-fix action layout",
      [{ type: "COLUMN_NO_NULL", level: "WARNING", engine: "POSTGRES" }], true
    )).name;
    await env.api.upsertReviewConfigTag(env.project, reviewConfig);
    const sheet = await env.api.createSheet(env.project, sql);
    const specId = "sql-fix-layout-spec";
    plan = (await env.api.createPlan(env.project, "SQL-fix action layout", [
      { id: specId, targets: options.targets ?? [env.database], sheet },
    ])).name;
    await env.api.runPlanChecks(plan);
    await waitForPlanChecksDone(env.api, plan);
    const checks = await env.api.getPlanCheckRun(plan);
    expect(checks.results).toEqual(expect.arrayContaining([
      expect.objectContaining({ status: "WARNING", title: "COLUMN_NO_NULL" }),
    ]));
    return { plan, sheet, specId, sql, replacement, cleanup };
  } catch (error) {
    await cleanup();
    throw error;
  }
}

export function captureSqlFixScreenshots(testInfo: TestInfo, width: number) {
  const screenshots: { file: string; label: string }[] = [];
  return async (surface: Locator, file: string, label: string) => {
    await surface.screenshot({ path: testInfo.outputPath(file) });
    screenshots.push({ file, label });
    writeFileSync(testInfo.outputPath("screenshots.json"),
      JSON.stringify({ title: testInfo.title, width, screenshots }, null, 2));
  };
}

export async function waitForRenderedSqlFixDiff(dialog: Locator) {
  const diff = dialog.locator(".monaco-diff-editor");
  await expect(diff).toBeVisible();
  await expect(dialog.getByText(/Checked SQL.*SHA256/)).toBeVisible();
  await expect(dialog.getByText("Proposed SQL", { exact: true })).toBeVisible();
  const lines = diff.locator(".modified .view-lines");
  await expect(lines).toBeVisible();
  await expect(lines).toContainText(/CREATE\s+TABLE/);
  await expect(lines).toContainText(/NOT\s+NULL/);
  await expect(lines.locator(".view-line").filter({ hasText: /^NOT\s+NULL$/ })).toBeVisible();
  if ((await diff.boundingBox())!.width >= 640) {
    const original = diff.locator(".original .view-lines");
    await expect(original).toBeVisible();
    await expect(original).toContainText(/CREATE\s+TABLE/);
    await expect(original).not.toContainText(/NOT\s+NULL/);
  }
}

export async function openSqlFixDiagnostic({ page, provider, env, fixture, width, expectReady = true, expectEditable = true }: {
  page: Page;
  provider: DeterministicProvider;
  env: Env;
  fixture: Awaited<ReturnType<typeof createSqlFixFixture>>;
  width: number;
  expectReady?: boolean;
  expectEditable?: boolean;
}) {
  await page.setViewportSize({ width, height: 900 });
  await page.addInitScript(() => {
    localStorage.setItem("bb.language", "en-US");
    localStorage.setItem("bb.release", JSON.stringify({
      ignoreRemindModalTillNextRelease: true, nextCheckTs: Date.now() + 86_400_000,
    }));
  });
  provider.respond(answer(10,
    `Add NOT NULL to the proposed column. No statements were executed.\n\n\`\`\`sql replacement\n${fixture.replacement}\n\`\`\``));
  const planPage = new PlanDetailPage(page, env.baseURL);
  await planPage.goto(env.project.split("/").at(-1)!, fixture.plan.split("/").at(-1)!);
  await planPage.dismissModals();
  await planPage.expandSection("Changes");
  const changes = page.locator("#plan-phase-changes");
  const editSql = changes.getByRole("button", { name: "Edit", exact: true }).filter({ hasText: /^Edit$/ });
  if (expectEditable) await expect(editSql).toBeEnabled();
  await changes.getByTestId("plan-check-row").getByRole("button").first().click();
  const checks = page.getByRole("dialog", { name: "Checks", exact: true });
  await expect(checks).toBeVisible();
  await checks.getByRole("button", { name: "Ask Agent", exact: true }).first().click();
  const agent = page.locator("[data-agent-window]");
  const response = agent.locator("[data-agent-answer]").filter({ hasText: "Add NOT NULL to the proposed column." });
  await expect(response).toBeVisible({ timeout: 30_000 });
  const review = agent.locator("[data-agent-action-review-sql-fix]");
  if (expectReady) await expect(review).toBeEnabled();
  return { planPage, changes, editSql, checks, agent, response, review };
}
