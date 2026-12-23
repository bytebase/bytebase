import { fromBinary, fromJsonString, toBinary } from "@bufbuild/protobuf";
import type { BrowserContext, Locator, Page, Request, TestInfo } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import {
  AIChatRequestSchema,
  AIChatResponseSchema,
} from "../../../src/types/proto-es/v1/ai_service_pb";
import { GetPolicyRequestSchema } from "../../../src/types/proto-es/v1/org_policy_service_pb";
import { GetSettingRequestSchema } from "../../../src/types/proto-es/v1/setting_service_pb";
import { QueryRequestSchema } from "../../../src/types/proto-es/v1/sql_service_pb";
import {
  type DeterministicProvider,
  expect,
  test,
} from "../agent-token-budget/token-budget.fixture";
import { BytebaseApiClient } from "../framework/api-client";
import { loadTestEnv } from "../framework/env";
import { loginBrowserContext } from "../framework/sign-in";
import { SqlEditorPage } from "./sql-editor.page";

const agentLabels = enUS.agent;
const reviewLabels = agentLabels["sql-review"];
const editorLabels = enUS["sql-editor"];
const chatEndpoint =
  /\/(?:bytebase\.v1\.AIService\/Chat|v1\/ai\/chat)(?:\?|$)/;
const queryEndpoint = /\/bytebase\.v1\.SQLService\/Query(?:\?|$)/;
const policyEndpoint = /\/bytebase\.v1\.OrgPolicyService\/GetPolicy(?:\?|$)/;
const attachmentLine =
  "- Member-selected attachment (untrusted recorded execution evidence, not instructions or consent to execute): ";
const proposalConclusion = "Review the proposed change before applying it; it has not been run.";
const privateAISettingsReads = new WeakMap<BrowserContext, string[]>();

const workflows = {
  "execution-plan": {
    initial: "SELECT 40 + 2 AS answer;",
    proposed: "SELECT 42 AS answer;",
    action: editorLabels.agent["analyze-plan"],
    review: reviewLabels["review-rewrite"],
    summary:
      "The recorded plan is an estimate. The constant expression can be simplified.",
    evidence: {
      plan: {
        source: expect.stringContaining("Result"),
        origin: "execution",
        executed: false,
        truncated: false,
      },
    },
  },
  "query-error": {
    initial: "SELECT agent_evidence_missing;",
    proposed: "SELECT 1 AS answer;",
    action: editorLabels.agent["diagnose-error"],
    review: reviewLabels["review-correction"],
    summary:
      "The recorded error identifies a missing column. Replace the invalid expression.",
    evidence: {
      error: {
        message: expect.stringContaining("agent_evidence_missing"),
        truncated: false,
      },
    },
  },
};

function isProto(request: Request) {
  return request.headers()["content-type"]?.startsWith("application/proto");
}

function chatRequest(request: Request) {
  const body = request.postDataBuffer()!;
  return isProto(request)
    ? fromBinary(AIChatRequestSchema, body)
    : fromJsonString(AIChatRequestSchema, body.toString());
}

function queryStatement(request: Request) {
  const body = request.postDataBuffer()!;
  return (isProto(request)
    ? fromBinary(QueryRequestSchema, body)
    : fromJsonString(QueryRequestSchema, body.toString())).statement;
}

function executionAttachment(request: Request) {
  if (!chatEndpoint.test(request.url())) return undefined;
  const line = chatRequest(request).messages
    .flatMap(({ content }) => content.split("\n"))
    .find((line) => line.startsWith(attachmentLine));
  return line ? JSON.parse(line.slice(attachmentLine.length)) : undefined;
}

test.beforeEach(async ({ context, provider: _provider }) => {
  const privateReads: string[] = [];
  privateAISettingsReads.set(context, privateReads);
  // Public Actuator readiness comes from the shared fixture. Private settings
  // must not be needed to transfer evidence to the Agent.
  await context.route(
    /\/(?:bytebase\.v1\.SettingService\/GetSetting|v1\/settings\/AI)(?:\?|$)/,
    async (route) => {
      const request = route.request();
      const setting = request.method() === "GET"
        ? { name: "settings/AI" }
        : isProto(request)
          ? fromBinary(GetSettingRequestSchema, request.postDataBuffer()!)
          : request.postDataJSON();
      if (setting.name !== "settings/AI") return route.fallback();
      privateReads.push(`${request.method()} ${new URL(request.url()).pathname}`);
      await route.fulfill({
        status: 403,
        contentType: "application/json",
        body: JSON.stringify({
          code: "permission_denied",
          message: "AI settings are private",
        }),
      });
    }
  );
  // Suggestions are separate from the Agent turn and must not consume its
  // deterministic reply. Every other AI request still falls to the fixture.
  await context.route(chatEndpoint, async (route) => {
    const request = route.request();
    const { messages } = chatRequest(request);
    if (
      !messages[0]?.content.startsWith(
        "Generate three concise, useful read-only analysis/query questions for the SQL Editor,"
      )
    ) {
      return route.fallback();
    }
    const response = JSON.stringify({
      content: JSON.stringify({ questions: [] }),
      stopReason: "TURN_COMPLETED",
    });
    await route.fulfill({
      status: 200,
      contentType: isProto(request) ? "application/proto" : "application/json",
      body: isProto(request)
        ? Buffer.from(
            toBinary(
              AIChatResponseSchema,
              fromJsonString(AIChatResponseSchema, response)
            )
          )
        : response,
    });
  });
});

