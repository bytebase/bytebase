// Workspace → MCP: the OAuth 2.1 consent loop an MCP client goes through
// (3.23: #21254 withholds Allow unless the page holds a served ceiling; #21517
// unifies the consent page with the MCP policy page; #21527 retires the
// masking-exemptions toggle).
//
// The loop is driven end to end: dynamic client registration through the API,
// the authorize redirect into the browser's consent page, Allow or Cancel, the
// redirect back to the client with a code or an error, and — for Allow — the
// PKCE token exchange and one MCP `initialize` with the issued token. The
// consent page must show the permission the grant is worth, the grant must
// hold the connection to it, and a DISABLED ceiling must withhold Allow
// entirely.
//
// State safety: afterAll puts the capability back to READ_ONLY, the value every
// workspace starts with (backend/store/workspace.go), since a workspace left
// DISABLED would break every later MCP test.

import { createHash, randomBytes } from "node:crypto";
import { test, expect, type Page } from "@playwright/test";
import enUS from "../../../src/locales/en-US.json";
import { loadTestEnv, type TestEnv } from "../framework/env";
import type { BytebaseApiClient } from "../framework/api-client";

const CONSENT = enUS.oauth2.consent;
const PERMISSION = CONSENT.mcp.permission;
const CLIENT_NAME = "E2E MCP client";
const CONSENT_TITLE = CONSENT.title.replace("{{clientName}}", CLIENT_NAME);

test.setTimeout(120_000);

let env: TestEnv & { api: BytebaseApiClient };
let clientId: string;
let redirectUri: string;

async function readCapability(): Promise<string> {
  const setting = (await env.api.getSetting("MCP")) as {
    value?: { mcp?: { capability?: string } };
  } | null;
  return setting?.value?.mcp?.capability ?? "";
}

async function setCapability(capability: string): Promise<void> {
  await env.api.upsertSetting("MCP", { mcp: { capability } }, "value.mcp.capability");
}

const base64url = (bytes: Buffer) => bytes.toString("base64url");

// A fresh PKCE pair per authorization request.
function pkce(): { verifier: string; challenge: string } {
  const verifier = base64url(randomBytes(32));
  const challenge = base64url(createHash("sha256").update(verifier).digest());
  return { verifier, challenge };
}

function authorizeUrl(state: string, challenge: string): string {
  const query = new URLSearchParams({
    response_type: "code",
    client_id: clientId,
    redirect_uri: redirectUri,
    state,
    code_challenge: challenge,
    code_challenge_method: "S256",
  });
  return `${env.baseURL}/api/oauth2/authorize?${query}`;
}

// The callback lands on a path the SPA does not know, so the app routes on
// to its 404 page; the navigation request itself still carries the code or
// the error the server redirected with, so it is captured at request time.
function waitForCallback(page: Page): Promise<URL> {
  return page
    .waitForRequest((request) => request.url().startsWith(`${redirectUri}?`), { timeout: 20_000 })
    .then((request) => new URL(request.url()));
}

test.beforeAll(async () => {
  env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  redirectUri = `${env.baseURL}/oauth-e2e-callback`;
  const client = await env.api.registerOAuth2Client(CLIENT_NAME, [redirectUri], [
    "authorization_code",
    "refresh_token",
  ]);
  clientId = client.client_id;
  expect(clientId).not.toBe("");
});

test.afterAll(async () => {
  await setCapability("READ_ONLY");
  expect(await readCapability()).toBe("READ_ONLY");
});

test.describe("Consent discloses the served ceiling and Allow issues a usable grant (X1)", () => {
  test("Allow access → code → token → MCP initialize", async ({ page }) => {
    await setCapability("READ_ONLY");
    const { verifier, challenge } = pkce();
    const state = `allow-${Date.now()}`;
    await page.goto(authorizeUrl(state, challenge));

    await expect(page).toHaveURL(/\/oauth2\/consent\?/);
    await expect(page.getByRole("heading", { name: CONSENT_TITLE, exact: true })).toBeVisible({ timeout: 20_000 });
    await expect(page.getByText(CLIENT_NAME).first()).toBeVisible();
    // The disclosure is the consent: a Read-only workspace offers one permission.
    await expect(page.getByText(PERMISSION["read-only"].title, { exact: true }).first()).toBeVisible();
    await expect(page.getByRole("radio")).toHaveCount(0);
    await expect(page.getByRole("button", { name: enUS.common.cancel, exact: true })).toBeVisible();

    const callback = waitForCallback(page);
    await page.getByRole("button", { name: CONSENT["allow-access"], exact: true }).click();
    const url = await callback;
    const code = url.searchParams.get("code") ?? "";
    expect(code).not.toBe("");
    expect(url.searchParams.get("state")).toBe(state);

    const token = await env.api.exchangeOAuth2Code({ clientId, code, codeVerifier: verifier, redirectUri });
    expect(token.error, token.error_description).toBeUndefined();
    expect(token.access_token).toBeTruthy();
    expect(token.refresh_token).toBeTruthy();

    const init = await env.api.mcpInitialize(token.access_token!);
    expect(init.status).toBe(200);
    expect(init.body).toContain('"protocolVersion"');
  });
});

