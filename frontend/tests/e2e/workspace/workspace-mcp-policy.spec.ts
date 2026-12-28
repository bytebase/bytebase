// Workspace Settings → MCP Integration → Access policy: the capability ladder.
//
// State safety: the MCP setting is snapshotted in beforeAll and restored via
// API in afterAll, because a workspace left on Read-write would change what a
// later suite's MCP session is allowed to do. This file runs before
// workspace-seat-limit's license drop (directory order).

import { createHash, randomBytes, randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type Page } from "@playwright/test";
import {
  MCP_CAPABILITY_GROUPS,
  MCP_CAPABILITY_ROWS,
} from "../../../src/components/mcp/mcpCapabilityRows";
import enUS from "../../../src/locales/en-US.json";
import { loadTestEnv, type TestEnv } from "../framework/env";
import { BytebaseApiClient } from "../framework/api-client";

// Prose the page must SHOW is read from the locale file, so a copy edit cannot
// leave an assertion pointing at a sentence that does not exist. Copy that must
// be ABSENT stays a literal below, since it has no key to read.
const COPY = enUS.settings.mcp;

test.setTimeout(120_000);

let env: TestEnv & { api: BytebaseApiClient };
// No default. getSetting turns every read error into null, so a fabricated
// baseline here would be indistinguishable from a real one — and teardown would
// then "restore" the workspace to a ceiling it never had.
let originalMCPSetting: Record<string, unknown>;

// The row titles, in list order, derived from the table the product renders, so
// a row added there is covered here without editing this file. The inventory
// itself is pinned in mcpCapabilityRows.test.ts, not here.
const rowTitle = (id: keyof typeof COPY.ladder.row) => COPY.ladder.row[id].title;
const titlesInTier = (tier: "read" | "write") =>
  MCP_CAPABILITY_ROWS.filter((row) => row.tier === tier).map((row) =>
    rowTitle(row.id)
  );
const READ_ROWS = titlesInTier("read");
const WRITE_ROWS = titlesInTier("write");

const READ_ONLY_SUMMARY = COPY.ladder.summary["read-only"];
const READ_WRITE_SUMMARY = COPY.ladder.summary["read-write"];

async function readCapability(): Promise<string> {
  const setting = (await env.api.getSetting("MCP")) as {
    value?: { mcp?: { capability?: string } };
  } | null;
  return setting?.value?.mcp?.capability ?? "";
}

async function setCapability(capability: string): Promise<void> {
  await env.api.upsertSetting(
    "MCP",
    { mcp: { capability } },
    "value.mcp.capability"
  );
}

async function gotoMCPPage(page: Page): Promise<void> {
  await page.goto(`${env.baseURL}/integration/mcp`);
  await page.waitForLoadState("networkidle").catch(() => {});
  await expect(
    page.getByRole("heading", { name: "Access policy", exact: true })
  ).toBeVisible({ timeout: 10_000 });
}

// Matched on rendered text: an attribute-based locator would pass while no
// name reached the accessibility tree.
function chip(page: Page, mode: string) {
  return page.getByText(COPY.policy.current.replace("{{mode}}", mode));
}

// The row's list item, so a title that also appears inside a summary sentence
// cannot satisfy the locator.
function row(page: Page, title: string) {
  return page.locator("li").filter({ hasText: title }).first();
}

// The rows of one mark, in the order shown. A row's text also carries its mark
// and tier tag, so the rows are matched as containing their titles.
function markedRows(page: Page, mark: "allowed" | "refused") {
  return page.locator("li").filter({
    has: page.getByText(COPY.ladder.mark[mark], { exact: true }),
  });
}

