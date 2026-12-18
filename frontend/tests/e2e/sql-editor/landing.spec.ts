import { create, fromBinary, fromJsonString, toBinary, toJsonString, type DescMessage, type MessageShape } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { expect, test, type Browser, type BrowserContext, type Locator, type Page, type Request, type Route, type TestInfo } from "@playwright/test";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import enUS from "../../../src/locales/en-US.json";
import jaJP from "../../../src/locales/ja-JP.json";
import { AccessGrant_Status, AccessGrantSchema, SearchMyAccessGrantsRequestSchema, SearchMyAccessGrantsResponseSchema, type AccessGrant, type SearchMyAccessGrantsRequest } from "../../../src/types/proto-es/v1/access_grant_service_pb";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import { AIChatMessageRole, AIChatRequestSchema, AIChatResponseSchema, type AIChatRequest } from "../../../src/types/proto-es/v1/ai_service_pb";
import { ListDatabasesRequestSchema } from "../../../src/types/proto-es/v1/database_service_pb";
import { GetIssueRequestSchema, IssueSchema } from "../../../src/types/proto-es/v1/issue_service_pb";
import { BatchGetProjectsResponseSchema, ProjectSchema, SearchProjectsRequestSchema, SearchProjectsResponseSchema } from "../../../src/types/proto-es/v1/project_service_pb";
import { SearchQueryHistoriesRequestSchema } from "../../../src/types/proto-es/v1/query_history_service_pb";
import { GetSettingRequestSchema, SettingSchema } from "../../../src/types/proto-es/v1/setting_service_pb";
import { PlanType, SubscriptionSchema } from "../../../src/types/proto-es/v1/subscription_service_pb";
import { WorkspaceSchema } from "../../../src/types/proto-es/v1/workspace_service_pb";
import { storageKeyRecentProjects, storageKeySqlEditorCurrentTab, storageKeySqlEditorLastProject, storageKeySqlEditorTabs, workspaceCacheScope } from "../../../src/utils/storage-keys";
import { BytebaseApiClient } from "../framework/api-client";
import { loadTestEnv } from "../framework/env";
import { signInBrowserAs } from "../framework/sign-in";
import { SqlEditorPage } from "./sql-editor.page";

test.setTimeout(120_000);

let env: ReturnType<typeof loadTestEnv>;
let ownerApi: BytebaseApiClient;
let authDirectory = "";
let ownerAuth = "";
let readerAuth = "";
let readerRole = "";
let emptyProject = "";
let projectTitle = "";
const users: string[] = [];
const savedQueries: { name: string; title: string; statement: string }[] = [];
const statements = [
  "SELECT 93001 AS landing_history;",
  "SELECT 93002 AS landing_history;",
  "SELECT 93003 AS landing_history;",
];

test.use({
  storageState: async ({}, use) => {
    await use(ownerAuth);
  },
});

test.beforeAll(async ({ browser }) => {
  env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  projectTitle = String((await env.api.getProject(env.project)).title);
  authDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "bytebase-sql-landing-"));
  ownerAuth = path.join(authDirectory, "owner.json");
  readerAuth = path.join(authDirectory, "reader.json");
  const stamp = Date.now();
  const password = "12345678";
  const ownerEmail = `sql-landing-owner-${stamp}@example.com`;
  const readerEmail = `sql-landing-reader-${stamp}@example.com`;

  await env.api.createUser(ownerEmail, password, "SQL landing owner");
  users.push(ownerEmail);
  await env.api.appendProjectBinding(env.project, "roles/projectOwner", [`user:${ownerEmail}`]);
  ownerApi = new BytebaseApiClient({
    baseURL: env.baseURL,
    credentials: { email: ownerEmail, password },
  });
  await ownerApi.login(ownerEmail, password);

  for (const [index, statement] of statements.entries()) {
    const title = `Landing saved query ${index + 1} with a deliberately long title for narrow screens`;
    const query = await ownerApi.createSavedQuery(env.project, title, env.database, statement);
    savedQueries.push({ ...query, title, statement });
    await ownerApi.query(env.database, statement);
  }
  // Query histories have no delete API; the disposable server owns their cleanup.
  await expect.poll(async () => {
    const response = await ownerApi.searchQueryHistories(env.project, 'type == "QUERY"');
    return response.queryHistories?.map((history) => history.statement) ?? [];
  }, { timeout: 30_000 }).toEqual(expect.arrayContaining(statements));

  const project = await env.api.createProject(`sql-landing-empty-${stamp}`, "SQL landing empty project");
  emptyProject = project.name;
  await env.api.appendProjectBinding(emptyProject, "roles/projectOwner", [`user:${ownerEmail}`]);

  const role = await env.api.createRole(`sql-landing-reader-${stamp}`, "SQL landing metadata reader", [
    "bb.projects.get",
    "bb.projects.getIamPolicy",
    "bb.databases.list",
    "bb.databases.get",
    "bb.instances.get",
  ]);
  readerRole = role.name;
  await env.api.createUser(readerEmail, password, "SQL landing metadata reader");
  users.push(readerEmail);
  await env.api.appendProjectBinding(env.project, readerRole, [`user:${readerEmail}`]);
  await signInBrowserAs(browser, env.baseURL, ownerEmail, password, ownerAuth);
  await signInBrowserAs(browser, env.baseURL, readerEmail, password, readerAuth);
});

test.afterAll(async () => {
  if (!env) return;
  for (const query of savedQueries) await ownerApi.deleteSavedQuery(query.name);
  const principals = new Set(users.map((email) => `user:${email}`));
  for (const project of [env.project, emptyProject].filter(Boolean)) {
    const policy = await env.api.getProjectIamPolicy(project);
    policy.bindings = policy.bindings.flatMap((binding) => {
      const members = binding.members.filter((member) => !principals.has(member));
      return !members.length && members.length !== binding.members.length
        ? []
        : [{ ...binding, members }];
    });
    await env.api.setProjectIamPolicy(project, policy);
  }
  if (emptyProject) await env.api.deleteProject(emptyProject);
  if (readerRole) await env.api.deleteRole(readerRole);
  for (const email of users) await env.api.deleteUser(email);
  if (authDirectory) fs.rmSync(authDirectory, { recursive: true, force: true });
});

function historySection(page: Page) {
  return page.getByRole("region", { name: "Recent queries", exact: true });
}

function databaseSection(page: Page) {
  return page.getByRole("region", { name: "Databases", exact: true });
}

function accessGrantSection(page: Page) {
  return page.getByRole("region", { name: "My access grants", exact: true });
}

function projectHeading(page: Page, project = env.project) {
  const title = project === emptyProject ? "SQL landing empty project" : projectTitle;
  return page.getByRole("heading", { level: 1, name: title, exact: true });
}

function landingHeader(page: Page) {
  return page.locator("header").filter({ has: projectHeading(page) });
}

function workspaceLanding(page: Page) {
  return page.getByRole("region", { name: "SQL Editor", exact: true });
}

function projectDirectory(page: Page) {
  return page.getByRole("region", { name: "Projects", exact: true });
}

async function openHome(page: Page, project = env.project) {
  await gotoSqlEditor(page, `/sql-editor/${project}`);
  await expect(projectHeading(page, project)).toBeVisible();
  await expect(page.getByText(project, { exact: true })).toBeVisible();
}

async function gotoSqlEditor(page: Page, pathname = "/sql-editor") {
  const bootstrap = page.waitForResponse((response) =>
    /\/bytebase\.v1\.ActuatorService\/GetActuatorInfo(?:\?|$)/.test(response.url())
  );
  await page.goto(`${env.baseURL}${pathname}`);
  await (await bootstrap).finished();
}

async function captureLanding(page: Page, testInfo: TestInfo, name: string) {
  const screenshot = testInfo.outputPath(name);
  await page.screenshot({ path: screenshot, fullPage: true, animations: "disabled" });
  const artifactDirectory = process.env.BYTEBASE_SQL_LANDING_ARTIFACT_DIR;
  if (artifactDirectory) {
    fs.mkdirSync(artifactDirectory, { recursive: true });
    fs.copyFileSync(screenshot, path.join(artifactDirectory, name));
  }
}

function observeLandingDataRequests(page: Page) {
  const requests: string[] = [];
  page.on("request", (request) => {
    const pathname = new URL(request.url()).pathname;
    if (
      /\/bytebase\.v1\.(?:DatabaseService\/(?:ListDatabases|GetDatabase|BatchGetDatabases|GetDatabaseMetadata)|QueryHistoryService\/SearchQueryHistories|SavedQueryService\/(?:SearchSavedQueries|GetSavedQuery)|AccessGrantService\/(?:SearchMyAccessGrants|ListAccessGrants))$/.test(pathname) ||
      /\/(?:databases(?:\/[^/]+)?|queryHistories:search|savedQueries(?::search|\/[^/]+)|accessGrants(?::search)?)$/.test(pathname)
    ) requests.push(request.url());
  });
  return requests;
}

function observeDatabaseDiscoveryRequests(page: Page) {
  const requests: Request[] = [];
  page.on("request", (request) => {
    const pathname = new URL(request.url()).pathname;
    if (
      pathname.endsWith("/bytebase.v1.DatabaseService/ListDatabases") ||
      (request.method() === "GET" && pathname.endsWith("/databases"))
    ) requests.push(request);
  });
  return requests;
}

