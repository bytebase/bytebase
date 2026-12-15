// SQL Editor — result export workflow (PRs #20487 / #20491 / #20501).
//
// Export goes through the backend Export RPC and requires bb.sql.export. A
// user who holds it through a role (SQL Editor Exporter, Workspace Admin) sees
// the toolbar's Export button. A user without it (SQL Editor Read User) sees a
// "Request export" affordance in projects that allow just-in-time access, and
// an active export grant for the EXACT statement re-enables the real Export
// button.
//
// One file per sub-area (the repo convention): all export CUJs live here as
// describe blocks with describe-scoped setup, and the bug-lock is inlined
// alongside them (matching how sql-editor-result / -admin-mode keep their locks
// with the CUJs). The BYT-9656 lock deliberately does NOT use test.fail() — see
// its block for why (it asserts the current buggy state so it fails only when
// the bug's state changes, not on an unrelated setup error).
//
// Groups (CUJ ids from the QA session):
//   - Exporter role: C1 backend Export RPC, C9 password
//   - Read user + JIT on: C2 Request export, C3/C4 drawer pre-fill (export only)
//   - Read user + JIT off: C8 no affordance
//   - Read user, multi-statement: C10 one affordance above the tabs
//   - Read user with an active export grant: C7 exact-match re-enable,
//     C5 badge, C6 filter
//   - Masking ↔ export security (admin): no-leak without grant, reveal with grant
//   - Cancel (admin): Cancel aborts a running export and the server records it
//     as canceled
//   - BUG (BYT-9656): re-request of a revoked grant drops the Export pre-fill
//
// Owns its fixtures (API/psql for setup, browser for verification): it creates
// the two role users, binds them on the sample project, and removes the
// bindings and restores project JIT in afterAll. Each role signs in to its own
// browser context. Requires `psql` + `unzip` on PATH and an enterprise license
// (installed at bootstrap).

import {
  test,
  expect,
  type Browser,
  type BrowserContext,
  type Page,
} from "@playwright/test";
import { execFileSync } from "child_process";
import { loadTestEnv, type TestEnv } from "../framework/env";
import { BytebaseApiClient } from "../framework/api-client";
import { execSql, getInstancePgPort } from "../framework/psql";
import { signInBrowserAs } from "../framework/sign-in";
import { SqlEditorPage } from "./sql-editor.page";

test.setTimeout(180_000);

let env: TestEnv & { api: BytebaseApiClient };
let projectId: string;
let pgPort = "";
let sharedContext: BrowserContext;
let page: Page;
let sqlEditor: SqlEditorPage;

// Snapshot of the project JIT flag so the file-level afterAll restores the
// baseline other specs depend on.
let originalJIT = false;
// createActiveGrant + the masking reveal test flip allowSelfApproval; snapshot it
// so afterAll restores it (otherwise it leaks into later specs).
let originalSelfApproval = false;

// The shared password of this file's role users.
const TEST_PASSWORD = "e2e-export-pw-1!"; // NOSONAR — e2e fixture only

// Holds bb.sql.export through SQL Editor Exporter.
const EXPORTER = {
  email: "e2e-export-exporter@example.com",
  title: "E2E Export Exporter",
  authFile: ".auth/export-exporter.json",
  role: "roles/sqlEditorExporter",
};
// Can query but lacks bb.sql.export.
const READER = {
  email: "e2e-export-reader@example.com",
  title: "E2E Export Reader",
  authFile: ".auth/export-reader.json",
  role: "roles/sqlEditorReadUser",
};

type RoleContext = {
  context: BrowserContext;
  page: Page;
  sqlEditor: SqlEditorPage;
};

let exporter: RoleContext;
let reader: RoleContext;
// The reader's own API client: access grants belong to their creator.
let readerApi: BytebaseApiClient;

async function openAs(
  browser: Browser,
  user: { authFile: string },
): Promise<RoleContext> {
  // Clipboard permission so the C9 generate-password copy-gate hits its
  // SUCCESS path.
  const context = await browser.newContext({
    storageState: user.authFile,
    permissions: ["clipboard-read", "clipboard-write"],
  });
  const rolePage = await context.newPage();
  return {
    context,
    page: rolePage,
    sqlEditor: new SqlEditorPage(rolePage, env.baseURL),
  };
}

// Set the project JIT flag, then hard-reload the editor so the SQL editor
// store picks up the change (the project is cached per-tab; an in-flight API
// change doesn't invalidate that cache).
async function openEditorAs(
  rc: RoleContext,
  opts: { jit: boolean },
): Promise<void> {
  await env.api.updateProjectSettings(env.project, {
    allowJustInTimeAccess: opts.jit,
  });
  await rc.sqlEditor.gotoWithDb(projectId, env.instanceId, env.databaseId);
  await rc.page.waitForTimeout(1200);
}

