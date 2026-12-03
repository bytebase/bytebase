import { join } from "node:path";
import {
  create,
  fromBinary,
  fromJsonString,
  toBinary,
  toJsonString,
  type DescMessage,
  type MessageShape,
} from "@bufbuild/protobuf";
import {
  expect,
  test,
  type Locator,
  type Page,
  type Route,
  type TestInfo,
} from "@playwright/test";
import { ActuatorInfoSchema } from "../../../src/types/proto-es/v1/actuator_service_pb";
import {
  AIChatMessageRole,
  AIChatRequestSchema,
  AIChatResponseSchema,
  type AIChatRequest,
} from "../../../src/types/proto-es/v1/ai_service_pb";
import {
  GetTaskRunSessionRequestSchema,
  TaskRunSessionSchema,
  type TaskRunSession_Postgres,
} from "../../../src/types/proto-es/v1/rollout_service_pb";
import {
  GetSettingRequestSchema,
  SettingSchema,
} from "../../../src/types/proto-es/v1/setting_service_pb";
import { BytebaseApiClient } from "../framework/api-client";
import { loadTestEnv } from "../framework/env";
import {
  execSql,
  getInstancePgPort,
  querySql,
  spawnPsql,
} from "../framework/psql";
import { loginBrowserContext } from "../framework/sign-in";
import {
  captureSoftActionStates,
  expectUntintedHeaderAgent,
} from "../agent/alert-soft-actions";
import { PlanDetailPage } from "./plan-detail.page";

test.setTimeout(180_000);

type Env = ReturnType<typeof loadTestEnv>;

function decode<T extends DescMessage>(schema: T, body: Buffer, json: boolean) {
  return json
    ? fromJsonString(schema, body.toString())
    : fromBinary(schema, body);
}

async function fulfill<T extends DescMessage>(
  route: Route,
  schema: T,
  message: MessageShape<T>
) {
  const json = route.request().headers()["content-type"]?.includes("json");
  await route.fulfill({
    contentType: json ? "application/json" : "application/proto",
    body: json
      ? toJsonString(schema, message)
      : Buffer.from(toBinary(schema, message)),
  });
}

// Only provider/configuration responses are fake; locks, sessions, and rollout
// execution are real PostgreSQL and Bytebase operations.
async function stubProvider(page: Page, enabled = true) {
  const requests: AIChatRequest[] = [];
  await page.route(
    "**/bytebase.v1.ActuatorService/GetActuatorInfo",
    async (route) => {
      const response = await route.fetch();
      const info = decode(
        ActuatorInfoSchema,
        await response.body(),
        response.headers()["content-type"]?.includes("json") ?? false
      );
      info.aiEnabled = enabled;
      await fulfill(route, ActuatorInfoSchema, info);
    }
  );
  await page.route(
    "**/bytebase.v1.SettingService/GetSetting",
    async (route) => {
      const request = decode(
        GetSettingRequestSchema,
        route.request().postDataBuffer()!,
        route.request().headers()["content-type"]?.includes("json") ?? false
      );
      if (request.name !== "settings/AI") return route.continue();
      await fulfill(
        route,
        SettingSchema,
        create(SettingSchema, {
          name: "settings/AI",
          value: { value: { case: "ai", value: { enabled } } },
        })
      );
    }
  );
  await page.route("**/bytebase.v1.AIService/Chat", async (route) => {
    requests.push(
      decode(
        AIChatRequestSchema,
        route.request().postDataBuffer()!,
        route.request().headers()["content-type"]?.includes("json") ?? false
      )
    );
    await fulfill(
      route,
      AIChatResponseSchema,
      create(AIChatResponseSchema, {
        toolCalls: [
          {
            id: "blocking-diagnosis-complete",
            name: "done",
            arguments: JSON.stringify({
              text: "The captured session is waiting for a lock held by another session. Verify the owning transaction before taking action. No changes were executed.",
              success: true,
              actions: [],
            }),
          },
        ],
      })
    );
  });
  return requests;
}