function databaseDiscoveryInput(request: Request) {
  if (request.method() === "POST") return decodeRequest(request, ListDatabasesRequestSchema);
  const url = new URL(request.url());
  return create(ListDatabasesRequestSchema, {
    parent: url.pathname.replace(/^\/v1\//, "").replace(/\/databases$/, ""),
    pageSize: Number(url.searchParams.get("pageSize")),
    pageToken: url.searchParams.get("pageToken") ?? "",
  });
}

function historySearchRequest(request: Request) {
  if (request.method() === "POST") return decodeRequest(request, SearchQueryHistoriesRequestSchema);
  const url = new URL(request.url());
  return create(SearchQueryHistoriesRequestSchema, {
    parent: url.pathname.replace(/^\/v1\//, "").replace(/\/queryHistories:search$/, ""),
    filter: url.searchParams.get("filter") ?? "",
    pageSize: Number(url.searchParams.get("pageSize")),
    pageToken: url.searchParams.get("pageToken") ?? "",
  });
}

function projectSearchRequest(request: Request) {
  if (request.method() === "POST") return decodeRequest(request, SearchProjectsRequestSchema);
  const url = new URL(request.url());
  return create(SearchProjectsRequestSchema, {
    filter: url.searchParams.get("filter") ?? "",
    pageSize: Number(url.searchParams.get("pageSize")),
    pageToken: url.searchParams.get("pageToken") ?? "",
  });
}

async function freshWorkspaceContext(browser: Browser, width: number, authentication = ownerAuth) {
  const storageState: Awaited<ReturnType<BrowserContext["storageState"]>> = JSON.parse(fs.readFileSync(authentication, "utf8"));
  const context = await browser.newContext({
    storageState: { cookies: storageState.cookies, origins: [] },
    viewport: { width, height: 844 },
  });
  await context.addInitScript(() => {
    localStorage.setItem("bb.release", JSON.stringify({
      ignoreRemindModalTillNextRelease: true,
      nextCheckTs: Date.now() + 86_400_000,
    }));
  });
  return context;
}

async function stubWorkspaceTitle(page: Page) {
  const workspace = { name: "", title: "SQL landing Workspace" };
  await page.route(/\/bytebase\.v1\.WorkspaceService\/GetWorkspace(?:\?|$)/, async (route) => {
    const response = await route.fetch();
    const body = await response.body();
    const value = response.headers()["content-type"]?.includes("application/proto")
      ? fromBinary(WorkspaceSchema, body)
      : fromJsonString(WorkspaceSchema, body.toString());
    workspace.name = value.name;
    value.title = workspace.title;
    await fulfillMessage(route, WorkspaceSchema, value);
  });
  return workspace;
}

async function stubLandingAccessGrants(page: Page, { jit = true, licensed = true, email = users[0] } = {}) {
  const fixture = {
    requests: [] as SearchMyAccessGrantsRequest[],
    projectGrantLists: [] as string[],
    fail: false,
    revokeOnRefresh: false,
    active: create(AccessGrantSchema, {
      name: `${env.project}/accessGrants/landing-active`,
      creator: `users/${email}`,
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT 96001 AS landing_grant;",
      createTime: timestampFromMs(Date.now() - 60_000),
      unmask: true,
      export: true,
      targets: [env.database],
      expiration: { case: "expireTime", value: timestampFromMs(Date.now() + 3_600_000) },
    }),
    pending: create(AccessGrantSchema, {
      name: `${env.project}/accessGrants/landing-pending`,
      creator: `users/${email}`,
      status: AccessGrant_Status.PENDING,
      issue: `${env.project}/issues/96002`,
      query: "SELECT 96002 AS landing_pending_grant;",
      createTime: timestampFromMs(Date.now() - 30_000),
      targets: [env.database],
    }),
  };
  page.on("request", (request) => {
    if (new URL(request.url()).pathname.endsWith("/bytebase.v1.AccessGrantService/ListAccessGrants")) fixture.projectGrantLists.push(request.url());
  });
  await page.route(/\/bytebase\.v1\.ProjectService\/GetProject(?:\?|$)/, async (route) => {
    const response = await route.fetch();
    const body = await response.body();
    const project = response.headers()["content-type"]?.includes("application/proto")
      ? fromBinary(ProjectSchema, body)
      : fromJsonString(ProjectSchema, body.toString());
    if (project.name === env.project) project.allowJustInTimeAccess = jit;
    await fulfillMessage(route, ProjectSchema, project);
  });
  await page.route(/\/bytebase\.v1\.ProjectService\/SearchProjects(?:\?|$)/, async (route) => {
    const response = await route.fetch();
    const body = await response.body();
    const projects = response.headers()["content-type"]?.includes("application/proto")
      ? fromBinary(SearchProjectsResponseSchema, body)
      : fromJsonString(SearchProjectsResponseSchema, body.toString());
    for (const project of projects.projects) if (project.name === env.project) project.allowJustInTimeAccess = jit;
    await fulfillMessage(route, SearchProjectsResponseSchema, projects);
  });
  // Database hydration refreshes cached owning Projects through this method.
  await page.route(/\/bytebase\.v1\.ProjectService\/BatchGetProjects(?:\?|$)/, async (route) => {
    const response = await route.fetch();
    const body = await response.body();
    const projects = response.headers()["content-type"]?.includes("application/proto")
      ? fromBinary(BatchGetProjectsResponseSchema, body)
      : fromJsonString(BatchGetProjectsResponseSchema, body.toString());
    for (const project of projects.projects) if (project.name === env.project) project.allowJustInTimeAccess = jit;
    await fulfillMessage(route, BatchGetProjectsResponseSchema, projects);
  });
  if (!licensed) await page.route(/\/bytebase\.v1\.SubscriptionService\/GetSubscription(?:\?|$)/, async (route) => {
    await fulfillMessage(route, SubscriptionSchema, create(SubscriptionSchema, { plan: PlanType.FREE }));
  });
  await page.route(/\/bytebase\.v1\.IssueService\/GetIssue(?:\?|$)/, async (route) => {
    const request = decodeRequest(route.request(), GetIssueRequestSchema);
    if (request.name !== fixture.pending.issue) return route.continue();
    await fulfillMessage(route, IssueSchema, create(IssueSchema, {
      name: fixture.pending.issue,
      title: "SQL landing pending access request",
      creator: `users/${email}`,
    }));
  });
  await page.route(/\/bytebase\.v1\.AccessGrantService\/SearchMyAccessGrants(?:\?|$)/, async (route) => {
    const request = decodeRequest(route.request(), SearchMyAccessGrantsRequestSchema);
    fixture.requests.push(request);
    if (fixture.fail) return route.abort("failed");
    const grants: AccessGrant[] = request.filter.includes("name ==")
      ? [{ ...fixture.active, status: fixture.revokeOnRefresh ? AccessGrant_Status.REVOKED : AccessGrant_Status.ACTIVE }]
      : [fixture.active, fixture.pending];
    await fulfillMessage(route, SearchMyAccessGrantsResponseSchema, create(SearchMyAccessGrantsResponseSchema, {
      accessGrants: request.parent === env.project ? grants : [],
    }));
  });
  return fixture;
}

function observeExecutionRequests(page: Page) {
  const executions: string[] = [];
  const observe = (request: Request) => {
    const pathname = new URL(request.url()).pathname;
    if (request.method() === "POST" && (
      pathname.endsWith("/bytebase.v1.SQLService/Query") ||
      pathname.endsWith("/bytebase.v1.SQLService/AdminExecute") ||
      /:(query|adminExecute)$/.test(pathname)
    )) executions.push(request.url());
  };
  page.on("request", observe);
  return executions;
}

function decodeRequest<T extends DescMessage>(request: Request, schema: T) {
  const body = request.postDataBuffer()!;
  return request.headers()["content-type"]?.includes("application/proto")
    ? fromBinary(schema, body)
    : fromJsonString(schema, body.toString());
}

async function fulfillMessage<T extends DescMessage>(route: Route, schema: T, message: MessageShape<T>) {
  const binary = route.request().headers()["content-type"]?.includes("application/proto");
  await route.fulfill({
    contentType: binary ? "application/proto" : "application/json",
    body: binary ? Buffer.from(toBinary(schema, message)) : toJsonString(schema, message),
  });
}

async function stubLandingAgent(page: Page, { saas = true, enabled = true } = {}) {
  const requests: AIChatRequest[] = [];
  const answer = "SQL landing fixture completed without executing SQL.";
  // Preserve the real bootstrap, changing only the readiness fields needed by
  // the release frontend. Every provider request is trapped below.
  await page.route(/\/bytebase\.v1\.ActuatorService\/GetActuatorInfo(?:\?|$)/, async (route) => {
    const response = await route.fetch();
    const body = await response.body();
    const info = response.headers()["content-type"]?.includes("application/proto")
      ? fromBinary(ActuatorInfoSchema, body)
      : fromJsonString(ActuatorInfoSchema, body.toString());
    info.saas = saas;
    info.aiEnabled = enabled;
    await fulfillMessage(route, ActuatorInfoSchema, info);
  });
  await page.route(/\/bytebase\.v1\.SettingService\/GetSetting(?:\?|$)/, async (route) => {
    if (decodeRequest(route.request(), GetSettingRequestSchema).name !== "settings/AI") return route.continue();
    await fulfillMessage(route, SettingSchema, create(SettingSchema, {
      name: "settings/AI",
      value: { value: { case: "ai", value: { enabled } } },
    }));
  });
  await page.route(/\/(?:bytebase\.v1\.AIService\/Chat|v1\/ai\/chat)(?:\?|$)/, async (route) => {
    requests.push(decodeRequest(route.request(), AIChatRequestSchema));
    await fulfillMessage(route, AIChatResponseSchema, fromJsonString(AIChatResponseSchema, JSON.stringify({
      toolCalls: [{
        id: "sql-landing-done",
        name: "done",
        arguments: JSON.stringify({ text: answer, success: true, actions: [] }),
      }],
      stopReason: "TURN_COMPLETED",
    })));
  });
  return { requests, answer };
}

function sqlComposer(page: Page) {
  return page.locator("[data-agent-composer]").filter({
    has: page.getByRole("textbox", { name: "Ask about SQL", exact: true }),
  });
}

async function expectFullBleedProjectTable(picker: Locator) {
  const table = picker.getByRole("table");
  await expect(table.getByRole("button").first()).toBeVisible();
  const inner = await picker.evaluate((element) => {
    const rect = element.getBoundingClientRect();
    return { left: rect.left + element.clientLeft, right: rect.left + element.clientLeft + element.clientWidth };
  });
  const geometry = await table.evaluate((element) => {
    const rect = element.getBoundingClientRect();
    const scroller = element.parentElement!;
    const scrollRect = scroller.getBoundingClientRect();
    return {
      tableLeft: rect.left,
      tableRight: rect.right,
      scrollerLeft: scrollRect.left,
      scrollerRight: scrollRect.right,
      contentLeft: scrollRect.left + scroller.clientLeft,
      contentRight: scrollRect.left + scroller.clientLeft + scroller.clientWidth,
    };
  });
  expect(Math.abs(geometry.scrollerLeft - inner.left), "project table scroller reaches the popup left edge").toBeLessThanOrEqual(1);
  expect(Math.abs(geometry.scrollerRight - inner.right), "project table scroller reaches the popup right edge").toBeLessThanOrEqual(1);
  expect(Math.abs(geometry.tableLeft - geometry.contentLeft), "project table fills the scroller left edge").toBeLessThanOrEqual(1);
  expect(Math.abs(geometry.tableRight - geometry.contentRight), "project table fills the scroller before its scrollbar").toBeLessThanOrEqual(1);
  const cells = await table.locator("th,td").evaluateAll((elements) => elements.flatMap((element) => {
    const rect = element.getBoundingClientRect();
    if (!rect.width || !rect.height || !element.textContent?.trim()) return [];
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    let text = walker.nextNode();
    while (text && !text.textContent?.trim()) text = walker.nextNode();
    if (!text) return [];
    const range = document.createRange();
    range.selectNodeContents(text);
    const style = getComputedStyle(element);
    return [{
      label: element.textContent.trim(),
      tag: element.tagName,
      paddingStart: Number.parseFloat(style.paddingInlineStart),
      paddingEnd: Number.parseFloat(style.paddingInlineEnd),
      textInset: range.getBoundingClientRect().left - rect.left,
    }];
  }));
  expect(cells.some((cell) => cell.tag === "TH")).toBe(true);
  expect(cells.some((cell) => cell.tag === "TD")).toBe(true);
  for (const cell of cells) {
    expect(cell.paddingStart, `${cell.label} inline start padding`).toBe(16);
    expect(cell.paddingEnd, `${cell.label} inline end padding`).toBe(16);
    expect(Math.abs(cell.textInset - 16), `${cell.label} rendered text inset`).toBeLessThanOrEqual(1);
  }
}

async function expectControlsToFit(region: Locator, width: number, skipTable = false) {
  const controls = await region.locator("a,button").evaluateAll((elements, skipTable) => elements
    .filter((element) => !skipTable || !element.closest("table"))
    .map((element) => {
      const { left, right, top, bottom, width, height } = element.getBoundingClientRect();
      return { label: element.getAttribute("aria-label") || element.textContent, left, right, top, bottom, width, height };
    })
    .filter((rect) => rect.width > 0 && rect.height > 0), skipTable);
  for (const [index, control] of controls.entries()) {
    expect(control.left, `${control.label} left edge`).toBeGreaterThanOrEqual(0);
    expect(control.right, `${control.label} right edge`).toBeLessThanOrEqual(width);
    for (const other of controls.slice(index + 1)) {
      const overlapWidth = Math.min(control.right, other.right) - Math.max(control.left, other.left);
      const overlapHeight = Math.min(control.bottom, other.bottom) - Math.max(control.top, other.top);
      expect(overlapWidth > 1 && overlapHeight > 1, `${control.label} overlaps ${other.label}`).toBe(false);
    }
  }
}

async function expectGrantTableLocalScroll(page: Page, width: number) {
  const grants = accessGrantSection(page);
  const table = grants.getByRole("table");
  const scroller = table.locator("..");
  await expect(table.getByRole("columnheader")).toHaveText([
    "Status", "Creator", "Databases", "Statement", "Expiration", "Created", "",
  ]);
  await expect(table.getByRole("button", { name: "More", exact: true })).toHaveCount(0);
  const creator = table.getByRole("columnheader", { name: "Creator", exact: true });
  await expect(creator.locator("svg")).toHaveCount(0);
  const geometry = await scroller.evaluate((element) => {
    const box = element.getBoundingClientRect();
    return { left: box.left, right: box.right, clientWidth: element.clientWidth, scrollWidth: element.scrollWidth, overflowX: getComputedStyle(element).overflowX };
  });
  expect(geometry.left).toBeGreaterThanOrEqual(0);
  expect(geometry.right).toBeLessThanOrEqual(width);
  expect(geometry.overflowX).toBe("auto");
  expect(geometry.scrollWidth).toBeGreaterThanOrEqual(geometry.clientWidth);
  if (width <= 1024) expect(geometry.scrollWidth).toBeGreaterThan(geometry.clientWidth);
  for (const row of await table.locator("tbody").getByRole("row").all()) {
    const cell = row.getByRole("cell").last();
    for (const action of await cell.locator("a,button").all()) {
      await action.scrollIntoViewIfNeeded();
      await expect(action).toBeInViewport();
      const bounds = await action.evaluate((element) => {
        const action = element.getBoundingClientRect();
        const cell = element.closest("td")!.getBoundingClientRect();
        return { action: { left: action.left, right: action.right, top: action.top, bottom: action.bottom }, cell: { left: cell.left, right: cell.right, top: cell.top, bottom: cell.bottom } };
      });
      expect(bounds.action.left).toBeGreaterThanOrEqual(bounds.cell.left);
      expect(bounds.action.right).toBeLessThanOrEqual(bounds.cell.right);
      expect(bounds.action.top).toBeGreaterThanOrEqual(bounds.cell.top);
      expect(bounds.action.bottom).toBeLessThanOrEqual(bounds.cell.bottom);
    }
  }
  await expectControlsToFit(grants, width, true);
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  expect(await page.evaluate(() => document.documentElement.scrollLeft)).toBe(0);
  await scroller.evaluate((element) => { element.scrollLeft = 0; });
}

async function expectQueryStripAligned(page: Page) {
  const controls = [
    page.getByRole("button", { name: "Home", exact: true }),
    page.locator("[data-tab-id]").first().locator(".body"),
    page.getByRole("button", { name: "Add", exact: true }),
  ];
  const boxes = await Promise.all(controls.map(async (control) => {
    await expect(control).toBeVisible();
    return (await control.boundingBox())!;
  }));
  for (const box of boxes.slice(1)) {
    expect(Math.abs(box.y - boxes[0].y)).toBeLessThanOrEqual(1);
    expect(Math.abs(box.y + box.height - boxes[0].y - boxes[0].height)).toBeLessThanOrEqual(1);
  }
}

function workspaceBreadcrumb(page: Page, title: string) {
  if ((page.viewportSize()?.width ?? 1280) < 768)
    return page.getByRole("banner").getByRole("button", { name: "Workspace", exact: true });
  return page.getByRole("banner").getByRole("button").filter({
    has: page.getByText(title, { exact: true }),
  });
}

async function chooseOwnedProject(page: Page) {
  const directory = projectDirectory(page);
  await directory.getByRole("tab", { name: "All", exact: true }).click();
  await directory.getByRole("textbox", { name: "Search", exact: true }).fill(env.project.replace(/^projects\//, ""));
  const project = directory.getByRole("tabpanel", { name: "All", exact: true }).getByRole("button", { name: projectTitle, exact: true });
  await expect(project).toBeVisible();
  await project.focus();
  await page.keyboard.press("Enter");
}

for (const width of [320, 390, 1280]) {
  test(`compact SQL Agent composer keeps SQL starters and fits the landing at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    const provider = await stubLandingAgent(page);
    const executions = observeExecutionRequests(page);
    await openHome(page);
    const composer = sqlComposer(page);
    const input = composer.getByRole("textbox", { name: "Ask about SQL", exact: true });
    await expect(composer).toBeVisible();
    await expect(composer).toHaveCount(1);
    await expect(input).toHaveAttribute("rows", "1");
    await expect(composer).toContainText(`Context: ${projectTitle}`);
    await expect(composer.getByRole("button", { name: "Show databases in this project", exact: true })).toBeEnabled();
    await expect(composer.getByRole("button", { name: "Send", exact: true })).toBeDisabled();
    await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "What can I do next?", exact: true })).toHaveCount(0);
    const composerBox = (await composer.boundingBox())!;
    const headerBox = (await landingHeader(page).boundingBox())!;
    const databasesBox = (await databaseSection(page).boundingBox())!;
    expect(composerBox.x).toBeGreaterThanOrEqual(0);
    expect(composerBox.x + composerBox.width).toBeLessThanOrEqual(width);
    expect(composerBox.y).toBeGreaterThanOrEqual(headerBox.y + headerBox.height);
    expect(composerBox.y + composerBox.height).toBeLessThanOrEqual(databasesBox.y);
    expect(composerBox.height).toBeLessThanOrEqual(180);
    await expectControlsToFit(composer, width);
    await composer.getByRole("button", { name: "More suggestions", exact: true }).click();
    const suggestions = page.getByRole("menu", { name: "Suggestions", exact: true });
    await expect(suggestions.getByRole("menuitem", { name: "Show my recent queries in this project", exact: true })).toBeVisible();
    await expect(suggestions.getByRole("menuitem", { name: "Help me fix a SQL error", exact: true })).toHaveCount(0);
    await expect(suggestions.getByRole("menuitem")).toHaveCount(1);
    await expect(suggestions.getByText("What needs my attention in this project?", { exact: true })).toHaveCount(0);
    await expectControlsToFit(suggestions, width);
    await page.keyboard.press("Escape");
    await expect(suggestions).not.toBeVisible();
    await page.mouse.move(0, 0);
    await input.focus();
    await expect(page.getByRole("tooltip")).toHaveCount(0);
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await captureLanding(page, testInfo, `sql-landing-agent-${width}.png`);
    expect(provider.requests).toEqual([]);
    expect(executions).toEqual([]);
  });
}

test("the native SQL Agent entry returns on an active tab and the composer returns on Home", async ({ page }) => {
  const provider = await stubLandingAgent(page);
  const executions = observeExecutionRequests(page);
  const editor = new SqlEditorPage(page, env.baseURL);
  await openHome(page);
  await expect(sqlComposer(page)).toBeVisible();
  await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toHaveCount(0);
  await historySection(page).getByRole("list").getByText(statements[2], { exact: true }).click();
  await expect(editor.codeEditor).toBeVisible();
  await expect(sqlComposer(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Home", exact: true }).click();
  await expect(projectHeading(page)).toBeVisible();
  await expect(sqlComposer(page)).toBeVisible();
  await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toHaveCount(0);
  expect(provider.requests).toEqual([]);
  expect(executions).toEqual([]);
});

for (const source of ["custom prompt", "databases starter", "recent queries starter"] as const) {
  test(`${source} opens the existing Agent with project-only SQL context and does not execute SQL`, async ({ page }) => {
    const provider = await stubLandingAgent(page);
    const executions = observeExecutionRequests(page);
    await openHome(page);
    const composer = sqlComposer(page);
    await expect(composer).toBeVisible();
    const label = source === "databases starter"
      ? "Show databases in this project"
      : "Show my recent queries in this project";
    const prompt = "Explain how to write a SQL aggregate without choosing a database.";
    if (source === "custom prompt") {
      await composer.getByRole("textbox", { name: "Ask about SQL", exact: true }).fill(prompt);
      await composer.getByRole("button", { name: "Send", exact: true }).click();
    } else {
      if (source === "recent queries starter") {
        await composer.getByRole("button", { name: "More suggestions", exact: true }).click();
        await page.getByRole("menuitem", { name: label, exact: true }).click();
      } else await composer.getByRole("button", { name: label, exact: true }).click();
    }
    const agent = page.locator("[data-agent-window]");
    await expect(agent).toBeVisible();
    await expect(agent).toHaveCount(1);
    const conversation = agent.getByTestId("agent-chat-main");
    if (source === "custom prompt") await expect(conversation.getByText(prompt, { exact: true })).toBeVisible();
    await expect(conversation.getByText(provider.answer, { exact: true })).toBeVisible();
    await expect.poll(() => provider.requests.length).toBe(1);
    const request = provider.requests[0];
    const systemPrompt = request.messages.find((message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_SYSTEM)?.content ?? "";
    expect(systemPrompt).toContain("Page: SQL Editor");
    expect(systemPrompt).toContain(`Chat context: ${env.project}`);
    expect(systemPrompt).toContain("No database is connected.");
    const frozen = systemPrompt.split("\n").find((line) => line.startsWith("- Frozen SQL Editor context for this turn"));
    expect(frozen).toBeDefined();
    expect(JSON.parse(frozen!.slice(frozen!.indexOf("{")))).toEqual({ project: env.project });
    const submitted = request.messages.find((message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER)?.content ?? "";
    if (source === "custom prompt") expect(submitted).toContain(prompt);
    else {
      expect(submitted).not.toBe(label);
      expect(submitted).toContain(env.project);
      expect(submitted).toContain(source === "databases starter" ? "DatabaseService.SearchDatabases" : "QueryHistoryService.SearchQueryHistories");
      expect(submitted).toContain("pageSize 20");
      expect(submitted).toContain("no pageToken");
      expect(submitted).toContain("Read only the first page");
      expect(submitted).toMatch(/(?:Do not run|Never rerun) SQL/);
    }
    expect(request.toolDefinitions.map((tool) => tool.name)).toEqual(expect.arrayContaining(["search_api", "call_api"]));
    expect(systemPrompt).not.toContain("This is a read-only request.");
    expect(executions).toEqual([]);
  });
}

for (const { name, saas, enabled } of [
  { name: "self-hosted release", saas: false, enabled: true },
  { name: "AI-disabled workspace", saas: true, enabled: false },
]) {
  test(`${name} keeps the fallback Agent entry instead of a landing composer`, async ({ page }) => {
    const provider = await stubLandingAgent(page, { saas, enabled });
    await openHome(page);
    await expect(sqlComposer(page)).toHaveCount(0);
    await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toBeVisible();
    await expect(databaseSection(page)).toBeVisible();
    await expect(historySection(page)).toBeVisible();
    expect(provider.requests).toEqual([]);
  });
}

for (const width of [320, 390, 768, 1280]) {
  test(`project databases and recent queries fit without duplicate saved queries at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    const databaseRequests = observeDatabaseDiscoveryRequests(page);
    await openHome(page);
    await expect(new SqlEditorPage(page, env.baseURL).runButton).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toHaveCount(0);
    if (width < 800) {
      const banner = (await page.getByRole("banner").boundingBox())!;
      const landing = (await page.getByRole("region", { name: projectTitle, exact: true }).boundingBox())!;
      expect(Math.abs(landing.y - banner.y - banner.height), "empty navigation row separates the project landing from its banner").toBeLessThanOrEqual(1);
    }
    const header = landingHeader(page);
    const selectDatabase = header.getByRole("button", { name: "Query database", exact: true });
    const savedShortcut = header.getByRole("button", { name: "Open saved query", exact: true });
    await expect(selectDatabase).toBeEnabled();
    await expect(page.getByRole("region", { name: "My saved queries", exact: true })).toHaveCount(0);
    if (width < 800) {
      await expect(savedShortcut).toBeEnabled();
    } else {
      await expect(savedShortcut).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Saved queries", exact: true })).toBeVisible();
      await expect(page.getByPlaceholder("Search saved queries", { exact: true })).toBeVisible();
      await expect(page.getByTestId("saved-query-tree").getByText(savedQueries[0].title, { exact: true }).first()).toBeVisible();
    }
    await expect(databaseSection(page).getByRole("list").getByRole("button").first()).toBeEnabled();
    expect(await databaseSection(page).getByRole("list").getByRole("button").count()).toBeLessThanOrEqual(5);
    const instance = await env.api.getInstance(env.instance);
    const instanceTitle = "title" in instance ? String(instance.title) : "";
    expect(instanceTitle.length).toBeGreaterThan(env.databaseId.length * 2);
    const databaseRow = databaseSection(page).getByRole("button", { name: env.database, exact: true });
    const databaseLabel = databaseRow.getByText(env.databaseId, { exact: true });
    const instanceLabel = databaseRow.getByText(instanceTitle, { exact: true });
    await expect(databaseLabel).toBeVisible();
    await expect(instanceLabel).toBeVisible();
    const databaseLabelSize = await databaseLabel.locator("..").evaluate((element) => ({
      clientWidth: element.clientWidth,
      scrollWidth: element.scrollWidth,
    }));
    expect(databaseLabelSize.clientWidth).toBeGreaterThan(0);
    expect(databaseLabelSize.scrollWidth, "short database name is truncated by instance context").toBeLessThanOrEqual(databaseLabelSize.clientWidth);
    const databaseLabelBox = await databaseLabel.boundingBox();
    const instanceLabelBox = await instanceLabel.boundingBox();
    expect(databaseLabelBox).not.toBeNull();
    expect(instanceLabelBox).not.toBeNull();
    expect(instanceLabelBox!.y, "instance context overlaps the primary database name").toBeGreaterThanOrEqual(databaseLabelBox!.y + databaseLabelBox!.height - 1);
    expect(databaseRequests).toHaveLength(1);
    const discovery = databaseRequests[0];
    if (discovery.method() === "POST") {
      const body = discovery.postDataBuffer()!;
      const request = discovery.headers()["content-type"]?.includes("application/proto")
        ? fromBinary(ListDatabasesRequestSchema, body)
        : fromJsonString(ListDatabasesRequestSchema, body.toString());
      expect(request).toMatchObject({ parent: env.project, pageSize: 5 });
    } else {
      const url = new URL(discovery.url());
      expect(url.pathname).toBe(`/v1/${env.project}/databases`);
      expect(url.searchParams.get("pageSize")).toBe("5");
    }
    await expect(historySection(page).getByRole("list").getByRole("button")).toHaveCount(3);
    const databases = await databaseSection(page).boundingBox();
    const history = await historySection(page).boundingBox();
    expect(databases).not.toBeNull();
    expect(history).not.toBeNull();
    if (width >= 1280) {
      expect(Math.abs(databases!.y - history!.y)).toBeLessThanOrEqual(1);
      expect(databases!.x + databases!.width).toBeLessThanOrEqual(history!.x);
    } else {
      expect(databases!.y + databases!.height).toBeLessThanOrEqual(history!.y);
      expect(Math.abs(databases!.width - history!.width)).toBeLessThanOrEqual(1);
    }
    for (const region of [header, databaseSection(page), historySection(page)]) await expectControlsToFit(region, width);
    const moreHistory = historySection(page).getByRole("button", { name: "View history", exact: true });
    await moreHistory.scrollIntoViewIfNeeded();
    await expect(moreHistory).toBeInViewport();
    await selectDatabase.scrollIntoViewIfNeeded();
    await expect(selectDatabase).toBeInViewport();
    await captureLanding(page, testInfo, `sql-landing-${width}.png`);
  });
}

for (const [openerName, placeholder] of [
  ["Open saved query", "Search saved queries"],
  ["View history", "Search by statement"],
] as const) {
  test(`mobile ${openerName} opens its sidebar and returns focus to its opener`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openHome(page);
    await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toHaveCount(0);
    const opener = page.getByRole("button", { name: openerName, exact: true });
    await expect(opener).toBeEnabled();
    await opener.click();
    const navigation = page.getByRole("dialog", { name: "Navigation", exact: true });
    await expect(navigation).toBeVisible();
    const search = navigation.getByPlaceholder(placeholder, { exact: true });
    await expect(search).toBeVisible();
    await search.focus();
    await page.keyboard.press("Escape");
    await expect(navigation).not.toBeVisible();
    await expect(opener).toBeFocused();
  });
}

for (const width of [320, 390, 1280]) {
  test(`history search stays single-line and normalizes pasted SQL before filtering and clearing at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    const searches: Request[] = [];
    const executions = observeExecutionRequests(page);
    page.on("request", (request) => {
      if (/\/(?:bytebase\.v1\.QueryHistoryService\/SearchQueryHistories|queryHistories:search)$/.test(new URL(request.url()).pathname)) searches.push(request);
    });
    await openHome(page);
    await historySection(page).getByRole("button", { name: "View history", exact: true }).click();
    const search = page.getByPlaceholder("Search by statement", { exact: true });
    const rows = page.locator("[data-history-row]");
    await expect(search).toBeVisible();
    await expect(search).toHaveJSProperty("tagName", "INPUT");
    await expect(rows).toHaveCount(3);
    await page.waitForLoadState("networkidle");
    const initialBox = (await search.boundingBox())!;
    expect(initialBox.height).toBe(28);
    const initialRequestCount = searches.length;
    await search.fill("9300");
    await search.press("ControlOrMeta+a");
    await search.evaluate((element, text) => {
      const clipboardData = new DataTransfer();
      clipboardData.setData("text/plain", text);
      element.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }));
    }, "SELECT\n93002 AS\r\nlanding_history;");
    await expect(search).toHaveValue(statements[1]);
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toContainText(statements[1]);
    const filteredRequests = searches.slice(initialRequestCount).map(historySearchRequest);
    expect(filteredRequests).toHaveLength(1);
    expect(filteredRequests[0]).toMatchObject({ parent: env.project, pageSize: 5, pageToken: "" });
    expect(filteredRequests[0].filter).toContain(`statement.contains(${JSON.stringify(statements[1])})`);

    const clear = page.getByRole("button", { name: "Clear", exact: true });
    await expect(clear).toBeVisible();
    const longSearch = `${statements[1]} /* ${"landing history search ".repeat(12)}*/`;
    const longSearchResponse = page.waitForResponse((response) =>
      /\/(?:bytebase\.v1\.QueryHistoryService\/SearchQueryHistories|queryHistories:search)$/.test(new URL(response.url()).pathname) &&
      historySearchRequest(response.request()).filter.includes(JSON.stringify(longSearch))
    );
    await search.fill(longSearch);
    await (await longSearchResponse).finished();
    await expect(rows).toHaveCount(0);
    await expect(page.getByText("No history found", { exact: true })).toBeVisible();
    const geometry = await search.evaluate((element) => {
      const input = element.getBoundingClientRect();
      const icon = element.parentElement!.querySelector("svg")!.getBoundingClientRect();
      const style = getComputedStyle(element);
      return {
        input: { left: input.left, right: input.right, top: input.top, bottom: input.bottom, height: input.height },
        icon: { left: icon.left, right: icon.right, top: icon.top, bottom: icon.bottom },
        paddingLeft: Number.parseFloat(style.paddingLeft),
        paddingRight: Number.parseFloat(style.paddingRight),
      };
    });
    const clearBox = (await clear.boundingBox())!;
    expect(geometry.input.height).toBe(initialBox.height);
    expect(geometry.input.left).toBeGreaterThanOrEqual(0);
    expect(geometry.input.right).toBeLessThanOrEqual(width);
    expect(geometry.icon.left).toBeGreaterThanOrEqual(geometry.input.left);
    expect(geometry.icon.right).toBeLessThanOrEqual(geometry.input.left + geometry.paddingLeft);
    expect(geometry.icon.top).toBeGreaterThanOrEqual(geometry.input.top);
    expect(geometry.icon.bottom).toBeLessThanOrEqual(geometry.input.bottom);
    expect(clearBox.x).toBeGreaterThanOrEqual(geometry.input.right - geometry.paddingRight);
    expect(clearBox.x + clearBox.width).toBeLessThanOrEqual(geometry.input.right);
    expect(clearBox.y).toBeGreaterThanOrEqual(geometry.input.top);
    expect(clearBox.y + clearBox.height).toBeLessThanOrEqual(geometry.input.bottom);
    expect(geometry.icon.right).toBeLessThanOrEqual(clearBox.x);
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await captureLanding(page, testInfo, `sql-history-search-${width}.png`);

    const requestsBeforeClear = searches.length;
    await clear.click();
    await expect(search).toHaveValue("");
    await expect(clear).toHaveCount(0);
    await expect(rows).toHaveCount(3);
    for (const statement of statements) await expect(rows.filter({ hasText: statement })).toHaveCount(1);
    const clearRequests = searches.slice(requestsBeforeClear).map(historySearchRequest);
    expect(clearRequests).toHaveLength(1);
    expect(clearRequests[0]).toMatchObject({ parent: env.project, pageSize: 5, pageToken: "" });
    expect(clearRequests[0].filter).not.toContain("statement.contains");
    const requestsBeforePendingClear = searches.length;
    await search.fill("discard this pending filter");
    await clear.click();
    await expect(search).toHaveValue("");
    await expect(search).toBeFocused();
    await expect(rows).toHaveCount(3);
    await page.waitForLoadState("networkidle");
    expect(searches).toHaveLength(requestsBeforePendingClear);
    await captureLanding(page, testInfo, `sql-history-search-empty-${width}.png`);
    expect(executions).toEqual([]);
  });
}

test("opening and resuming a saved query preserves unsaved SQL without execution", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 844 });
  const executions = observeExecutionRequests(page);
  const editor = new SqlEditorPage(page, env.baseURL);
  await openHome(page);
  await page.getByRole("button", { name: "Saved queries", exact: true }).click();
  const savedQuery = page.getByTestId("saved-query-tree").getByText(savedQueries[0].title, { exact: true }).first();
  await savedQuery.click();
  await expect(editor.codeEditor).toBeVisible();
  await expect(editor.runButton).toHaveCount(1);
  await expect.poll(() => editor.readEditorContent()).toContain(savedQueries[0].statement);
  const tabId = await editor.activeTab().getAttribute("data-tab-id");

  // Keep the backend baseline unchanged so reopening must retain the local draft.
  await page.route(/\/bytebase\.v1\.SavedQueryService\/UpdateSavedQuery$|\/savedQueries\/[^/?]+(?:\?.*)?$/, async (route) => {
    if (route.request().method() === "POST" || route.request().method() === "PATCH") await route.abort("failed");
    else await route.continue();
  });
  const draft = "SELECT 94001 AS unsaved_landing_draft;";
  await editor.codeEditor.click();
  await page.keyboard.press("Control+a");
  await page.keyboard.insertText(draft);
  await expect.poll(() => editor.readEditorContent()).toContain(draft);
  await page.getByRole("button", { name: "Home", exact: true }).click();
  await expect(projectHeading(page)).toBeVisible();
  await savedQuery.click();
  await expect(editor.codeEditor).toBeVisible();
  await expect(editor.runButton).toHaveCount(1);
  await expect.poll(() => editor.readEditorContent()).toContain(draft);
  await expect(editor.activeTab()).toHaveAttribute("data-tab-id", tabId!);
  expect(await editor.tabCount()).toBe(1);
  expect(executions).toEqual([]);
});

test("opening recent history creates a fresh draft without executing or replacing another tab", async ({ page }) => {
  const executions = observeExecutionRequests(page);
  const editor = new SqlEditorPage(page, env.baseURL);
  // Leave this draft local so autosave cannot add untracked preview fixtures.
  await page.route(/\/bytebase\.v1\.SavedQueryService\/CreateSavedQuery$|\/v1\/projects\/[^/]+\/savedQueries$/, (route) => route.abort("failed"));
  await openHome(page);
  await databaseSection(page).getByRole("button", { name: env.database, exact: true }).click();
  await expect(editor.codeEditor).toBeVisible();
  const originalTab = await editor.activeTab().getAttribute("data-tab-id");
  await page.getByRole("button", { name: "Home", exact: true }).click();
  await expect(projectHeading(page)).toBeVisible();
  await historySection(page).getByRole("list").getByText(statements[2], { exact: true }).click();
  await expect(editor.codeEditor).toBeVisible();
  await expect.poll(() => editor.readEditorContent()).toContain(statements[2]);
  await expect(editor.runButton).toHaveCount(1);
  await expect(editor.runButton).toBeDisabled();
  expect(await editor.tabCount()).toBe(2);
  const original = page.locator(`[data-tab-id="${originalTab}"]`);
  await expect(original).toBeVisible();
  await original.click();
  await expect.poll(() => editor.readEditorContent()).toBe("");
  expect(executions).toEqual([]);
});

for (const width of [390, 1280]) {
  test(`database quick picks open a fresh connected blank draft and preserve dirty SQL at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    const executions = observeExecutionRequests(page);
    const editor = new SqlEditorPage(page, env.baseURL);
    await page.route(/\/bytebase\.v1\.SavedQueryService\/CreateSavedQuery$|\/v1\/projects\/[^/]+\/savedQueries$/, (route) => route.abort("failed"));
    await openHome(page);
    await databaseSection(page).getByRole("button", { name: env.database, exact: true }).click();
    await expect(editor.codeEditor).toBeVisible();
    const navigation = page.getByRole("button", { name: "Open mobile sidebar", exact: true });
    if (width < 800) await expect(navigation).toBeVisible();
    else await expect(navigation).toHaveCount(0);
    const originalTab = await editor.activeTab().getAttribute("data-tab-id");
    const draft = "SELECT 95001 AS untouched_database_quick_pick_draft;";
    await editor.codeEditor.click();
    await page.keyboard.insertText(draft);
    await expect.poll(async () => (await editor.readEditorContent()).replace(/\s+/g, " ").trim()).toBe(draft.replace(/\s+/g, " ").trim());
    await page.getByRole("button", { name: "Home", exact: true }).click();
    await expect(projectHeading(page)).toBeVisible();
    await expect(navigation).toHaveCount(0);
    await expect(page.locator(`[data-tab-id="${originalTab}"]`)).toBeVisible();
    await expectQueryStripAligned(page);

    const database = databaseSection(page).getByRole("button", { name: env.database, exact: true });
    await expect(database).toBeEnabled();
    await database.click();
    await expect(editor.codeEditor).toBeVisible();
    if (width < 800) await expect(navigation).toBeVisible();
    await expect.poll(() => editor.readEditorContent()).toBe("");
    await expect(editor.runButton).toBeDisabled();
    await expect(editor.activeTab()).not.toHaveAttribute("data-tab-id", originalTab!);
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    expect(await editor.tabCount()).toBe(2);
    await page.locator(`[data-tab-id="${originalTab}"]`).click();
    await expect.poll(async () => (await editor.readEditorContent()).replace(/\s+/g, " ").trim()).toBe(draft.replace(/\s+/g, " ").trim());
    await expect(editor.activeTab()).toHaveAttribute("data-tab-id", originalTab!);
    await expectQueryStripAligned(page);
    expect(executions).toEqual([]);
  });
}

for (const width of [320, 390, 1280]) {
  test(`a fresh SQL Workspace shows a searchable Projects directory without data fanout at ${width}px`, async ({ browser }, testInfo) => {
    const context = await freshWorkspaceContext(browser, width);
    try {
      const page = await context.newPage();
      const workspace = await stubWorkspaceTitle(page);
      const provider = await stubLandingAgent(page);
      const dataRequests = observeLandingDataRequests(page);
      const executions = observeExecutionRequests(page);
      const projectSearches: Request[] = [];
      page.on("request", (request) => {
        if (new URL(request.url()).pathname.endsWith("/bytebase.v1.ProjectService/SearchProjects")) projectSearches.push(request);
      });
      await gotoSqlEditor(page);
      await page.waitForLoadState("networkidle");
      const landing = workspaceLanding(page);
      await expect(landing).toBeVisible();
      const semanticHeading = landing.getByRole("heading", { level: 1, name: "SQL Editor", exact: true });
      await expect(semanticHeading).toHaveCount(1);
      const semanticHeadingBox = (await semanticHeading.boundingBox())!;
      expect(semanticHeadingBox.width).toBeLessThanOrEqual(1);
      expect(semanticHeadingBox.height).toBeLessThanOrEqual(1);
      await expect(landing.getByRole("heading", { level: 1, name: workspace.title, exact: true })).toHaveCount(0);
      await expect(landing.getByText("Workspace", { exact: true })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
      const chooser = projectDirectory(page);
      await expect(chooser.getByRole("heading", { name: "Projects", exact: true })).toBeVisible();
      await expect(page).toHaveURL(`${env.baseURL}/sql-editor`);
      const search = chooser.getByRole("textbox", { name: "Search", exact: true });
      await expect(search).toBeVisible();
      await expect(chooser.getByRole("tab", { name: "Recent", exact: true })).toBeVisible();
      await expect(chooser.getByRole("tab", { name: "All", exact: true })).toHaveAttribute("aria-selected", "true");
      await expect(chooser.getByRole("table")).toBeVisible();
      await expect(chooser.getByRole("columnheader", { name: "Name", exact: true })).toBeVisible();
      const idColumn = chooser.getByRole("columnheader", { name: "ID", exact: true });
      if (width === 1280) await expect(idColumn).toBeVisible();
      else await expect(idColumn).not.toBeVisible();
      await expect(chooser.getByRole("button", { name: "SQL landing empty project", exact: true })).toBeVisible();
      await expect(chooser.getByRole("combobox")).toBeVisible();
      await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toHaveCount(0);
      await expect(page.getByPlaceholder("Search saved queries", { exact: true })).not.toBeVisible();
      await expectControlsToFit(chooser, width);
      const searchBox = await search.boundingBox();
      expect(searchBox).not.toBeNull();
      expect(searchBox!.x).toBeGreaterThanOrEqual(0);
      expect(searchBox!.x + searchBox!.width).toBeLessThanOrEqual(width);
      await expect(page.getByRole("dialog")).toHaveCount(0);
      await expect(databaseSection(page)).toHaveCount(0);
      await expect(historySection(page)).toHaveCount(0);
      const directoryHeader = chooser.locator("header");
      await expect(page.getByRole("button", { name: "Query database", exact: true })).toHaveCount(0);
      await expect(page.getByRole("button", { name: /^New project$/i })).toHaveCount(0);
      await expect(sqlComposer(page)).toBeVisible();
      await expect(sqlComposer(page).getByText(workspace.title, { exact: true })).toBeVisible();
      await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toHaveCount(0);
      await expectControlsToFit(sqlComposer(page), width);
      const composerBox = (await sqlComposer(page).boundingBox())!;
      const directoryBox = (await chooser.boundingBox())!;
      const titleBox = (await directoryHeader.getByRole("heading", { name: "Projects", exact: true }).boundingBox())!;
      expect(composerBox.y + composerBox.height).toBeLessThanOrEqual(directoryBox.y);
      expect(titleBox.y + titleBox.height).toBeLessThanOrEqual(searchBox!.y);
      const tableBox = (await chooser.getByRole("table").boundingBox())!;
      expect(searchBox!.y + searchBox!.height).toBeLessThanOrEqual(tableBox.y);
      expect(Math.abs(tableBox.x - titleBox.x), "embedded picker aligns with the Projects heading").toBeLessThanOrEqual(1);
      expect(Math.abs(tableBox.x - directoryBox.x), "embedded picker has no extra left inset").toBeLessThanOrEqual(1);
      expect(Math.abs(tableBox.x + tableBox.width - directoryBox.x - directoryBox.width), "embedded picker uses the full section width").toBeLessThanOrEqual(1);
      expect(tableBox.x).toBeGreaterThanOrEqual(0);
      expect(tableBox.x + tableBox.width).toBeLessThanOrEqual(width);
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
      expect(provider.requests).toEqual([]);
      expect(dataRequests).toEqual([]);
      await captureLanding(page, testInfo, `sql-landing-no-project-${width}.png`);

      await search.fill(env.project.replace(/^projects\//, ""));
      const project = chooser.getByRole("button", { name: projectTitle, exact: true });
      await expect(project).toBeVisible();
      await expect(chooser.getByRole("button", { name: "SQL landing empty project", exact: true })).toHaveCount(0);
      const searches = projectSearches.map(projectSearchRequest);
      const pageSize = Number(await chooser.getByRole("combobox").innerText());
      expect(searches.some((request) => request.filter.includes(env.project.replace(/^projects\//, "")) && request.pageSize === pageSize && request.pageToken === "")).toBe(true);
      expect(dataRequests).toEqual([]);
      if (width === 1280) {
        await project.focus();
        await expect(project).toBeFocused();
        await page.keyboard.press("Enter");
      } else {
        await project.click();
      }
      await expect(projectHeading(page)).toBeVisible();
      await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
      await expect(page.getByText(env.project, { exact: true })).toBeVisible();
      await expect(databaseSection(page).getByRole("list").getByRole("button").first()).toBeVisible();
      await expect(historySection(page)).toBeVisible();
      await expect(sqlComposer(page)).toBeVisible();
      const recentKey = storageKeyRecentProjects(workspaceCacheScope(true, workspace.name), users[0]);
      await expect.poll(() => page.evaluate((key) => JSON.parse(localStorage.getItem(key) ?? "[]"), recentKey)).toContain(env.project);
      await page.getByRole("button", { name: "Select project", exact: true }).click();
      const picker = page.getByRole("dialog").filter({ has: page.getByRole("tab", { name: "All", exact: true }) });
      const back = picker.getByRole("button", { name: "Back to workspace", exact: true });
      await expect(back).toBeVisible();
      await expect(picker.getByRole("tab", { name: "Recent", exact: true })).toHaveAttribute("aria-selected", "true");
      const backBox = (await back.boundingBox())!;
      const pickerBox = (await picker.boundingBox())!;
      const toolbarBox = (await picker.getByRole("tablist").boundingBox())!;
      expect(backBox.x - pickerBox.x, "Back to workspace outer inset").toBeGreaterThanOrEqual(12);
      expect(Math.abs(backBox.x - toolbarBox.x), "Back to workspace shares the toolbar inset").toBeLessThanOrEqual(1);
      await expectFullBleedProjectTable(picker);
      expect(provider.requests).toEqual([]);
      expect(executions).toEqual([]);
    } finally {
      await context.close();
    }
  });
}

for (const width of [320, 1280]) {
  for (const { name, saas, enabled } of [
    { name: "self-hosted", saas: false, enabled: true },
    { name: "AI-disabled", saas: true, enabled: false },
  ]) {
    test(`${name} Workspace keeps the fallback Agent action inside Projects without an empty tab strip at ${width}px`, async ({ browser }, testInfo) => {
      const context = await freshWorkspaceContext(browser, width, path.join(__dirname, "../../../.auth/state.json"));
      try {
        const page = await context.newPage();
        await stubWorkspaceTitle(page);
        const provider = await stubLandingAgent(page, { saas, enabled });
        const dataRequests = observeLandingDataRequests(page);
        await gotoSqlEditor(page);
        await expect(workspaceLanding(page)).toBeVisible();
        const directory = projectDirectory(page);
        await expect(directory.getByRole("button", { name: enUS.agent.self, exact: true })).toBeVisible();
        await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toHaveCount(1);
        await expect(page.getByRole("button", { name: "Query database", exact: true })).toHaveCount(0);
        await expect(page.getByRole("button", { name: /^New project$/i })).toHaveCount(0);
        await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
        await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
        await expect(page.locator("[data-tab-id]")).toHaveCount(0);
        await expect(sqlComposer(page)).toHaveCount(0);
        await expectControlsToFit(directory, width);
        await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
        await captureLanding(page, testInfo, `sql-workspace-${name.toLowerCase()}-${width}.png`);
        expect(dataRequests).toEqual([]);
        expect(provider.requests).toEqual([]);
      } finally {
        await context.close();
      }
    });
  }
}

test("Workspace picker defaults to usable Recent projects and searches All when Recent has no match", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 1280);
  try {
    const recentKey = storageKeyRecentProjects(workspaceCacheScope(false, ""), users[0]);
    await context.addInitScript(({ key, project }) => {
      localStorage.setItem(key, JSON.stringify([project]));
    }, { key: recentKey, project: emptyProject });
    const page = await context.newPage();
    await stubWorkspaceTitle(page);
    await stubLandingAgent(page, { saas: false, enabled: false });
    const dataRequests = observeLandingDataRequests(page);
    await gotoSqlEditor(page);
    const chooser = projectDirectory(page);
    const recent = chooser.getByRole("tab", { name: "Recent", exact: true });
    const all = chooser.getByRole("tab", { name: "All", exact: true });
    const recentPanel = chooser.getByRole("tabpanel", { name: "Recent", exact: true });
    const allPanel = chooser.getByRole("tabpanel", { name: "All", exact: true });
    const savedRecent = recentPanel.getByRole("button", { name: "SQL landing empty project", exact: true });
    const otherProject = allPanel.getByRole("button", { name: projectTitle, exact: true });
    await expect(recent).toHaveAttribute("aria-selected", "true");
    await expect(savedRecent).toBeVisible();
    await expect(recentPanel.getByRole("button", { name: projectTitle, exact: true })).toHaveCount(0);
    await expect(recentPanel.getByRole("combobox")).toHaveCount(0);

    await all.click();
    await expect(all).toHaveAttribute("aria-selected", "true");
    await expect(otherProject).toBeVisible();
    await expect(allPanel.getByRole("button", { name: "SQL landing empty project", exact: true })).toBeVisible();
    await all.focus();
    await page.keyboard.press("ArrowLeft");
    await expect(recent).toBeFocused();
    await expect(all).toHaveAttribute("aria-selected", "true");
    await page.keyboard.press("Enter");
    await expect(recent).toHaveAttribute("aria-selected", "true");
    await expect(savedRecent).toBeVisible();
    await expect(recentPanel.getByRole("button", { name: projectTitle, exact: true })).toHaveCount(0);
    const search = chooser.getByRole("textbox", { name: "Search", exact: true });
    await search.fill(env.project.replace(/^projects\//, ""));
    await expect(all).toHaveAttribute("aria-selected", "true");
    await expect(otherProject).toBeVisible();
    await expect(allPanel.getByRole("button", { name: "SQL landing empty project", exact: true })).toHaveCount(0);
    await expect(search).toHaveValue(env.project.replace(/^projects\//, ""));
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor`);
    expect(dataRequests).toEqual([]);
  } finally {
    await context.close();
  }
});

for (const { width, height, administrator } of [
  { width: 320, height: 844, administrator: true },
  { width: 320, height: 568, administrator: true },
  { width: 390, height: 844, administrator: true },
  { width: 1280, height: 844, administrator: true },
  { width: 1280, height: 844, administrator: false },
]) {
  test(`header picker keeps creation permission separate from Workspace at ${width}px${height === 568 ? " with a 568px viewport" : ""} as ${administrator ? "admin" : "project owner"}`, async ({ browser }, testInfo) => {
    const context = await freshWorkspaceContext(browser, width, administrator ? path.join(__dirname, "../../../.auth/state.json") : ownerAuth);
    const shortViewportProjects: { name: string; title: string }[] = [];
    const shortViewportPrefix = `sql-landing-short-header-${Date.now()}`;
    try {
      if (height === 568) {
        for (let index = 0; index < 6; index++) {
          const title = `Short SQL header picker ${index + 1}`;
          const project = await env.api.createProject(`${shortViewportPrefix}-${index}`, title);
          shortViewportProjects.push({ ...project, title });
        }
      }
      const page = await context.newPage();
      await page.setViewportSize({ width, height });
      await stubWorkspaceTitle(page);
      await stubLandingAgent(page, { saas: false, enabled: false });
      const dataRequests = observeLandingDataRequests(page);
      const bootstrapReady = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith("/bytebase.v1.ActuatorService/GetActuatorInfo") && response.ok()
      );
      await gotoSqlEditor(page);
      await bootstrapReady;
      const directory = projectDirectory(page);
      await expect(directory.getByRole("table")).toBeVisible();
      await expect(directory.getByRole("button", { name: /^New project$/i })).toHaveCount(0);
      await expect(directory.getByRole("button", { name: "Query database", exact: true })).toHaveCount(0);
      await page.getByRole("button", { name: "Select project", exact: true }).click();
      const picker = page.getByRole("dialog").filter({ has: page.getByRole("tab", { name: "All", exact: true }) });
      await expect(picker).toBeVisible();
      await expect(picker.getByRole("tab", { name: "Recent", exact: true })).toBeVisible();
      await expect(picker.getByRole("tab", { name: "All", exact: true })).toHaveAttribute("aria-selected", "true");
      await expect(picker.getByRole("table")).toBeVisible();
      await expect(picker.getByRole("combobox")).toBeVisible();
      if (shortViewportProjects.length) {
        await picker.getByRole("textbox", { name: "Search", exact: true }).fill(shortViewportPrefix);
        await expect(picker.getByRole("table").getByRole("button")).toHaveCount(shortViewportProjects.length);
        await expect.poll(() => picker.getByRole("table").evaluate((table) => {
          const scrollArea = table.parentElement!;
          return scrollArea.scrollHeight > scrollArea.clientHeight;
        })).toBe(true);
      }
      const createProjectButton = picker.getByRole("button", { name: /^New project$/i });
      if (administrator) await expect(createProjectButton).toBeVisible();
      else await expect(createProjectButton).toHaveCount(0);
      const pickerBox = (await picker.boundingBox())!;
      expect(pickerBox.x).toBeGreaterThanOrEqual(0);
      expect(pickerBox.x + pickerBox.width).toBeLessThanOrEqual(width);
      expect(pickerBox.y).toBeGreaterThanOrEqual(0);
      expect(pickerBox.y + pickerBox.height).toBeLessThanOrEqual(height);
      await expectFullBleedProjectTable(picker);
      const insetControls = [
        picker.getByRole("tablist"),
        picker.getByRole("textbox", { name: "Search", exact: true }),
        picker.getByRole("combobox"),
        ...(administrator ? [createProjectButton] : []),
      ];
      for (const control of insetControls) {
        const box = (await control.boundingBox())!;
        expect(box.x - pickerBox.x, "picker control left padding").toBeGreaterThanOrEqual(12);
        expect(pickerBox.x + pickerBox.width - box.x - box.width, "picker control right padding").toBeGreaterThanOrEqual(12);
      }
      await expect(picker.getByRole("combobox")).toBeInViewport({ ratio: 1 });
      if (shortViewportProjects.length) {
        const footerY = (await picker.getByRole("combobox").boundingBox())!.y;
        const lastProject = picker.getByRole("button", { name: shortViewportProjects.at(-1)!.title, exact: true });
        await lastProject.scrollIntoViewIfNeeded();
        await expect(lastProject).toBeInViewport({ ratio: 1 });
        await expect(picker.getByRole("combobox")).toBeInViewport({ ratio: 1 });
        expect(Math.abs((await picker.getByRole("combobox").boundingBox())!.y - footerY)).toBeLessThanOrEqual(1);
      }
      if (shortViewportProjects.length) {
        await expectControlsToFit(picker.getByRole("tablist").locator(".."), width);
        await expectControlsToFit(picker.getByRole("combobox").locator("..").locator(".."), width);
      } else {
        await expectControlsToFit(picker, width);
      }
      await captureLanding(page, testInfo, `sql-shared-header-picker-${administrator ? "admin" : "owner"}-${width}${height === 568 ? "-short" : ""}.png`);
      await page.keyboard.press("Escape");
      await expect(picker).not.toBeVisible();
      const search = directory.getByRole("textbox", { name: "Search", exact: true });
      await search.fill("sql-landing-no-project-with-this-title");
      const emptyCell = directory.getByRole("cell").filter({ hasText: "No projects match your search." });
      await expect(emptyCell).toContainText("No projects match your search.");
      const clear = emptyCell.getByRole("button", { name: "Clear", exact: true });
      await expect(clear).toBeVisible();
      await expect(directory.getByRole("button", { name: projectTitle, exact: true })).toHaveCount(0);
      await expect(directory.getByRole("button", { name: "SQL landing empty project", exact: true })).toHaveCount(0);
      await expect(directory.getByRole("button", { name: /^New project$/i })).toHaveCount(0);
      await expect(directory.getByRole("button", { name: "Query database", exact: true })).toHaveCount(0);
      await expect(search).toHaveValue("sql-landing-no-project-with-this-title");
      await page.route(/\/bytebase\.v1\.ProjectService\/SearchProjects(?:\?|$)/, (route) => fulfillMessage(route, SearchProjectsResponseSchema, create(SearchProjectsResponseSchema)));
      await clear.click();
      await expect(search).toHaveValue("");
      await expect(directory.getByText("No accessible projects yet.", { exact: true })).toBeVisible();
      await expect(clear).toHaveCount(0);
      await expect(directory.getByRole("button", { name: /^New project$/i })).toHaveCount(0);
      await expect(directory.getByRole("button", { name: "Query database", exact: true })).toHaveCount(0);
      await expect(directory.getByRole("button", { name: "Load more", exact: true })).toHaveCount(0);
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
      expect(dataRequests).toEqual([]);
    } finally {
      await context.close();
      for (const project of shortViewportProjects) await env.api.deleteProject(project.name);
    }
  });
}

for (const source of ["custom prompt", "SQL starter"] as const) {
  test(`Workspace SQL ${source} opens the Agent without inventing a Project or database`, async ({ browser }) => {
    const context = await freshWorkspaceContext(browser, 1280);
    try {
      const page = await context.newPage();
      const workspace = await stubWorkspaceTitle(page);
      const provider = await stubLandingAgent(page);
      const dataRequests = observeLandingDataRequests(page);
      const executions = observeExecutionRequests(page);
      await gotoSqlEditor(page);
      await expect(workspaceLanding(page)).toBeVisible();
      const composer = sqlComposer(page);
      await expect(composer).toBeVisible();
      await expect(composer.getByText(workspace.title, { exact: true })).toBeVisible();
      await expect(composer.getByRole("button", { name: "More suggestions", exact: true })).toHaveCount(0);
      await expect(composer.getByRole("button", { name: "Show projects I can access", exact: true })).toBeEnabled();
      await expect(composer.getByRole("button", { name: "Show databases in this project", exact: true })).toHaveCount(0);
      const prompt = "Explain SQL aggregate syntax without choosing a Project.";
      if (source === "custom prompt") {
        await composer.getByRole("textbox", { name: "Ask about SQL", exact: true }).fill(prompt);
        await composer.getByRole("button", { name: "Send", exact: true }).click();
      } else {
        await composer.getByRole("button", { name: "Show projects I can access", exact: true }).click();
      }
      const agent = page.locator("[data-agent-window]");
      await expect(agent).toHaveCount(1);
      await expect(agent.getByTestId("agent-chat-main").getByText(provider.answer, { exact: true })).toBeVisible();
      if (source === "custom prompt") await expect(agent.getByTestId("agent-chat-main").getByText(prompt, { exact: true })).toBeVisible();
      await expect.poll(() => provider.requests.length).toBe(1);
      expect(workspace.name).toMatch(/^workspaces\/[^/]+$/);
      const systemPrompt = provider.requests[0].messages.find((message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_SYSTEM)?.content ?? "";
      expect(systemPrompt).toContain("Page: SQL Editor");
      expect(systemPrompt).toContain(`Chat context: ${workspace.name}`);
      expect(systemPrompt).toContain("No database is connected.");
      const frozen = systemPrompt.split("\n").find((line) => line.startsWith("- Frozen SQL Editor context for this turn"));
      expect(frozen).toBeDefined();
      expect(JSON.parse(frozen!.slice(frozen!.indexOf("{")))).toEqual({ project: null });
      const request = provider.requests[0];
      const submitted = request.messages.find((message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER)?.content ?? "";
      if (source === "custom prompt") expect(submitted).toContain(prompt);
      else {
        expect(submitted).toContain("ProjectService.SearchProjects");
        expect(submitted).toContain("pageSize 20");
        expect(submitted).toContain("no pageToken");
        expect(submitted).toContain("Do not select a project");
        expect(submitted).toContain("run SQL");
        expect(submitted).not.toContain(env.project);
      }
      expect(request.toolDefinitions.map((tool) => tool.name)).toEqual(expect.arrayContaining(["search_api", "call_api"]));
      expect(systemPrompt).not.toContain("This is a read-only request.");
      expect(dataRequests).toEqual([]);
      expect(executions).toEqual([]);
    } finally {
      await context.close();
    }
  });
}

for (const width of [390, 1280]) {
  test(`Workspace Project entry opens its native database picker without executing SQL at ${width}px`, async ({ browser }, testInfo) => {
    const context = await freshWorkspaceContext(browser, width);
    try {
      const page = await context.newPage();
      await stubWorkspaceTitle(page);
      const provider = await stubLandingAgent(page);
      const dataRequests = observeLandingDataRequests(page);
      const databases = observeDatabaseDiscoveryRequests(page);
      const executions = observeExecutionRequests(page);
      await page.route(/\/bytebase\.v1\.SavedQueryService\/CreateSavedQuery$|\/v1\/projects\/[^/]+\/savedQueries$/, (route) => route.abort("failed"));
      await gotoSqlEditor(page);
      await expect(workspaceLanding(page)).toBeVisible();
      expect(dataRequests).toEqual([]);
      await expect(page.getByRole("button", { name: "Query database", exact: true })).toHaveCount(0);
      await expect(new SqlEditorPage(page, env.baseURL).codeEditor).toHaveCount(0);
      await expect(page.locator("[data-tab-id]")).toHaveCount(0);
      expect(dataRequests).toEqual([]);
      await projectDirectory(page).getByRole("button", { name: projectTitle, exact: true }).click();
      await expect(projectHeading(page)).toBeVisible();
      await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${env.project}`);
      const query = landingHeader(page).getByRole("button", { name: "Query database", exact: true });
      await query.click();
      const databasePicker = page.getByRole("dialog", { name: "Select database", exact: true });
      await expect(databasePicker).toBeVisible();
      const database = databasePicker.locator(".tree-node-database").filter({ hasText: env.databaseId });
      await expect(database).toBeVisible();
      await expect(databasePicker.getByRole("tab", { name: "Databases", exact: true })).toBeVisible();
      await expect(page.getByRole("dialog", { name: "Choose project", exact: true })).toHaveCount(0);
      await expect(databasePicker.getByRole("button", { name: "Change project", exact: true })).toHaveCount(0);
      const editor = new SqlEditorPage(page, env.baseURL);
      await expect(page.locator("[data-tab-id]")).toHaveCount(1);
      const blankTabId = await editor.activeTab().getAttribute("data-tab-id");
      expect(blankTabId).toBeTruthy();
      await expect(databasePicker.getByRole("button", { name: "Close", exact: true })).toBeInViewport({ ratio: 1 });
      await expectControlsToFit(databasePicker, width);
      await captureLanding(page, testInfo, `sql-workspace-project-picker-${width}.png`);
      await databasePicker.getByRole("button", { name: "Close", exact: true }).click();
      await expect(databasePicker).not.toBeVisible();
      await expect(editor.codeEditor).toBeVisible();
      await expect.poll(() => editor.readEditorContent()).toBe("");
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", blankTabId!);
      await expect(page.locator("[data-tab-id]")).toHaveCount(1);

      await page.getByRole("button", { name: "Select a database to start", exact: true }).click();
      await expect(database).toBeVisible();
      await database.click();
      await expect(editor.codeEditor).toBeVisible();
      await expect.poll(() => editor.readEditorContent()).toBe("");
      await expect(editor.runButton).toBeDisabled();
      await expect(page.locator("[data-tab-id]")).toHaveCount(1);
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", blankTabId!);
      await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
      expect(databases.every((request) => databaseDiscoveryInput(request).parent === env.project)).toBe(true);
      expect(provider.requests).toEqual([]);
      expect(executions).toEqual([]);
    } finally {
      await context.close();
    }
  });
}

for (const width of [390, 1280]) {
  test(`Workspace Home ignores remembered worksheets without losing same-layout drafts at ${width}px`, async ({ browser }, testInfo) => {
    const context = await freshWorkspaceContext(browser, width);
    try {
      const scope = workspaceCacheScope(false, "");
      const tabIds = ["landing-retained-first-owned-query", "landing-retained-second-owned-query"];
      const metadata = tabIds.map((id, index) => ({ id, mode: "SAVED_QUERY", savedQuery: savedQueries[index].name }));
      await context.addInitScript(({ lastProject, currentTab, tabs, project, selected, metadata }) => {
        localStorage.setItem(lastProject, JSON.stringify(project));
        localStorage.setItem(currentTab, JSON.stringify(selected));
        localStorage.setItem(tabs, JSON.stringify(metadata));
      }, {
        lastProject: storageKeySqlEditorLastProject(scope),
        currentTab: storageKeySqlEditorCurrentTab(scope, env.project, users[0]),
        tabs: storageKeySqlEditorTabs(scope, env.project, users[0]),
        project: env.project,
        selected: tabIds[1],
        metadata,
      });
      const page = await context.newPage();
      const workspace = await stubWorkspaceTitle(page);
      const provider = await stubLandingAgent(page, { saas: false, enabled: false });
      const dataRequests = observeLandingDataRequests(page);
      const executions = observeExecutionRequests(page);
      await page.route(/\/bytebase\.v1\.SavedQueryService\/(?:UpdateSavedQuery|CreateSavedQuery)$/, (route) => route.abort("failed"));
      await gotoSqlEditor(page, `/sql-editor/${savedQueries[0].name}`);
      const editor = new SqlEditorPage(page, env.baseURL);
      await expect(editor.codeEditor).toBeVisible();
      await expect(editor.activeTab()).toHaveAttribute("data-tab-id", tabIds[0]);
      await expect(page.locator("[data-tab-id]")).toHaveCount(2);
      const order = () => page.locator("[data-tab-id]").evaluateAll((nodes) => nodes.map((node) => node.getAttribute("data-tab-id")));
      expect(await order()).toEqual(tabIds);
      const draft = "SELECT 98101 AS retained_workspace_home_draft;";
      const readSql = async () => (await editor.readEditorContent()).replace(/\s+/g, " ").trim();
      await editor.codeEditor.click();
      await page.keyboard.press("Control+a");
      await page.keyboard.insertText(draft);
      await expect.poll(readSql).toBe(draft);
      await expectQueryStripAligned(page);
      await captureLanding(page, testInfo, `sql-query-strip-aligned-${width}.png`);
      await page.waitForLoadState("networkidle");
      dataRequests.splice(0);
      await workspaceBreadcrumb(page, workspace.title).click();
      await expect(page).toHaveURL(`${env.baseURL}/sql-editor`);
      await expect(workspaceLanding(page)).toBeVisible();
      await expect(page.locator("[data-tab-id]")).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Home", exact: true })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
      await expect(editor.codeEditor).toHaveCount(0);
      await expect(page.getByRole("banner").getByTitle(projectTitle, { exact: true })).toHaveCount(0);
      await page.waitForLoadState("networkidle");
      expect(dataRequests).toEqual([]);
      await captureLanding(page, testInfo, `sql-workspace-retained-session-${width}.png`);
      await page.goBack();
      await expect(editor.codeEditor).toBeVisible();
      await expect.poll(readSql).toBe(draft);
      expect(await order()).toEqual(tabIds);
      await page.goForward();
      await expect(workspaceLanding(page)).toBeVisible();
      await chooseOwnedProject(page);
      await expect(projectHeading(page)).toBeVisible();
      expect(await order()).toEqual(tabIds);
      await page.locator(`[data-tab-id="${tabIds[0]}"]`).click();
      await expect.poll(readSql).toBe(draft);
      await expectQueryStripAligned(page);
      await workspaceBreadcrumb(page, workspace.title).click();
      dataRequests.splice(0);
      await gotoSqlEditor(page);
      await expect(workspaceLanding(page)).toBeVisible();
      const bootstrap = page.waitForResponse(/\/bytebase\.v1\.ActuatorService\/GetActuatorInfo(?:\?|$)/);
      await page.reload();
      await (await bootstrap).finished();
      await expect(workspaceLanding(page)).toBeVisible();
      await expect(page).toHaveURL(`${env.baseURL}/sql-editor`);
      await expect(page.locator("[data-tab-id]")).toHaveCount(0);
      await expect(editor.codeEditor).toHaveCount(0);
      await page.waitForLoadState("networkidle");
      expect(dataRequests).toEqual([]);
      expect(provider.requests).toEqual([]);
      expect(executions).toEqual([]);
      await captureLanding(page, testInfo, `sql-workspace-remembered-reload-${width}.png`);
    } finally {
      await context.close();
    }
  });
}

test("a database deep link cannot leak retained SQL into the Workspace starter", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 1280);
  try {
    const page = await context.newPage();
    const workspace = await stubWorkspaceTitle(page);
    const provider = await stubLandingAgent(page);
    const dataRequests = observeLandingDataRequests(page);
    const executions = observeExecutionRequests(page);
    await page.route(/\/bytebase\.v1\.SavedQueryService\/CreateSavedQuery$/, (route) => route.abort("failed"));
    const databasePath = `/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`;
    await gotoSqlEditor(page, databasePath);
    const editor = new SqlEditorPage(page, env.baseURL);
    await expect(editor.codeEditor).toBeVisible();
    await expect(page).toHaveURL(`${env.baseURL}${databasePath}`);
    const draft = "SELECT 98102 AS retained_connection_private_draft;";
    await editor.codeEditor.click();
    await page.keyboard.insertText(draft);
    await expect.poll(() => editor.readEditorContent()).toBe(draft);
    await page.waitForLoadState("networkidle");
    dataRequests.splice(0);
    await workspaceBreadcrumb(page, workspace.title).click();
    await expect(workspaceLanding(page)).toBeVisible();
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor`);
    await expect(page.locator("[data-tab-id]")).toHaveCount(0);
    const composer = sqlComposer(page);
    await expect(composer.getByText(workspace.title, { exact: true })).toBeVisible();
    await expect(composer.getByRole("button", { name: "More suggestions", exact: true })).toHaveCount(0);
    await composer.getByRole("button", { name: "Show projects I can access", exact: true }).click();
    await expect(page.locator("[data-agent-window]").getByTestId("agent-chat-main").getByText(provider.answer, { exact: true })).toBeVisible();
    expect(provider.requests).toHaveLength(1);
    const request = provider.requests[0];
    const system = request.messages.find((message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_SYSTEM)?.content ?? "";
    const frozen = system.split("\n").find((line) => line.startsWith("- Frozen SQL Editor context for this turn"));
    expect(frozen).toBeDefined();
    expect(JSON.parse(frozen!.slice(frozen!.indexOf("{")))).toEqual({ project: null });
    expect(system).toContain(`Chat context: ${workspace.name}`);
    expect(system).not.toContain(draft);
    expect(system).not.toContain(env.database);
    expect(request.toolDefinitions.map((tool) => tool.name)).toEqual(expect.arrayContaining(["search_api", "call_api"]));
    expect(system).not.toContain("This is a read-only request.");
    expect(dataRequests).toEqual([]);
    expect(executions).toEqual([]);
  } finally {
    await context.close();
  }
});

test("late worksheet restoration cannot reclaim Workspace Home", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 1280);
  let releaseRestoration = () => {};
  const restorationGate = new Promise<void>((resolve) => { releaseRestoration = resolve; });
  try {
    const tabsKey = storageKeySqlEditorTabs(workspaceCacheScope(false, ""), env.project, users[0]);
    await context.addInitScript(({ key, savedQuery }) => {
      localStorage.setItem(key, JSON.stringify([{ id: "landing-late-owned-query", mode: "SAVED_QUERY", savedQuery }]));
    }, { key: tabsKey, savedQuery: savedQueries[0].name });
    const page = await context.newPage();
    const workspace = await stubWorkspaceTitle(page);
    await stubLandingAgent(page, { saas: false, enabled: false });
    const dataRequests = observeLandingDataRequests(page);
    const executions = observeExecutionRequests(page);
    let markStarted = () => {};
    const started = new Promise<void>((resolve) => { markStarted = resolve; });
    await page.route("**/bytebase.v1.SavedQueryService/GetSavedQuery", async (route) => {
      markStarted();
      await restorationGate;
      await route.continue();
    });
    await gotoSqlEditor(page);
    await expect(workspaceLanding(page)).toBeVisible();
    const directoryProject = projectDirectory(page).getByRole("tabpanel", { name: "All", exact: true }).getByRole("button", { name: projectTitle, exact: true });
    await directoryProject.click();
    await started;
    await workspaceBreadcrumb(page, workspace.title).click();
    await expect(workspaceLanding(page)).toBeVisible();
    dataRequests.splice(0);
    const response = page.waitForResponse("**/bytebase.v1.SavedQueryService/GetSavedQuery");
    releaseRestoration();
    await (await response).finished();
    await page.waitForLoadState("networkidle");
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor`);
    await expect(workspaceLanding(page)).toBeVisible();
    await expect(page.locator("[data-tab-id]")).toHaveCount(0);
    await expect(new SqlEditorPage(page, env.baseURL).codeEditor).toHaveCount(0);
    expect(dataRequests).toEqual([]);
    expect(executions).toEqual([]);
  } finally {
    releaseRestoration();
    await context.close();
  }
});

test("Workspace Project entry restores saved queries before native database selection opens a blank tab", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 1280);
  try {
    const restoredTabId = "landing-restored-owned-saved-query";
    const tabsKey = storageKeySqlEditorTabs(workspaceCacheScope(false, ""), env.project, users[0]);
    // Only tab metadata is seeded; the fresh origin has no last-Project selection.
    await context.addInitScript(({ key, metadata }) => {
      localStorage.setItem(key, JSON.stringify(metadata));
    }, {
      key: tabsKey,
      metadata: [{ id: restoredTabId, mode: "SAVED_QUERY", savedQuery: savedQueries[0].name }],
    });
    const page = await context.newPage();
    await stubWorkspaceTitle(page);
    const provider = await stubLandingAgent(page, { saas: false, enabled: false });
    const databases = observeDatabaseDiscoveryRequests(page);
    const executions = observeExecutionRequests(page);
    await gotoSqlEditor(page);
    await expect(workspaceLanding(page)).toBeVisible();
    await expect(page.locator("[data-tab-id]")).toHaveCount(0);
    await projectDirectory(page).getByRole("button", { name: projectTitle, exact: true }).click();
    await expect(projectHeading(page)).toBeVisible();
    const restoredTab = page.locator(`[data-tab-id="${restoredTabId}"]`);
    await expect(restoredTab).toContainText(savedQueries[0].title);
    await expect(page.locator("[data-tab-id]")).toHaveCount(1);
    await landingHeader(page).getByRole("button", { name: "Query database", exact: true }).click();
    const databasePicker = page.getByRole("dialog", { name: "Select database", exact: true });
    await expect(databasePicker).toBeVisible();
    await databasePicker.locator(".tree-node-database").filter({ hasText: env.databaseId }).click();
    await expect(databasePicker).not.toBeVisible();
    const editor = new SqlEditorPage(page, env.baseURL);
    await expect(editor.codeEditor).toBeVisible();
    await expect.poll(() => editor.readEditorContent()).toBe("");
    await expect(page.locator("[data-tab-id]")).toHaveCount(2);
    await expect(editor.activeTab()).not.toHaveAttribute("data-tab-id", restoredTabId);
    await expect(editor.runButton).toBeDisabled();
    await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
    const blankTabId = await editor.activeTab().getAttribute("data-tab-id");
    await expect(restoredTab).toContainText(savedQueries[0].title);
    await restoredTab.click();
    await expect(editor.activeTab()).toHaveAttribute("data-tab-id", restoredTabId);
    await expect.poll(() => editor.readEditorContent()).toBe(savedQueries[0].statement);
    await page.locator(`[data-tab-id="${blankTabId}"]`).click();
    await expect.poll(() => editor.readEditorContent()).toBe("");
    expect(databases.every((request) => databaseDiscoveryInput(request).parent === env.project)).toBe(true);
    expect(provider.requests).toEqual([]);
    expect(executions).toEqual([]);
  } finally {
    await context.close();
  }
});

test("Project restoration blocks tab edits until saved tabs are ready and preserves restored and new tabs", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 1280);
  let releaseRestoration = () => {};
  const restorationGate = new Promise<void>((resolve) => { releaseRestoration = resolve; });
  try {
    const restoredTabId = "landing-slow-restoration-owned-query";
    const tabsKey = storageKeySqlEditorTabs(workspaceCacheScope(false, ""), env.project, users[0]);
    await context.addInitScript(({ key, metadata }) => {
      localStorage.setItem(key, JSON.stringify(metadata));
    }, { key: tabsKey, metadata: [{ id: restoredTabId, mode: "SAVED_QUERY", savedQuery: savedQueries[0].name }] });
    const page = await context.newPage();
    await stubWorkspaceTitle(page);
    await stubLandingAgent(page, { saas: false, enabled: false });
    const executions = observeExecutionRequests(page);
    let markRestorationStarted = () => {};
    const restorationStarted = new Promise<void>((resolve) => { markRestorationStarted = resolve; });
    await page.route("**/bytebase.v1.SavedQueryService/GetSavedQuery", async (route) => {
      markRestorationStarted();
      await restorationGate;
      await route.continue();
    });
    await gotoSqlEditor(page);
    await expect(workspaceLanding(page)).toBeVisible();
    await page.getByRole("region", { name: "Projects", exact: true }).getByRole("button", { name: projectTitle, exact: true }).click();
    await restorationStarted;
    const editor = new SqlEditorPage(page, env.baseURL);
    await expect(page.getByRole("button", { name: "Add", exact: true })).toHaveCount(0);
    await expect(editor.codeEditor).toHaveCount(0);
    const restoredResponse = page.waitForResponse("**/bytebase.v1.SavedQueryService/GetSavedQuery");
    releaseRestoration();
    await (await restoredResponse).finished();
    await expect(projectHeading(page)).toBeVisible();
    const restored = page.locator(`[data-tab-id="${restoredTabId}"]`);
    await expect(restored).toContainText(savedQueries[0].title);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await expect(editor.codeEditor).toBeVisible();
    const draftTabId = await editor.activeTab().getAttribute("data-tab-id");
    expect(draftTabId).toBeTruthy();
    expect(draftTabId).not.toBe(restoredTabId);
    const draft = "SELECT 98001 AS newer_draft_during_restoration;";
    await editor.setEditorContent(draft);
    await expect(editor.activeTab()).toHaveAttribute("data-tab-id", draftTabId!);
    await expect.poll(() => editor.readEditorContent()).toBe(draft);
    await expect(restored).toContainText(savedQueries[0].title);
    await expect.poll(() => page.evaluate((key) =>
      (JSON.parse(localStorage.getItem(key) ?? "[]") as { id: string }[]).map((tab) => tab.id), tabsKey)
    ).toEqual(expect.arrayContaining([restoredTabId, draftTabId]));
    expect(executions).toEqual([]);
  } finally {
    releaseRestoration();
    await context.close();
  }
});

test("modified Project entry opens its landing in a new window while retaining restored queries", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 1280);
  try {
    const restoredTabId = "landing-modified-entry-owned-query";
    const tabsKey = storageKeySqlEditorTabs(workspaceCacheScope(false, ""), env.project, users[0]);
    await context.addInitScript(({ key, metadata }) => {
      localStorage.setItem(key, JSON.stringify(metadata));
    }, { key: tabsKey, metadata: [{ id: restoredTabId, mode: "SAVED_QUERY", savedQuery: savedQueries[0].name }] });
    const page = await context.newPage();
    await stubWorkspaceTitle(page);
    const provider = await stubLandingAgent(page, { saas: false, enabled: false });
    await gotoSqlEditor(page);
    await expect(workspaceLanding(page)).toBeVisible();
    const popupPromise = context.waitForEvent("page");
    await page.getByRole("region", { name: "Projects", exact: true }).getByRole("button", { name: projectTitle, exact: true }).click({ modifiers: ["ControlOrMeta"] });
    const popup = await popupPromise;
    const executions = observeExecutionRequests(popup);
    await expect(projectHeading(popup)).toBeVisible();
    await expect(popup).toHaveURL(`${env.baseURL}/sql-editor/${env.project}`);
    const editor = new SqlEditorPage(popup, env.baseURL);
    await expect(editor.codeEditor).toHaveCount(0);
    const restored = popup.locator(`[data-tab-id="${restoredTabId}"]`);
    await expect(restored).toContainText(savedQueries[0].title);
    await restored.click();
    await expect(editor.codeEditor).toBeVisible();
    await expect.poll(() => editor.readEditorContent()).toBe(savedQueries[0].statement);
    await expect(workspaceLanding(page)).toBeVisible();
    await expect(page.locator("[data-tab-id]")).toHaveCount(0);
    expect(provider.requests).toEqual([]);
    expect(executions).toEqual([]);
  } finally {
    await context.close();
  }
});