// Create a grant for `query` as `creator` and drive it to ACTIVE. JIT grants
// open an approval issue even with no workspace approval rules; the workspace
// admin approves it, which needs self-approval when the admin is also the
// creator. The issue's approval flow can 404 for a beat right after creation,
// so retry approve until the grant activates.
async function createActiveGrant(
  creator: BytebaseApiClient,
  query: string,
  caps: { unmask: boolean; export: boolean },
): Promise<string> {
  const grant = await creator.createAccessGrant(env.project, {
    targets: [env.database],
    query,
    reason: "e2e export grant",
    unmask: caps.unmask,
    export: caps.export,
    ttlSeconds: 3600,
  });
  if (grant.status === "ACTIVE") return grant.name;
  await env.api.updateProjectSettings(env.project, { allowSelfApproval: true });
  await expect
    .poll(
      async () => {
        try {
          if (grant.issue) await env.api.approveIssue(grant.issue);
        } catch {
          /* approval flow not ready yet */
        }
        // Filter server-side by THIS grant's name (it keeps its name through
        // PENDING→ACTIVE) so the result is exactly our grant — independent of how
        // many other grants exist (a client-side scan of a status==ACTIVE page
        // could miss ours past pageSize, and matching by query/caps could pick a
        // stale grant from a prior CI retry against the same server).
        const r = await creator.searchMyAccessGrants(
          env.project,
          `name == "${grant.name}"`,
        );
        return r.accessGrants.some(
          (g) => g.name === grant.name && g.status === "ACTIVE",
        );
      },
      { timeout: 30_000, message: "grant should activate after approval" },
    )
    .toBe(true);
  return grant.name;
}

// Open the export drawer (after a query is on screen) and return it, ready at
// the Confirm step. Centralizes the click-Export + "Export Data" dialog + wait
// ritual that C1/C7/C9 and the masking export helper all need.
async function openExportDrawer(on: Page = page) {
  await on.getByRole("button", { name: /^Export$/ }).first().click();
  const drawer = on.getByRole("dialog").filter({ hasText: "Export Data" });
  await expect(drawer.getByText("Export rows")).toBeVisible({ timeout: 10_000 });
  return drawer;
}

// Remove this file's role users from the project IAM policy.
async function removeRoleBindings(): Promise<void> {
  const members = [EXPORTER, READER].map((u) => `user:${u.email}`);
  const policy = await env.api.getProjectIamPolicy(env.project);
  policy.bindings = policy.bindings
    .map((b) => ({ ...b, members: b.members.filter((m) => !members.includes(m)) }))
    .filter((b) => b.members.length > 0);
  await env.api.setProjectIamPolicy(env.project, policy);
}

test.beforeAll(async ({ browser }) => {
  test.setTimeout(180_000);
  env = loadTestEnv();
  projectId = env.project.split("/").pop()!;
  await env.api.login(env.adminEmail, env.adminPassword);
  pgPort = await getInstancePgPort(env);

  const project = (await env.api.getProject(env.project)) as {
    allowJustInTimeAccess?: boolean;
    allowSelfApproval?: boolean;
  };
  originalJIT = Boolean(project.allowJustInTimeAccess);
  originalSelfApproval = Boolean(project.allowSelfApproval);

  // A rerun against the same server finds the users already created.
  for (const u of [EXPORTER, READER]) {
    try {
      await env.api.createUser(u.email, TEST_PASSWORD, u.title);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      if (!msg.includes("(409)")) throw err;
    }
    await env.api.appendProjectBinding(env.project, u.role, [
      `user:${u.email}`,
    ]);
    await signInBrowserAs(browser, env.baseURL, u.email, TEST_PASSWORD, u.authFile);
  }
  exporter = await openAs(browser, EXPORTER);
  reader = await openAs(browser, READER);
  readerApi = await BytebaseApiClient.asUser(
    env.baseURL,
    READER.email,
    TEST_PASSWORD,
  );

  // Clipboard permission so the C9 generate-password copy-gate hits its
  // SUCCESS path; acceptDownloads so the masking tests can read the export zip.
  sharedContext = await browser.newContext({
    storageState: ".auth/state.json",
    permissions: ["clipboard-read", "clipboard-write"],
    acceptDownloads: true,
  });
  page = await sharedContext.newPage();
  sqlEditor = new SqlEditorPage(page, env.baseURL);
});

test.afterAll(async () => {
  // Restore each piece of mutated state independently so one failing restore
  // doesn't skip the others (and so a leak in one field is isolated).
  for (const restore of [
    removeRoleBindings,
    () =>
      env.api.updateProjectSettings(env.project, {
        allowJustInTimeAccess: originalJIT,
        allowSelfApproval: originalSelfApproval,
      }),
  ]) {
    try {
      await restore();
    } catch {
      /* best-effort restore */
    }
  }
  await exporter?.context.close();
  await reader?.context.close();
  await sharedContext?.close();
});

// --- Direct export with bb.sql.export from a role (C1, C9) ----------------