const containing = (titles: string[]) =>
  titles.map(
    (title) => new RegExp(title.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
  );

// Located by test id, not by label: the trigger's accessible name is the mode
// summary only while collapsed and the list heading once expanded, so a
// name-based locator cannot see the state it is meant to branch on — it would
// match nothing in the already-open case and block until the test timeout.
async function openLadder(page: Page): Promise<void> {
  const trigger = page.getByTestId("mcp-ladder-trigger");
  if ((await trigger.getAttribute("aria-expanded")) === "false") {
    await trigger.click();
  }
  await expect(trigger).toHaveAttribute("aria-expanded", "true");
  await expect(row(page, READ_ROWS[0])).toBeVisible();
}

test.beforeAll(async ({}, testInfo) => {
  env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);

  // Captured once per run, not once per attempt. A CI retry restarts the worker
  // and re-runs this hook, so an attempt that died after M3 persisted
  // Read-write would otherwise be re-snapshotted as the baseline — and teardown
  // would pin the shared workspace there, which is the outcome the snapshot
  // exists to prevent. The project output directory is cleared at the start of
  // a run and survives its retries.
  const baselinePath = join(testInfo.project.outputDir, "mcp-baseline.json");
  if (existsSync(baselinePath)) {
    originalMCPSetting = JSON.parse(readFileSync(baselinePath, "utf8"));
    return;
  }

  const setting = (await env.api.getSetting("MCP")) as {
    value?: { mcp?: Record<string, unknown> };
  } | null;
  // Workspace creation persists an MCP row (backend/store/workspace.go), so a
  // missing one means the read failed. Refuse to mutate a ceiling that could not
  // be snapshotted, rather than leave the workspace on whatever this suite last
  // wrote.
  if (!setting?.value?.mcp?.capability) {
    throw new Error(
      "could not read the workspace MCP setting; refusing to run, since teardown could not restore it"
    );
  }
  originalMCPSetting = setting.value.mcp;
  mkdirSync(testInfo.project.outputDir, { recursive: true });
  writeFileSync(baselinePath, JSON.stringify(originalMCPSetting));
});

test.afterAll(async () => {
  // Nothing was written if the snapshot never resolved, and PATCHing an absent
  // body would fail with "mcp setting is required" — a second, misleading error
  // stacked on the one that actually stopped the run.
  if (!originalMCPSetting) {
    return;
  }
  // Not best-effort otherwise: M3 persists Read-write on a shared server, and a
  // silent restore failure would broaden what every later suite's MCP session
  // may do. A failure here fails this run rather than poisoning the next one.
  // The Customized list first, since the server takes it only with that mode.
  if (originalMCPSetting.customized) {
    await env.api.upsertSetting(
      "MCP",
      { mcp: { ...originalMCPSetting, capability: "CUSTOMIZED" } },
      "value.mcp.capability,value.mcp.customized"
    );
  }
  await env.api.upsertSetting(
    "MCP",
    { mcp: originalMCPSetting },
    "value.mcp.capability"
  );
  expect(await readCapability()).toBe(originalMCPSetting.capability);
});