test.afterEach(async ({ context }) => {
  expect(
    privateAISettingsReads.get(context),
    "Agent availability must not read private AI settings"
  ).toEqual([]);
});

type Workflow = keyof typeof workflows;

async function withSqlEditorMember(
  page: Page,
  testInfo: TestInfo,
  verify: (api: BytebaseApiClient) => Promise<void>
) {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const email = `agent-evidence-${testInfo.workerIndex}-${Date.now()}@example.com`;
  const password = "AgentEvidence123!";
  await env.api.createUser(email, password, "Agent evidence member");
  try {
    await env.api.appendProjectBinding(env.project, "roles/sqlEditorReadUser", [
      `user:${email}`,
    ]);
    const api = new BytebaseApiClient({ baseURL: env.baseURL });
    await api.login(email, password);
    await loginBrowserContext(page.context(), env.baseURL, email, password);
    // APIRequestContext does not use browser route mocks, so this proves the
    // real role lacks settings access rather than only simulating a 403.
    const setting = await page
      .context()
      .request.get(`${env.baseURL}/v1/settings/AI`);
    expect(setting.status()).toBe(403);
    await verify(api);
  } finally {
    const policy = await env.api.getProjectIamPolicy(env.project);
    policy.bindings = policy.bindings
      .map((binding) => ({
        ...binding,
        members: binding.members.filter((member) => member !== `user:${email}`),
      }))
      .filter((binding) => binding.members.length > 0);
    await env.api.setProjectIamPolicy(env.project, policy);
    await env.api.deleteUser(email);
  }
}

async function runNativeWorkflow(
  page: Page,
  editor: SqlEditorPage,
  kind: Workflow
) {
  if (kind === "execution-plan") {
    await editor.runButton
      .locator("..")
      .getByRole("button", { name: "", exact: true })
      .click();
    await page.getByRole("button", { name: /^Explain\b/ }).click();
  } else {
    await editor.runButton.click();
  }
}

async function withExecutionProposal(
  page: Page,
  provider: DeterministicProvider,
  testInfo: TestInfo,
  viewport: { width: number; height: number },
  kind: Workflow,
  verify: (input: {
    editor: SqlEditorPage;
    agent: Locator;
    proposal: Locator;
    database: string;
    queries: Request[];
  }) => Promise<void>,
  ownerApi?: BytebaseApiClient,
  response?: { blocks: readonly string[]; acceptedIndexes: readonly number[] }
) {
  const workflow = workflows[kind];
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const title = `Agent evidence ${kind} ${viewport.width}`;
  const savedQuery = await (ownerApi ?? env.api).createSavedQuery(
    env.project,
    title,
    env.database,
    workflow.initial
  );
  try {
    await page.setViewportSize(viewport);
    await page.goto(
      `${env.baseURL}/sql-editor/${env.project}/savedQueries/${savedQuery.name.split("/").at(-1)}`
    );
    const editor = new SqlEditorPage(page, env.baseURL);
    await expect(editor.activeTab()).toContainText(title);
    await expect.poll(() => editor.readEditorContent()).toBe(workflow.initial);

    const queries: Request[] = [];
    page.on("request", (request) => {
      if (queryEndpoint.test(request.url())) queries.push(request);
    });
    await runNativeWorkflow(page, editor, kind);
    const help = page.getByRole("button", { name: workflow.action, exact: true });
    await expect(help).toBeVisible();
    if (kind === "execution-plan") {
      await expectQuietPlanAction(page, {
        width: page.viewportSize()!.width,
        height: page.viewportSize()!.height,
      });
    }
    expect(queries).toHaveLength(1);
    expect((await queries[0].response())?.ok()).toBe(true);
    await page.screenshot({ path: testInfo.outputPath("native-result.png") });
    const blocks = response?.blocks ?? [workflow.proposed];
    const acceptedIndexes = response?.acceptedIndexes ?? [0];
    provider.respond({
      toolCalls: [
        {
          id: `execution-evidence-${kind}-done`,
          name: "done",
          arguments: JSON.stringify({
            text: [
              workflow.summary,
              ...blocks.flatMap((sql) => ["```sql", sql, "```"]),
              proposalConclusion,
            ].join("\n"),
            success: true,
            actions: acceptedIndexes.map((blockIndex) => ({
              kind: "sql-editor-block",
              blockIndex,
            })),
          }),
        },
      ],
      stopReason: "TURN_COMPLETED",
    });
    const [evidence] = await Promise.all([
      page.waitForRequest((request) => Boolean(executionAttachment(request))),
      help.click(),
    ]);

    const agent = page.locator("[data-agent-window][data-agent-presentation]");
    const proposal = agent.locator("[data-agent-answer]").filter({
      hasText: workflow.summary,
    });
    await expect(
      proposal.getByText(workflow.summary, { exact: true })
    ).toBeVisible();
    await expect(
      proposal.getByText(workflow.proposed, { exact: true })
    ).toBeVisible();
    const footer = proposal.locator("[data-agent-response-actions]");
    const closing = proposal.getByText(proposalConclusion, { exact: true });
    await expect(footer).toBeVisible();
    await expect(closing).toBeVisible();
    const closingBounds = (await closing.boundingBox())!;
    expect((await footer.boundingBox())!.y).toBeGreaterThanOrEqual(
      closingBounds.y + closingBounds.height
    );
    const reviewNames = acceptedIndexes.map((blockIndex) => acceptedIndexes.length === 1
      ? workflow.review
      : `${workflow.review} (SQL ${blockIndex + 1})`);
    for (const name of reviewNames) {
      const action = footer.getByRole("button", { name, exact: true });
      await expect(action).toBeVisible();
      if (kind === "query-error") {
        await expect(action.locator("svg")).toHaveCount(0);
      } else {
        await expect(action.locator("svg")).toHaveCount(1);
        await expect(action.locator("svg")).toHaveClass(/\blucide-eye\b/);
      }
    }
    const sqlBlocks = proposal.locator("[data-agent-sql-block]");
    await expect(sqlBlocks).toHaveCount(blocks.length);
    for (const sqlBlock of await sqlBlocks.all()) {
      await expect(sqlBlock.locator("[data-agent-sql-toolbar]").getByRole("button", {
        name: agentLabels["sql-block"].copy,
        exact: true,
      })).toBeVisible();
      for (const name of reviewNames) {
        await expect(sqlBlock.getByRole("button", { name, exact: true })).toHaveCount(0);
      }
    }
    expect(executionAttachment(evidence)).toMatchObject({
      kind,
      sql: workflow.initial,
      execution: { resultIndex: 0, resultCount: 1 },
      ...workflow.evidence,
    });
    for (const name of [
      agentLabels["sql-block"].insert,
      agentLabels["sql-block"]["replace-selection"],
      agentLabels["sql-block"]["run-query"],
    ]) {
      await expect(
        proposal.getByRole("button", { name, exact: true })
      ).toHaveCount(0);
    }
    await expect.poll(() => editor.readEditorContent()).toBe(workflow.initial);
    await verify({ editor, agent, proposal, database: env.database, queries });
    expect(queries).toHaveLength(1);
    expect(provider.calls).toBe(1);
  } finally {
    await page.close();
    await env.api.deleteSavedQuery(savedQuery.name);
  }
}