test.describe("Direct export with the SQL Editor Exporter role (C1, C9)", () => {
  test("running a query then Export opens the backend-export drawer and Confirm fires the Export RPC", async () => {
    const { page, sqlEditor } = exporter;
    // JIT on, so a missing Request export proves the role, not the project.
    await openEditorAs(exporter, { jit: true });
    await sqlEditor.runPreparedQuery("SELECT emp_no, first_name FROM employee LIMIT 5;");

    await expect(
      page.getByRole("button", { name: /^Export$/ }).first(),
    ).toBeVisible({ timeout: 10_000 });
    await expect(sqlEditor.requestExportButton).toHaveCount(0);
    const drawer = await openExportDrawer(page);
    await expect(drawer.getByText("Export format")).toBeVisible();
    // The format is a Select whose list renders in a popup outside the drawer.
    const formatSelect = drawer.getByRole("combobox");
    await expect(formatSelect).toHaveText("CSV");
    await formatSelect.click();
    for (const fmt of ["CSV", "JSON", "SQL", "XLSX"]) {
      await expect(
        page.getByRole("option", { name: fmt, exact: true }),
        `format option "${fmt}" must be offered`,
      ).toBeVisible();
    }
    // Re-pick the default to close the list without dismissing the drawer.
    await page.getByRole("option", { name: "CSV", exact: true }).click();
    await expect(formatSelect).toHaveText("CSV");
    await expect(
      drawer.getByText("Encrypt with password (Optional)"),
    ).toBeVisible();

    // "Wired vs works": Confirm must fire the backend Export RPC, not just
    // close the drawer. The Connect path is "/bytebase.v1.SQLService/Export"
    // — a "." precedes "SQLService", so match without a leading slash.
    const exportResponse = page.waitForResponse(
      (r) => r.url().includes("SQLService/Export"),
      { timeout: 20_000 },
    );
    await drawer.getByRole("button", { name: "Confirm", exact: true }).click();
    const resp = await exportResponse;
    expect(resp.ok(), "Export RPC should succeed").toBeTruthy();
  });

  test("Generate password fills an 8-character value (copy-gated) (C9)", async () => {
    const { page, sqlEditor } = exporter;
    await openEditorAs(exporter, { jit: originalJIT });
    await sqlEditor.runPreparedQuery("SELECT emp_no FROM employee LIMIT 2;");

    const drawer = await openExportDrawer(page);
    await drawer.getByRole("button", { name: "Generate password" }).click();

    // The password commits to the field ONLY after the clipboard copy
    // resolves (the copy-gate). With clipboard permission granted, the
    // success path fills an 8-char crypto-random value.
    const passwordInput = drawer.locator('input[type="password"]');
    await expect
      .poll(async () => (await passwordInput.inputValue()).length, {
        timeout: 5000,
        message: "generated password should fill the field after a successful copy",
      })
      .toBe(8);

    // Prove the copy-gate actually copied — not just that the field filled. The
    // contract is "commit to the field ONLY after the clipboard write succeeds",
    // so the clipboard must hold exactly the generated value.
    const fieldValue = await passwordInput.inputValue();
    const clipboard = await page.evaluate(() => navigator.clipboard.readText());
    expect(
      clipboard,
      "the generated password must have been copied to the clipboard",
    ).toBe(fieldValue);

    await drawer.getByRole("button", { name: "Cancel", exact: true }).click();
  });
});

// --- Without bb.sql.export, JIT on → Request export (C2, C3, C4) ----------

test.describe("Read user without bb.sql.export, JIT enabled (C2, C3, C4)", () => {
  test('the toolbar shows "Request export" instead of "Export"', async () => {
    const { page, sqlEditor } = reader;
    await openEditorAs(reader, { jit: true });
    await sqlEditor.runPreparedQuery("SELECT emp_no, first_name FROM employee LIMIT 5;");

    await expect(
      sqlEditor.requestExportButton.first(),
    ).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: /^Export$/ })).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Copy", exact: true }).first(),
    ).toBeVisible();
  });

  test('the export-blocked "Request export" CTA opens the grant drawer pre-filled with the statement, DB, and Export checked (unmask not)', async () => {
    const { page, sqlEditor } = reader;
    await openEditorAs(reader, { jit: true });
    const statement = "SELECT emp_no, last_name FROM employee LIMIT 4;";
    await sqlEditor.runPreparedQuery(statement);

    await sqlEditor.requestExportButton.first().click();

    const drawer = sqlEditor.accessGrantDrawer;
    await expect(drawer).toBeVisible({ timeout: 10_000 });
    await expect(drawer.getByText(statement)).toBeVisible();
    await expect(drawer.getByText(env.databaseId, { exact: false })).toBeVisible();

    // C4: the RequestExportButton scopes its pre-fill to the EXPORT capability
    // (#20516 changed it from unmask+export to export-only — the export-blocked
    // CTA requests export, not unmasking). So Export is pre-checked and Unmask is
    // left for the user to opt into.
    await expect(
      drawer.getByRole("checkbox", { name: "Export the query result" }),
      "Export must be pre-checked",
    ).toBeChecked();
    await expect(
      drawer.getByRole("checkbox", { name: "See unmasked sensitive data" }),
      "Unmask must NOT be pre-checked by Request-export (#20516)",
    ).not.toBeChecked();

    await page.keyboard.press("Escape");
  });

  test("submitting a Request-export creates a grant with export=true and unmask=false (BYT-9654 end-to-end)", async () => {
    // BYT-9654 end-to-end: the C4 sibling above proves the drawer PRE-FILL
    // (Export checked, Unmask not). This proves the SUBMITTED grant carries the
    // same capabilities — an export request must not silently escalate into an
    // unmask request that approvers would unknowingly grant.
    const { sqlEditor } = reader;
    await openEditorAs(reader, { jit: true });
    // Unique statement so we can find exactly this grant via the API.
    const marker = Date.now();
    const statement = `SELECT emp_no FROM employee WHERE emp_no = ${marker % 100000} LIMIT 1;`;
    await sqlEditor.runPreparedQuery(statement);

    await sqlEditor.requestExportButton.first().click();

    const drawer = sqlEditor.accessGrantDrawer;
    await expect(drawer).toBeVisible({ timeout: 10_000 });
    // Leave the pre-filled capabilities untouched (Export checked, Unmask not).
    await expect(
      drawer.getByRole("checkbox", { name: "Export the query result" }),
    ).toBeChecked();
    await expect(
      drawer.getByRole("checkbox", { name: "See unmasked sensitive data" }),
    ).not.toBeChecked();

    // Reason is the only field the user must fill (targets, query, and a 4h
    // duration are pre-filled by RequestExportButton). The drawer ALSO contains
    // a Monaco editor whose hidden textarea has class "inputarea" — exclude it so
    // we target the real Reason <textarea>.
    const reason = drawer.locator('textarea:not([class*="inputarea"])').first();
    await expect(reason).toBeVisible({ timeout: 10_000 });
    await reason.click();
    await reason.fill("e2e BYT-9654 export request");
    await expect(reason).toHaveValue("e2e BYT-9654 export request");
    const submit = drawer.locator("[data-submit-btn]");
    await expect(submit).toBeEnabled({ timeout: 8000 });
    await submit.click();

    // The created grant (PENDING or ACTIVE) must carry export=true, unmask=false.
    let createdName = "";
    await expect
      .poll(
        async () => {
          const r = await readerApi.searchMyAccessGrants(env.project);
          const g = r.accessGrants.find((x) => x.query === statement);
          if (!g) return "not-found";
          createdName = g.name;
          // The API omits `unmask` when false (returns undefined), so coerce to
          // boolean: the contract is export=true, unmask NOT set.
          return `export=${!!g.export},unmask=${!!g.unmask}`;
        },
        {
          timeout: 20_000,
          message: "the submitted Request-export grant should be created",
        },
      )
      .toBe("export=true,unmask=false");

    // Clean up the grant we created so it doesn't leak into sibling describes.
    if (createdName) await env.api.revokeAccessGrant(createdName).catch(() => {});
  });
});

