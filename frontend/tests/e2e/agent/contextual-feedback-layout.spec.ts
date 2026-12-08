import { writeFileSync } from "node:fs";
import { fromBinary, fromJsonString } from "@bufbuild/protobuf";
import type { Locator, Page, TestInfo } from "@playwright/test";
import { AIChatRequestSchema } from "../../../src/types/proto-es/v1/ai_service_pb";
import { CreateInstanceRequestSchema } from "../../../src/types/proto-es/v1/instance_service_pb";
import { answer, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { execSql, getInstancePgPort } from "../framework/psql";
import { PlanDetailPage } from "../plan-detail/plan-detail.page";
import { expectUntintedHeaderAgent } from "./alert-soft-actions";

test.setTimeout(180_000);
test.use({ actionTimeout: 15_000 });

type Env = ReturnType<typeof loadTestEnv>;
type Screenshot = { file: string; label: string };

async function preparePage(page: Page, width: number) {
  await page.setViewportSize({ width, height: 1000 });
  await page.addInitScript(() => {
    localStorage.setItem("bb.language", "en-US");
    localStorage.setItem("bb.release", JSON.stringify({
      ignoreRemindModalTillNextRelease: true,
      nextCheckTs: Date.now() + 86_400_000,
    }));
  });
}

function observeHelpEffects(page: Page) {
  const mutations: string[] = [];
  const prompts: string[] = [];
  page.on("request", (request) => {
    const pathname = new URL(request.url()).pathname;
    if (request.method() === "POST" && /\/(?:Create|Update|Delete|BatchRun|BatchCancel|BatchSkip|Approve|Reject|Query)[^/]*$/.test(pathname))
      mutations.push(pathname);
    if (pathname !== "/bytebase.v1.AIService/Chat") return;
    const body = request.postDataBuffer();
    if (!body) return;
    const chat = request.headers()["content-type"]?.startsWith("application/proto")
      ? fromBinary(AIChatRequestSchema, body)
      : fromJsonString(AIChatRequestSchema, body.toString());
    prompts.push(chat.messages.map((message) => message.content ?? "").join("\n"));
  });
  return { mutations, prompts };
}

async function expectNeutralHelp(help: Locator, hover = false) {
  await expect(help).toBeVisible();
  await expect.poll(() => help.evaluate((element, hovered) => {
    const probe = document.createElement("span");
    element.appendChild(probe);
    const token = (name: string) => {
      probe.style.color = `rgb(var(${name}) / 1)`;
      return getComputedStyle(probe).color;
    };
    const style = getComputedStyle(element);
    const matches = {
      background: style.backgroundColor === token(hovered ? "--color-control-bg-hover" : "--color-background"),
      foreground: style.color === token(hovered ? "--color-control-hover" : "--color-control"),
      border: style.borderColor === token("--color-control-border"),
    };
    probe.remove();
    return matches;
  }, hover)).toEqual({ background: true, foreground: true, border: true });
  await expect(help).toHaveCSS("border-left-width", "1px");
  await expect(help).toHaveCSS("border-right-width", "1px");
}

async function expectInsideFooter(alert: Locator, help: Locator) {
  const footer = alert.locator("[data-slot='alert-footer']");
  const row = footer.locator("[data-slot='alert-actions']");
  await expect(footer).toBeVisible();
  await expect(row).toBeVisible();
  const geometry = await help.evaluate((element) => {
    const alert = element.closest('[role="alert"]')!;
    const footer = element.closest('[data-slot="alert-footer"]')!;
    const content = footer.parentElement!;
    const frame = alert.getBoundingClientRect();
    const column = content.getBoundingClientRect();
    const style = getComputedStyle(alert);
    const control = element.getBoundingClientRect();
    return {
      contentIsAlertChild: content.parentElement === alert,
      footerIsLast: footer === content.lastElementChild,
      inside: alert.contains(element),
      left: control.left,
      right: control.right,
      bottom: control.bottom,
      contentLeft: column.left,
      contentRight: column.right,
      frameRight: frame.right - Number.parseFloat(style.borderRightWidth) - Number.parseFloat(style.paddingRight),
      contentBottom: frame.bottom - Number.parseFloat(style.borderBottomWidth) - Number.parseFloat(style.paddingBottom),
      precedingBottom: footer.previousElementSibling?.getBoundingClientRect().bottom,
      top: control.top,
      overflow: element.scrollWidth - element.clientWidth,
    };
  });
  expect(geometry.contentIsAlertChild).toBe(true);
  expect(geometry.footerIsLast).toBe(true);
  expect(geometry.inside).toBe(true);
  expect(Math.abs(geometry.left - geometry.contentLeft)).toBeLessThanOrEqual(1);
  expect(geometry.right).toBeLessThanOrEqual(geometry.contentRight + 1);
  expect(geometry.right).toBeLessThanOrEqual(geometry.frameRight + 1);
  expect(geometry.bottom).toBeLessThanOrEqual(geometry.contentBottom + 1);
  if (geometry.precedingBottom !== undefined)
    expect(geometry.top).toBeGreaterThanOrEqual(geometry.precedingBottom);
  expect(geometry.overflow).toBeLessThanOrEqual(1);
}

async function captureFooterStates(
  page: Page,
  alert: Locator,
  help: Locator,
  name: string,
  width: number,
  testInfo: TestInfo,
  screenshots: Screenshot[]
) {
  await help.scrollIntoViewIfNeeded();
  const size = (await help.boundingBox())!;
  for (const state of ["rest", "hover", "keyboard-focus"] as const) {
    await page.mouse.move(0, 0);
    if (state === "hover") await help.hover();
    else if (state === "keyboard-focus") {
      await help.focus();
      await page.keyboard.press("Shift+Tab");
      await page.keyboard.press("Tab");
      await expect(help).toBeFocused();
      await expect.poll(() => help.evaluate((element) => element.matches(":focus-visible"))).toBe(true);
    } else await help.evaluate((element) => (element as HTMLElement).blur());
    await expectNeutralHelp(help, state === "hover");
    await expectInsideFooter(alert, help);
    const bounds = (await help.boundingBox())!;
    expect({ width: bounds.width, height: bounds.height }).toEqual({ width: size.width, height: size.height });
    const file = `contextual-feedback-${name}-${width}-${state}.png`;
    await alert.screenshot({ path: testInfo.outputPath(file), animations: "disabled" });
    screenshots.push({ file, label: `${name}: neutral help inside the framed footer (${state})` });
    writeFileSync(testInfo.outputPath("screenshots.json"), JSON.stringify({ title: testInfo.title, width, screenshots }, null, 2));
  }
}

async function createFailedTask(env: Env, width: number) {
  await env.api.login(env.adminEmail, env.adminPassword);
  const project = await env.api.getProject(env.project);
  const settings = {
    requireIssueApproval: !!project.requireIssueApproval,
    requirePlanCheckNoError: !!project.requirePlanCheckNoError,
    enforceSqlReview: !!project.enforceSqlReview,
    forceIssueLabels: !!project.forceIssueLabels,
    executionRetryPolicy: (project.executionRetryPolicy as { maximumRetries?: number } | undefined) ?? { maximumRetries: 0 },
  };
  const schema = `feedback_footer_${width}_${Date.now()}`;
  expect(schema).toMatch(/^[a-z_][a-z0-9_]*$/);
  const port = await getInstancePgPort(env);
  let plan = "";
  let schemaCreated = false;
  const cleanup = async () => {
    const errors: unknown[] = [];
    for (const restore of [
      async () => { if (plan) await env.api.closePlan(plan); },
      async () => {
        if (schemaCreated) execSql(env.databaseId, port, `DROP SCHEMA IF EXISTS ${schema} CASCADE;`);
        await env.api.syncDatabase(env.database);
      },
      () => env.api.updateProjectSettings(env.project, settings),
    ]) {
      try { await restore(); } catch (error) { errors.push(error); }
    }
    if (errors.length) throw new AggregateError(errors, "Contextual feedback fixture cleanup failed");
  };
  try {
    await env.api.updateProjectSettings(env.project, { requireIssueApproval: false, requirePlanCheckNoError: false, enforceSqlReview: false, forceIssueLabels: false, executionRetryPolicy: { maximumRetries: 0 } });
    execSql(env.databaseId, port, `CREATE SCHEMA ${schema};`);
    schemaCreated = true;
    await env.api.syncDatabase(env.database);
    const sheet = await env.api.createSheet(env.project, `ALTER TABLE ${schema}.missing ADD COLUMN reviewed INT;`);
    plan = (await env.api.createPlan(env.project, "Contextual feedback footer", [{ id: "feedback-footer", targets: [env.database], sheet }])).name;
    if (!(await env.api.getPlan(plan)).hasRollout) await env.api.createRollout(plan);
    const stages = (await env.api.getRollout(plan)).stages ?? [];
    expect(stages).toHaveLength(1);
    expect(stages[0].tasks).toHaveLength(1);
    const task = stages[0].tasks![0];
    const runs: { name: string; status: string; detail?: string }[] = [];
    for (let attempt = 0; attempt < 2; attempt++) {
      const before = new Set((await env.api.listTaskRuns(task.name)).map((run) => run.name));
      await env.api.batchRunTasks(stages[0].name, [task.name]);
      await expect.poll(async () => (await env.api.listTaskRuns(task.name)).filter((run) => !before.has(run.name)).map((run) => run.status), { timeout: 90_000 }).toEqual(["FAILED"]);
      runs.push((await env.api.listTaskRuns(task.name)).find((run) => !before.has(run.name))!);
    }
    return { task: task.name, latest: runs[1], previous: runs[0], schema, cleanup };
  } catch (error) {
    await cleanup();
    throw error;
  }
}

for (const width of [390, 1440]) {
  test(`failed Task Run help keeps latest and history footers neutral and inside at ${width}px`, async ({ page, provider }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createFailedTask(env, width);
    const screenshots: Screenshot[] = [];
    try {
      await preparePage(page, width);
      const effects = observeHelpEffects(page);
      await page.goto(`${env.baseURL}/${fixture.task}`);
      await new PlanDetailPage(page, env.baseURL).dismissModals();
      const latestHelp = page.locator(`[data-testid="task-run-diagnostic-help"][data-task-run-name="${fixture.latest.name}"]`).getByRole("button", { name: "Ask Agent", exact: true });
      await expect(latestHelp).toBeVisible({ timeout: 30_000 });
      const latestAlert = latestHelp.locator('xpath=ancestor::*[@role="alert"][1]');
      await expect(latestAlert).toContainText(`${fixture.schema}.missing`);
      await expectUntintedHeaderAgent(page);
      await captureFooterStates(page, latestAlert, latestHelp, "task-run-latest", width, testInfo, screenshots);
      expect(provider.calls).toBe(0);
      expect(effects.mutations).toEqual([]);

      await page.getByRole("button", { name: "History (2)", exact: true }).click();
      const history = page.getByRole("dialog", { name: "History", exact: true });
      await expect(history).toBeVisible();
      const historyHelp = history.locator(`[data-testid="task-run-diagnostic-help"][data-task-run-name="${fixture.previous.name}"]`).getByRole("button", { name: "Ask Agent", exact: true });
      await expect(historyHelp).toBeVisible({ timeout: 30_000 });
      const historyAlert = historyHelp.locator('xpath=ancestor::*[@role="alert"][1]');
      await captureFooterStates(page, historyAlert, historyHelp, "task-run-history", width, testInfo, screenshots);
      expect(provider.calls).toBe(0);
      provider.respond(answer(10, "The recorded failure was inspected without retrying the task."));
      await historyHelp.click();
      const agent = page.locator("[data-agent-window]:not(button)");
      await expect(agent.getByText("The recorded failure was inspected without retrying the task.", { exact: true })).toBeVisible();
      expect(provider.calls).toBe(1);
      expect(provider.unexpectedCalls).toBe(0);
      expect(effects.prompts[0]).toContain(fixture.previous.name);
      expect(effects.prompts[0]).toContain("explicit-history");
      expect(effects.mutations).toEqual([]);
      expect((await env.api.listTaskRuns(fixture.task)).map((run) => run.status)).toEqual(["FAILED", "FAILED"]);
    } finally {
      await fixture.cleanup();
    }
  });

  test(`instance-create failure help has a neutral inside footer without changing header controls at ${width}px`, async ({ page, context, provider }, testInfo) => {
    const env = loadTestEnv();
    await env.api.login(env.adminEmail, env.adminPassword);
    const instance = await env.api.getInstance(env.instance);
    const admin = instance.dataSources.find((source) => source.type === "ADMIN") ?? instance.dataSources[0];
    if (!admin?.host || !admin.port || !admin.username) throw new Error("Sample instance is missing its admin data source");
    let validations = 0;
    let creates = 0;
    await context.route(/\/bytebase\.v1\.InstanceService\/CreateInstance(?:\?|$)/, async (route) => {
      const body = route.request().postDataBuffer()!;
      const request = route.request().headers()["content-type"]?.startsWith("application/proto")
        ? fromBinary(CreateInstanceRequestSchema, body)
        : fromJsonString(CreateInstanceRequestSchema, body.toString());
      if (request.validateOnly) {
        validations++;
        return route.continue();
      }
      creates++;
      return route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ code: "unavailable", message: "Instance registration is temporarily unavailable for this isolated test." }) });
    });
    await preparePage(page, width);
    await page.goto(`${env.baseURL}/instances/new`);
    await page.getByRole("radiogroup", { name: "Engine", exact: true }).getByText("PostgreSQL", { exact: true }).click();
    await expect(page.getByRole("button", { name: "Engine: PostgreSQL", exact: true })).toBeVisible();
    await page.getByRole("textbox", { name: "Instance Name *", exact: true }).fill(`Feedback footer ${width}`);
    await page.getByRole("textbox", { name: "Hostname *", exact: true }).fill(admin.host);
    await page.getByRole("textbox", { name: "Port", exact: true }).fill(admin.port);
    await page.getByRole("textbox", { name: "Username", exact: true }).fill(admin.username);
    expect(validations).toBe(0);
    expect(creates).toBe(0);
    await page.getByRole("button", { name: "Create", exact: true }).click();
    const alert = page.getByRole("alert").filter({ hasText: "Instance creation failed" });
    await expect(alert).toBeVisible({ timeout: 30_000 });
    await expect(alert).toContainText("Instance registration is temporarily unavailable for this isolated test.");
    const notifications = page.getByRole("region", { name: "Notifications", exact: true });
    const notificationTitle = notifications.getByText("Code 14: Unavailable", { exact: true });
    await expect(notificationTitle).toBeVisible();
    await notifications.getByLabel("Close", { exact: true }).click();
    await expect(notificationTitle).toBeHidden();
    const help = alert.getByRole("button", { name: "Ask Agent about this error", exact: true });
    expect(validations).toBe(1);
    expect(creates).toBe(1);
    const effects = observeHelpEffects(page);
    await expectUntintedHeaderAgent(page);
    await captureFooterStates(page, alert, help, "instance-create-failure", width, testInfo, []);
    expect(provider.calls).toBe(0);
    expect(effects.mutations).toEqual([]);
    provider.respond(answer(10, "Review the registration failure without submitting the instance again."));
    await help.click();
    const agent = page.locator("[data-agent-window]:not(button)");
    await expect(agent.getByText("Review the registration failure without submitting the instance again.", { exact: true })).toBeVisible();
    expect(provider.calls).toBe(1);
    expect(provider.unexpectedCalls).toBe(0);
    expect(effects.prompts[0]).toContain("instance creation");
    expect(effects.prompts[0]).toContain("Unavailable");
    expect(effects.mutations).toEqual([]);
    expect(validations).toBe(1);
    expect(creates).toBe(1);
    await expect(page).toHaveURL(/\/instances\/new(?:[?#]|$)/);
  });
}