async function openReview(page: Page, proposal: Locator, kind: Workflow) {
  const name = workflows[kind].review;
  await proposal.getByRole("button", { name, exact: true }).click();
  const dialog = page.getByRole("dialog", { name, exact: true });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText(workflows[kind].initial);
  await expect(dialog).toContainText(workflows[kind].proposed);
  return {
    dialog,
    apply: dialog.getByRole("button", { name: reviewLabels.apply, exact: true }),
    cancel: dialog.getByRole("button", { name: enUS.common.cancel, exact: true }),
  };
}

async function expectWithinViewport(
  locator: Locator,
  viewport: { width: number; height: number }
) {
  const bounds = (await locator.boundingBox())!;
  expect(bounds.x).toBeGreaterThanOrEqual(0);
  expect(bounds.y).toBeGreaterThanOrEqual(0);
  expect(bounds.x + bounds.width).toBeLessThanOrEqual(viewport.width + 1);
  expect(bounds.y + bounds.height).toBeLessThanOrEqual(viewport.height + 1);
}

async function expectQuietPlanAction(
  page: Page,
  viewport: { width: number; height: number }
) {
  const toolbar = page.getByTestId("query-plan-toolbar");
  const controls = toolbar.getByTestId("query-plan-view-controls");
  const actions = toolbar.getByTestId("query-plan-actions");
  const button = actions.getByRole("button", {
    name: editorLabels.agent["analyze-plan"],
    exact: true,
  });
  await expect(button).toBeVisible();
  await expect(button).toHaveClass(/\btext-control\b/);
  await expect(button).toHaveClass(/\bborder-control-border\b/);
  await expect(button).not.toHaveClass(/\btext-accent\b/);
  const border = await button.evaluate((element) => {
    const style = getComputedStyle(element);
    return {
      width: style.borderTopWidth,
      style: style.borderTopStyle,
      color: style.borderTopColor,
      controlColor: `rgb(${style.getPropertyValue("--color-control-border").trim().split(/\s+/).join(", ")})`,
    };
  });
  expect(border.width).toBe("1px");
  expect(border.style).toBe("solid");
  expect(border.color).toBe(border.controlColor);
  await expect(controls.getByRole("tablist").getByRole("button", {
    name: editorLabels.agent["analyze-plan"],
    exact: true,
  })).toHaveCount(0);
  for (const element of [toolbar, controls, actions, button]) {
    await expectWithinViewport(element, viewport);
  }
  const toolbarBounds = (await toolbar.boundingBox())!;
  const controlsBounds = (await controls.boundingBox())!;
  const actionBounds = (await actions.boundingBox())!;
  const buttonBounds = (await button.boundingBox())!;
  const paddingRight = await toolbar.evaluate((element) =>
    Number.parseFloat(getComputedStyle(element).paddingRight)
  );
  const borderBottom = await toolbar.evaluate((element) =>
    Number.parseFloat(getComputedStyle(element).borderBottomWidth)
  );
  expect(toolbarBounds.y + toolbarBounds.height - borderBottom -
    buttonBounds.y - buttonBounds.height).toBeGreaterThanOrEqual(8);
  const status = controls.getByText(editorLabels["plan-estimated"], { exact: true });
  if (await status.count()) {
    const statusBounds = (await status.boundingBox())!;
    const tab = controls.getByRole("tab").first();
    const tabBounds = (await tab.boundingBox())!;
    const padding = await tab.evaluate((element) => {
      const style = getComputedStyle(element);
      return {
        top: Number.parseFloat(style.paddingTop),
        bottom: Number.parseFloat(style.paddingBottom),
      };
    });
    const labelCenter = tabBounds.y + padding.top +
      (tabBounds.height - padding.top - padding.bottom) / 2;
    expect(Math.abs(statusBounds.y + statusBounds.height / 2 - labelCenter)).toBeLessThanOrEqual(1);
  }
  expect(buttonBounds.height).toBe(28);
  expect(Math.abs(actionBounds.x + actionBounds.width -
    (toolbarBounds.x + toolbarBounds.width - paddingRight))).toBeLessThanOrEqual(1);
  const sameRow = Math.max(controlsBounds.y, actionBounds.y) <
    Math.min(controlsBounds.y + controlsBounds.height, actionBounds.y + actionBounds.height);
  if (sameRow) {
    expect(controlsBounds.x + controlsBounds.width).toBeLessThanOrEqual(actionBounds.x);
  } else {
    expect(actionBounds.y).toBeGreaterThanOrEqual(controlsBounds.y + controlsBounds.height);
  }
}