for (const width of [320, 390]) {
test(`Workspace Projects pagination fits in Japanese at ${width}px and resets its continuation on page-size changes`, async ({ browser }, testInfo) => {
  const prefix = `sql-landing-pagination-${Date.now()}`;
  const principal = `user:${users[0]}`;
  const projects: { name: string; title: string }[] = [];
  let context: BrowserContext | undefined;
  try {
    for (const [index, suffix] of ["first", "second"].entries()) {
      const title = `${prefix} ${suffix}`;
      const project = await env.api.createProject(`${prefix}-${index}`, title);
      projects.push({ ...project, title });
      await env.api.appendProjectBinding(project.name, "roles/projectOwner", [principal]);
    }
    const storageState: Awaited<ReturnType<BrowserContext["storageState"]>> = JSON.parse(fs.readFileSync(ownerAuth, "utf8"));
    context = await browser.newContext({
      storageState: { cookies: storageState.cookies, origins: [] },
      viewport: { width, height: 844 },
    });
    await context.addInitScript(() => {
      localStorage.setItem("bb.language", JSON.stringify("ja-JP"));
      localStorage.setItem("bb.release", JSON.stringify({
        ignoreRemindModalTillNextRelease: true,
        nextCheckTs: Date.now() + 86_400_000,
      }));
    });
    const page = await context.newPage();
    const searches: { filter: string; pageSize: number; pageToken: string }[] = [];
    // Keep real search results and tokens, but avoid creating 51 projects for pagination.
    await page.route(/\/bytebase\.v1\.ProjectService\/SearchProjects$|\/projects:search(?:\?.*)?$/, async (route) => {
      const request = route.request();
      const input = projectSearchRequest(request);
      searches.push({ filter: input.filter, pageSize: input.pageSize, pageToken: input.pageToken });
      if (request.method() === "POST") {
        const body = request.postDataBuffer()!;
        const isProto = request.headers()["content-type"]?.includes("application/proto");
        const payload = isProto
          ? fromBinary(SearchProjectsRequestSchema, body)
          : fromJsonString(SearchProjectsRequestSchema, body.toString());
        payload.pageSize = 1;
        await route.continue({ postData: isProto
          ? Buffer.from(toBinary(SearchProjectsRequestSchema, payload))
          : toJsonString(SearchProjectsRequestSchema, payload) });
      } else {
        const url = new URL(request.url());
        url.searchParams.set("pageSize", "1");
        await route.continue({ url: url.toString() });
      }
    });
    await gotoSqlEditor(page);
    const chooser = page.getByRole("region", { name: jaJP.common.projects, exact: true });
    await expect(chooser.getByRole("heading", { name: jaJP.common.projects, exact: true })).toBeVisible();
    const search = chooser.getByRole("textbox", { name: jaJP.common.search, exact: true });
    await expect(search).toBeVisible();
    await search.fill(prefix);
    const firstProject = chooser.getByRole("button", { name: projects[0].title, exact: true });
    const secondProject = chooser.getByRole("button", { name: projects[1].title, exact: true });
    await expect(firstProject).toBeVisible();
    await expect(secondProject).toHaveCount(0);
    const loadMore = chooser.getByRole("button", { name: jaJP.common["load-more"], exact: true });
    await expect(loadMore).toBeEnabled();
    const pageSize = chooser.getByRole("combobox", { name: jaJP.common["rows-per-page"], exact: true });
    await expect(pageSize).toBeVisible();
    await captureLanding(page, testInfo, `sql-landing-no-project-pagination-ja-${width}.png`);
    await expectControlsToFit(chooser, width);
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await loadMore.click();
    await expect(firstProject).toBeVisible();
    await expect(secondProject).toBeVisible();
    await expect(loadMore).toHaveCount(0);
    const initial = searches.find((request) => request.filter.includes(prefix) && !request.pageToken)!;
    expect(initial).toBeDefined();
    expect(searches.some((request) => request.filter === initial.filter && request.pageSize === initial.pageSize && Boolean(request.pageToken))).toBe(true);
    await pageSize.click();
    await page.getByRole("option", { name: "100", exact: true }).click();
    await expect(pageSize).toContainText("100");
    await expect.poll(() => searches.some((request) => request.filter === initial.filter && request.pageSize === 100 && request.pageToken === "")).toBe(true);
    await expect(firstProject).toBeVisible();
    await expect(secondProject).toHaveCount(0);
    await expect(loadMore).toBeEnabled();
    await expectControlsToFit(chooser, width);
    await loadMore.click();
    await expect(secondProject).toBeVisible();
    await expect(loadMore).toHaveCount(0);
  } finally {
    await context?.close();
    for (const project of projects) {
      const policy = await env.api.getProjectIamPolicy(project.name);
      policy.bindings = policy.bindings.flatMap((binding) => {
        const members = binding.members.filter((member) => member !== principal);
        return members.length ? [{ ...binding, members }] : [];
      });
      await env.api.setProjectIamPolicy(project.name, policy);
      await env.api.deleteProject(project.name);
    }
  }
});
}

