import { fromBinary, fromJsonString, toBinary } from "@bufbuild/protobuf";
import type { Locator, Page, Request } from "@playwright/test";
import { AIChatRequestSchema, AIChatResponseSchema } from "../../../src/types/proto-es/v1/ai_service_pb";
import {
  GetSettingRequestSchema,
  SettingSchema,
} from "../../../src/types/proto-es/v1/setting_service_pb";
import {
  QueryRequestSchema,
  QueryResponseSchema,
} from "../../../src/types/proto-es/v1/sql_service_pb";
import { storageKeyAiConversations } from "../../../src/utils/storage-keys";
import { answer, expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { loginBrowserContext } from "../framework/sign-in";
import { SqlEditorPage } from "./sql-editor.page";

const chatEndpoint =
  /\/(?:bytebase\.v1\.AIService\/Chat|v1\/ai\/chat)(?:\?|$)/;
const queryEndpoint = /\/bytebase\.v1\.SQLService\/Query(?:\?|$)/;
const initialSql = "SELECT 20;";
const proposedSql = "SELECT 731 AS agent_result;";
const exampleSql = "SELECT 732;";
const suggestedQuestions = ["Show row counts by table", "Which columns can join these tables?", "Show recent records"];
const proposal = {
  toolCalls: [
    {
      id: "editor-migration-done",
      name: "done",
      arguments: JSON.stringify({
        text: [
          "Proposed query",
          "```sql",
          proposedSql,
          "```",
          "Unmarked example",
          "```sql",
          exampleSql,
          "```",
        ].join("\n"),
        success: true,
        actions: [{ kind: "sql-editor-block", blockIndex: 0 }],
      }),
    },
  ],
  stopReason: "TURN_COMPLETED",
};

function requestBody(request: Request) {
  return request.postDataBuffer()!;
}

function isProto(request: Request) {
  return request.headers()["content-type"]?.startsWith("application/proto");
}

function agentTurn(request: Request) {
  if (!chatEndpoint.test(request.url())) return false;
  const body = requestBody(request);
  const chat = isProto(request) ? fromBinary(AIChatRequestSchema, body) : fromJsonString(AIChatRequestSchema, body.toString());
  return chat.messages.some(message => message.content.includes("- Frozen SQL Editor context for this turn"));
}

// Suggestion generation must not consume the conversation provider's queued replies.
test.beforeEach(async ({ context, provider: _provider }) => {
  await context.route(chatEndpoint, async route => {
    const request = route.request();
    const body = requestBody(request);
    const chat = isProto(request) ? fromBinary(AIChatRequestSchema, body) : fromJsonString(AIChatRequestSchema, body.toString());
    if (!chat.messages[0]?.content.startsWith("Generate three concise, useful read-only analysis/query questions for the SQL Editor,")) return route.fallback();
    const response = JSON.stringify({ content: JSON.stringify({ questions: suggestedQuestions }), stopReason: "TURN_COMPLETED" });
    await route.fulfill({ status: 200, contentType: isProto(request) ? "application/proto" : "application/json", body: isProto(request) ? Buffer.from(toBinary(AIChatResponseSchema, fromJsonString(AIChatResponseSchema, response))) : response });
  });
});

function frozenContext(request: Request) {
  const body = requestBody(request);
  const chat = isProto(request)
    ? fromBinary(AIChatRequestSchema, body)
    : fromJsonString(AIChatRequestSchema, body.toString());
  const line = chat.messages
    .flatMap((message) => message.content.split("\n"))
    .find((value) => value.startsWith("- Frozen SQL Editor context for this turn"));
  expect(line).toBeDefined();
  return JSON.parse(line!.slice(line!.indexOf("{"))) as {
    project: string;
    tab?: { id: string; mode: string };
    connection?: { database: string };
  };
}

function agentWindow(page: Page) {
  return page.locator("[data-agent-window][data-agent-presentation]");
}

function launcher(page: Page) {
  return page.getByRole("button", { name: "Agent", exact: true });
}

async function openAgent(page: Page) {
  const agent = agentWindow(page);
  await launcher(page).click();
  await expect(agent).toBeVisible();
  await expect(agent).toHaveCount(1);
  return agent;
}

async function send(agent: Locator, prompt: string) {
  await agent.locator("textarea").fill(prompt);
  await agent.getByRole("button", { name: "Send", exact: true }).click();
}

async function openSavedQuery(page: Page, run: (editor: SqlEditorPage) => Promise<void>) {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const savedQuery = await env.api.createSavedQuery(
    env.project,
    "Agent migration query",
    env.database,
    initialSql
  );
  try {
    await page.goto(
      `${env.baseURL}/sql-editor/${env.project}/savedQueries/${savedQuery.name.split("/").at(-1)}`
    );
    const editor = new SqlEditorPage(page, env.baseURL);
    await expect(editor.activeTab()).toContainText("Agent migration query");
    await expect.poll(() => editor.readEditorContent()).toBe(initialSql);
    await run(editor);
  } finally {
    await page.close();
    await env.api.deleteSavedQuery(savedQuery.name);
  }
}

async function toolbarAgentGeometry(page: Page, chooser: Locator) {
  const button = launcher(page);
  await expect(button).toBeVisible();
  await expect(chooser).toBeVisible();
  const buttonBounds = (await button.boundingBox())!;
  const chooserBounds = (await chooser.boundingBox())!;
  expect(buttonBounds.height).toBe(chooserBounds.height);
  expect(buttonBounds.height).toBe(28);
  expect(Math.abs(
    buttonBounds.y + buttonBounds.height / 2 - chooserBounds.y - chooserBounds.height / 2
  )).toBeLessThan(1);
  const logoBounds = (await button.locator("svg").boundingBox())!;
  expect(logoBounds.width).toBe(16);
  expect(logoBounds.height).toBe(16);
  return buttonBounds;
}

for (const width of [1440, 390]) {
  for (const connected of [false, true]) {
    test(`SQL Editor Agent toolbar matches the ${connected ? "connected" : "disconnected"} chooser at ${width}px`, async ({ page, provider }, testInfo) => {
      const env = loadTestEnv();
      await page.setViewportSize({ width, height: 900 });
      await page.goto(connected
        ? `${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`
        : `${env.baseURL}/sql-editor/${env.project}`);
      const chooser = connected
        ? page.getByRole("button").filter({ hasText: env.databaseId }).first()
        : page.getByRole("button", { name: "Select a database to start", exact: true });
      const closed = await toolbarAgentGeometry(page, chooser);
      const agent = await openAgent(page);
      await expect(launcher(page)).toHaveAttribute("aria-pressed", "true");
      expect((await toolbarAgentGeometry(page, chooser)).width).toBe(closed.width);
      await agent.getByTitle("Close", { exact: true }).click();
      await expect(agent).toHaveCount(0);
      await expect(launcher(page)).toHaveAttribute("aria-pressed", "false");
      expect((await toolbarAgentGeometry(page, chooser)).width).toBe(closed.width);
      await page.screenshot({ path: testInfo.outputPath("agent-toolbar-aligned.png") });
      expect(provider.calls).toBe(0);
      expect(provider.unexpectedCalls).toBe(0);
    });
  }

  test(`SQL Editor unconfigured Agent toolbar matches the chooser at ${width}px`, async ({ page, provider }, testInfo) => {
    const env = loadTestEnv();
    await page.route(/\/bytebase\.v1\.SettingService\/GetSetting(?:\?|$)/, async route => {
      const request = route.request();
      const settingRequest = isProto(request)
        ? fromBinary(GetSettingRequestSchema, requestBody(request))
        : request.postDataJSON();
      if (settingRequest.name !== "settings/AI") return route.fallback();
      const body = JSON.stringify({ name: "settings/AI", value: { ai: { enabled: false } } });
      await route.fulfill({
        status: 200,
        contentType: isProto(request) ? "application/proto" : "application/json",
        body: isProto(request) ? Buffer.from(toBinary(SettingSchema, fromJsonString(SettingSchema, body))) : body,
      });
    });
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
    const button = launcher(page);
    const chooser = page.getByRole("button", { name: "Select a database to start", exact: true });
    await expect(button).toHaveAttribute("aria-disabled", "true");
    const closed = await toolbarAgentGeometry(page, chooser);
    await button.hover();
    await expect(page.getByText("AI Assistant is not configured.")).toBeVisible();
    expect((await toolbarAgentGeometry(page, chooser)).width).toBe(closed.width);
    await expect(agentWindow(page)).toHaveCount(0);
    await page.screenshot({ path: testInfo.outputPath("agent-toolbar-unconfigured-aligned.png") });
    expect(provider.calls).toBe(0);
    expect(provider.unexpectedCalls).toBe(0);
  });
}

for (const width of [1440, 390]) {
  test(`Project-only SQL Editor opens and restores one Agent at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    await page.setViewportSize({ width, height: 900 });
    provider.respond(answer(undefined, "Project-only answer without a database."));
    await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
    const agent = await openAgent(page);
    await expect(agent).toHaveAttribute(
      "data-agent-presentation",
      width === 1440 ? "sql-editor-docked" : "sql-editor-overlay"
    );
    const context = agent.locator("[data-agent-context-trigger]");
    await expect(context).toBeDisabled();

    const outgoing = page.waitForRequest(agentTurn);
    await send(agent, "Explain what a SQL transaction is.");
    const snapshot = frozenContext(await outgoing);
    expect(snapshot.project).toBe(env.project);
    expect(snapshot.connection).toBeUndefined();
    await expect(agent.getByText("Project-only answer without a database.")).toBeVisible();
    expect(provider.calls).toBe(1);
    const separator = page.getByRole("separator", {
      name: "AI Assistant",
      exact: true,
    });
    let settledWidth: number | undefined;
    if (width === 1440) {
      await expect(separator).toHaveAttribute("aria-orientation", "vertical");
      await separator.press("End");
      const maximum = Number(await separator.getAttribute("aria-valuemax"));
      await expect(separator).toHaveAttribute("aria-valuenow", String(maximum));
      await separator.press("ArrowRight");
      settledWidth = maximum - 16;
      await expect(separator).toHaveAttribute("aria-valuenow", String(settledWidth));
      await expect
        .poll(async () => Math.round((await agent.boundingBox())!.width))
        .toBe(settledWidth);
    } else {
      await expect(separator).toHaveCount(0);
      const chats = agent.getByRole("button", { name: "Chats", exact: true });
      await expect(chats.locator("svg.lucide-menu")).toBeVisible();
      await chats.hover();
      await expect(page.locator("[data-agent-tooltip-content]").getByText("Chats", { exact: true })).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath("editor-agent-mobile-menu.png") });
      await chats.click();
      const rows = agent.locator("[data-agent-mobile-chat-list] [data-agent-chat-row]");
      await expect(rows).toHaveCount(1);
      await rows.getByRole("button", { name: "Explain what a SQL transaction is.", exact: true }).click();
      await expect(agent.getByText("Project-only answer without a database.")).toBeVisible();
      expect(provider.calls).toBe(1);
    }
    const bounds = (await agent.boundingBox())!;
    expect(bounds.x).toBeGreaterThanOrEqual(0);
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(width + 1);
    expect(bounds.y + bounds.height).toBeLessThanOrEqual(901);
    await page.screenshot({ path: testInfo.outputPath(`editor-agent-${width}.png`) });

    await agent.getByTitle("Minimize", { exact: true }).click();
    await expect(agent).toHaveCount(0);
    await expect(separator).toHaveCount(0);
    await page.locator("button[data-agent-window]").click();
    await expect(agent).toHaveCount(1);
    await expect(agent.getByText("Project-only answer without a database.")).toBeVisible();
    if (settledWidth !== undefined) {
      await page.reload();
      await openAgent(page);
      await expect(separator).toHaveAttribute("aria-valuenow", String(settledWidth));
      expect(provider.calls).toBe(1);
    }
  });
}

for (const { entry, connected } of [
  { entry: "manual Send", connected: false },
  { entry: "suggested prompt", connected: false },
  { entry: "manual Send", connected: true },
]) {
  test(`New Chat keeps a separate SQL Editor conversation after ${entry}${connected ? " with a database" : ""}`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const firstPrompt = "Explain SQL comments in chat one.";
    const firstAnswer = "The first owned chat contains only SQL comment guidance.";
    const secondPrompt = entry === "manual Send"
      ? "Explain SQL aliases in chat two."
      : "Help me write a query";
    const secondAnswer = "The second owned chat starts without the first conversation.";
    provider.respond(answer(undefined, firstAnswer));
    provider.respond(answer(undefined, secondAnswer));
    await page.setViewportSize({ width: 1440, height: 900 });
    const verifySeparateChat = async () => {
      const agent = await openAgent(page);
      await page.getByRole("separator", { name: "AI Assistant", exact: true }).press("End");
      await send(agent, firstPrompt);
      await expect(agent.getByText(firstAnswer, { exact: true })).toBeVisible();

      const rail = agent.locator("[data-agent-compact-rail]");
      await rail.getByRole("button", { name: "New Chat", exact: true }).click();
      await expect(agent.getByText(firstAnswer, { exact: true })).toHaveCount(0);
      const outgoing = page.waitForRequest(agentTurn);
      if (entry === "manual Send") {
        await send(agent, secondPrompt);
      } else {
        await agent.getByRole("button", { name: secondPrompt, exact: true }).click();
      }
      const request = await outgoing;
      const snapshot = frozenContext(request);
      expect(snapshot.project).toBe(env.project);
      expect(snapshot.connection?.database).toBe(connected ? env.database : undefined);
      await expect(agent.getByText(secondAnswer, { exact: true })).toBeVisible();
      await page.screenshot({ path: testInfo.outputPath("new-chat-separate-conversation.png") });
      const chat = isProto(request)
        ? fromBinary(AIChatRequestSchema, requestBody(request))
        : fromJsonString(AIChatRequestSchema, requestBody(request).toString());
      const history = chat.messages.map(message => message.content).join("\n");
      expect(history).toContain(secondPrompt);
      expect(history.includes(firstPrompt)).toBe(false);
      expect(history.includes(firstAnswer)).toBe(false);
      await expect(agent.locator("[data-agent-user-message]").getByText(firstPrompt, { exact: true })).toHaveCount(0);
      await expect(agent.getByText(firstAnswer, { exact: true })).toHaveCount(0);

      await rail.getByRole("button", { name: "Chats", exact: true }).click();
      const rows = agent.locator("[data-agent-chat-row]");
      await expect(rows).toHaveCount(2);
      const oldChat = rows.filter({ hasText: firstPrompt });
      await expect(oldChat).toHaveCount(1);
      await expect(rows.filter({ hasText: secondPrompt })).toHaveCount(1);
      await oldChat.getByRole("button", { name: firstPrompt, exact: true }).click();
      await expect(agent.getByText(firstAnswer, { exact: true })).toBeVisible();
      await expect(agent.locator("[data-agent-user-message]").getByText(firstPrompt, { exact: true })).toBeVisible();
      await expect(agent.locator("[data-agent-user-message]").getByText(secondPrompt, { exact: true })).toHaveCount(0);
      await expect(agent.getByText(secondAnswer, { exact: true })).toHaveCount(0);
      expect(provider.calls).toBe(2);
      expect(provider.unexpectedCalls).toBe(0);
    };
    if (connected) {
      await openSavedQuery(page, verifySeparateChat);
    } else {
      await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
      await verifySeparateChat();
    }
  });
}

test("only the marked SQL block can request a native Query, once allowed", async ({
  page,
  provider,
}, testInfo) => {
  const env = loadTestEnv();
  await page.setViewportSize({ width: 1440, height: 900 });
  provider.respond(proposal);
  await openSavedQuery(page, async (editor) => {
    const observed: Request[] = [];
    page.on("request", (request) => {
      if (queryEndpoint.test(request.url())) observed.push(request);
    });
    const agent = await openAgent(page);
    const outgoing = page.waitForRequest(agentTurn);
    await send(agent, "Suggest a harmless query for checking the connection.");
    expect(frozenContext(await outgoing).connection?.database).toBe(env.database);
    const marked = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
    const example = agent.locator("[data-agent-sql-block]").filter({ hasText: exampleSql });
    await expect(example.getByRole("button", { name: "Copy SQL", exact: true })).toBeVisible();
    await expect(example.getByRole("button", { name: /^(Run query|Insert|Replace selection)$/ })).toHaveCount(0);
    await expect(marked.getByRole("button", { name: "Insert", exact: true })).toBeEnabled();
    await marked.getByRole("button", { name: "Run query", exact: true }).click();
    await expect(agent.getByText("Request permission", { exact: true })).toBeVisible();
    expect(observed).toHaveLength(0);
    await expect(agent.locator("[data-agent-pending-preview]")).toContainText(proposedSql);
    const query = page.waitForResponse((response) => queryEndpoint.test(response.url()));
    await agent.getByRole("button", { name: "Allow once", exact: true }).click();
    expect((await query).ok()).toBe(true);
    const row = page
      .locator('[data-row-index="0"]:not([data-agent-window] *)')
      .filter({ hasText: "731" });
    await expect(row).toBeVisible();
    const resultBounds = (await row.boundingBox())!;
    const agentBounds = (await agent.boundingBox())!;
    const tabs = page.locator(".bb-sql-editor-tab-list");
    const tabBounds = (await tabs.boundingBox())!;
    expect(tabBounds.x + tabBounds.width).toBeLessThanOrEqual(agentBounds.x + 1);
    expect(Math.abs(tabBounds.y - agentBounds.y)).toBeLessThanOrEqual(1);
    expect(resultBounds.y + resultBounds.height).toBeLessThanOrEqual(agentBounds.y + agentBounds.height + 1);
    expect(resultBounds.x + resultBounds.width).toBeLessThanOrEqual(agentBounds.x + 1);
    expect(observed).toHaveLength(1);
    const request = observed[0]!;
    const body = requestBody(request);
    const parsed = isProto(request)
      ? fromBinary(QueryRequestSchema, body)
      : fromJsonString(QueryRequestSchema, body.toString());
    expect(parsed).toMatchObject({ name: env.database, statement: proposedSql });
    expect(parsed.limit).toBeGreaterThan(0);
    expect(provider.calls).toBe(1);
    await expect.poll(() => editor.readEditorContent()).toBe(initialSql);
    await page.screenshot({ path: testInfo.outputPath("approved-query-results.png") });
  });
});

for (const repeatsSql of [true, false]) {
  test(`completed Query owns its result and requires fresh rerun approval (${repeatsSql ? "repeated SQL" : "summary only"})`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const summary = "Returned a one-row preview from the selected database.";
    await page.setViewportSize({ width: 1440, height: 900 });
    provider.respond({
      toolCalls: [{
        id: "editor-completion-query",
        name: "call_api",
        arguments: JSON.stringify({
          operationId: "SQLService/Query",
          body: { name: env.database, statement: proposedSql, limit: 1 },
        }),
      }],
      stopReason: "TURN_COMPLETED",
    });
    provider.respond({
      toolCalls: [{
        id: "editor-completion-done",
        name: "done",
        arguments: JSON.stringify({
          text: repeatsSql
            ? [summary, "```sql", proposedSql, "```"].join("\n")
            : summary,
          success: true,
          actions: repeatsSql ? [{ kind: "sql-editor-block", blockIndex: 0 }] : [],
        }),
      }],
      stopReason: "TURN_COMPLETED",
    });

    await openSavedQuery(page, async (editor) => {
      const queries: Request[] = [];
      page.on("request", (request) => {
        if (queryEndpoint.test(request.url())) queries.push(request);
      });
      const agent = await openAgent(page);
      await send(agent, "Run a harmless one-row query against the current database.");
      const allow = agent.getByRole("button", { name: "Allow once", exact: true });
      await expect(allow).toBeEnabled();
      await expect(agent.locator("[data-agent-pending-preview]")).toContainText(proposedSql);
      expect(queries).toHaveLength(0);
      const query = page.waitForResponse((response) => queryEndpoint.test(response.url()));
      await allow.click();
      expect((await query).ok()).toBe(true);

      const finalAnswer = agent.locator("[data-agent-answer]").filter({ hasText: summary });
      await expect(finalAnswer).toBeVisible();
      await page.screenshot({
        path: testInfo.outputPath(`completed-query-${repeatsSql ? "repeated-sql" : "summary-only"}.png`),
      });
      const completed = finalAnswer.locator("[data-agent-completed-query]");
      await expect(completed).toHaveCount(1);
      await expect(completed.locator("[data-agent-query-result]")).toContainText("731");
      await expect(agent.locator("[data-agent-query-result]")).toHaveCount(1);
      await expect(finalAnswer.locator("[data-agent-sql-block]")).toHaveCount(1);
      await expect(finalAnswer.getByRole("button", { name: "Run query", exact: true })).toHaveCount(0);

      const executed = finalAnswer.locator("[data-agent-executed-sql]");
      const details = executed.getByRole("button", { name: "Executed SQL", exact: true });
      await expect(details).toHaveAttribute("aria-expanded", "false");
      await expect(executed.locator("pre")).toBeHidden();
      await expect(executed.getByRole("button", { name: "Run again", exact: true })).toBeEnabled();
      await details.click();
      await expect(executed.locator("pre")).toContainText(proposedSql);
      await details.click();
      await expect(details).toHaveAttribute("aria-expanded", "false");
      await expect.poll(() => editor.readEditorContent()).toBe(initialSql);
      expect(queries).toHaveLength(1);
      expect(provider.calls).toBe(2);
      expect(provider.unexpectedCalls).toBe(0);

      if (repeatsSql) {
        await page.setViewportSize({ width: 390, height: 900 });
        await expect(agent).toHaveAttribute("data-agent-presentation", "sql-editor-overlay");
        await expect(completed.locator("[data-agent-query-result]")).toContainText("731");
        await executed.scrollIntoViewIfNeeded();
        const mobileBounds = (await agent.boundingBox())!;
        expect(mobileBounds.x).toBeGreaterThanOrEqual(0);
        expect(mobileBounds.x + mobileBounds.width).toBeLessThanOrEqual(391);
        expect(mobileBounds.y + mobileBounds.height).toBeLessThanOrEqual(901);
        await page.screenshot({ path: testInfo.outputPath("completed-query-mobile.png") });
        await page.setViewportSize({ width: 1440, height: 900 });
        await expect(agent).toHaveAttribute("data-agent-presentation", "sql-editor-docked");
      }

      await executed.getByRole("button", { name: "Run again", exact: true }).click();
      await expect(allow).toBeEnabled();
      await expect(agent.locator("[data-agent-pending-preview]")).toContainText(proposedSql);
      expect(queries).toHaveLength(1);
      if (repeatsSql) {
        await agent.getByRole("button", { name: "Deny", exact: true }).click();
      } else {
        const rerun = page.waitForResponse((response) => queryEndpoint.test(response.url()));
        await allow.click();
        expect((await rerun).ok()).toBe(true);
        await expect.poll(() => queries.length).toBe(2);
        const request = queries[1]!;
        const body = requestBody(request);
        const parsed = isProto(request)
          ? fromBinary(QueryRequestSchema, body)
          : fromJsonString(QueryRequestSchema, body.toString());
        expect(parsed).toMatchObject({ name: env.database, statement: proposedSql });
      }
      await expect(allow).toBeHidden();
      await expect(agent.getByRole("button", { name: "Send", exact: true })).toBeDisabled();
      expect(queries).toHaveLength(repeatsSql ? 1 : 2);
      expect(provider.calls).toBe(2);

      if (repeatsSql) {
        await page.reload();
        const restoredAgent = await openAgent(page);
        await restoredAgent.getByRole("button", { name: "Continue last chat", exact: true }).click();
        const restoredAnswer = restoredAgent.locator("[data-agent-answer]").filter({ hasText: summary });
        await expect(restoredAnswer.locator("[data-agent-query-result]")).toContainText("731");
        await expect(restoredAgent.locator("[data-agent-query-result]")).toHaveCount(1);
        expect(queries).toHaveLength(1);
        expect(provider.calls).toBe(2);
      }
    });
  });
}

test("Project Viewer cannot execute the marked SQL through one-time Agent approval", async ({
  context,
  page,
  provider,
}) => {
  const env = loadTestEnv();
  const email = `agent-migration-viewer-${Date.now()}@example.com`;
  const password = "agent-migration-test-123!";
  await env.api.login(env.adminEmail, env.adminPassword);
  await env.api.createUser(email, password, "SQL Editor Agent test viewer");
  try {
    await env.api.appendProjectBinding(env.project, "roles/projectViewer", [`user:${email}`]);
    await loginBrowserContext(context, env.baseURL, email, password);
    provider.respond(proposal);
    await page.goto(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    await expect(new SqlEditorPage(page).codeEditor).toBeVisible();
    const sqlRequests: string[] = [];
    page.on("request", (request) => {
      if (/\/bytebase\.v1\.SQLService\/(?:Query|Execute|AdminExecute)(?:\?|$)/.test(request.url())) {
        sqlRequests.push(request.url());
      }
    });
    const agent = await openAgent(page);
    await send(agent, "Propose a sample SQL query for this database.");
    const block = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
    await block.getByRole("button", { name: "Run query", exact: true }).click();
    const allow = agent.getByRole("button", { name: "Allow once", exact: true });
    await expect(allow).toBeVisible();
    expect(sqlRequests).toHaveLength(0);
    const deniedQuery = page.waitForResponse((response) => queryEndpoint.test(response.url()));
    await allow.click();
    const response = await deniedQuery;
    if (response.ok()) {
      const body = await response.body();
      const query = response.headers()["content-type"]?.startsWith("application/proto")
        ? fromBinary(QueryResponseSchema, body)
        : fromJsonString(QueryResponseSchema, body.toString());
      expect(query.results.some(({ detailedError }) => detailedError.case === "permissionDenied")).toBe(true);
      expect(query.results.flatMap(({ rows }) => rows)).toHaveLength(0);
    } else {
      expect(await response.json()).toMatchObject({ code: "permission_denied" });
    }
    await expect(allow).toBeHidden();
    await expect(page.locator('[data-row-index="0"]').filter({ hasText: "731" })).toHaveCount(0);
    expect(sqlRequests).toEqual([response.url()]);
    expect(provider.calls).toBe(1);
  } finally {
    await page.close();
    try {
      const policy = await env.api.getProjectIamPolicy(env.project);
      policy.bindings = policy.bindings.flatMap((binding) => {
        if (!binding.members.includes(`user:${email}`)) return [binding];
        const members = binding.members.filter((member) => member !== `user:${email}`);
        return members.length ? [{ ...binding, members }] : [];
      });
      await env.api.setProjectIamPolicy(env.project, policy);
    } finally {
      await env.api.deleteUser(email);
    }
  }
});

test("an in-flight Agent conversation and draft survive an app route change and return", async ({
  page,
  provider,
}) => {
  const env = loadTestEnv();
  const editorUrl = `${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`;
  const prompt = "Explain the current database connection.";
  const draft = "This unsent follow-up stays in the composer.";
  const release = provider.hold(answer(undefined, "The original turn completed."));
  await page.setViewportSize({ width: 1440, height: 900 });
  try {
    await page.goto(editorUrl);
    const agent = await openAgent(page);
    await expect(agent).toHaveAttribute("data-agent-presentation", "sql-editor-docked");
    const outgoing = page.waitForRequest(agentTurn);
    await send(agent, prompt);
    expect(frozenContext(await outgoing).connection?.database).toBe(env.database);
    const input = agent.locator("textarea");
    const submitted = agent
      .locator("[data-agent-user-message]")
      .getByText(prompt, { exact: true });
    await input.fill(draft);

    const profile = page.locator("header").getByRole("button", {
      name: "D",
      exact: true,
    });
    await profile.click();
    const account = page.getByRole("menuitem").filter({ hasText: env.adminEmail });
    await expect(account).toBeVisible();
    await expect(agent).toHaveCount(0);
    await account.click({ timeout: 5_000 });
    await expect(page).toHaveURL(/\/account(?:\?|$)/);
    await expect(agent).toHaveAttribute("data-agent-presentation", "floating");
    await expect(agent).toHaveCount(1);
    await expect(input).toHaveValue(draft);
    await expect(submitted).toHaveCount(1);

    await page.goBack();
    await expect(page).toHaveURL(/\/sql-editor\//);
    await expect(agent).toHaveAttribute("data-agent-presentation", "sql-editor-docked");
    await expect(agent).toHaveCount(1);
    await expect(input).toHaveValue(draft);
    release();
    await expect(submitted).toHaveCount(1);
    await expect(agent.getByText("The original turn completed.")).toBeVisible();
    await expect(input).toHaveValue(draft);
    expect(provider.calls).toBe(1);
  } finally {
    release();
  }
});

for (const width of [1440, 390]) {
  test(`switching the live database changes only the next Agent turn at ${width}px`, async ({
    page,
    provider,
  }) => {
    const env = loadTestEnv();
    const nextDatabase = env.databaseId === "hr_prod" ? "hr_test" : "hr_prod";
    const release = provider.hold(proposal);
    const presentation = width === 1440 ? "sql-editor-docked" : "sql-editor-overlay";
    const prompt = "Propose a query for the current database.";
    await page.setViewportSize({ width, height: 900 });
    try {
      await openSavedQuery(page, async () => {
        const agent = await openAgent(page);
        await expect(agent).toHaveAttribute("data-agent-presentation", presentation);
        const first = page.waitForRequest(agentTurn);
        await send(agent, prompt);
        expect(frozenContext(await first).connection?.database).toBe(env.database);

        await page.getByRole("button").filter({ hasText: env.databaseId }).first().click({
          timeout: 5_000,
        });
        const chooser = page.getByRole("dialog", { name: "Select database", exact: true });
        await expect(chooser).toBeVisible();
        await expect(agent).toHaveCount(0);
        await chooser.getByText(nextDatabase, { exact: true }).click({
          timeout: 5_000,
        });
        await expect(chooser).toBeHidden();
        await expect(page.getByRole("button").filter({ hasText: nextDatabase }).first()).toBeVisible();
        await expect(agent).toHaveAttribute("data-agent-presentation", presentation);
        await expect(agent).toHaveCount(1);
        await expect(agent.getByText(prompt, { exact: true })).toHaveCount(1);
        release();

        const prior = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
        await expect(prior.getByRole("button", { name: "Copy SQL", exact: true })).toBeVisible();
        await expect(prior.getByRole("button", { name: "Run query", exact: true })).toBeDisabled();
        provider.respond(answer(undefined, "Second database context received."));
        const second = page.waitForRequest(agentTurn);
        await send(agent, "Which database is selected for this turn?");
        expect(frozenContext(await second).connection?.database).toBe(
          `${env.database.replace(/\/databases\/[^/]+$/, "")}/databases/${nextDatabase}`
        );
        await expect(agent.getByText("Second database context received.")).toBeVisible();
        await expect(agent).toHaveCount(1);
        expect(provider.calls).toBe(2);
      });
    } finally {
      release();
    }
  });
}

for (const action of ["Insert", "Replace selection"] as const) {
  test(`${action} preserves Undo and keeps fresh Insert and Run available`, async ({
    page,
    provider,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    provider.respond(proposal);
    await openSavedQuery(page, async (editor) => {
      await editor.codeEditor.click();
      const replace = action === "Replace selection";
      await page.keyboard.press(replace ? "Control+a" : "End");
      const agent = await openAgent(page);
      await send(agent, "Propose a sample SQL query for this editor.");
      const marked = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
      await marked.getByRole("button", { name: action, exact: true }).click();
      await expect
        .poll(() => editor.readEditorContent())
        .toBe(replace ? proposedSql : `${initialSql}\n${proposedSql}`);
      await expect(marked.getByRole("button", { name: "Insert", exact: true })).toBeEnabled();
      await expect(marked.getByRole("button", { name: "Run query", exact: true })).toBeEnabled();
      if (replace) await expect(marked.getByRole("button", { name: "Replace selection", exact: true })).toBeDisabled();
      await editor.codeEditor.first().click();
      await page.keyboard.press("Control+z");
      await expect.poll(() => editor.readEditorContent()).toBe(initialSql);
      expect(provider.calls).toBe(1);
    });
  });
}

for (const decision of ["deny", "database-change", "editor-change"] as const) {
  test(`SQL response approval handles ${decision} without retargeting or replay`, async ({ page, provider }) => {
    const env = loadTestEnv();
    await page.setViewportSize({ width: 1440, height: 900 });
    provider.respond(proposal);
    await openSavedQuery(page, async (editor) => {
      const requests: Request[] = [];
      page.on("request", request => {
        if (/\/bytebase\.v1\.SQLService\/(?:Query|Execute|AdminExecute)(?:\?|$)/.test(request.url())) requests.push(request);
      });
      const agent = await openAgent(page);
      await send(agent, "Propose a sample SQL query for this database.");
      const block = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
      await block.getByRole("button", { name: "Run query", exact: true }).click();
      const allow = agent.getByRole("button", { name: "Allow once", exact: true });
      await expect(allow).toBeEnabled();
      expect(requests).toHaveLength(0);
      if (decision === "deny") {
        await agent.getByRole("button", { name: "Deny", exact: true }).click();
      } else if (decision === "database-change") {
        const nextDatabase = env.databaseId === "hr_prod" ? "hr_test" : "hr_prod";
        await page.getByRole("button").filter({ hasText: env.databaseId }).first().click();
        const chooser = page.getByRole("dialog", { name: "Select database", exact: true });
        await expect(chooser).toBeVisible();
        await chooser.getByText(nextDatabase, { exact: true }).click();
        await expect(chooser).toBeHidden();
        await expect(allow).toBeDisabled();
        await agent.getByRole("button", { name: "Dismiss", exact: true }).click();
      } else {
        const newerSql = `${initialSql} -- newer editor text`;
        await editor.codeEditor.first().click();
        await page.keyboard.press("Control+a");
        await page.keyboard.type(newerSql);
        await expect.poll(() => editor.readEditorContent()).toBe(newerSql);
        await expect(allow).toBeEnabled();
        const response = page.waitForResponse(value => queryEndpoint.test(value.url()));
        await allow.click();
        expect((await response).ok()).toBe(true);
        await expect.poll(() => editor.readEditorContent()).toBe(newerSql);
      }
      await expect(allow).toBeHidden();
      expect(requests).toHaveLength(decision === "editor-change" ? 1 : 0);
      if (requests.length) {
        const request = requests[0]!;
        const body = requestBody(request);
        const parsed = isProto(request) ? fromBinary(QueryRequestSchema, body) : fromJsonString(QueryRequestSchema, body.toString());
        expect(parsed).toMatchObject({ name: env.database, statement: proposedSql });
      }
      expect(provider.calls).toBe(1);
    });
  });
}

test("switching Project captures the new Project without leaking the old database", async ({ page, provider }) => {
  const env = loadTestEnv();
  const title = `Agent migration Project ${Date.now()}`;
  await env.api.login(env.adminEmail, env.adminPassword);
  const project = await env.api.createProject(`agent-migration-${Date.now()}`, title);
  try {
    provider.respond(answer(undefined, "Original Project answer."));
    await page.goto(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    const agent = await openAgent(page);
    const first = page.waitForRequest(agentTurn);
    await send(agent, "Which database is selected?");
    expect(frozenContext(await first).connection?.database).toBe(env.database);
    await expect(agent.getByText("Original Project answer.")).toBeVisible();
    await page.getByRole("button", { name: "Select project" }).first().click();
    const picker = page.getByRole("dialog", { name: "Select project" });
    await picker.getByRole("textbox", { name: "Search" }).fill(title);
    await picker.getByRole("button", { name: title, exact: true }).click();
    await expect(page.getByRole("banner").getByRole("button", { name: "Select project" })).toContainText(title);
    await expect(agent.getByText("Original Project answer.")).toHaveCount(0);
    provider.respond(answer(undefined, "New Project answer without a database."));
    const second = page.waitForRequest(agentTurn);
    await send(agent, "Show databases in this project");
    const snapshot = frozenContext(await second);
    expect(snapshot.project).toBe(project.name);
    expect(snapshot.connection).toBeUndefined();
    await expect(agent.getByText("New Project answer without a database.")).toBeVisible();
    expect(provider.calls).toBe(2);
  } finally {
    await page.close();
    await env.api.deleteProject(project.name);
  }
});

test("live resizing preserves one running Agent and its draft across the dock boundary", async ({ page, provider }, testInfo) => {
  const env = loadTestEnv();
  const prompt = "Explain the current connection while I resize the editor.";
  const draft = "Keep this unsent SQL follow-up.";
  const release = provider.hold(answer(undefined, "The resized conversation completed."));
  await page.setViewportSize({ width: 1600, height: 900 });
  try {
    await page.goto(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    const agent = await openAgent(page);
    const column = page.getByTestId("sql-editor-agent-main-column");
    const outgoing = page.waitForRequest(agentTurn);
    await send(agent, prompt);
    await outgoing;
    const input = agent.locator("textarea");
    await input.fill(draft);
    for (const target of [961, 959, 961]) {
      for (let attempt = 0; attempt < 8; attempt++) {
        const viewport = page.viewportSize()!;
        const width = (await column.boundingBox())!.width;
        if (Math.abs(width - target) < 0.75) break;
        await page.setViewportSize({ width: viewport.width + Math.round(target - width), height: 900 });
        await expect.poll(async () => (await column.boundingBox())!.width).not.toBe(width);
      }
      const width = (await column.boundingBox())!.width;
      expect(Math.abs(width - target)).toBeLessThan(0.75);
      expect(width >= 960).toBe(target >= 960);
      await expect(agent).toHaveAttribute("data-agent-presentation", target >= 960 ? "sql-editor-docked" : "sql-editor-overlay");
      await expect(agent).toHaveCount(1);
      await expect(input).toHaveValue(draft);
      await expect(agent.locator("[data-agent-user-message]").getByText(prompt, { exact: true })).toHaveCount(1);
      await page.screenshot({ path: testInfo.outputPath(`live-resize-${target}.png`) });
    }
    await page.setViewportSize({ width: 390, height: 900 });
    await expect(agent).toHaveAttribute("data-agent-presentation", "sql-editor-overlay");
    await expect(input).toHaveValue(draft);
    const bounds = (await agent.boundingBox())!;
    expect(bounds.x).toBeGreaterThanOrEqual(0);
    expect(bounds.x + bounds.width).toBeLessThanOrEqual(391);
    await page.screenshot({ path: testInfo.outputPath("live-resize-mobile.png") });
    await page.setViewportSize({ width: 1600, height: 900 });
    await expect(agent).toHaveAttribute("data-agent-presentation", "sql-editor-docked");
    await expect(input).toHaveValue(draft);
    release();
    await expect(agent.getByText("The resized conversation completed.")).toBeVisible();
    await expect(input).toHaveValue(draft);
    expect(provider.calls).toBe(1);
  } finally {
    release();
  }
});

test("legacy SQL history continues in the owning project without reconnecting the old database", async ({
  page,
  provider,
}) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const { workspace } = await env.api.getActuatorInfo();
  const key = storageKeyAiConversations(workspace, env.adminEmail);
  const title = "Legacy sample SQL chat";
  const inaccessibleTitle = "Legacy inaccessible SQL chat";
  const legacyPrompt = "Show a sample query";
  const prompt = "Explain SQL aliases.";
  const response = "Only the new SQL Editor conversation is active.";
  const content = ["Historical example", "", "```sql", exampleSql, "```"].join("\n");
  const createdTs = Date.now() - 60_000;
  const source = JSON.stringify({
    version: 1,
    conversations: [{
      id: "legacy-sql-migration-e2e",
      created_ts: createdTs,
      name: title,
      database: env.database,
      instance: env.instance,
      messageList: [
        { id: "legacy-user", created_ts: createdTs, author: "USER", content: legacyPrompt, status: "DONE", error: "" },
        { id: "legacy-answer", created_ts: createdTs + 1, author: "AI", content, status: "DONE", error: "" },
      ],
    }, {
      id: "legacy-sql-inaccessible-e2e",
      created_ts: createdTs,
      name: inaccessibleTitle,
      database: `${env.instance}/databases/agent_migration_missing_database`,
      instance: env.instance,
      messageList: [
        { id: "missing-user", created_ts: createdTs, author: "USER", content: "Unavailable history", status: "DONE", error: "" },
      ],
    }],
  });
  let queries = 0;
  page.on("request", request => { if (queryEndpoint.test(request.url())) queries++; });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${env.baseURL}/landing`);
  await page.evaluate(({ key, source }) => localStorage.setItem(key, source), { key, source });
  provider.respond(answer(undefined, response));
  await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
  const agent = await openAgent(page);
  const outgoing = page.waitForRequest(agentTurn);
  await send(agent, prompt);
  const snapshot = frozenContext(await outgoing);
  expect(snapshot.project).toBe(env.project);
  expect(snapshot.connection).toBeUndefined();
  await expect(agent.getByText(response, { exact: true })).toBeVisible();
  await expect(agent.getByText(legacyPrompt, { exact: true })).toHaveCount(0);
  await expect(agent.getByText("Historical example", { exact: true })).toHaveCount(0);

  const assertImportedHistory = async () => {
    await agent.getByRole("button", { name: "Chats", exact: true }).first().click();
    await expect(agent.getByRole("button", { name: prompt, exact: true })).toHaveCount(1);
    await expect(agent.getByRole("button", { name: prompt, exact: true })).toBeVisible();
    const imported = agent.getByRole("button", { name: title, exact: true });
    await expect(imported).toHaveCount(1);
    await expect(agent.getByRole("button", { name: inaccessibleTitle, exact: true })).toHaveCount(0);
    await imported.click();
    await expect(agent.getByText(legacyPrompt, { exact: true })).toBeVisible();
    await expect(agent.getByText("Historical example", { exact: true })).toBeVisible();
    await expect(agent.locator("textarea")).toBeVisible();
    await expect(agent.getByRole("button", { name: /^(Insert|Run query)$/ })).toHaveCount(0);
    expect(await page.evaluate((key) => localStorage.getItem(key), key)).toBe(source);
  };
  await assertImportedHistory();
  await expect(agent.getByRole("button", { name: "Resend message" })).toHaveCount(0);
  await page.reload();
  await openAgent(page);
  await agent.getByRole("button", { name: "Continue last chat", exact: true }).click();
  await expect(agent.getByText(response, { exact: true })).toBeVisible();
  await assertImportedHistory();

  const followUp = "Explain the historical example.";
  const explanation = "That example returns a constant.";
  provider.respond(answer(undefined, explanation));
  const continuing = page.waitForRequest(agentTurn);
  await send(agent, followUp);
  const request = await continuing;
  expect(frozenContext(request).project).toBe(env.project);
  expect(frozenContext(request).connection).toBeUndefined();
  const body = requestBody(request);
  const chat = isProto(request) ? fromBinary(AIChatRequestSchema, body) : fromJsonString(AIChatRequestSchema, body.toString());
  expect(chat.messages.some(m => m.content.includes(legacyPrompt))).toBe(true);
  expect(chat.messages.some(m => m.content.includes(exampleSql))).toBe(true);
  await expect(agent.getByText(explanation, { exact: true })).toBeVisible();
  await expect(agent.getByText(legacyPrompt, { exact: true })).toBeVisible();

  await page.goto(`${env.baseURL}/landing`);
  await page.getByRole("button", { name: "Agent", exact: true }).click();
  await expect(agent).toBeVisible();
  await assertImportedHistory();
  await page.reload();
  await page.getByRole("button", { name: "Agent", exact: true }).click();
  await expect(agent).toBeVisible();
  await assertImportedHistory();
  await expect(agent.getByText(followUp, { exact: true })).toBeVisible();
  await expect(agent.getByText(explanation, { exact: true })).toBeVisible();
  expect(queries).toBe(0);
  expect(provider.calls).toBe(2);
  expect(provider.unexpectedCalls).toBe(0);
});

test("previously imported SQL chat keeps old SQL passive but enables new proposals in the active editor", async ({ page, provider }, testInfo) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const { workspace } = await env.api.getActuatorInfo();
  const workspaceId = workspace.split("/").at(-1)!;
  const key = `bb-agent-state-v3.${workspaceId.length}:${workspaceId}.${env.adminEmail}`;
  const id = "legacy-sql:retained-shared-transcript-e2e";
  const title = "Retained imported SQL conversation";
  const prompt = "Explain this preserved historical query.";
  const sql = "SELECT 763 AS historical_result;";
  const content = ["Preserved historical SQL.", "", "```sql", sql, "```"].join("\n");
  const createdTs = Date.now() - 60_000;
  const state = {
    currentChatId: id,
    chats: [{
      id, title, context: env.project, workspaceName: workspace,
      createdTs, updatedTs: createdTs + 1, archived: false, status: "idle", totalTokensUsed: 0,
      legacySqlImport: { version: 1, sourceId: "retained-shared-transcript", readOnly: true, instance: env.instance, database: env.database },
    }],
    messagesByChatId: {
      [id]: [
        { id: "retained-user", chatId: id, role: "user", content: prompt, createdTs, metadata: { legacySqlStatus: "DONE" } },
        {
          id: "retained-answer", chatId: id, role: "assistant", content, createdTs: createdTs + 1,
          toolCalls: [{ id: "retained-tool", name: "call_api", arguments: "{}" }],
          metadata: { legacySqlStatus: "DONE", actions: [{ kind: "sql-editor-block", blockIndex: 0 }, { kind: "continue", prompt: "Run the historical query now" }] },
        },
      ],
    },
    pendingAskByChatId: {}, draftsByChatId: {}, queuedUserMessagesByChatId: {},
  };
  let queries = 0;
  page.on("request", request => { if (queryEndpoint.test(request.url())) queries++; });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${env.baseURL}/landing`);
  await page.evaluate(({ key, state }) => localStorage.setItem(key, JSON.stringify(state)), { key, state });
  await page.goto(`${env.baseURL}/sql-editor/${env.project}`);

  const selectImportedChat = async () => {
    const agent = await openAgent(page);
    await agent.getByRole("button", { name: "Chats", exact: true }).first().click();
    await agent.getByRole("button", { name: title, exact: true }).click();
    await expect(agent.locator("[data-agent-user-message]").getByText(prompt, { exact: true })).toBeVisible();
    await expect(agent.locator("[data-agent-answer]").getByText("Preserved historical SQL.", { exact: true })).toBeVisible();
    const block = agent.locator("[data-agent-sql-block]").filter({ hasText: sql });
    await expect(block).toContainText(sql);
    await expect(block.getByRole("button", { name: "Copy SQL", exact: true })).toBeVisible();
    await expect(agent.locator("textarea")).toBeVisible();
    await expect(agent.getByRole("button", { name: /^(Resend message|Retry|Insert|Replace selection|Run query|Run again|Queue)$/ })).toHaveCount(0);
    await expect(agent.locator("[data-agent-follow-up], [data-agent-empty-suggestion]")).toHaveCount(0);
    await expect(agent.getByText("call_api", { exact: true })).toHaveCount(0);
    await expect(agent.getByText("Run the historical query now", { exact: true })).toHaveCount(0);
    return agent;
  };
  await selectImportedChat();
  await page.reload();
  await selectImportedChat();
  provider.respond(proposal);
  await openSavedQuery(page, async () => {
    const agent = await selectImportedChat();
    const outgoing = page.waitForRequest(agentTurn);
    await send(agent, "Suggest a new query for this editor.");
    expect(frozenContext(await outgoing).connection?.database).toBe(env.database);
    const marked = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
    await expect(marked.getByRole("button", { name: "Insert", exact: true })).toBeEnabled();
    await expect(marked.getByRole("button", { name: "Run query", exact: true })).toBeEnabled();
    const historical = agent.locator("[data-agent-sql-block]").filter({ hasText: sql });
    await expect(historical.getByRole("button", { name: "Copy SQL" })).toBeVisible();
    await expect(historical.getByRole("button", { name: /^(Insert|Replace selection|Run query)$/ })).toHaveCount(0);
    await page.screenshot({ path: testInfo.outputPath("continued-imported-chat.png") });
  });
  expect(queries).toBe(0);
  expect(provider.calls).toBe(1);
  expect(provider.unexpectedCalls).toBe(0);
});

test("connected database suggestions remain stable when the Agent is reopened", async ({ page, provider }) => {
  const env = loadTestEnv();
  const requests: Request[] = [];
  page.on("request", request => { if (chatEndpoint.test(request.url())) requests.push(request); });
  await page.goto(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
  const agent = await openAgent(page);
  for (const question of suggestedQuestions) await expect(agent.getByRole("button", { name: question, exact: true })).toBeVisible();
  expect(requests).toHaveLength(1);
  await launcher(page).click();
  await expect(agent).toHaveCount(0);
  await launcher(page).click();
  for (const question of suggestedQuestions) await expect(agent.getByRole("button", { name: question, exact: true })).toBeVisible();
  expect(requests).toHaveLength(1);
  expect(provider.calls).toBe(0);
});

test("queued SQL questions retain their captured database after a connection switch", async ({ page, provider }) => {
  const env = loadTestEnv();
  const nextDatabase = env.databaseId === "hr_prod" ? "hr_test" : "hr_prod";
  const release = provider.hold(answer(undefined, "The original SQL question completed."));
  provider.respond(answer(undefined, "The queued SQL question completed."));
  try {
    await page.goto(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    const agent = await openAgent(page);
    const first = page.waitForRequest(agentTurn);
    await send(agent, "Explain the current database.");
    await first;
    await agent.locator("textarea").fill("Explain another feature of the same database.");
    await agent.getByRole("button", { name: "Queue", exact: true }).click();
    await expect(agent.getByText("1 queued", { exact: true })).toBeVisible();
    await page.getByRole("button").filter({ hasText: env.databaseId }).first().click();
    const chooser = page.getByRole("dialog", { name: "Select database", exact: true });
    await chooser.getByText(nextDatabase, { exact: true }).click();
    await expect(chooser).toBeHidden();
    const queued = page.waitForRequest(agentTurn);
    release();
    expect(frozenContext(await queued).connection?.database).toBe(env.database);
    await expect(agent.getByText("The queued SQL question completed.")).toBeVisible();
    provider.respond(answer(undefined, "The newly selected database is used."));
    const live = page.waitForRequest(agentTurn);
    await send(agent, "Explain the database selected now.");
    expect(frozenContext(await live).connection?.database).toBe(`${env.database.replace(/\/databases\/[^/]+$/, "")}/databases/${nextDatabase}`);
    await expect(agent.getByText("The newly selected database is used.")).toBeVisible();
    expect(provider.calls).toBe(3);
  } finally {
    release();
  }
});

test("Admin mode retains Project help without native SQL response actions", async ({ page, provider }) => {
  const env = loadTestEnv();
  provider.respond(proposal);
  await openSavedQuery(page, async editor => {
    await editor.adminModeButton.click();
    const agent = await openAgent(page);
    const outgoing = page.waitForRequest(agentTurn);
    await send(agent, "Explain this connection without executing any SQL.");
    const snapshot = frozenContext(await outgoing);
    expect(snapshot.project).toBe(env.project);
    expect(snapshot.tab?.mode).toBe("ADMIN");
    const block = agent.locator("[data-agent-sql-block]").filter({ hasText: proposedSql });
    await expect(block.getByRole("button", { name: "Copy SQL", exact: true })).toBeVisible();
    await expect(agent.getByRole("button", { name: /^(Insert|Replace selection|Run query)$/ })).toHaveCount(0);
    expect(provider.calls).toBe(1);
  });
});