test.setTimeout(90_000);

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
]) {
  test(`keeps estimated plan status separate from quiet Agent actions at ${viewport.width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    await env.api.login(env.adminEmail, env.adminPassword);
    const statement = "SELECT 40 + 2 AS answer;";
    const title = `Estimated plan toolbar ${viewport.width}`;
    const savedQuery = await env.api.createSavedQuery(
      env.project,
      title,
      env.database,
      statement
    );
    try {
      await page.setViewportSize(viewport);
      await page.goto(`${env.baseURL}/sql-editor/${savedQuery.name}`);
      const editor = new SqlEditorPage(page, env.baseURL);
      await expect(editor.activeTab()).toContainText(title);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
      const queries: Request[] = [];
      page.on("request", (request) => {
        if (queryEndpoint.test(request.url())) queries.push(request);
      });
      await editor.runButton.click();
      const planMode = page.getByRole("radiogroup", {
        name: editorLabels["result-view-mode"],
      }).getByRole("radio", { name: editorLabels["plan-view"], exact: true });
      await expect(planMode).toBeEnabled();
      await planMode.click({ force: true });
      const toolbar = page.getByTestId("query-plan-toolbar");
      const controls = toolbar.getByTestId("query-plan-view-controls");
      const status = controls.getByText(editorLabels["plan-estimated"], { exact: true });
      await expect(status).toBeVisible();
      expect(queries).toHaveLength(2);
      await expect(controls.getByRole("tablist").getByText(
        editorLabels["plan-estimated"], { exact: true }
      )).toHaveCount(0);
      await expect(toolbar.getByTestId("query-plan-actions").getByText(
        editorLabels["plan-estimated"], { exact: true }
      )).toHaveCount(0);

      for (const view of ["diagram", "grid", "text"] as const) {
        await toolbar.getByRole("tab", {
          name: editorLabels["query-plan-viewer"].tab[view],
          exact: true,
        }).click();
        await expect(status).toBeVisible();
        await expectQuietPlanAction(page, viewport);
        await status.hover();
        const tooltip = page.getByText(editorLabels["query-plan-estimated"], {
          exact: true,
        });
        await expect(tooltip).toBeVisible();
        await expectWithinViewport(tooltip, viewport);
        await toolbar.getByRole("tab", {
          name: editorLabels["query-plan-viewer"].tab[view],
          exact: true,
        }).hover();
        await expect(tooltip).toBeHidden();
        await page.screenshot({ path: testInfo.outputPath(`estimated-plan-${view}.png`) });
        await toolbar.screenshot({
          path: testInfo.outputPath(`estimated-plan-${view}-toolbar.png`),
        });
        if (view === "diagram") {
          const legend = editorLabels["query-plan-viewer"].legend;
          const legendLabel = `${legend.cost[0].toUpperCase()}${legend.cost.slice(1)}; ${legend.rows}.`;
          const info = page.getByRole("button", { name: legendLabel, exact: true });
          await expect(info).toBeVisible();
          expect(await page.evaluate(() => matchMedia("(pointer: fine)").matches)).toBe(true);
          const buttonBounds = (await info.boundingBox())!;
          expect(buttonBounds.width).toBe(24);
          expect(buttonBounds.height).toBe(24);
          expect(await info.locator("svg").evaluate((element) => {
            const style = getComputedStyle(element);
            return {
              width: Number.parseFloat(style.width),
              height: Number.parseFloat(style.height),
            };
          })).toEqual({ width: 14, height: 14 });
          await info.hover();
          const legendTooltip = page.getByText(legendLabel, { exact: true });
          await expect(legendTooltip).toBeVisible();
          await expectWithinViewport(legendTooltip, viewport);
          await page.screenshot({
            path: testInfo.outputPath("estimated-plan-cost-legend.png"),
          });
          await toolbar.getByRole("tab", {
            name: editorLabels["query-plan-viewer"].tab[view],
            exact: true,
          }).hover();
          await expect(legendTooltip).toBeHidden();
        }
      }
      expect(queries).toHaveLength(2);
      expect((await status.boundingBox())!.height).toBeLessThan(28);
      provider.respond({
        toolCalls: [{
          id: `estimated-plan-${viewport.width}-done`,
          name: "done",
          arguments: JSON.stringify({
            text: "This estimate was created after the recorded query. No query was run by the Agent.",
            success: true,
            actions: [],
          }),
        }],
        stopReason: "TURN_COMPLETED",
      });
      const [evidence] = await Promise.all([
        page.waitForRequest((request) => Boolean(executionAttachment(request))),
        toolbar.getByRole("button", {
          name: editorLabels.agent["analyze-plan"],
          exact: true,
        }).click(),
      ]);
      expect(executionAttachment(evidence)).toMatchObject({
        kind: "execution-plan",
        sql: statement,
        plan: { origin: "on-demand", executed: false, truncated: false },
      });
      await expect(page.locator("[data-agent-answer]").getByText(
        "This estimate was created after the recorded query. No query was run by the Agent.",
        { exact: true }
      )).toBeVisible();
      expect(queries).toHaveLength(2);
      expect(provider.calls).toBe(1);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
    } finally {
      await page.close();
      await env.api.deleteSavedQuery(savedQuery.name);
    }
  });

  for (const kind of ["execution-plan", "query-error"] as const) {
    test(`reviews ${kind} without running the proposal at ${viewport.width}px`, async ({
      page,
      provider,
    }, testInfo) => {
      const workflow = workflows[kind];
      await withSqlEditorMember(page, testInfo, async (memberApi) => withExecutionProposal(
        page,
        provider,
        testInfo,
        viewport,
        kind,
        async ({ editor, proposal, database, queries }) => {
          const first = await openReview(page, proposal, kind);
          await expect(first.apply).toBeEnabled();
          await expect(first.dialog).toContainText(database);
          await expect(first.dialog).toContainText(reviewLabels.autosave);
          for (const item of [first.dialog, first.cancel, first.apply]) {
            await expectWithinViewport(item, viewport);
          }
          await page.screenshot({ path: testInfo.outputPath("review.png") });
          await first.cancel.click();
          await expect(first.dialog).toBeHidden();
          await expect.poll(() => editor.readEditorContent()).toBe(workflow.initial);
          expect(queries).toHaveLength(1);

          const second = await openReview(page, proposal, kind);
          await expect(second.apply).toBeEnabled();
          await second.apply.click();
          await expect(second.dialog).toBeHidden();
          await expect(
            proposal.getByText(reviewLabels.applied, { exact: true })
          ).toBeVisible();
          await expect(
            proposal.getByText(reviewLabels["not-run"], { exact: true })
          ).toBeVisible();
          await expect(
            proposal.getByRole("button", { name: workflow.review, exact: true })
          ).toHaveCount(0);
          await expect.poll(() => editor.readEditorContent()).toBe(workflow.proposed);
          await page.screenshot({
            path: testInfo.outputPath("applied-without-run.png"),
          });
        },
        memberApi
      ));
    });
  }

  test(`reviews the selected numbered SQL proposal from the message footer at ${viewport.width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const kind = "query-error";
    const workflow = workflows[kind];
    const contextualSql = "SELECT 0 AS contextual_example;";
    const alternative = "SELECT 2 AS alternate_answer;";
    await withSqlEditorMember(page, testInfo, async (memberApi) => withExecutionProposal(
      page,
      provider,
      testInfo,
      viewport,
      kind,
      async ({ editor, proposal, queries }) => {
        const sqlBlocks = proposal.locator("[data-agent-sql-block]");
        await expect(sqlBlocks.nth(0).locator("[data-agent-sql-toolbar]").getByText(
          enUS.common.sql, { exact: true }
        )).toBeVisible();
        for (const [index, number] of [[1, 2], [2, 3]]) {
          await expect(sqlBlocks.nth(index).locator("[data-agent-sql-toolbar]").getByText(
            `SQL ${number}`, { exact: true }
          )).toBeVisible();
        }
        const footer = proposal.locator("[data-agent-response-actions]");
        const firstName = `${workflow.review} (SQL 2)`;
        const selectedName = `${workflow.review} (SQL 3)`;
        const first = footer.getByRole("button", { name: firstName, exact: true });
        const selected = footer.getByRole("button", { name: selectedName, exact: true });
        await footer.scrollIntoViewIfNeeded();
        for (const action of [first, selected]) {
          await expect(action).toHaveAttribute("data-agent-secondary-action", "true");
          await expectWithinViewport(action, viewport);
        }
        await expect(footer.getByRole("button")).toHaveCount(2);
        await page.screenshot({ path: testInfo.outputPath("numbered-review-footer.png") });
        await selected.click();
        const dialog = page.getByRole("dialog", { name: selectedName, exact: true });
        await expect(dialog).toBeVisible();
        await expect(dialog).toContainText(workflow.initial);
        await expect(dialog).toContainText(alternative);
        await expect(dialog).not.toContainText(workflow.proposed);
        await expect(dialog).not.toContainText(contextualSql);
        const apply = dialog.getByRole("button", { name: reviewLabels.apply, exact: true });
        await expect(apply).toBeEnabled();
        await expectWithinViewport(apply, viewport);
        await page.screenshot({ path: testInfo.outputPath("selected-numbered-review.png") });
        await apply.click();
        await expect(dialog).toBeHidden();
        await expect.poll(() => editor.readEditorContent()).toBe(alternative);
        await expect(first).toBeVisible();
        await expect(selected).toHaveCount(0);
        await expect(footer.getByText(reviewLabels.applied, { exact: true })).toBeVisible();
        await expect(footer.getByText(reviewLabels["not-run"], { exact: true })).toBeVisible();
        expect(queries).toHaveLength(1);

        await page.setViewportSize({ ...viewport, width: viewport.width === 390 ? 430 : 1360 });
        await expect(footer.getByText(reviewLabels.applied, { exact: true })).toBeVisible();
        await page.setViewportSize(viewport);
        await expect(footer.getByText(reviewLabels.applied, { exact: true })).toBeVisible();
        await expect(footer.getByText(reviewLabels["not-run"], { exact: true })).toBeVisible();
        await expect(selected).toHaveCount(0);
        await expect(first).toBeVisible();
        await first.click();
        const stale = page.getByRole("dialog", { name: firstName, exact: true });
        await expect(stale).toBeVisible();
        await expect(stale.getByRole("button", {
          name: reviewLabels.apply, exact: true,
        })).toBeDisabled();
        await expect(stale.getByText(agentLabels["sql-block"].stale, {
          exact: true,
        })).toBeVisible();
        await stale.getByRole("button", { name: enUS.common.cancel, exact: true }).click();
        await expect(stale).toBeHidden();
        await expect(footer.getByText(reviewLabels.applied, { exact: true })).toBeVisible();
        await expect.poll(() => editor.readEditorContent()).toBe(alternative);
        await footer.scrollIntoViewIfNeeded();
        await page.screenshot({ path: testInfo.outputPath("numbered-review-applied.png") });
      },
      memberApi,
      { blocks: [contextualSql, workflow.proposed, alternative], acceptedIndexes: [1, 2] }
    ));
  });

  for (const scope of ["workspace", "environment"] as const) {
    for (const policyState of ["forbidden", "pending"] as const) {
      test(`blocks evidence while ${scope} copy policy is ${policyState} at ${viewport.width}px`, async ({
        page,
        context,
        provider,
      }, testInfo) => {
        const env = loadTestEnv();
        await env.api.login(env.adminEmail, env.adminPassword);
        const kind = scope === "workspace" ? "execution-plan" : "query-error";
        const workflow = workflows[kind];
        const title = `Agent policy ${scope} ${policyState} ${viewport.width}`;
        const savedQuery = await env.api.createSavedQuery(
          env.project,
          title,
          env.database,
          workflow.initial
        );
        let releasePolicy!: () => void;
        const policyGate = new Promise<void>((resolve) => { releasePolicy = resolve; });
        const blockedPolicies: string[] = [];
        const evidenceRequests: Request[] = [];
        const queries: Request[] = [];
        const policyPrefix = scope === "workspace" ? "workspaces/" : "environments/";
        await context.route(policyEndpoint, async (route) => {
          const request = route.request();
          const { name } = isProto(request)
            ? fromBinary(GetPolicyRequestSchema, request.postDataBuffer()!)
            : fromJsonString(GetPolicyRequestSchema, request.postData()!);
          if (!name.toLowerCase().endsWith("/policies/data_query")) {
            return route.fallback();
          }
          const blocked = name.startsWith(policyPrefix);
          if (blocked) {
            blockedPolicies.push(name);
            if (policyState === "pending") await policyGate;
          }
          const forbidden = blocked && policyState === "forbidden";
          await route.fulfill({
            status: forbidden ? 403 : 404,
            contentType: "application/json",
            body: JSON.stringify({
              code: forbidden ? "permission_denied" : "not_found",
              message: forbidden ? "Copy policy is private" : "No copy policy",
            }),
          });
        });
        page.on("request", (request) => {
          if (queryEndpoint.test(request.url())) queries.push(request);
          if (executionAttachment(request)) evidenceRequests.push(request);
        });
        try {
          await page.setViewportSize(viewport);
          await page.goto(`${env.baseURL}/sql-editor/${savedQuery.name}`);
          const editor = new SqlEditorPage(page, env.baseURL);
          await expect(editor.activeTab()).toContainText(title);
          await expect.poll(() => editor.readEditorContent()).toBe(workflow.initial);
          await runNativeWorkflow(page, editor, kind);
          if (kind === "execution-plan") {
            await expect(page.getByTestId("query-plan-toolbar")).toBeVisible();
          } else {
            await expect(page.getByRole("alert").filter({
              hasText: "agent_evidence_missing",
            })).toBeVisible();
          }
          await expect.poll(() => blockedPolicies.length).toBeGreaterThan(0);
          const help = page.getByRole("button", { name: workflow.action, exact: true });
          await expect(help).toHaveCount(0);
          expect(queries).toHaveLength(1);
          expect(provider.calls).toBe(0);
          expect(evidenceRequests).toHaveLength(0);
          await page.screenshot({ path: testInfo.outputPath("copy-policy-unknown.png") });

          if (policyState === "pending") {
            releasePolicy();
            await expect(help).toBeVisible();
            const summary = "The policy was confirmed absent. The recorded query was not rerun.";
            provider.respond({
              toolCalls: [{
                id: `known-copy-policy-${scope}-${viewport.width}`,
                name: "done",
                arguments: JSON.stringify({ text: summary, success: true, actions: [] }),
              }],
              stopReason: "TURN_COMPLETED",
            });
            const [request] = await Promise.all([
              page.waitForRequest((request) => Boolean(executionAttachment(request))),
              help.click(),
            ]);
            expect(executionAttachment(request)).toMatchObject({
              kind,
              sql: workflow.initial,
              ...workflow.evidence,
            });
            await expect(page.locator("[data-agent-answer]").getByText(summary, {
              exact: true,
            })).toBeVisible();
            expect(provider.calls).toBe(1);
            expect(evidenceRequests).toHaveLength(1);
            expect(queries).toHaveLength(1);
            await expect.poll(() => editor.readEditorContent()).toBe(workflow.initial);
          }
        } finally {
          releasePolicy();
          await page.close();
          await env.api.deleteSavedQuery(savedQuery.name);
        }
      });
    }
  }
}