test("Workspace picker follows a permission-filtered empty page and retries a failed continuation without losing rows", async ({ browser }) => {
  const context = await freshWorkspaceContext(browser, 390);
  try {
    const availableProject = fromJsonString(ProjectSchema, JSON.stringify(await env.api.getProject(env.project)));
    const availableEmptyProject = fromJsonString(ProjectSchema, JSON.stringify(await env.api.getProject(emptyProject)));
    const page = await context.newPage();
    await stubWorkspaceTitle(page);
    await stubLandingAgent(page, { saas: false, enabled: false });
    const dataRequests = observeLandingDataRequests(page);
    const inputs: ReturnType<typeof projectSearchRequest>[] = [];
    let failContinuation = true;
    await page.route(/\/bytebase\.v1\.ProjectService\/SearchProjects(?:\?|$)/, async (route) => {
      const input = projectSearchRequest(route.request());
      inputs.push(input);
      if (input.pageToken === "landing-last-page" && failContinuation) {
        failContinuation = false;
        await route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ code: "unavailable", message: "Project continuation unavailable" }) });
        return;
      }
      await fulfillMessage(route, SearchProjectsResponseSchema, create(SearchProjectsResponseSchema,
        !input.pageToken
          ? { projects: [], nextPageToken: "landing-permission-filtered-page" }
          : input.pageToken === "landing-permission-filtered-page"
            ? { projects: [availableEmptyProject], nextPageToken: "landing-last-page" }
            : { projects: [availableProject] }
      ));
    });
    await gotoSqlEditor(page);
    const chooser = projectDirectory(page);
    const loadMore = chooser.getByRole("button", { name: "Load more", exact: true });
    const firstProject = chooser.getByRole("button", { name: availableEmptyProject.title, exact: true });
    const lastProject = chooser.getByRole("button", { name: availableProject.title, exact: true });
    await expect(loadMore).toBeEnabled();
    await expect(firstProject).toHaveCount(0);
    await expect(chooser.getByText("No accessible projects yet.", { exact: true })).toHaveCount(0);
    await expect(chooser.getByRole("button", { name: /^New project$/i })).toHaveCount(0);
    await loadMore.click();
    await expect(firstProject).toBeVisible();
    await expect(loadMore).toBeEnabled();
    await loadMore.click();
    const retry = chooser.getByRole("button", { name: "Retry", exact: true });
    await expect(retry).toBeEnabled();
    await expect(firstProject).toBeVisible();
    await expect(lastProject).toHaveCount(0);
    await retry.click();
    await expect(firstProject).toBeVisible();
    await expect(lastProject).toBeVisible();
    await expect(retry).toHaveCount(0);
    await expect(loadMore).toHaveCount(0);
    expect(inputs[0].pageToken).toBe("");
    expect(inputs.slice(-3).map((input) => input.pageToken)).toEqual(["landing-permission-filtered-page", "landing-last-page", "landing-last-page"]);
    expect(new Set(inputs.map((input) => input.pageSize)).size).toBe(1);
    await expectControlsToFit(chooser, 390);
    expect(dataRequests).toEqual([]);
  } finally {
    await context.close();
  }
});

