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
const create = () => page.getByRole("button", { name: COMMON["add-instance"], exact: true });

async function gotoNewPostgresInstance(): Promise<void> {
  await page.goto(`${env.baseURL}/instances/new`);
  await page.getByRole("button", { name: /^Engine:/ }).click();
  await page.getByRole("radiogroup", { name: "Engine", exact: true })
    .getByText("PostgreSQL", { exact: true }).click();
  await expect(hostname()).toBeVisible();
  await expect(hostname()).toHaveValue("");
}

for (const width of [1440, 960, 390, 320]) {
  test(`Hosted on matches the engine control while retaining its touch area at ${width}px`, async () => {
    await page.setViewportSize({ width, height: 900 });
    try {
      await gotoNewPostgresInstance();
      const engine = (await page.getByRole("button", { name: /^Engine:/ }).boundingBox())!;
      expect(engine.height).toBe(32);
      const group = page.getByRole("radiogroup", { name: INSTANCE.vendor.self });
      for (const name of [INSTANCE.vendor.neon, INSTANCE.vendor.generic]) {
        const radio = group.getByRole("radio", { name, exact: true });
        const label = group.locator("label").filter({ hasText: name });
        const box = (await label.boundingBox())!;
        expect(box.height).toBe(engine.height);
        if (width === 1440) expect(box.y).toBeCloseTo(engine.y, 0);
        await expect(label.getByText(name, { exact: true })).toHaveCSS("font-size", "13px");
        await expect(label.locator("svg, img")).toHaveCSS("width", "16px");
        if (width < 768) {
          // Hit the outer edges of the 44px target, outside the visible border.
          const y = name === INSTANCE.vendor.neon ? box.y - 5 : box.y + box.height + 5;
          await page.mouse.click(box.x + box.width / 2, y);
          await expect(radio).toBeChecked();
        }
      }
    } finally {
      await page.setViewportSize({ width: 1280, height: 720 });
    }
  });

  test(`manual setup keeps TLS outside the options and retains collapsed drafts at ${width}px`, async () => {
    await page.setViewportSize({ width, height: 900 });
    try {
      await gotoNewPostgresInstance();
      const options = page.locator("[data-instance-options]");
      const summary = options.locator("summary");
      await expect(summary).toContainText(INSTANCE.options.title);
      await expect(options).not.toHaveAttribute("open");
      const tls = page.getByRole("combobox", {
        name: enUS["data-source"].ssl.posture.self,
        exact: true,
      });
      await expect(tls).toBeVisible();
      const auth = page.getByRole("combobox", {
        name: INSTANCE.authentication,
        exact: true,
      });
      const a = (await auth.boundingBox())!;
      const b = (await tls.boundingBox())!;
      if (width === 1440 || width === 390) {
        expect(b.y).toBeCloseTo(a.y, 0);
        expect(b.x - a.x - a.width).toBeGreaterThanOrEqual(12);
      } else {
        expect(b.y).toBeGreaterThan(a.y + a.height);
      }
      const name = page.locator("#name");
      const field = (await name.boundingBox())!;
      if (width === 1440) expect(field.width).toBe(736);
      if (width === 390) expect(field.width).toBe(358);
      for (const input of [
        username(),
        page.locator("input[type=password]").first(),
      ]) {
        const box = (await input.boundingBox())!;
        expect(box.x).toBeCloseTo(field.x, 0);
        expect(box.width).toBeCloseTo(field.width, 0);
      }
      const guide = page.getByRole("button", { name: INSTANCE["setup-guide"] });
      const example = page.locator("pre").filter({ hasText: "CREATE USER" });
      await expect(guide).toHaveAttribute("aria-expanded", "false");
      await expect(example).toBeHidden();
      await guide.press("Enter");
      await expect(guide).toHaveAttribute("aria-expanded", "true");
      await expect(example).toBeVisible();
      const preview = (await example.boundingBox())!;
      expect(preview.x).toBeCloseTo(field.x, 0);
      expect(preview.width).toBeCloseTo(field.width, 0);
      expect(preview.y + preview.height).toBeLessThan(
        (await auth.boundingBox())!.y
      );
      await guide.press("Space");
      await expect(example).toBeHidden();
      await expect(summary).toContainText(INSTANCE["connection-database"]);
      await expect(summary).not.toContainText("0");
      await summary.click();
      const database = options.getByPlaceholder(COMMON.database, {
        exact: true,
      });
      await database.fill("orders");
      await summary.click();
      await expect(summary).toContainText("orders");
      await expect(summary).not.toContainText(COMMON.labels);
      await expect(database).toBeHidden();
      await summary.click();
      await expect(database).toHaveValue("orders");
      expect(
        await page.getByTestId("instance-form-scroll").evaluate(
          (scroller) => scroller.scrollWidth - scroller.clientWidth
        )
      ).toBeLessThanOrEqual(1);
    } finally {
      await page.setViewportSize({ width: 1280, height: 720 });
    }
  });
}