test.describe("MCP access policy capability ladder", () => {
  test("the chip is the subject of the view and the disclosure carries the description (M1)", async ({
    page,
  }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);

    await expect(chip(page, "Read-only")).toBeVisible();
    await expect(page.getByText(READ_ONLY_SUMMARY)).toBeVisible();

    // The chip names the policy without an "In force" label, and the audit
    // fact belongs to the section description rather than to the current state.
    await expect(page.getByText("In force")).toHaveCount(0);
    await expect(page.getByText(COPY.policy.audit)).toHaveCount(1);
    await expect(
      page.getByText(
        COPY.policy.description
          .replace("{{bound}}", COPY.policy.bound)
          .replace("{{audit}}", COPY.policy.audit)
      )
    ).toBeVisible();
    // Pinned as a literal, not read from the locale: this description carries
    // the page's only audit disclosure, so the claim has to survive a copy edit
    // that keeps the sentence and drops the clause.
    await expect(
      page.getByText(
        /All operations executed via MCP will be recorded in the audit log/
      )
    ).toBeVisible();

    // The sign-in step carries the authentication clause; nothing repeats it
    // as a separate alert.
    await expect(page.getByText("Authentication Required")).toHaveCount(0);
    await expect(
      page.getByRole("heading", {
        name: COPY.connect.step["sign-in"],
        exact: true,
      })
    ).toBeVisible();

    // Collapsed by default: the list is a disclosure, not the card.
    await expect(row(page, READ_ROWS[0])).toHaveCount(0);
  });

  test("the list groups every capability and marks what the mode allows (M2)", async ({
    page,
  }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await openLadder(page);

    await expect(
      page.getByRole("heading", { name: COPY.ladder.heading, exact: true })
    ).toBeVisible();
    for (const group of MCP_CAPABILITY_GROUPS) {
      await expect(
        page.getByRole("heading", { name: COPY.ladder.group[group.id] })
      ).toBeVisible();
    }
    await expect(markedRows(page, "allowed")).toHaveText(containing(READ_ROWS));
    await expect(markedRows(page, "refused")).toHaveText(
      containing([
        ...MCP_CAPABILITY_GROUPS.flatMap((group) => group.rows)
          .filter((row) => row.tier === "write")
          .map((row) => rowTitle(row.id)),
        COPY.ladder.floor.text,
      ])
    );
    // The tier tag rides the served rows only, so the word "write" never
    // appears beside something Read-only allows.
    for (const title of READ_ROWS) {
      await expect(
        row(page, title).getByText(COPY.ladder.tier.read, { exact: true })
      ).toBeVisible();
    }
    for (const title of WRITE_ROWS) {
      await expect(
        row(page, title).getByText(COPY.ladder.tier.write, { exact: true })
      ).toHaveCount(0);
    }

    // What each row covers is in the docs, not behind a details control.
    await expect(page.getByRole("button", { name: "Show details" })).toHaveCount(
      0
    );
    await expect(
      page.getByRole("link", { name: COPY.ladder["docs-link"] })
    ).toHaveAttribute(
      "href",
      "https://docs.bytebase.com/integrations/mcp#what-each-mode-allows"
    );
  });

  test("picking Read-write renders the post-save list, and Save persists it (M3)", async ({
    page,
  }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: "Edit policy" }).click();

    // The cards are an icon, the mode name and a three-word caption; the
    // "Best for" line is shown once, for the pick.
    await expect(
      page.getByText(COPY.policy.mode["read-only"].caption)
    ).toBeVisible();
    await expect(
      page.getByText(COPY.policy.mode["read-only"]["best-for"])
    ).toBeVisible();

    await page.getByText(COPY.policy.mode["read-write"].caption).click();
    await expect(
      page.getByText(COPY.policy.mode["read-write"]["best-for"])
    ).toBeVisible();

    // The disclosure line follows the pick: collapsed, it already describes
    // Read-write before anything is saved. No delta marks and no "adds N" —
    // the edit state renders exactly the view that saving will produce.
    await expect(page.getByText(READ_WRITE_SUMMARY)).toBeVisible();
    await openLadder(page);
    for (const title of WRITE_ROWS) {
      await expect(
        row(page, title).getByText(COPY.ladder.tier.write, { exact: true })
      ).toBeVisible();
    }

    // The footer names the transition rather than stating a general rule.
    await expect(
      page.getByText(
        COPY.policy["tightening-change"]
          .replace("{{from}}", COPY.policy.mode["read-only"].title)
          .replace("{{to}}", COPY.policy.mode["read-write"].title)
      )
    ).toBeVisible();

    await page.getByRole("button", { name: "Save policy" }).click();
    await expect.poll(readCapability, { timeout: 10_000 }).toBe("READ_WRITE");
    await expect(chip(page, "Read-write")).toBeVisible();
    // The ladder was opened above and stays open across the save, so the
    // trigger carries the heading rather than the summary. Asserting the view's
    // write rows proves it re-read the stored mode, which the summary string
    // would not.
    await expect(
      page.getByRole("heading", { name: COPY.ladder.heading, exact: true })
    ).toBeVisible();
    await expect(markedRows(page, "refused")).toHaveText(
      containing([COPY.ladder.floor.text])
    );
    for (const title of WRITE_ROWS) {
      await expect(
        row(page, title).getByText(COPY.ladder.tier.write, { exact: true })
      ).toBeVisible();
    }
  });
});