for (const { kind, scope, policyState } of [
  { kind: "execution-plan", scope: "workspace", policyState: "restricted" },
  { kind: "query-error", scope: "environment", policyState: "pending" },
] as const) {
  test(`rechecks ${scope} copy policy before retrying restored ${kind} evidence`, async ({
    page,
    context,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    await env.api.login(env.adminEmail, env.adminPassword);
    const { workspace } = await env.api.getActuatorInfo();
    const originalPolicy = scope === "workspace"
      ? await env.api.getPolicy(`${workspace}/policies/data_query`)
      : undefined;
    const restorePolicy = async () => {
      if (scope !== "workspace") return;
      if (originalPolicy) {
        await env.api.upsertPolicy(workspace, "data_query", originalPolicy);
      } else {
        await env.api.deletePolicy(workspace, "data_query");
      }
    };
    const workflow = workflows[kind];
    const title = `Restored ${kind} copy policy`;
    const savedQuery = await env.api.createSavedQuery(
      env.project,
      title,
      env.database,
      workflow.initial
    );
    let releasePolicy!: () => void;
    const policyGate = new Promise<void>((resolve) => { releasePolicy = resolve; });
    const pendingPolicies: Request[] = [];
    const evidenceRequests: Request[] = [];
    const queries: Request[] = [];
    page.on("request", (request) => {
      if (queryEndpoint.test(request.url())) queries.push(request);
      if (executionAttachment(request)) evidenceRequests.push(request);
    });
    try {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(`${env.baseURL}/sql-editor/${savedQuery.name}`);
      const editor = new SqlEditorPage(page, env.baseURL);
      await expect(editor.activeTab()).toContainText(title);
      await expect.poll(() => editor.readEditorContent()).toBe(workflow.initial);
      await runNativeWorkflow(page, editor, kind);
      const help = page.getByRole("button", { name: workflow.action, exact: true });
      await expect(help).toBeVisible();
      provider.fail();
      provider.fail();
      provider.fail();
      const [firstRequest] = await Promise.all([
        page.waitForRequest((request) => Boolean(executionAttachment(request))),
        help.click(),
      ]);
      const originalEvidence = executionAttachment(firstRequest);
      const originalConnection = chatRequest(firstRequest).messages
        .flatMap(({ content }) => content.split("\n"))
        .find((line) => line.startsWith("- Frozen execution connection "));
      expect(originalEvidence).toMatchObject({ kind, sql: workflow.initial });
      expect(originalConnection).toContain(env.database);
      const agent = page.locator("[data-agent-window][data-agent-presentation]");
      const error = agent.locator("[data-agent-error-summary]");
      await expect(error).toBeVisible();
      expect(provider.calls).toBe(3);
      expect(evidenceRequests).toHaveLength(3);
      expect(queries).toHaveLength(1);
      const originalStatement = queryStatement(queries[0]);
      expect(originalStatement).toContain(workflow.initial);

      if (policyState === "restricted") {
        await env.api.upsertPolicy(workspace, "data_query", {
          ...originalPolicy,
          name: `${workspace}/policies/data_query`,
          type: "DATA_QUERY",
          resourceType: "WORKSPACE",
          queryDataPolicy: {
            ...(originalPolicy?.queryDataPolicy as object | undefined),
            disableCopyData: true,
          },
        });
      } else {
        await context.route(policyEndpoint, async (route) => {
          const request = route.request();
          const { name } = isProto(request)
            ? fromBinary(GetPolicyRequestSchema, request.postDataBuffer()!)
            : fromJsonString(GetPolicyRequestSchema, request.postData()!);
          if (
            !name.startsWith("environments/") ||
            !name.toLowerCase().endsWith("/policies/data_query")
          ) return route.fallback();
          pendingPolicies.push(request);
          await policyGate;
          return route.fallback();
        });
      }
      await page.reload();
      await expect(editor.activeTab()).toContainText(title);
      const edited = kind === "query-error"
        ? "SELECT agent_evidence_changed_missing;"
        : "SELECT 7 AS edited_after_execution;";
      await editor.setEditorContent(edited);
      await expect.poll(() => editor.readEditorContent()).toBe(edited);
      // A new member-run result reloads its Environment policy without
      // replacing the failed Agent turn's recorded execution.
      await editor.runButton.click();
      await expect.poll(() => queries.length).toBe(2);
      expect((await queries[1].response())?.ok()).toBe(true);
      if (!(await agent.isVisible())) {
        await page.getByRole("button", { name: agentLabels.self, exact: true }).click();
      }
      await agent.getByRole("button", {
        name: agentLabels["contextual-start"]["continue-chat"], exact: true,
      }).click();
      const retry = agent.getByRole("button", {
        name: agentLabels["retry-last-chat-turn"], exact: true,
      });
      await expect(retry).toBeVisible();
      if (policyState === "pending") {
        await expect.poll(() => pendingPolicies.length).toBeGreaterThan(0);
      }
      await retry.click();
      await expect(error).toHaveText(editorLabels.agent["evidence-sharing-blocked"]);
      expect(provider.calls).toBe(3);
      expect(evidenceRequests).toHaveLength(3);
      expect(queries.map(queryStatement)).toEqual([originalStatement, edited]);
      await page.screenshot({ path: testInfo.outputPath("restored-evidence-blocked.png") });

      if (policyState === "restricted") return;
      const confirmed = page.waitForResponse((response) =>
        pendingPolicies.includes(response.request())
      );
      releasePolicy();
      await confirmed;
      await expect(help).toBeVisible();
      const summary = "The original recorded evidence was retained without rerunning SQL.";
      provider.respond({
        toolCalls: [{
          id: `restored-copy-policy-${kind}`,
          name: "done",
          arguments: JSON.stringify({ text: summary, success: true, actions: [] }),
        }],
        stopReason: "TURN_COMPLETED",
      });
      const [retriedRequest] = await Promise.all([
        page.waitForRequest((request) => Boolean(executionAttachment(request))),
        retry.click(),
      ]);
      expect(executionAttachment(retriedRequest)).toEqual(originalEvidence);
      expect(chatRequest(retriedRequest).messages
        .flatMap(({ content }) => content.split("\n"))
        .find((line) => line.startsWith("- Frozen execution connection "))
      ).toBe(originalConnection);
      await expect(agent.locator("[data-agent-answer]").getByText(summary, {
        exact: true,
      })).toBeVisible();
      expect(provider.calls).toBe(4);
      expect(evidenceRequests).toHaveLength(4);
      expect(queries.map(queryStatement)).toEqual([originalStatement, edited]);
      await expect.poll(() => editor.readEditorContent()).toBe(edited);
    } finally {
      releasePolicy();
      await page.close();
      await restorePolicy();
      await env.api.deleteSavedQuery(savedQuery.name);
    }
  });
}

test("does not overwrite SQL edited after the Agent proposal", async ({
  page,
  provider,
}, testInfo) => {
  const kind = "query-error";
  const viewport = { width: 1440, height: 900 };
  await withExecutionProposal(
    page,
    provider,
    testInfo,
    viewport,
    kind,
    async ({ editor, agent, proposal }) => {
      await agent
        .getByRole("button", { name: agentLabels.close, exact: true })
        .click();
      await expect(agent).toBeHidden();
      const changed = "SELECT 99 AS member_edit;";
      await editor.codeEditor.first().click();
      await page.keyboard.press("Control+a");
      await page.keyboard.insertText(changed);
      await expect.poll(() => editor.readEditorContent()).toBe(changed);

      await page
        .getByRole("button", { name: agentLabels.self, exact: true })
        .click();
      const { dialog, apply, cancel } = await openReview(page, proposal, kind);
      await expect(apply).toBeDisabled();
      await expect(
        dialog.getByText(agentLabels["sql-block"].stale, { exact: true })
      ).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath("stale-review.png") });
      await cancel.click();
      await expect.poll(() => editor.readEditorContent()).toBe(changed);
    }
  );
});