test("Query database connects through the existing picker without executing SQL", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const executions = observeExecutionRequests(page);
  const editor = new SqlEditorPage(page, env.baseURL);
  await openHome(page);
  const opener = page.getByRole("button", { name: "Query database", exact: true });
  await expect(opener).toBeEnabled();
  await opener.click();
  const picker = page.getByRole("dialog", { name: "Select database", exact: true });
  await expect(picker).toBeVisible();
  await expect(page.getByRole("dialog", { name: "Choose project", exact: true })).toHaveCount(0);
  await expect(picker.getByRole("tab", { name: "Databases", exact: true })).toBeVisible();
  await expect(picker.getByRole("button", { name: "Change project", exact: true })).toHaveCount(0);
  await picker.locator(".tree-node-database").filter({ hasText: env.databaseId }).click();
  await expect(picker).not.toBeVisible();
  await expect(editor.codeEditor).toBeVisible();
  await expect(editor.runButton).toHaveCount(1);
  await expect(page).toHaveURL(`${env.baseURL}/sql-editor/${env.project}/instances/${env.instanceId}/databases/${env.databaseId}`);
  expect(executions).toEqual([]);
});

test("Project SQL Agent composer and access grants coexist without duplicate navigation", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 1000 });
  const provider = await stubLandingAgent(page);
  const fixture = await stubLandingAccessGrants(page);
  const executions = observeExecutionRequests(page);
  await openHome(page);
  await expect(sqlComposer(page)).toBeVisible();
  await expect(sqlComposer(page)).toContainText(`Context: ${projectTitle}`);
  await expect(page.getByRole("button", { name: enUS.agent.self, exact: true })).toHaveCount(0);
  await expect(accessGrantSection(page).getByText(fixture.active.query, { exact: true })).toBeVisible();
  for (const section of [sqlComposer(page), databaseSection(page), historySection(page)]) {
    await expectControlsToFit(section, 1280);
  }
  await expectGrantTableLocalScroll(page, 1280);
  await captureLanding(page, testInfo, "sql-project-agent-grants-1280.png");
  expect(fixture.projectGrantLists).toEqual([]);
  expect(provider.requests).toEqual([]);
  expect(executions).toEqual([]);
});

