import { fromBinary, fromJsonString } from "@bufbuild/protobuf";
import { expect, test, type Locator, type Page, type Request, type Response } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { ListDatabasesRequestSchema } from "../../../src/types/proto-es/v1/database_service_pb";
import { SavedQuerySchema } from "../../../src/types/proto-es/v1/saved_query_service_pb";
import { loadTestEnv } from "../framework/env";
import { SqlEditorPage } from "./sql-editor.page";

const sqlLabels = enUS["sql-editor"];
const createSavedQueryEndpoint = /\/bytebase\.v1\.SavedQueryService\/CreateSavedQuery(?:\?|$)|\/v1\/projects\/[^/]+\/savedQueries(?:\?|$)/;
const executionEndpoint = /\/bytebase\.v1\.SQLService\/(?:Query|AdminExecute)(?:\?|$)|:(?:query|adminExecute)(?:\?|$)/;

function observeRequests(page: Page) {
  const executions: Request[] = [];
  const creations: Request[] = [];
  const databaseLists: Request[] = [];
  page.on("request", (request) => {
    if (request.method() === "POST" && executionEndpoint.test(request.url())) executions.push(request);
    if (request.method() === "POST" && createSavedQueryEndpoint.test(request.url())) creations.push(request);
    if (/\/bytebase\.v1\.DatabaseService\/ListDatabases(?:\?|$)/.test(request.url())) databaseLists.push(request);
  });
  return { executions, creations, databaseLists };
}

function databaseParent(request: Request) {
  const body = request.postDataBuffer()!;
  return (
    request.headers()["content-type"]?.startsWith("application/proto")
      ? fromBinary(ListDatabasesRequestSchema, body)
      : fromJsonString(ListDatabasesRequestSchema, body.toString())
  ).parent;
}

async function createdQueryName(response: Response) {
  const body = await response.body();
  return (
    response.headers()["content-type"]?.startsWith("application/proto")
      ? fromBinary(SavedQuerySchema, body)
      : fromJsonString(SavedQuerySchema, body.toString())
  ).name;
}

async function openProjectHome(page: Page) {
  const env = loadTestEnv();
  await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
  await expect(page.getByRole("button", { name: sqlLabels.landing["query-database"], exact: true })).toBeEnabled();
  return { env, editor: new SqlEditorPage(page, env.baseURL) };
}

async function startBlankQuery(page: Page, editor: SqlEditorPage) {
  await page.getByRole("button", { name: sqlLabels.landing["query-database"], exact: true }).click();
  const picker = page.getByRole("dialog", { name: enUS.database.select, exact: true });
  await expect(picker).toBeVisible();
  await expect(editor.activeTab()).toBeAttached();
  const tabId = (await editor.activeTab().getAttribute("data-tab-id"))!;
  expect(tabId).toBeTruthy();
  await expect.poll(() => editor.readEditorContent()).toBe("");
  await expect(page.getByRole("button", { name: sqlLabels["select-a-database-to-start"], exact: true, includeHidden: true })).toBeAttached();
  await expect(picker.getByRole("button", { name: "Change project", exact: true })).toHaveCount(0);
  return { picker, tabId };
}

async function selectDatabase(picker: Locator, page: Page, name: string) {
  const database = picker.locator(".tree-node-database").filter({
    has: page.getByText(name, { exact: true }),
  });
  await expect(database).toBeVisible();
  await database.click();
  await expect(picker).toBeHidden();
  await expect(page.locator(".monaco-editor textarea").first()).toBeFocused();
}

test.setTimeout(90_000);

for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 844 }]) {
  test(`Query database creates a blank worksheet before connecting it at ${viewport.width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize(viewport);
    const requests = observeRequests(page);
    const { env, editor } = await openProjectHome(page);
    await expect(page.locator("[data-tab-id]")).toHaveCount(0);

    const { picker, tabId } = await startBlankQuery(page, editor);
    await expect(page.locator("[data-tab-id]")).toHaveCount(1);
    expect(requests.creations).toEqual([]);
    expect(requests.executions).toEqual([]);
    await page.screenshot({ path: testInfo.outputPath("blank-query-picker.png") });

    await selectDatabase(picker, page, env.databaseId);
    await expect(editor.activeTab()).toHaveAttribute("data-tab-id", tabId);
    await expect(page.locator("[data-tab-id]")).toHaveCount(1);
    await expect.poll(() => editor.readEditorContent()).toBe("");
    await expect(editor.runButton).toBeDisabled();
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    expect(requests.databaseLists.length).toBeGreaterThan(0);
    expect(requests.databaseLists.every((request) => databaseParent(request) === env.project)).toBe(true);
    expect(requests.creations).toEqual([]);
    expect(requests.executions).toEqual([]);
    await page.screenshot({ path: testInfo.outputPath("connected-blank-query.png") });
  });

  test(`dismissing the picker keeps an editable blank worksheet and preserves it when starting another at ${viewport.width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize(viewport);
    const requests = observeRequests(page);
    const { env, editor } = await openProjectHome(page);
    let savedQueryName = "";
    let saved: Promise<string> | undefined;
    try {
      const first = await startBlankQuery(page, editor);
      await first.picker.getByRole("button", { name: enUS.common.close, exact: true }).click();
      await expect(first.picker).toBeHidden();
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", first.tabId);
      await expect(page.locator("[data-tab-id]")).toHaveCount(1);
      await expect(page.locator(".monaco-editor textarea").first()).toBeFocused();
      expect(requests.creations).toEqual([]);
      expect(requests.executions).toEqual([]);
      await page.screenshot({ path: testInfo.outputPath("dismissed-blank-query.png") });

      saved = page.waitForResponse((response) => response.request().method() === "POST" && createSavedQueryEndpoint.test(response.url()) && response.ok()).then(createdQueryName);
      const statement = "SELECT 8675309;";
      await page.keyboard.insertText(statement);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
      await page.getByRole("button", { name: enUS.common.home, exact: true }).click();
      const second = await startBlankQuery(page, editor);
      expect(second.tabId).not.toBe(first.tabId);
      await expect(page.locator("[data-tab-id]")).toHaveCount(2);
      await selectDatabase(second.picker, page, env.databaseId);
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", second.tabId);
      await expect.poll(() => editor.readEditorContent()).toBe("");
      await expect(editor.runButton).toBeDisabled();

      await page.locator(`[data-tab-id="${first.tabId}"]`).locator(".body").click();
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", first.tabId);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
      await expect(page.getByRole("button", { name: sqlLabels["select-a-database-to-start"], exact: true })).toBeVisible();
      savedQueryName = await saved;
      await page.getByRole("button", { name: sqlLabels["select-a-database-to-start"], exact: true }).click();
      const picker = page.getByRole("dialog", { name: enUS.database.select, exact: true });
      await selectDatabase(picker, page, env.databaseId);
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", first.tabId);
      await expect(page.locator("[data-tab-id]")).toHaveCount(2);
      await expect.poll(() => editor.readEditorContent()).toBe(statement);
      expect(requests.executions).toEqual([]);
      await page.screenshot({ path: testInfo.outputPath("preserved-draft.png") });
    } finally {
      savedQueryName ||= await saved?.catch(() => "") ?? "";
      await page.close();
      if (savedQueryName) {
        await env.api.login(env.adminEmail, env.adminPassword);
        await env.api.deleteSavedQuery(savedQueryName);
      }
    }
  });
}