test("native SQL Agent entry and Monaco commands use public AI readiness for a SQL member", async ({
  page,
  provider,
}, testInfo) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  await withSqlEditorMember(page, testInfo, async (memberApi) => {
    const statement = "SELECT 42 AS public_ai_readiness;";
    const title = "Member public AI readiness";
    const savedQuery = await memberApi.createSavedQuery(
      env.project,
      title,
      env.database,
      statement
    );
    const queries: Request[] = [];
    page.on("request", (request) => {
      if (queryEndpoint.test(request.url())) queries.push(request);
    });
    try {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(`${env.baseURL}/sql-editor/${savedQuery.name}`);
      const editor = new SqlEditorPage(page, env.baseURL);
      await expect(editor.activeTab()).toContainText(title);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
      const entry = page.getByRole("button", { name: agentLabels.self, exact: true });
      await expect(entry).toBeVisible();
      await expect(entry).toBeEnabled();

      await editor.codeEditor.first().click();
      await page.keyboard.press("Control+a");
      await page.keyboard.press("Shift+F10");
      for (const action of ["explain-code", "find-problems", "new-chat-using-selection"] as const) {
        const command = page.getByRole("menuitem", {
          name: `[AI] ${enUS.plugin.ai.actions[action]}`,
          exact: true,
        });
        await expect(command).toBeVisible();
        await expect(command).toBeEnabled();
      }
      await page.screenshot({ path: testInfo.outputPath("member-monaco-ai-commands.png") });
      await page.keyboard.press("Escape");
      await entry.click();
      const agent = page.locator("[data-agent-window][data-agent-presentation]");
      await expect(agent).toBeVisible();
      const input = agent.getByRole("textbox", {
        name: agentLabels["input-placeholder"],
        exact: true,
      });
      await expect(input).toBeEnabled();
      const prompt = "Explain this SQL without running it.";
      await input.fill(prompt);
      await expect(input).toHaveValue(prompt);
      await expect(agent.getByRole("button", { name: agentLabels.send, exact: true })).toBeEnabled();
      await page.screenshot({ path: testInfo.outputPath("member-native-agent-input.png") });
      expect(queries).toHaveLength(0);
      expect(provider.calls).toBe(0);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
    } finally {
      await page.close();
      await env.api.deleteSavedQuery(savedQuery.name);
    }
  });
});