for (const message of [
  "lookup unavailable.example.com: no such host",
  "getaddrinfo ENOTFOUND unavailable.example.com",
]) {
  test(`a DNS failure shows one diagnosis and clears after correction: ${message}`, async () => {
    await gotoNewPostgresInstance();
    await hostname().fill("unavailable.example.com");
    const rpc = "**/bytebase.v1.InstanceService/CreateInstance*";
    await page.route(rpc, (route) =>
      route.fulfill({
        status: 400,
        headers: {
          "bytebase-connection-failure-category": "network_unreachable",
        },
        json: { code: "invalid_argument", message },
      })
    );
    try {
      await testConnection().click();
      const alert = page
        .getByRole("alert")
        .filter({ hasText: INSTANCE["host-not-found"] });
      await expect(alert).toHaveCount(1);
      await expect(
        page.getByText(INSTANCE["host-not-found"], { exact: true })
      ).toHaveCount(1);
      expect((await alert.boundingBox())!.y).toBeLessThan(
        (await page.locator("[data-instance-options]").boundingBox())!.y
      );
      expect((await alert.boundingBox())!.x).toBeCloseTo(
        (await hostname().boundingBox())!.x,
        0
      );
      await expect(hostname()).toHaveAttribute("aria-invalid", "true");
      await expect(hostname()).toHaveAccessibleDescription(
        INSTANCE["host-not-found"]
      );
      await alert
        .getByRole("button", { name: INSTANCE["review-host"] })
        .click();
      await expect(hostname()).toBeFocused();
      await hostname().fill("db.example.com");
      await expect(hostname()).not.toHaveAttribute("aria-invalid", "true");
      await expect(alert).toHaveCount(0);
    } finally {
      await page.unroute(rpc);
    }
  });
}

for (const [category, action, name] of [
  ["auth_failed", INSTANCE["review-authentication"], INSTANCE.authentication],
  [
    "ssl_tls_failed",
    INSTANCE["review-tls"],
    enUS["data-source"].ssl.posture.self,
  ],
  [
    "network_unreachable",
    INSTANCE["set-up-ssh-tunnel"],
    enUS["data-source"]["ssh-connection"],
  ],
] as const) {
  test(`${action} focuses the appropriate control without changing the connection`, async () => {
    await gotoNewPostgresInstance();
    await hostname().fill("db.example.com");
    const rpc = "**/bytebase.v1.InstanceService/CreateInstance*";
    await page.route(rpc, (route) =>
      route.fulfill({
        status: 400,
        headers: { "bytebase-connection-failure-category": category },
        json: { code: "invalid_argument", message: "Connection test failed" },
      })
    );
    try {
      await testConnection().click();
      const alert = page.getByRole("alert").filter({ hasText: action });
      await alert.getByRole("button", { name: action }).click();
      const ssh = category === "network_unreachable";
      const control = page.getByRole(ssh ? "switch" : "combobox", {
        name,
        exact: true,
      });
      await expect(control).toBeFocused();
      await expect(control).toBeInViewport();
      if (ssh) {
        await expect(page.locator("[data-instance-options]")).toHaveAttribute(
          "open",
          ""
        );
        await expect(control).not.toBeChecked();
      }
      await expect(hostname()).not.toHaveAttribute("aria-invalid", "true");
      await expect(alert).toBeVisible();
    } finally {
      await page.unroute(rpc);
    }
  });
}

test("DynamoDB authentication recovery focuses the current credential control", async () => {
  await page.goto(`${env.baseURL}/instances/new`);
  await page.getByRole("button", { name: /^Engine:/ }).click();
  await page.getByRole("radiogroup", { name: "Engine", exact: true })
    .getByText("DynamoDB", { exact: true }).click();
  const source = page.getByRole("switch", {
    name: INSTANCE["iam-extension"]["credential-source"],
  });
  const rpc = "**/bytebase.v1.InstanceService/CreateInstance*";
  await page.route(rpc, (route) =>
    route.fulfill({
      status: 400,
      headers: { "bytebase-connection-failure-category": "auth_failed" },
      json: { code: "invalid_argument", message: "Authentication failed" },
    })
  );
  const review = page.getByRole("button", { name: INSTANCE["review-authentication"] });
  try {
    await testConnection().click();
    await review.click();
    await expect(source).toBeFocused();
    await expect(source).not.toBeChecked();

    await source.click();
    await page.getByPlaceholder(INSTANCE["database-region-placeholder"]).fill("us-east-1");
    const accessKey = page.getByRole("textbox", { name: "Access Key ID" });
    await accessKey.fill("example");
    await testConnection().click();
    await review.click();
    await expect(accessKey).toBeFocused();
    await expect(accessKey).toBeInViewport();
    await expect(accessKey).toHaveValue("example");
    await expect(source).toBeChecked();

    const role = page.getByRole("textbox", { name: INSTANCE["role-arn"], exact: true });
    await role.fill("arn:aws:iam::123456789012:role/example");
    await testConnection().click();
    await review.click();
    await expect(role).toBeFocused();
    await expect(role).toBeInViewport();
  } finally {
    await page.unroute(rpc);
  }
});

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
  await page.locator("[data-instance-options] summary").click();
  await page.getByRole("button", { name: "Add label", exact: true }).click();
  const key = page.getByPlaceholder("Label key...");
  await create().press("Enter");
  await expect(key).toBeFocused();
  await expect(key).toHaveAttribute("aria-invalid", "true");
  await expect(page).toHaveURL(/\/instances\/new$/);
});

test("Hive restores the Kerberos draft and focuses its missing keytab", async () => {
  await page.goto(`${env.baseURL}/instances/new`);
  await page.getByRole("button", { name: /^Engine:/ }).click();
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
    const options = page.locator("[data-instance-options]");
    await options.locator("summary").click();
    await tunnel.click();
    await options.locator("summary").click();
    await expect(options).not.toHaveAttribute("open");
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