// --- Without bb.sql.export, JIT off → no export affordance (C8) -----------

test.describe("Read user without bb.sql.export, JIT disabled (C8)", () => {
  test("neither an Export button nor a Request-export button is shown", async () => {
    const { page, sqlEditor } = reader;
    await openEditorAs(reader, { jit: false });
    await sqlEditor.runPreparedQuery("SELECT emp_no FROM employee LIMIT 3;");

    await expect(
      page.getByRole("button", { name: "Copy", exact: true }).first(),
    ).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: /^Export$/ })).toHaveCount(0);
    await expect(
      sqlEditor.requestExportButton,
    ).toHaveCount(0);
  });
});

test.describe("Multi-statement and batch export access checks (C10)", () => {
  let page: Page;
  let editor: SqlEditorPage;
  const lookup = "**/bytebase.v1.AccessGrantService/SearchMyAccessGrants";
  const query = "SELECT 'row-' || generate_series(1, 1000) AS sample_value;";

  test.beforeEach(async ({ browser }) => {
    await env.api.updateProjectSettings(env.project, { allowJustInTimeAccess: true });
    page = await browser.newPage({
      storageState: READER.authFile,
      viewport: { width: 1440, height: 750 },
    });
    editor = new SqlEditorPage(page, env.baseURL);
    await page.goto(`${env.baseURL}/sql-editor/${env.project}`);
    await page.getByRole("region", { name: "Databases", exact: true })
      .getByRole("button", { name: env.database, exact: true }).click();
    await expect(page.getByRole("code").first()).toBeVisible();
  });

  test.afterEach(async () => {
    await page?.close();
  });

  test("two SELECTs render Query #1 / #2 tabs with a single Request-export control above them", async () => {
    await editor.runPreparedQuery("SELECT 1 AS a; SELECT 2 AS b;");

    await expect(
      page.getByRole("tab", { name: /Query\s*#1/ }).first(),
    ).toBeVisible({ timeout: 10_000 });
    await expect(
      page.getByRole("tab", { name: /Query\s*#2/ }).first(),
    ).toBeVisible();
    await expect(editor.requestExportButton).toHaveCount(1);
  });

  async function failGrantLookup() {
    await page.route(lookup, (route) => route.fulfill({
      status: 500,
      json: { code: "internal", message: "Grant lookup unavailable" },
    }));
  }

  async function checkVirtualScroll() {
    await expect(page.getByText(/Grant lookup unavailable/)).toHaveCount(0);
    const grid = page.locator("[data-query-result-table-grid]:visible").first();
    const first = grid.getByText("row-1", { exact: true });
    const last = grid.getByText("row-1000", { exact: true });
    await grid.evaluate((node) => {
      node.scrollTop = 0;
      node.scrollIntoView({ block: "center" });
    }, undefined, { timeout: 10000 });
    await expect(first).toBeInViewport({ ratio: 1 });
    await expect(last).toHaveCount(0);
    await grid.evaluate((node) => { node.scrollTop = node.scrollHeight; });
    await expect(last).toBeInViewport({ ratio: 1 });
    await expect(first).toHaveCount(0);
    await expect(grid.getByText("sample_value", { exact: true })).toBeInViewport({ ratio: 1 });
  }

  test("a multi-statement lookup failure keeps large results virtualized", async () => {
    await failGrantLookup();
    await editor.setEditorContent(`${query} SELECT 2;`);
    await editor.runButton.click();
    await expect(page.getByRole("tab", { name: /Query\s*#2/ })).toBeVisible();
    await expect(page.getByRole("alert").filter({ hasText: "Could not check export access." })).toBeVisible();
    await checkVirtualScroll();
  });

  test("a failed check leaves Retry and the virtualized batch result reachable at the minimum split", async () => {
    const group = await env.api.createDatabaseGroup(
      env.project,
      `batch-lookup-${Date.now()}`,
      "Batch lookup test",
      'resource.database_name.startsWith("hr_")',
    );
    try {
      await page.locator("button").filter({ hasText: env.databaseId }).first().click();
      const picker = page.getByRole("dialog");
      await picker.getByRole("tab", { name: "Database Group" }).click();
      await picker.getByText("Batch lookup test").click();
      await expect(picker).toBeHidden();

      await failGrantLookup();
      await editor.setEditorContent(query);
      await editor.runButton.click();
      const batchError = page.getByRole("alert").filter({
        hasText: "Could not check export access for this batch.",
      });
      await expect(batchError).toBeVisible();

      const split = page.locator('[data-separator][aria-orientation="horizontal"]');
      await split.press("End");
      await checkVirtualScroll();
      const lookupErrors = page.getByRole("alert").filter({
        hasText: "Could not check export access",
      });
      await expect(page.getByRole("button", { name: /Checking export access/ })).toHaveCount(0);
      await expect(lookupErrors).toHaveCount(1);

      await page.unroute(lookup);
      const [response] = await Promise.all([
        page.waitForResponse(lookup),
        batchError.getByRole("button", { name: "Retry" }).click(),
      ]);
      expect(response.ok()).toBe(true);
      await expect(editor.requestExportButton).toHaveCount(2);
      await expect(lookupErrors).toHaveCount(0);
      await checkVirtualScroll();
    } finally {
      await env.api.deleteDatabaseGroup(group.name);
    }
  });
});

// --- A read user's active export grant re-enables Export for its exact
//     statement (C7), surfaces an Export badge (C5), and is filterable (C6) --

test.describe("Active export grant without bb.sql.export (C5, C6, C7)", () => {
  const GRANTED_STATEMENT =
    "SELECT emp_no, first_name, last_name FROM employee LIMIT 6;";
  const UNGRANTED_STATEMENT = "SELECT emp_no FROM employee LIMIT 6;";
  let grantedAccessName = "";

  test.beforeAll(async () => {
    await env.api.updateProjectSettings(env.project, {
      allowJustInTimeAccess: true,
    });
    grantedAccessName = await createActiveGrant(readerApi, GRANTED_STATEMENT, {
      unmask: true,
      export: true,
    });
  });

  test.afterAll(async () => {
    // Best-effort: revokeAccessGrant now throws on non-OK, so guard the teardown
    // so a transient cleanup failure can't fail the suite after the tests passed.
    try {
      if (grantedAccessName) await env.api.revokeAccessGrant(grantedAccessName);
    } catch {
      /* best-effort */
    }
  });

  test.beforeEach(async () => {
    await reader.sqlEditor.gotoWithDb(projectId, env.instanceId, env.databaseId);
    await reader.page.waitForTimeout(1000);
  });

  test("the granted statement re-enables Export AND exporting under the grant succeeds (C7)", async () => {
    const { page, sqlEditor } = reader;
    await sqlEditor.runPreparedQuery(GRANTED_STATEMENT);

    const exportButton = page.getByRole("button", { name: /^Export$/ }).first();
    await expect(exportButton).toBeVisible({ timeout: 10_000 });
    await expect(
      sqlEditor.requestExportButton,
    ).toHaveCount(0);

    await exportButton.hover();
    // The tooltip attributes the export to the grant. #20513 made the headline
    // "Export available via issue \"<title>\"" when the grant has an approval
    // issue (ours does), falling back to "Export enabled by access grant"
    // otherwise (or before the issue title resolves) — accept either.
    await expect(
      page.getByText(/Export (available via issue|enabled by access grant)/),
    ).toBeVisible({ timeout: 5000 });

    // Not just "the button shows" — actually export. Without bb.sql.export the
    // backend must honor the export grant, so Confirm fires a successful Export
    // RPC. (We can't read ExportResponse.applied_access_grant here: the Export RPC
    // uses the Connect protobuf codec, so the response body is binary protobuf —
    // the zip-bearing ExportResponse — not JSON. The grant-vs-ACL authorization is
    // a backend concern covered by backend tests; here we prove the UI exports
    // end-to-end under the grant.)
    const drawer = await openExportDrawer(page);
    const exportResponse = page.waitForResponse(
      (r) => r.url().includes("SQLService/Export"),
      { timeout: 20_000 },
    );
    await drawer.getByRole("button", { name: "Confirm", exact: true }).click();
    const resp = await exportResponse;
    expect(
      resp.ok(),
      "exporting under an active export grant must succeed",
    ).toBeTruthy();
  });

  test("running a DIFFERENT statement keeps export gated (Request export, no Export) (C7)", async () => {
    const { page, sqlEditor } = reader;
    await sqlEditor.runPreparedQuery(UNGRANTED_STATEMENT);

    await expect(
      sqlEditor.requestExportButton.first(),
    ).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: /^Export$/ })).toHaveCount(0);
  });

  test("the granted access is listed in the ACCESS pane with an Export badge (C5)", async () => {
    const { page, sqlEditor } = reader;
    await sqlEditor.gutterAccessTab.click();
    await page.waitForTimeout(1000);

    const grantRow = page
      .locator("div.border-b")
      .filter({ hasText: GRANTED_STATEMENT })
      .first();
    await expect(grantRow).toBeVisible({ timeout: 10_000 });
    await expect(
      grantRow.getByText("Export", { exact: true }),
      "the access grant must carry an Export badge",
    ).toBeVisible();
    await expect(grantRow.getByText("Unmask", { exact: true })).toBeVisible();
  });

  test('filtering the ACCESS pane by export "No" hides the export grant (C6)', async () => {
    const { page, sqlEditor } = reader;
    await sqlEditor.gutterAccessTab.click();
    await page.waitForTimeout(1000);
    await expect(page.getByText(GRANTED_STATEMENT).first()).toBeVisible({
      timeout: 10_000,
    });

    const searchRow = page
      .locator("div")
      .filter({ has: sqlEditor.requestAccessGrantButton })
      .last();
    await searchRow.locator("input").first().click();
    await page
      .getByText("Filter by whether the grant allows exporting the query result")
      .click();
    await page.getByText("No", { exact: true }).click();
    await page.waitForTimeout(800);

    await expect(page.getByText(GRANTED_STATEMENT)).toHaveCount(0);
    await expect(page.getByText("No access grants")).toBeVisible({
      timeout: 5000,
    });
  });
});

// --- Masking ↔ export security contract -----------------------------------
//
// Exporting a MASKED column must not leak the plaintext (no grant); an active
// unmask grant for the exact statement reveals it. We download the real export
// zip and inspect the CSV bytes — a leak only shows in the file, not on screen.

test.describe("Masking ↔ export security", () => {
  const SEMANTIC_TYPE_ID = "bb.export-mask-qa";
  const SCHEMA = "qa_export_mask";
  const TABLE = "secret";
  const COLUMN = "ssn";
  const SECRET_1 = "QASECRETVALUEAAA";
  const SECRET_2 = "QASECRETVALUEBBB";
  // The distinctive shared token in both secrets. With a FULL mask the whole
  // value becomes MASK_MARKER, so this token must be wholly absent from a masked
  // export — asserting only the full 16-char value is too weak, because a PARTIAL
  // mask intentionally reveals substrings and would let the recognizable token
  // leak while the test stayed green.
  const SECRET_TOKEN = "QASECRETVALUE";
  // A UNIQUE full-mask substitution — not Bytebase's default "******". Asserting
  // a unique marker proves OUR semantic type actually applied: if it silently
  // failed to apply, the column would render plaintext (no masking rules exist on
  // the fresh server) or a default "******", and this marker would be absent.
  const MASK_MARKER = "QAEXPORTMASKED";
  const STATEMENT = `SELECT id, ${COLUMN} FROM ${SCHEMA}.${TABLE} ORDER BY id;`;
  let unmaskGrantName = "";
  // Snapshot the SEMANTIC_TYPES setting so afterAll restores it (we overwrite it
  // here, which would otherwise clobber it for later specs).
  let originalSemanticTypes: unknown = null;

  function readExportedCsv(zipPath: string): string {
    return execFileSync("unzip", ["-p", zipPath, "*.result.csv"], {
      encoding: "utf-8",
    });
  }

  // Run STATEMENT, click Export → Confirm, return the exported CSV text.
  async function exportStatementToCsv(): Promise<string> {
    await sqlEditor.runPreparedQuery(STATEMENT);
    const drawer = await openExportDrawer();
    // Bind the download to the backend Export RPC: the masking we're verifying is
    // server-side, so the exported bytes MUST come from SQLService/Export — not a
    // client-side dump of the (already-masked) result grid. Waiting on both proves
    // the masked CSV is the backend's output.
    const exportRpc = page.waitForResponse(
      (r) => r.url().includes("SQLService/Export"),
      { timeout: 20_000 },
    );
    const downloadPromise = page.waitForEvent("download", { timeout: 20_000 });
    await drawer.getByRole("button", { name: "Confirm", exact: true }).click();
    const resp = await exportRpc;
    expect(resp.ok(), "the masked export must come from the backend Export RPC").toBeTruthy();
    const download = await downloadPromise;
    return readExportedCsv(await download.path());
  }

  test.beforeAll(async () => {
    // The admin holds bb.sql.export, so the Export button shows; JIT on for
    // the grant test.
    await env.api.updateProjectSettings(env.project, {
      allowJustInTimeAccess: true,
    });

    // Snapshot then register a FULL-mask semantic type. The masker resolves a
    // column's algorithm from this registered setting by id (masking_evaluator.go),
    // and FullMasker replaces the ENTIRE value with the substitution — so the
    // masked cell is exactly MASK_MARKER and NO plaintext substring survives.
    // (A partial/range mask would expose substrings and make a "no leak" check
    // meaningless.)
    originalSemanticTypes =
      (await env.api.getSetting("SEMANTIC_TYPES"))?.value ?? null;
    await env.api.upsertSetting(
      "SEMANTIC_TYPES",
      {
        semanticType: {
          types: [
            {
              id: SEMANTIC_TYPE_ID,
              title: "QA Export Mask",
              description: "masking ↔ export e2e",
              algorithm: { fullMask: { substitution: MASK_MARKER } },
            },
          ],
        },
      },
      "value.semantic_type",
    );

    // Create the table with known plaintext via psql, sync, then mask the
    // column through the catalog (note the nested columns:{columns:[...]} shape).
    execSql(env.databaseId, pgPort, `DROP SCHEMA IF EXISTS ${SCHEMA} CASCADE`);
    execSql(env.databaseId, pgPort, `CREATE SCHEMA ${SCHEMA}`);
    execSql(
      env.databaseId,
      pgPort,
      `CREATE TABLE ${SCHEMA}.${TABLE} (id INT PRIMARY KEY, ${COLUMN} TEXT)`,
    );
    execSql(
      env.databaseId,
      pgPort,
      `INSERT INTO ${SCHEMA}.${TABLE} VALUES (1, '${SECRET_1}'), (2, '${SECRET_2}')`,
    );
    await env.api.syncDatabase(env.database);
    await env.api.updateCatalog(env.database, {
      name: `${env.database}/catalog`,
      schemas: [
        {
          name: SCHEMA,
          tables: [
            {
              name: TABLE,
              columns: {
                columns: [{ name: COLUMN, semanticType: SEMANTIC_TYPE_ID }],
              },
            },
          ],
        },
      ],
    });
  });

  test.afterAll(async () => {
    // Restore each mutation independently and clean up the catalog: drop the
    // schema THEN re-sync so Bytebase forgets the masked table's metadata, and
    // restore the SEMANTIC_TYPES setting we overwrote.
    try {
      if (unmaskGrantName) await env.api.revokeAccessGrant(unmaskGrantName);
    } catch {
      /* best-effort */
    }
    try {
      execSql(env.databaseId, pgPort, `DROP SCHEMA IF EXISTS ${SCHEMA} CASCADE`);
      await env.api.syncDatabase(env.database);
    } catch {
      /* best-effort */
    }
    try {
      await env.api.upsertSetting(
        "SEMANTIC_TYPES",
        originalSemanticTypes ?? { semanticType: { types: [] } },
        "value.semantic_type",
      );
    } catch {
      /* best-effort */
    }
  });

  test("exporting a masked column does NOT leak the plaintext (no grant)", async () => {
    await sqlEditor.gotoWithDb(projectId, env.instanceId, env.databaseId);
    await page.waitForTimeout(1000);

    await sqlEditor.runPreparedQuery(STATEMENT);
    // No recognizable plaintext on screen (the full mask renders MASK_MARKER).
    await expect(
      page.locator(`text=${SECRET_TOKEN}`),
      "no recognizable plaintext substring may be visible on screen without a grant",
    ).toHaveCount(0);

    const csv = await exportStatementToCsv();
    // Airtight no-leak: the distinctive token must be wholly absent (full mask),
    // not just the full 16-char value.
    expect(
      csv.includes(SECRET_TOKEN) ||
        csv.includes(SECRET_1) ||
        csv.includes(SECRET_2),
      `export leaked recognizable plaintext — CSV:\n${csv}`,
    ).toBe(false);
    // And the masked rows are actually present (not an empty/zero-row export):
    // the masked marker proves both that rows exist and that masking produced
    // the no-leak result.
    expect(
      csv.includes(MASK_MARKER),
      `expected ${csv.split("\n").length - 1} masked rows with the mask marker, CSV:\n${csv}`,
    ).toBe(true);
    expect(csv).toContain(COLUMN);
  });

  test("an active unmask grant for the exact statement reveals the plaintext in the export", async () => {
    await env.api.updateProjectSettings(env.project, {
      allowSelfApproval: true,
    });
    unmaskGrantName = await createActiveGrant(env.api, STATEMENT, {
      unmask: true,
      export: true,
    });

    await sqlEditor.gotoWithDb(projectId, env.instanceId, env.databaseId);
    await page.waitForTimeout(1000);

    await sqlEditor.runPreparedQuery(STATEMENT);
    await expect(page.locator(`text=${SECRET_1}`).first()).toBeVisible({
      timeout: 10_000,
    });

    const csv = await exportStatementToCsv();
    expect(
      csv,
      `with an unmask grant the export must reveal the plaintext, got:\n${csv}`,
    ).toContain(SECRET_1);
  });
});

// --- Canceling a running export --------------------------------------------

test.describe("Canceling a running export", () => {
  test("Cancel aborts the Export request quietly and query history records the export as canceled", async () => {
    await sqlEditor.gotoWithDb(projectId, env.instanceId, env.databaseId);
    // The export reruns the statement, so pg_sleep keeps it running long
    // enough to cancel.
    const marker = `export-cancel-${Date.now()}`;
    await sqlEditor.runPreparedQuery(`SELECT pg_sleep(4), '${marker}' AS marker;`);

    const drawer = await openExportDrawer();
    const abortedExport = page.waitForEvent("requestfailed", {
      predicate: (r) => r.url().includes("SQLService/Export"),
      timeout: 10_000,
    });
    await drawer.getByRole("button", { name: "Confirm", exact: true }).click();
    await expect(drawer.getByRole("progressbar")).toBeVisible();

    await drawer.getByRole("button", { name: "Cancel", exact: true }).click();
    await abortedExport;
    await expect(drawer).toBeHidden();

    await expect
      .poll(
        async () => {
          const { queryHistories = [] } = await env.api.searchQueryHistories(
            env.project,
            `type == "EXPORT" && statement.contains("${marker}")`,
          );
          return queryHistories[0]?.error;
        },
        { timeout: 15_000, message: "the canceled export should be in query history" },
      )
      .toBe("canceled: the request was canceled before the query finished");
    await expect(page.getByText("Failed to export data")).toHaveCount(0);
    await expect(page.getByText(/Canceled/)).toHaveCount(0);
  });
});

// --- REGRESSION GUARD (BYT-9656, FIXED) -----------------------------------
//
// Re-requesting a revoked grant from the ACCESS pane must restore BOTH the
// Unmask AND Export capabilities the original grant held. BYT-9656 was the bug
// where Export was dropped (AccessPane forwarded `unmask` but not `export`).
//
// FIXED in #20516 ("chore: update access ui"): AccessPane now renders
// `<AccessGrantRequestDrawer ... export={pendingCreate?.export}>`, so the
// re-request drawer pre-checks Export again. This started life as a `test.fail`
// -free bug-lock asserting the buggy `Export not.toBeChecked()` state; verified
// against main that the fix flips it (Export now checked), so it is now a
// forward regression guard asserting both capabilities are preserved.

test.describe("Re-requesting a revoked grant restores Unmask AND Export (BYT-9656)", () => {
  const REVOKED_STATEMENT = "SELECT emp_no, first_name FROM employee LIMIT 9;";

  test.beforeAll(async () => {
    await env.api.updateProjectSettings(env.project, {
      allowJustInTimeAccess: true,
    });
    // Seed an unmask+export grant, then revoke it so the ACCESS pane offers
    // a "Re-request" affordance for it. (revokeAccessGrant throws on non-OK,
    // so a failed revoke surfaces here instead of silently leaving it ACTIVE.)
    const name = await createActiveGrant(env.api, REVOKED_STATEMENT, {
      unmask: true,
      export: true,
    });
    await env.api.revokeAccessGrant(name);
  });

  test("re-request restores both the Unmask and Export capabilities of the original grant", async () => {
    await sqlEditor.gotoWithDb(projectId, env.instanceId, env.databaseId);
    await page.waitForTimeout(1000);
    await sqlEditor.gutterAccessTab.click();
    await page.waitForTimeout(1000);

    // The default filter is status ACTIVE + PENDING, which hides REVOKED
    // grants. Clear all filters (the AdvancedSearch clear-all button — the
    // only `rounded-full mr-1` button on screen with no query run, so no
    // result scroll buttons). Class locator is acceptable for a bug-lock.
    await page.locator("button.rounded-full.mr-1").first().click();
    await page.waitForTimeout(800);

    // Hard preconditions — a failure here is a REAL failure, not the bug.
    // Scope to the grant ITEM (`div.border-b` is the AccessGrantItem root), not a
    // plain `div...first()` which resolves to the whole list container. Earlier
    // describes leave their own grants REVOKED, so several "Revoked" badges are
    // on screen — only this item carries REVOKED_STATEMENT.
    const grantRow = page
      .locator("div.border-b")
      .filter({ hasText: REVOKED_STATEMENT })
      .first();
    await expect(grantRow).toBeVisible({ timeout: 10_000 });
    await expect(grantRow.getByText("Revoked", { exact: true })).toBeVisible();
    // Precondition: the grant we re-request MUST be an export grant (carries the
    // Export badge). This pins the lock: if we ever re-requested a non-export
    // grant, Export-unchecked would be correct, not the bug — so prove it here.
    await expect(
      grantRow.getByText("Export", { exact: true }),
      "the revoked grant must be an export grant (Export badge) for this lock to be meaningful",
    ).toBeVisible();
    await grantRow.getByRole("button", { name: "Re-request" }).click();

    const drawer = sqlEditor.accessGrantDrawer;
    await expect(drawer).toBeVisible({ timeout: 10_000 });

    // Both capabilities the original grant held must be pre-checked on
    // re-request. Unmask was always carried over; Export is the one BYT-9656
    // dropped and #20516 restored — this is the assertion that guards it.
    await expect(
      drawer.getByRole("checkbox", { name: "See unmasked sensitive data" }),
      "Unmask must be pre-checked on re-request",
    ).toBeChecked();
    await expect(
      drawer.getByRole("checkbox", { name: "Export the query result" }),
      "BYT-9656 regression guard: Export must be pre-checked on re-request of an " +
        "export grant (AccessPane must forward `export`)",
    ).toBeChecked();
  });
});