async function observeSessions(page: Page, runName: string) {
  const state = {
    fail: false,
    failures: 0,
    snapshots: [] as TaskRunSession_Postgres[],
  };
  await page.route(
    "**/bytebase.v1.RolloutService/GetTaskRunSession",
    async (route) => {
      const request = decode(
        GetTaskRunSessionRequestSchema,
        route.request().postDataBuffer()!,
        route.request().headers()["content-type"]?.includes("json") ?? false
      );
      if (request.parent !== runName) return route.continue();
      if (state.fail) {
        state.failures++;
        await route.fulfill({
          status: 503,
          contentType: "application/json",
          body: JSON.stringify({
            code: "unavailable",
            message: "Temporary session refresh failure",
          }),
        });
        return;
      }
      const response = await route.fetch();
      if (response.ok()) {
        const snapshot = decode(
          TaskRunSessionSchema,
          await response.body(),
          response.headers()["content-type"]?.includes("json") ?? false
        );
        if (snapshot.session.case === "postgres")
          state.snapshots.push(snapshot.session.value);
      }
      await route.fulfill({ response });
    }
  );
  return state;
}

async function createBlockingFixture(env: Env) {
  await env.api.login(env.adminEmail, env.adminPassword);
  const project = await env.api.getProject(env.project);
  const settings = {
    requireIssueApproval: !!project.requireIssueApproval,
    requirePlanCheckNoError: !!project.requirePlanCheckNoError,
    enforceSqlReview: !!project.enforceSqlReview,
    forceIssueLabels: !!project.forceIssueLabels,
    executionRetryPolicy: project.executionRetryPolicy ?? { maximumRetries: 0 },
  };
  const schema = `agent_blocking_${Date.now()}`;
  const port = await getInstancePgPort(env);
  const statement = `ALTER TABLE ${schema}.records ADD COLUMN diagnosed INTEGER;`;
  let plan = "";
  let task = "";
  let lock: ReturnType<typeof spawnPsql> | undefined;
  const release = () => {
    lock?.kill();
    lock = undefined;
  };
  const cleanup = async () => {
    release();
    const errors: unknown[] = [];
    for (const restore of [
      async () => {
        if (task)
          await expect
            .poll(
              async () =>
                (await env.api.listTaskRuns(task)).every(
                  (run) =>
                    run.status === "DONE" ||
                    run.status === "FAILED" ||
                    run.status === "CANCELED"
                ),
              { timeout: 60_000 }
            )
            .toBe(true);
      },
      () => env.api.updateProjectSettings(env.project, settings),
      async () => {
        if (plan) await env.api.closePlan(plan);
      },
      async () => {
        execSql(
          env.databaseId,
          port,
          `SET lock_timeout = '5s'; DROP SCHEMA IF EXISTS ${schema} CASCADE;`
        );
      },
      () => env.api.syncDatabase(env.database),
    ]) {
      try {
        await restore();
      } catch (error) {
        errors.push(error);
      }
    }
    if (errors.length)
      throw new AggregateError(errors, "Blocking fixture cleanup failed");
  };
  try {
    await env.api.updateProjectSettings(env.project, {
      requireIssueApproval: false,
      requirePlanCheckNoError: false,
      enforceSqlReview: false,
      forceIssueLabels: false,
      executionRetryPolicy: { maximumRetries: 0 },
    });
    execSql(
      env.databaseId,
      port,
      `CREATE SCHEMA ${schema}; CREATE TABLE ${schema}.records (id INT PRIMARY KEY);`
    );
    await env.api.syncDatabase(env.database);
    const sheet = await env.api.createSheet(env.project, statement);
    plan = (
      await env.api.createPlan(env.project, "Agent blocking diagnosis", [
        { id: "blocking-diagnosis", targets: [env.database], sheet },
      ])
    ).name;
    if (!(await env.api.getPlan(plan)).hasRollout)
      await env.api.createRollout(plan);
    const stages = (await env.api.getRollout(plan)).stages ?? [];
    expect(stages).toHaveLength(1);
    expect(stages[0].tasks).toHaveLength(1);
    task = stages[0].tasks![0].name;
    lock = spawnPsql(
      env.databaseId,
      port,
      `BEGIN; LOCK TABLE ${schema}.records IN ACCESS EXCLUSIVE MODE;`
    );
    const blocker = () =>
      querySql(
        env.databaseId,
        port,
        `SELECT pid FROM pg_locks WHERE relation = '${schema}.records'::regclass AND mode = 'AccessExclusiveLock' AND granted;`
      );
    await expect.poll(blocker, { timeout: 15_000 }).toMatch(/^\d+$/);
    const blockerPid = blocker();
    await env.api.batchRunTasks(stages[0].name, [task]);
    await expect
      .poll(
        async () => (await env.api.listTaskRuns(task)).map((run) => run.status),
        { timeout: 60_000 }
      )
      .toEqual(["RUNNING"]);
    const run = (await env.api.listTaskRuns(task))[0];
    return {
      plan,
      task,
      run,
      blockerPid,
      schema,
      port,
      statement,
      release,
      cleanup,
    };
  } catch (error) {
    await cleanup();
    throw error;
  }
}

