// Workspace → Instances → Add instance: the connection form (3.23: #21396,
// #21419, #21449, #21454).
//
// The form validates the relevant fields before testing or creating,
// offers an explicit Test Connection with inline recovery guidance on failure,
// asks before creating an instance whose connection failed, and edits secrets
// through SecretInput: "Unchanged" until touched, an explicit clear, and the
// form's Cancel to discard.
//
// The connection target is the suite's own sample Postgres, reached over its
// Unix socket directory (the sample instance registers `/tmp` as its host), so
// the success path needs no network and no extra database.

import { test, expect, type BrowserContext, type Page } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { loadTestEnv, type TestEnv } from "../framework/env";
import type { BytebaseApiClient } from "../framework/api-client";

const INSTANCE = enUS.instance;
const RECOVERY = enUS.instance["connection-recovery"];
const COMMON = enUS.common;

test.setTimeout(120_000);

let env: TestEnv & { api: BytebaseApiClient };
let sharedContext: BrowserContext;
let page: Page;
// The sample Postgres' admin data source: host (socket dir), port, user.
let sample: { host: string; port: string; username: string };
const createdInstances: string[] = [];

test.beforeAll(async ({ browser }) => {
  env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const instance = await env.api.getInstance(env.instance);
  const admin = instance.dataSources.find((ds) => ds.type === "ADMIN") ?? instance.dataSources[0];
  if (!admin?.host || !admin.port || !admin.username) {
    throw new Error(
      `sample instance ${env.instance} has no usable admin data source: ${JSON.stringify(instance.dataSources)}`,
    );
  }
  sample = { host: admin.host, port: admin.port, username: admin.username };
  sharedContext = await browser.newContext({ storageState: ".auth/state.json" });
  page = await sharedContext.newPage();
});

test.afterAll(async () => {
  for (const name of createdInstances) {
    await env.api.deleteInstance(name).catch((e) => console.warn("cleanup failed:", name, e));
  }
  await sharedContext?.close();
});

const hostname = () => page.getByRole("textbox", { name: "Hostname *" });
const port = () => page.getByRole("textbox", { name: "Port", exact: true });
const username = () => page.getByRole("textbox", { name: "Username", exact: true });
const testConnection = () => page.getByRole("button", { name: INSTANCE["test-connection"], exact: true });
const create = () => page.getByRole("button", { name: "Create", exact: true });

async function gotoNewPostgresInstance(): Promise<void> {
  await page.goto(`${env.baseURL}/instances/new`);
  await page.getByRole("radiogroup", { name: "Engine", exact: true })
    .getByText("PostgreSQL", { exact: true }).click();
  await expect(hostname()).toBeVisible();
  await expect(hostname()).toHaveValue("");
}

test("both actions focus the empty hostname without testing or creating", async () => {
  await gotoNewPostgresInstance();
  const requests: string[] = [];
  const rpc = "**/bytebase.v1.InstanceService/CreateInstance*";
  await page.route(rpc, (route) => {
    requests.push(route.request().url());
    return route.abort();
  });
  try {
    await expect(testConnection()).toBeEnabled();
    await expect(create()).toBeEnabled();
    await hostname().click();
    await page.keyboard.press("Tab");
    await expect(hostname()).toHaveAttribute("aria-invalid", "true");
    await expect(hostname()).not.toBeFocused();
    await testConnection().click();
    await expect(hostname()).toBeFocused();
    await expect(page.getByRole("alert").filter({ hasText: INSTANCE.validation.required }).first()).toBeInViewport();
    await create().press("Enter");
    await expect(hostname()).toBeFocused();
    await expect(hostname()).toBeInViewport();
    expect(requests).toEqual([]);
  } finally {
    await page.unroute(rpc);
  }
});

test("connection validation is independent of the instance name and ID", async () => {
  await gotoNewPostgresInstance();
  const name = page.getByRole("textbox", { name: "Instance Name *" });
  await name.fill("");
  await hostname().fill(sample.host);
  await port().fill(sample.port);
  await username().fill(sample.username);
  await expect(create()).toBeEnabled();
  await testConnection().press("Enter");
  await expect(page.getByText(INSTANCE["successfully-connected-instance"])).toBeVisible({ timeout: 20_000 });
  await create().click();
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute("aria-invalid", "true");
  await expect(page).toHaveURL(/\/instances\/new$/);
});