// #21527 retired the "Ignore masking exemptions" toggle from the access policy:
// an MCP session applies the caller's own masking provisioning exactly as the
// console does, so the editor holds only the mode cards and the project limit.
test.describe("The policy editor holds the mode cards and the project limit (X4)", () => {
  test("Edit policy offers the four modes, the project switch and no masking control", async ({
    page,
  }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: COPY.policy.edit }).click();

    await expect(
      page.getByRole("radiogroup", { name: "Access policy" })
    ).toBeVisible();
    for (const mode of ["disabled", "read-only", "read-write", "customized"] as const) {
      await expect(
        page.getByRole("radio", { name: new RegExp(`^${COPY.policy.mode[mode].title}`) })
      ).toBeVisible();
    }
    await expect(page.getByRole("switch")).toHaveCount(1);
    await expect(
      page.getByRole("switch", { name: COPY.policy.projects["allow-all"] })
    ).toBeVisible();
    await expect(page.getByRole("checkbox")).toHaveCount(0);
    await expect(page.getByText(/masking exemption/i)).toHaveCount(0);
    // Nothing to save until a different mode is picked.
    await expect(
      page.getByRole("button", { name: COPY.policy.save })
    ).toBeDisabled();
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(chip(page, "Read-only")).toBeVisible();
  });

  test("picking projects moves neither the button nor its panel", async ({ page }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: COPY.policy.edit }).click();
    await page.getByRole("switch", { name: COPY.policy.projects["allow-all"] }).click();
    const add = page.getByRole("button", { name: COPY.policy.projects.add });
    await add.click();
    const panel = page.getByRole("dialog", { name: COPY.policy.projects.add });
    const boxes = panel.getByRole("checkbox");
    await expect(boxes.first()).toBeVisible();
    // Not while the panel still grows open.
    await panel.evaluate((el) => Promise.all(el.getAnimations().map(({ finished }) => finished)));
    expect((await panel.boundingBox())!.x).toBe((await add.boundingBox())!.x);
    const places = async () => [await add.boundingBox(), await panel.boundingBox()];
    const opened = await places();
    const removes = page.getByRole("list", { name: enUS.common.projects }).getByRole("button");
    for (let picked = 1; picked <= Math.min(await boxes.count(), 3); picked++) {
      await boxes.nth(picked - 1).click();
      await expect(removes).toHaveCount(picked);
      expect(await places()).toEqual(opened);
    }
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
  });
});