async function openSessionPanel(page: Page, env: Env, task: string) {
  await page.goto(`${env.baseURL}/${task}`);
  await new PlanDetailPage(page, env.baseURL).dismissModals();
  const panel = page.getByTestId("task-run-session-panel");
  await expect(panel).toBeVisible({ timeout: 30_000 });
  return panel;
}

async function capture(
  page: Page,
  testInfo: TestInfo,
  name: string,
  target?: Locator
) {
  const file = `agent-blocking-${name}.png`;
  const directory = process.env.BYTEBASE_E2E_SCREENSHOT_DIR;
  await (target ?? page).screenshot({
    animations: "disabled",
    path: directory ? join(directory, file) : testInfo.outputPath(file),
  });
}

const viewports = [
  { label: "desktop", width: 1440, height: 1000 },
  { label: "mobile", width: 390, height: 844 },
] as const;

for (const viewport of viewports) {
  test(`${viewport.label} diagnoses a real PostgreSQL blocker without changing the rollout`, async ({
    page,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createBlockingFixture(env);
    try {
      await page.setViewportSize({ width: viewport.width, height: viewport.height });
      const requests = await stubProvider(page);
      const sessions = await observeSessions(page, fixture.run.name);
      const panel = await openSessionPanel(page, env, fixture.task);
      const help = panel.getByRole("button", { name: "Ask Agent", exact: true });
      await expect(help).toBeVisible({ timeout: 30_000 });
      await expect
        .poll(() =>
          sessions.snapshots.some((snapshot) =>
            snapshot.session?.blockedByPids.includes(fixture.blockerPid)
          )
        )
        .toBe(true);
      await expect(
        panel.getByRole("table").getByRole("button", { name: "Ask Agent" })
      ).toHaveCount(0);
      const alert = panel.getByRole("alert");
      await expect(alert).toBeVisible();
      await expect(
        alert.getByRole("button", { name: "Ask Agent", exact: true })
      ).toHaveCount(1);
      await expect(alert.getByText(/^Snapshot captured /)).toBeVisible();
      await help.scrollIntoViewIfNeeded();
      const helpBounds = (await help.boundingBox())!;
      const alertBounds = (await alert.boundingBox())!;
      const titleBounds = (await alert.getByRole("heading").boundingBox())!;
      expect(helpBounds.x).toBeGreaterThanOrEqual(alertBounds.x);
      expect(helpBounds.x + helpBounds.width).toBeLessThanOrEqual(viewport.width);
      expect(Math.abs(helpBounds.x - titleBounds.x)).toBeLessThanOrEqual(1);
      const snapshotBounds = (await alert.getByText(/^Snapshot captured /).boundingBox())!;
      expect(helpBounds.y).toBeGreaterThanOrEqual(snapshotBounds.y + snapshotBounds.height);
      expect(helpBounds.y + helpBounds.height).toBeLessThanOrEqual(
        alertBounds.y + alertBounds.height
      );
      await capture(page, testInfo, `${viewport.label}-blocked`, panel);
      await alert.scrollIntoViewIfNeeded();
      await capture(page, testInfo, `${viewport.label}-blocked-context`);
      await expectUntintedHeaderAgent(page);
      await captureSoftActionStates(
        page, help, alert, `${viewport.label}-blocking-ask-agent`, testInfo
      );

      const mutations: string[] = [];
      page.on("request", (request) => {
        const pathname = new URL(request.url()).pathname;
        if (
          /\/(?:Create|Update|Delete|BatchRun|BatchSkip|BatchCancel|Query|AdminExecute)[^/]*$/.test(pathname)
        )
          mutations.push(pathname);
      });
      await help.focus();
      await expect(help).toBeFocused();
      await page.keyboard.press("Enter");
      const agent = page.locator("[data-agent-window]");
      await expect(
        agent.getByText("No changes were executed.", { exact: false })
      ).toBeVisible({ timeout: 30_000 });
      expect(requests).toHaveLength(1);
      const prompt = requests[0].messages.find(
        (message) => message.role === AIChatMessageRole.AI_CHAT_MESSAGE_ROLE_USER
      )!.content!;
      const snapshot = JSON.parse(
        prompt.split("\n").find((line) => line.startsWith('{"resource":'))!
      );
      expect(snapshot).toMatchObject({
        resource: { kind: "plan", name: fixture.plan, project: env.project },
        kind: "session-blocking",
        sourceId: fixture.run.name,
      });
      const evidence = JSON.stringify(snapshot);
      const taskPid = sessions.snapshots.find((value) =>
        value.session?.blockedByPids.includes(fixture.blockerPid)
      )!.session!.pid;
      expect(evidence).toContain(taskPid);
      expect(evidence).toContain(fixture.blockerPid);
      expect(evidence).toMatch(/\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/);
      for (const privateValue of [
        fixture.statement,
        fixture.schema,
        "bbsample",
        "bytebase-taskrun-",
        '"query":',
        '"usename":',
        '"datname":',
        '"clientAddr":',
        '"clientPort":',
        '"applicationName":',
      ])
        expect(evidence).not.toContain(privateValue);
      expect(snapshot).not.toHaveProperty("sql");
      expect(snapshot).not.toHaveProperty("sqlFixSource");
      expect(mutations).toEqual([]);
      expect(await env.api.listTaskRuns(fixture.task)).toEqual([fixture.run]);
      await capture(page, testInfo, `${viewport.label}-diagnostic-chat`);

      fixture.release();
      await expect
        .poll(
          async () => (await env.api.listTaskRuns(fixture.task))[0]?.status,
          { timeout: 60_000 }
        )
        .toBe("DONE");
      await expect(help).toHaveCount(0, { timeout: 30_000 });
      expect(
        querySql(
          env.databaseId,
          fixture.port,
          `SELECT count(*) FROM information_schema.columns WHERE table_schema = '${fixture.schema}' AND table_name = 'records' AND column_name = 'diagnosed';`
        )
      ).toBe("1");
    } finally {
      await fixture.cleanup();
    }
  });
}

for (const viewport of viewports) {
test(`${viewport.label} refresh failures retain the blocking evidence but disable diagnostic help until fresh`, async ({
  page,
}, testInfo) => {
  const env = loadTestEnv();
  const fixture = await createBlockingFixture(env);
  try {
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await stubProvider(page);
    const sessions = await observeSessions(page, fixture.run.name);
    const panel = await openSessionPanel(page, env, fixture.task);
    const help = panel.getByRole("button", { name: "Ask Agent", exact: true });
    await expect(help).toBeVisible({ timeout: 30_000 });
    sessions.fail = true;
    await expect
      .poll(() => sessions.failures, { timeout: 15_000 })
      .toBeGreaterThan(0);
    await expect(help).toHaveCount(0);
    const error = panel.getByRole("alert").filter({
      hasText: "Session information could not be refreshed.",
    });
    await expect(error).toBeVisible();
    await expect(error.getByText(/^Snapshot captured /)).toBeVisible();
    const retry = error.getByRole("button", { name: "Refresh", exact: true });
    await expect(retry).toBeEnabled();
    const retryBounds = (await retry.boundingBox())!;
    const titleBounds = (await error.getByRole("heading").boundingBox())!;
    expect(Math.abs(retryBounds.x - titleBounds.x)).toBeLessThanOrEqual(1);
    const snapshotBounds = (await error.getByText(/^Snapshot captured /).boundingBox())!;
    expect(retryBounds.y).toBeGreaterThanOrEqual(snapshotBounds.y + snapshotBounds.height);
    await expect(
      panel.getByRole("cell", { name: fixture.blockerPid, exact: true }).first()
    ).toBeVisible();
    await error.scrollIntoViewIfNeeded();
    await capture(page, testInfo, `${viewport.label}-stale`, panel);
    await capture(page, testInfo, `${viewport.label}-stale-context`);
    const previousSnapshots = sessions.snapshots.length;
    sessions.fail = false;
    await retry.click();
    await expect
      .poll(() => sessions.snapshots.length, { timeout: 15_000 })
      .toBeGreaterThan(previousSnapshots);
    await expect(help).toBeVisible({ timeout: 15_000 });
    await expect(error).toHaveCount(0);
    await expect(panel.getByRole("button", { name: "Refresh", exact: true })).toHaveCount(0);
    await capture(page, testInfo, `${viewport.label}-refreshed`, panel);
  } finally {
    await fixture.cleanup();
  }
});
}

test("blocking remains visible without an Agent button when AI is disabled", async ({ page }) => {
  const env = loadTestEnv();
  const fixture = await createBlockingFixture(env);
  try {
    const requests = await stubProvider(page, false);
    await observeSessions(page, fixture.run.name);
    const panel = await openSessionPanel(page, env, fixture.task);
    await expect(panel.getByRole("cell", { name: fixture.blockerPid, exact: true }).first()).toBeVisible({ timeout: 30_000 });
    await expect(panel.getByRole("button", { name: "Ask Agent", exact: true })).toHaveCount(0);
    expect(requests).toEqual([]);
  } finally {
    await fixture.cleanup();
  }
});

test("a member without project access cannot obtain a blocking diagnosis", async ({ page }) => {
  const env = loadTestEnv();
  const fixture = await createBlockingFixture(env);
  const email = `blocking-restricted-${Date.now()}@example.com`;
  const password = "blocking-e2e-only-123";
  let created = false;
  try {
    await env.api.createUser(email, password, "Restricted blocking member");
    created = true;
    const restricted = await BytebaseApiClient.asUser(env.baseURL, email, password);
    await expect(restricted.getPlan(fixture.plan)).rejects.toThrow(/403|permission/i);
    await page.context().clearCookies();
    await loginBrowserContext(page.context(), env.baseURL, email, password);
    const requests = await stubProvider(page);
    await page.goto(`${env.baseURL}/${fixture.plan}`);
    await expect(page.getByText(/missing.*permission|permission.*denied|not found/i).first()).toBeVisible();
    await expect(page.getByTestId("task-run-session-panel")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Ask Agent", exact: true })).toHaveCount(0);
    expect(requests).toEqual([]);
  } finally {
    try {
      if (created) await env.api.deleteUser(email);
    } finally {
      await fixture.cleanup();
    }
  }
});