test("Create focuses invalid metadata in order even with valid connection fields", async () => {
  await gotoNewPostgresInstance();
  await hostname().fill(sample.host);
  await port().fill(sample.port);
  await username().fill(sample.username);
  await page.getByRole("button", { name: "Edit", exact: true }).first().click();
  const id = page.getByRole("textbox", { name: /Instance ID/ });
  const original = await id.inputValue();
  await id.fill("INVALID ID");
  await expect(id).toHaveAttribute("aria-invalid", "true");
  await create().click();
  await expect(id).toBeFocused();
  await id.fill(original);
  await expect(id).not.toHaveAttribute("aria-invalid", "true");
  await page.getByRole("button", { name: "Add label", exact: true }).click();
  const key = page.getByPlaceholder("Label key...");
  await create().press("Enter");
  await expect(key).toBeFocused();
  await expect(key).toHaveAttribute("aria-invalid", "true");
  await expect(page).toHaveURL(/\/instances\/new$/);
});

test("Hive restores the Kerberos draft and focuses its missing keytab", async () => {
  await page.goto(`${env.baseURL}/instances/new`);
  await page.getByRole("radiogroup", { name: "Engine", exact: true }).getByText("Hive", {exact:true}).click();
  await hostname().fill("hive.example.com");
  const authentication = page.getByRole("combobox", { name: INSTANCE.authentication });
  await authentication.click();
  await page.getByRole("option", { name: INSTANCE.kerberos, exact: true }).click();
  const primary = page.getByPlaceholder(INSTANCE["kerberos-primary-placeholder"],{exact:true});
  const realm = page.getByPlaceholder(INSTANCE["kerberos-realm-placeholder"],{exact:true});
  const kdc = page.getByPlaceholder(INSTANCE["kerberos-kdc-host-placeholder"]);
  await primary.fill("reader");
  await realm.fill("EXAMPLE.COM");
  await kdc.fill("kdc.example.com");
  await testConnection().press("Enter");
  const upload = page.getByLabel(INSTANCE["keytab-file"], { exact: true });
  await expect(upload).toBeFocused();
  await expect(upload).toHaveAttribute("aria-invalid", "true");
  await upload.setInputFiles({ name:"test.keytab", mimeType:"application/octet-stream", buffer:Buffer.from("sample") });
  await expect(testConnection()).toBeEnabled();
  await authentication.click();
  await page.getByRole("option", { name: COMMON.password, exact: true }).click();
  await expect(upload).toHaveCount(0);
  await authentication.click();
  await page.getByRole("option", { name: INSTANCE.kerberos, exact: true }).click();
  await expect(primary).toHaveValue("reader");
  await expect(realm).toHaveValue("EXAMPLE.COM");
  await expect(kdc).toHaveValue("kdc.example.com");
  await expect(page.getByText("test.keytab")).toBeVisible();
  await expect(testConnection()).toBeEnabled();
});

test.describe("Test Connection explains an unreachable host (I2)", () => {
  test("retest without dismissing feedback and invalidate the result on edit", async () => {
    await gotoNewPostgresInstance();
    await hostname().fill("127.0.0.1");
    await port().fill("1");
    await expect(testConnection()).toBeEnabled();
    await testConnection().click();

    const warning = page.getByRole("alert").filter({ hasText: RECOVERY.network.refused });
    await expect(warning).toBeInViewport({ timeout: 20_000 });
    await expect(page.locator('[data-slot="toast-close"]')).toHaveCount(0);
    await expect(warning.locator("details")).not.toHaveAttribute("open");
    await warning.locator("summary").click();
    await expect(warning.locator("details")).toContainText(/connection refused/i);
    await expect(testConnection()).toBeInViewport();
    // Still on the form: nothing was created.
    await expect(page).toHaveURL(/\/instances\/new$/);

    const retried = page.waitForResponse((response) =>
      response.url().endsWith("/bytebase.v1.InstanceService/CreateInstance"),
    );
    await testConnection().click();
    await retried;
    await expect(warning).toBeVisible();
    await port().fill("5432");
    await expect(warning).toHaveCount(0);
    await expect(hostname()).toHaveValue("127.0.0.1");
  });

  test("review the incomplete tunnel without testing and keep its draft across toggles", async () => {
    await gotoNewPostgresInstance();
    await hostname().fill("127.0.0.1");
    const tunnel = page.getByRole("switch", { name: enUS["data-source"]["ssh-connection"] });
    await tunnel.click();
    await expect(testConnection()).toBeEnabled();
    await testConnection().press("Enter");
    await expect(page.locator("#sshHost")).toBeFocused();
    await expect(page.locator("#sshHost")).toHaveAttribute("aria-invalid", "true");
    await page.locator("#sshHost").fill("jump.example.com");
    await page.locator("#sshPort").fill("22");
    await page.locator("#sshUser").fill("demo");
    await expect(testConnection()).toBeEnabled();
    await tunnel.click();
    await expect(page.locator("#sshHost")).toHaveCount(0);
    await tunnel.click();
    await expect(page.locator("#sshHost")).toHaveValue("jump.example.com");
    await expect(page.locator("#sshPort")).toHaveValue("22");
    await expect(page.locator("#sshUser")).toHaveValue("demo");
  });
});