// A Read-write workspace offers the choice, Read and write first, and the grant
// holds the connection to the permission picked (D13 to D15 of
// docs/design/mcp-consent-layout.md).
test.describe("The permission picked is the permission the connection gets (X4)", () => {
  async function connect(page: Page, pickReadOnly: boolean) {
    await setCapability("READ_WRITE");
    const { verifier, challenge } = pkce();
    const state = `pick-${Date.now()}`;
    await page.goto(authorizeUrl(state, challenge));
    await expect(page.getByRole("heading", { name: CONSENT_TITLE, exact: true })).toBeVisible({ timeout: 20_000 });
    await expect(page.getByRole("radio", { name: new RegExp(PERMISSION["read-write"].title) })).toBeChecked();
    if (pickReadOnly) {
      await page.getByRole("radio", { name: new RegExp(PERMISSION["read-only"].title) }).click();
    }
    const callback = waitForCallback(page);
    await page.getByRole("button", { name: CONSENT["allow-access"], exact: true }).click();
    const code = (await callback).searchParams.get("code") ?? "";
    expect(code).not.toBe("");
    const token = await env.api.exchangeOAuth2Code({ clientId, code, codeVerifier: verifier, redirectUri });
    expect(token.error, token.error_description).toBeUndefined();
    return token;
  }

  test("Read only refuses a write in a Read-write workspace", async ({ page }) => {
    const token = await connect(page, true);
    expect(token.scope).toBe("mcp:read-only");
    const refused = await env.api.mcpCallAPI(token.access_token!, "SheetService/CreateSheet", {
      parent: "projects/e2e-none",
      sheet: {},
    });
    expect(refused).toContain("this MCP connection was approved as Read only");
  });

  test("Read and write is stored when the person changes nothing", async ({ page }) => {
    const token = await connect(page, false);
    expect(token.scope).toBe("mcp:read-write");
  });
});

// D18 to D21: the connection reaches the projects picked, whatever else the
// person can open.
test.describe("The projects picked are the projects the connection reaches (X5)", () => {
  const created: string[] = [];
  test.afterAll(async () => {
    for (const name of created) await env.api.deleteProject(name);
  });

  test("one picked project answers and another is refused, also after a refresh", async ({ page }) => {
    await setCapability("READ_WRITE");
    const stamp = Date.now();
    const picked = await env.api.createProject(`mcp-picked-${stamp}`, `MCP picked ${stamp}`);
    created.push(picked.name);
    const other = await env.api.createProject(`mcp-other-${stamp}`, `MCP other ${stamp}`);
    created.push(other.name);
    const { verifier, challenge } = pkce();
    await page.goto(authorizeUrl(`projects-${stamp}`, challenge));

    const toggle = page.getByRole("button", { name: new RegExp(`^${enUS.common.projects}`) });
    await expect(toggle).toContainText(CONSENT.mcp.projects.all, { timeout: 20_000 });
    await toggle.click();
    await page.getByRole("switch", { name: CONSENT.mcp.projects.switch }).click();
    const allow = page.getByRole("button", { name: CONSENT["allow-access"], exact: true });
    await expect(allow).toBeDisabled();
    await page.getByRole("button", { name: enUS.settings.mcp.policy.projects.add }).click();
    await page.getByRole("textbox", { name: enUS.settings.mcp.policy.projects.search }).fill(`mcp-picked-${stamp}`);
    await page.getByRole("checkbox", { name: new RegExp(`MCP picked ${stamp}`) }).click();
    await page.keyboard.press("Escape");
    await expect(toggle).toContainText(`MCP picked ${stamp}`);

    const callback = waitForCallback(page);
    await allow.click();
    const code = (await callback).searchParams.get("code") ?? "";
    expect(code).not.toBe("");
    const token = await env.api.exchangeOAuth2Code({ clientId, code, codeVerifier: verifier, redirectUri });
    expect(token.error, token.error_description).toBeUndefined();

    const get = (accessToken: string, name: string) =>
      env.api.mcpCallAPI(accessToken, "ProjectService/GetProject", { name });
    expect(await get(token.access_token!, picked.name)).toContain(`MCP picked ${stamp}`);
    const refused = await get(token.access_token!, other.name);
    expect(refused).toContain("this connection was not approved for");
    expect(refused).not.toContain(`MCP other ${stamp}`);

    const refreshed = await env.api.refreshOAuth2Token({ clientId, refreshToken: token.refresh_token! });
    expect(refreshed.error, refreshed.error_description).toBeUndefined();
    expect(await get(refreshed.access_token!, picked.name)).toContain(`MCP picked ${stamp}`);
    expect(await get(refreshed.access_token!, other.name)).toContain("this connection was not approved for");
  });
});

test.describe("Cancel sends the client an access_denied error (X3)", () => {
  test("the callback carries error=access_denied and the state", async ({ page }) => {
    await setCapability("READ_ONLY");
    const { challenge } = pkce();
    const state = `deny-${Date.now()}`;
    await page.goto(authorizeUrl(state, challenge));
    await expect(page.getByRole("heading", { name: CONSENT_TITLE, exact: true })).toBeVisible({ timeout: 20_000 });

    const callback = waitForCallback(page);
    await page.getByRole("button", { name: enUS.common.cancel, exact: true }).click();
    const url = await callback;
    expect(url.searchParams.get("error")).toBe("access_denied");
    expect(url.searchParams.get("state")).toBe(state);
    expect(url.searchParams.get("code")).toBeNull();
  });
});

test.describe("A DISABLED ceiling withholds Allow (X2)", () => {
  test("the page says MCP is turned off and offers only Close", async ({ page }) => {
    await setCapability("DISABLED");
    const { challenge } = pkce();
    await page.goto(authorizeUrl(`disabled-${Date.now()}`, challenge));

    await expect(page.getByRole("heading", { name: CONSENT.mcp.disabled.title })).toBeVisible({ timeout: 20_000 });
    await expect(page.getByRole("button", { name: CONSENT["allow-access"] })).toHaveCount(0);
    await expect(page.getByRole("button", { name: enUS.common.cancel })).toHaveCount(0);
    await expect(page.getByRole("button", { name: enUS.common.close, exact: true })).toBeVisible();
    await setCapability("READ_ONLY");
  });
});