for (const width of [390, 1024, 1280]) {
  test(`Project access grants remain below database history and open SQL without execution at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 844 });
    const provider = await stubLandingAgent(page, { saas: false, enabled: false });
    const fixture = await stubLandingAccessGrants(page);
    const executions = observeExecutionRequests(page);
    await page.route(/\/bytebase\.v1\.SavedQueryService\/CreateSavedQuery$|\/v1\/projects\/[^/]+\/savedQueries$/, (route) => route.abort("failed"));
    await openHome(page);
    const grants = accessGrantSection(page);
    await expect(grants).toBeVisible();
    const table = grants.getByRole("table");
    await expect(table.locator("tbody").getByRole("row")).toHaveCount(2);
    const active = table.getByRole("row").filter({ has: page.getByText(fixture.active.query, { exact: true }) });
    const pending = table.getByRole("row").filter({ has: page.getByText(fixture.pending.query, { exact: true }) });
    await expect(active.getByText(users[0], { exact: true })).toBeVisible();
    await expect(active.getByText("Unmask", { exact: true })).toBeVisible();
    await expect(active.getByText("Export", { exact: true })).toBeVisible();
    await expect(active.getByRole("cell").nth(4)).toContainText(/GMT|UTC/);
    await expect(active.getByRole("cell").nth(5)).toContainText(/GMT|UTC/);
    await expect(active.getByRole("button", { name: "Open query", exact: true })).toBeEnabled();
    await expect(pending.getByRole("button", { name: "Open query", exact: true })).toHaveCount(0);
    await expect(pending.getByRole("link", { name: "View request", exact: true })).toHaveAttribute("href", `/${fixture.pending.issue}`);
    await expect(grants.getByRole("button", { name: "Request access grant", exact: true })).toBeEnabled();
    const previewRequests = fixture.requests.filter((request) => request.pageSize === 3);
    expect(previewRequests).toHaveLength(1);
    expect(previewRequests[0]).toMatchObject({ parent: env.project, pageToken: "" });
    expect(previewRequests[0].filter).toBe('(status == "ACTIVE" || status == "PENDING")');
    expect(fixture.projectGrantLists).toEqual([]);
    const grantsBox = (await grants.boundingBox())!;
    const headerBox = (await landingHeader(page).boundingBox())!;
    expect(Math.abs(grantsBox.x - headerBox.x)).toBeLessThanOrEqual(1);
    expect(Math.abs(grantsBox.width - headerBox.width)).toBeLessThanOrEqual(1);
    for (const preceding of [databaseSection(page), historySection(page)]) {
      const box = (await preceding.boundingBox())!;
      expect(grantsBox.y).toBeGreaterThanOrEqual(box.y + box.height);
    }
    const databaseLabel = active.getByText(env.databaseId, { exact: true });
    await expect(databaseLabel).toBeVisible();
    const databaseLabelSize = await databaseLabel.locator("..").evaluate((element) => ({
      clientWidth: element.clientWidth,
      scrollWidth: element.scrollWidth,
    }));
    expect(databaseLabelSize.clientWidth).toBeGreaterThan(0);
    expect(databaseLabelSize.scrollWidth, "grant target database name is truncated by instance context").toBeLessThanOrEqual(databaseLabelSize.clientWidth);
    await expectGrantTableLocalScroll(page, width);
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await grants.scrollIntoViewIfNeeded();
    await captureLanding(page, testInfo, `sql-project-access-grants-${width}.png`);
    await active.getByRole("button", { name: "Open query", exact: true }).scrollIntoViewIfNeeded();
    await captureLanding(page, testInfo, `sql-project-access-grants-actions-${width}.png`);
    await active.getByRole("button", { name: "Open query", exact: true }).click();
    const editor = new SqlEditorPage(page, env.baseURL);
    await expect(editor.codeEditor).toBeVisible();
    if (width < 800) await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toBeVisible();
    await expect.poll(async () => (await editor.readEditorContent()).replace(/\s+/g, " ").trim()).toBe(fixture.active.query);
    await expect(page.locator("[data-tab-id]")).toHaveCount(1);
    const refresh = fixture.requests.filter((request) => request.pageSize === 1);
    expect(refresh).toHaveLength(1);
    expect(refresh[0]).toMatchObject({ parent: env.project });
    expect(refresh[0].filter).toContain(`name == "${fixture.active.name}"`);
    expect(refresh[0].filter).toContain('status == "ACTIVE"');
    expect(executions).toEqual([]);
    await page.getByRole("button", { name: "Home", exact: true }).click();
    await expect(projectHeading(page)).toBeVisible();
    await expect(page.getByRole("button", { name: "Open mobile sidebar", exact: true })).toHaveCount(0);
    const viewAll = grants.getByRole("button", { name: "View all", exact: true });
    await viewAll.click();
    if (width < 800) {
      const navigation = page.getByRole("dialog", { name: "Navigation", exact: true });
      await expect(navigation).toBeVisible();
      await expect(navigation.getByRole("textbox")).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(navigation).not.toBeVisible();
      await expect(viewAll).toBeFocused();
    } else {
      await expect(page.getByRole("textbox")).toBeVisible();
    }
    expect(fixture.requests.some((request) => request.parent === env.project && request.pageSize === 50)).toBe(true);
    expect(fixture.projectGrantLists).toEqual([]);
    expect(provider.requests).toEqual([]);
    expect(executions).toEqual([]);
  });
}

for (const gate of ["Project JIT", "license"] as const) {
  test(`${gate} disables the access grant landing section without fetching grants`, async ({ page }) => {
    await stubLandingAgent(page, { saas: false, enabled: false });
    const fixture = await stubLandingAccessGrants(page, { jit: gate !== "Project JIT", licensed: gate !== "license" });
    await openHome(page);
    await expect(databaseSection(page)).toBeVisible();
    await expect(historySection(page)).toBeVisible();
    await expect(accessGrantSection(page)).toHaveCount(0);
    expect(fixture.requests).toEqual([]);
    expect(fixture.projectGrantLists).toEqual([]);
  });
}

test("access grant preview retries a failed caller search and rejects a revoked Open query", async ({ page }) => {
  const provider = await stubLandingAgent(page, { saas: false, enabled: false });
  const fixture = await stubLandingAccessGrants(page);
  fixture.fail = true;
  const executions = observeExecutionRequests(page);
  await openHome(page);
  const grants = accessGrantSection(page);
  await expect(grants.getByRole("alert")).toBeVisible();
  await expect(grants.getByRole("table")).toHaveCount(0);
  fixture.fail = false;
  await grants.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(grants.getByText(fixture.active.query, { exact: true })).toBeVisible();
  expect(fixture.requests.filter((request) => request.pageSize === 3)).toHaveLength(2);
  fixture.revokeOnRefresh = true;
  await grants.getByRole("button", { name: "Open query", exact: true }).click();
  await expect(grants.getByRole("alert")).toBeVisible();
  await expect(projectHeading(page)).toBeVisible();
  await expect(page.locator("[data-tab-id]")).toHaveCount(0);
  expect(fixture.requests.filter((request) => request.pageSize === 1)).toHaveLength(1);
  expect(provider.requests).toEqual([]);
  expect(executions).toEqual([]);
});

test("history fetch failure leaves database selection usable and retries the real request", async ({ page }) => {
  let failHistory = true;
  await page.route(/\/bytebase\.v1\.QueryHistoryService\/SearchQueryHistories$|\/queryHistories:search$/, async (route) => {
    if (failHistory) await route.abort("failed");
    else await route.continue();
  });
  await openHome(page);
  await expect(historySection(page).getByRole("alert")).toContainText("Couldn't load recent queries.");
  await expect(landingHeader(page).getByRole("button", { name: "Query database", exact: true })).toBeEnabled();
  failHistory = false;
  await historySection(page).getByRole("button", { name: "Retry", exact: true }).click();
  await expect(historySection(page).getByRole("list").getByRole("button")).toHaveCount(3);
  await expect(landingHeader(page).getByRole("button", { name: "Query database", exact: true })).toBeEnabled();
});

test("empty projects show empty history rather than another project's work", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await openHome(page, emptyProject);
  await expect(page.getByRole("button", { name: "Query database", exact: true })).toBeDisabled();
  await expect(historySection(page).getByText("No query history in this project yet.", { exact: true })).toBeVisible();
  await expect(page.getByText(savedQueries[0].title, { exact: true })).toHaveCount(0);
});

test.describe("restricted landing", () => {
  test.use({
    storageState: async ({}, use) => {
      await use(readerAuth);
    },
  });

  test("offers databases but no saved queries without their permissions", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await openHome(page);
    // The caller can still request access from the editor.
    await expect(page.getByRole("button", { name: "Query database", exact: true })).toBeEnabled();
    await expect(databaseSection(page).getByRole("button", { name: env.database, exact: true })).toBeEnabled();
    await expect(databaseSection(page).getByRole("button", { name: "Find database", exact: true })).toBeEnabled();
    await expect(landingHeader(page).getByRole("button", { name: "Open saved query", exact: true })).toBeDisabled();
    await expect(historySection(page).getByText("No query history in this project yet.", { exact: true })).toBeVisible();
    await expect(page.getByText(savedQueries[0].title, { exact: true })).toHaveCount(0);
  });

  test("caller access grant discovery does not expose request actions without create permission", async ({ page }) => {
    const token = await env.api.login(env.adminEmail, env.adminPassword);
    const { workspace } = await env.api.getActuatorInfo();
    const policy = await env.api.getWorkspaceIamPolicy(workspace);
    expect(policy.bindings.some((binding) => binding.role === "roles/workspaceMember")).toBe(true);
    const memberResponse = await page.request.get(`${env.baseURL}/v1/roles/workspaceMember`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    expect(memberResponse.ok()).toBe(true);
    const memberRole = await memberResponse.json() as { permissions: string[] };
    expect(memberRole.permissions).toContain("bb.accessGrants.create");
    const restrictedMemberRole = await env.api.createRole(
      `sql-landing-no-access-create-${Date.now()}`,
      "SQL landing member without access grant creation",
      memberRole.permissions.filter((permission) => permission !== "bb.accessGrants.create"),
    );
    try {
      await env.api.setWorkspaceIamPolicy(workspace, {
        ...policy,
        bindings: policy.bindings.map((binding) => binding.role === "roles/workspaceMember"
          ? { ...binding, role: restrictedMemberRole.name }
          : binding),
      });
      await stubLandingAgent(page, { saas: false, enabled: false });
      const fixture = await stubLandingAccessGrants(page, { email: users[1] });
      await openHome(page);
      const grants = accessGrantSection(page);
      await expect(grants.getByText(fixture.active.query, { exact: true })).toBeVisible();
      await expect(grants.getByRole("button", { name: "Request access grant", exact: true })).toHaveCount(0);
      await expect(grants.getByRole("button", { name: "View all", exact: true })).toBeEnabled();
      expect(fixture.requests.filter((request) => request.pageSize === 3)).toHaveLength(1);
      expect(fixture.projectGrantLists).toEqual([]);
    } finally {
      try {
        const current = await env.api.getWorkspaceIamPolicy(workspace);
        await env.api.setWorkspaceIamPolicy(workspace, { ...policy, etag: current.etag });
      } finally {
        await env.api.deleteRole(restrictedMemberRole.name);
      }
    }
  });
});