test.describe("Create asks before saving a connection that failed (I4)", () => {
  test("Cancel keeps the form; nothing is created", async () => {
    await gotoNewPostgresInstance();
    await hostname().fill("127.0.0.1");
    await port().fill("1");
    await create().click();

    const dialog = page.getByRole("dialog", { name: INSTANCE["failed-to-connect-instance"] });
    await expect(dialog.getByRole("heading", { name: INSTANCE["failed-to-connect-instance"] })).toBeVisible({ timeout: 20_000 });
    const warning = dialog.getByRole("alert");
    await expect(warning.getByRole("heading", { name: RECOVERY.network.title })).toBeVisible();
    const actions = warning.locator('[data-slot="alert-footer"] [data-slot="alert-actions"]');
    await expect(actions.getByRole("link", { name: RECOVERY.docs })).toBeVisible();
    await expect(actions.getByRole("button", { name: INSTANCE["ask-agent-about-error"] })).toBeVisible();
    await expect(dialog.getByRole("button", { name: COMMON["continue-anyway"] })).toBeVisible();
    await dialog.getByRole("button", { name: COMMON.cancel, exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(page).toHaveURL(/\/instances\/new$/);
    await expect(hostname()).toHaveValue("127.0.0.1");
    await expect(port()).toHaveValue("1");
  });
});

test.describe("Test, create, then edit the secret (I3)", () => {
  const title = `E2E Instance Form ${Date.now()}`;
  let instanceId = "";

  test("a tested connection creates the instance, whose stored password then edits through SecretInput", async () => {
    test.setTimeout(180_000);
    await test.step("a reachable sample Postgres tests successfully and Create lands on the instance", async () => {
      await gotoNewPostgresInstance();
      await page.getByRole("textbox", { name: "Instance Name *" }).fill(title);
      await hostname().fill(sample.host);
      await port().fill(sample.port);
      await username().fill(sample.username);
      await testConnection().click();
      await expect(page.getByText(INSTANCE["successfully-connected-instance"])).toBeVisible({ timeout: 20_000 });

      await expect(page).toHaveURL(/\/instances\/new$/);
      await expect(page.locator('[data-slot="toast-close"]')).toHaveCount(0);
      await create().click();
      await page.waitForURL(/\/instances\/(?!new$)[^/?#]+/, { timeout: 60_000 });
      instanceId = page.url().match(/\/instances\/([^/?#]+)/)?.[1] ?? "";
      expect(instanceId).not.toBe("");
      createdInstances.push(`instances/${instanceId}`);
      // Exact and level 1: the creation toast's heading also contains the title.
      await expect(page.getByRole("heading", { level: 1, name: title, exact: true })).toBeVisible({
        timeout: 20_000,
      });
    });

    await test.step("the stored password reads Unchanged; typing, clearing and Cancel round-trip", async () => {
      // Re-enter the instance without the post-create ?intro= query: that product
      // intro dims the page once the database list loads and swallows clicks.
      expect(instanceId).not.toBe("");
      await page.goto(`${env.baseURL}/instances/${instanceId}`);
      await page.getByRole("tab", { name: COMMON.overview, exact: true }).click();

      const password = page.getByRole("textbox", { name: "Password", exact: true });
      // The environment picker has a Clear button of its own.
      const clear = page
        .locator("[data-agent-sensitive]")
        .filter({ has: password })
        .getByRole("button", { name: COMMON.clear, exact: true });
      const reveal = page.getByRole("button", { name: COMMON["toggle-password-visibility"] });
      const update = page.getByRole("button", { name: COMMON.update, exact: true });

      // Untouched: a placeholder, an explicit clear, no pending change.
      await expect(password).toHaveAttribute("placeholder", COMMON["secret-input"].unchanged);
      await expect(password).toHaveValue("");
      await expect(clear).toBeVisible();
      await expect(reveal).toHaveCount(0);
      await expect(update).toHaveCount(0);

      // Typing replaces: the eye reveals only the new input, the form is dirty.
      await password.fill("e2e-new-secret");
      await expect(password).toHaveValue("e2e-new-secret");
      await expect(reveal).toBeVisible();
      await expect(update).toBeEnabled();

      // × clears explicitly — an empty value, no "Unchanged" placeholder, still dirty.
      await clear.click();
      await expect(password).toHaveValue("");
      await expect(password).not.toHaveAttribute("placeholder", COMMON["secret-input"].unchanged);
      await expect(update).toBeEnabled();

      // The form's Cancel discards: back to Unchanged, nothing pending.
      await page.getByRole("button", { name: COMMON.cancel, exact: true }).click();
      await expect(password).toHaveAttribute("placeholder", COMMON["secret-input"].unchanged);
      await expect(update).toHaveCount(0);
    });
  });
});