// The journey docs/design/mcp-customized-mode.md exists for: an admin lets
// agents propose changes and change no database directly.
test.describe("Customized allows the capabilities the admin picks (X6)", () => {
  const CONSENT = enUS.oauth2.consent;
  let plan: string | undefined;
  let issue: string | undefined;

  for (const width of [375, 1280]) {
    test(`the Save bar keeps its buttons right and covers no focused switch at ${width}px`, async ({
      page,
    }) => {
      await page.setViewportSize({ width, height: 800 });
      await setCapability("READ_ONLY");
      await gotoMCPPage(page);
      await page.getByRole("button", { name: COPY.policy.edit }).click();
      await page.getByText(COPY.policy.mode.customized.caption).click();
      const save = page.getByRole("button", { name: COPY.policy.save });
      const [end, card] = [
        await save.boundingBox(),
        await page.locator('[data-slot="sticky-action-footer"]').boundingBox(),
      ];
      expect(card!.x + card!.width - end!.x - end!.width).toBeCloseTo(16, 0);
      for (const { id } of MCP_CAPABILITY_ROWS) {
        const toggle = page.getByRole("switch", { name: rowTitle(id) });
        await toggle.focus();
        const [box, bar] = [await toggle.boundingBox(), await save.boundingBox()];
        expect(box!.y + box!.height, id).toBeLessThan(bar!.y);
        await expect(save, id).toBeInViewport();
      }
    });
  }

  test.afterAll(async () => {
    try {
      if (issue) await env.api.cancelIssue(issue);
    } finally {
      if (plan) await env.api.closePlan(plan);
    }
  });

  // Connects as an AI tool does and returns the token the consent page issued.
  async function connect(page: Page): Promise<string> {
    const redirectUri = `${env.baseURL}/oauth-e2e-callback`;
    const { client_id: clientId } = await env.api.registerOAuth2Client(
      "E2E customized client",
      [redirectUri],
      ["authorization_code", "refresh_token"]
    );
    const verifier = randomBytes(32).toString("base64url");
    const query = new URLSearchParams({
      response_type: "code",
      client_id: clientId,
      redirect_uri: redirectUri,
      state: "customized",
      code_challenge: createHash("sha256").update(verifier).digest("base64url"),
      code_challenge_method: "S256",
    });
    await page.goto(`${env.baseURL}/api/oauth2/authorize?${query}`);

    // The six read rows and the one the admin added.
    await expect(
      page.getByRole("button", { name: CONSENT.mcp["full-list"] })
    ).toContainText(
      CONSENT.mcp["full-list-some"]
        .replace("{{count}}", "7")
        .replace("{{total}}", String(MCP_CAPABILITY_ROWS.length)),
      { timeout: 20_000 }
    );
    await expect(
      page.getByText(CONSENT.mcp["write-caution"].changes)
    ).toBeVisible();
    const callback = page.waitForRequest((request) =>
      request.url().startsWith(`${redirectUri}?`)
    );
    await page
      .getByRole("button", { name: CONSENT["allow-access"], exact: true })
      .click();
    const code = new URL((await callback).url()).searchParams.get("code") ?? "";
    const token = await env.api.exchangeOAuth2Code({
      clientId,
      code,
      codeVerifier: verifier,
      redirectUri,
    });
    expect(token.error, token.error_description).toBeUndefined();
    return token.access_token!;
  }

  test("an agent files a change, and its direct write is refused", async ({
    page,
  }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: COPY.policy.edit }).click();
    await page.getByText(COPY.policy.mode.customized.caption).click();
    const propose = page.getByRole("switch", { name: rowTitle("propose") });
    // A retry finds the list its first attempt stored.
    if ((await propose.getAttribute("aria-checked")) === "false") {
      await propose.click();
    }
    await expect(propose).toBeChecked();
    await expect(
      page.getByRole("switch", { name: rowTitle("run-statements") })
    ).not.toBeChecked();
    await page.getByRole("button", { name: COPY.policy.save }).click();
    await expect.poll(readCapability, { timeout: 10_000 }).toBe("CUSTOMIZED");
    await expect(chip(page, COPY.policy.mode.customized.title)).toBeVisible();

    const token = await connect(page);
    const planned = await env.api.mcpCallAPI(token, "PlanService/CreatePlan", {
      parent: env.project,
      plan: {
        title: "Add a database",
        specs: [
          {
            id: randomUUID(),
            createDatabaseConfig: {
              target: env.instance,
              database: `mcp_customized_${Date.now()}`,
              environment: "environments/test",
            },
          },
        ],
      },
    });
    expect(planned).toContain(`${env.project}/plans/`);
    plan = planned.match(/projects\/[^/"\\]+\/plans\/\d+/)![0];
    const filed = await env.api.mcpCallAPI(token, "IssueService/CreateIssue", {
      parent: env.project,
      issue: { title: "Add a database", type: "DATABASE_CHANGE", plan },
    });
    expect(filed).toContain(`${env.project}/issues/`);
    issue = filed.match(/projects\/[^/"\\]+\/issues\/\d+/)![0];
    expect((await env.api.getIssue(issue)).status).toBe("OPEN");

    const refused = await env.api.mcpCallAPI(token, "SQLService/Query", {
      name: env.database,
      statement: "CREATE TABLE mcp_customized_refused (id INT)",
      limit: 1,
    });
    expect(refused).toContain(rowTitle("run-statements"));
    expect(refused).toContain("does not allow");
  });
});
