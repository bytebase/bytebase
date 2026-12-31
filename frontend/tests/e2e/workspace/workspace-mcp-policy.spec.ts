// Workspace Settings → MCP Integration → Access policy: the capability ladder.
//
// State safety: the MCP setting is snapshotted in beforeAll and restored via
// API in afterAll, because a workspace left on Read-write would change what a
// later suite's MCP session is allowed to do. This file runs before
// workspace-seat-limit's license drop (directory order).

import { createHash, randomBytes, randomUUID } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type Locator, type Page } from "@playwright/test";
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

const countLine = (allowed: number) =>
  COPY.ladder.total
    .replace("{{allowed}}", String(allowed))
    .replace("{{total}}", String(MCP_CAPABILITY_ROWS.length));

async function readCapability(): Promise<string> {
  const setting = (await env.api.getSetting("MCP")) as {
    value?: { mcp?: { capability?: string } };
  } | null;
  return setting?.value?.mcp?.capability ?? "";
}

async function setCapability(capability: string): Promise<void> {
  await env.api.upsertSetting(
    "MCP",
    { mcp: { capability, projectScope: "ALL_PROJECTS" } },
    "value.mcp.capability,value.mcp.project_scope"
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

const foldLine = (page: Page, title: string) =>
  page.getByRole("heading", { level: 3, name: title }).getByRole("button");

const refusedSwitch = (page: Page, refused: number) =>
  page.getByRole("switch", {
    name: COPY.ladder["show-refused"].replace("{{refused}}", String(refused)),
  });

async function openLadder(page: Page): Promise<void> {
  const line = foldLine(page, COPY.ladder.heading);
  if ((await line.getAttribute("aria-expanded")) === "false") {
    await line.click();
  }
  await expect(line).toHaveAttribute("aria-expanded", "true");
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
  // Likewise the project list, only with a scope that limits projects.
  const limited = originalMCPSetting.projectScope === "SELECTED_PROJECTS";
  await env.api.upsertSetting(
    "MCP",
    {
      mcp: {
        ...originalMCPSetting,
        projectScope: limited ? "SELECTED_PROJECTS" : "ALL_PROJECTS",
      },
    },
    `value.mcp.capability,value.mcp.project_scope${limited ? ",value.mcp.allowed_projects" : ""}`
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
    await expect(foldLine(page, COPY.ladder.heading)).toContainText(
      countLine(READ_ROWS.length)
    );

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

    for (const group of MCP_CAPABILITY_GROUPS) {
      await expect(
        page.getByRole("heading", { name: COPY.ladder.group[group.id] })
      ).toBeVisible();
    }
    await expect(markedRows(page, "allowed")).toHaveText(containing(READ_ROWS));
    await expect(markedRows(page, "refused")).toHaveCount(0);

    // The rows it adds do not move it from under the pointer.
    const more = refusedSwitch(page, WRITE_ROWS.length);
    const before = await more.boundingBox();
    await more.click();
    await expect(row(page, COPY.ladder.floor.text)).toBeVisible();
    expect(await more.boundingBox()).toEqual(before);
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

  for (const width of [375, 1280]) {
    test(`the capabilities and the projects fold alike, in the view and the editor, at ${width}px`, async ({
      page,
    }) => {
      await page.setViewportSize({ width, height: 800 });
      await setCapability("READ_ONLY");
      await gotoMCPPage(page);
      const titles = [COPY.ladder.heading, COPY.policy.projects.title];
      const lines = titles.map((title) => foldLine(page, title));
      const alike = async () => {
        const [first, second] = await Promise.all(
          lines.map(async (line, i) => ({
            left: (await line.boundingBox())!.x,
            height: (await line.boundingBox())!.height,
            type: await line
              .getByText(titles[i], { exact: true })
              .evaluate((el) => {
                const { font, color } = getComputedStyle(el);
                return `${font} ${color}`;
              }),
          }))
        );
        expect(second).toEqual(first);
      };
      await alike();
      await expect(lines[0]).toHaveAttribute("aria-expanded", "false");
      await expect(lines[1]).toHaveAttribute("aria-expanded", "true");
      await lines[1].click();
      await expect(page.getByText(COPY.policy.projects["view-all"])).toHaveCount(0);

      await page.getByRole("button", { name: COPY.policy.edit }).click();
      for (const mode of ["read-only", "customized"] as const) {
        await page.getByText(COPY.policy.mode[mode].caption).click();
        await alike();
      }
      await expect(lines[1]).toHaveAttribute("aria-expanded", "true");

      // The longest count goes under the title, not beside it, and the arrow
      // stays with the title.
      await page.getByText(COPY.policy.mode["read-write"].caption).click();
      await expect(lines[0]).toContainText(countLine(MCP_CAPABILITY_ROWS.length));
      const title = (await lines[0]
        .getByText(COPY.ladder.heading, { exact: true })
        .boundingBox())!;
      const arrow = (await lines[0].locator("svg").boundingBox())!;
      expect(title.height).toBeLessThan(24);
      expect(arrow.y + arrow.height / 2).toBeCloseTo(title.y + title.height / 2, 0);
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth - window.innerWidth
        )
      ).toBeLessThanOrEqual(0);
    });
  }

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
    await expect(foldLine(page, COPY.ladder.heading)).toContainText(
      countLine(MCP_CAPABILITY_ROWS.length)
    );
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
    // Opened above, the list stays open across the save.
    await expect(page.getByRole("switch")).toHaveCount(0);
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

  test("a save that fails leaves the keyboard on Save policy", async ({ page }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: COPY.policy.edit }).click();
    await page
      .getByRole("radio", { name: new RegExp(`^${COPY.policy.mode["read-write"].title}`) })
      .click();
    const release = Promise.withResolvers<void>();
    await page.route(/SettingService\/UpdateSetting/, async (route) => {
      await release.promise;
      await route.abort();
    });
    const save = page.getByRole("button", { name: COPY.policy.save });
    await save.focus();
    await page.keyboard.press("Enter");
    await expect(save).toBeDisabled();
    release.resolve();
    await expect(save).toBeEnabled();
    await expect(save).toBeFocused();
    expect(await readCapability()).toBe("READ_ONLY");
  });

  test("a save under way changes nothing on hover, and nothing moves with reduced motion", async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: COPY.policy.edit }).click();
    await page.getByRole("switch", { name: COPY.policy.projects["allow-all"] }).click();
    await page.getByRole("button", { name: COPY.policy.projects.add }).click();
    await page
      .getByRole("dialog", { name: COPY.policy.projects.add })
      .getByRole("checkbox")
      .first()
      .click();
    await page.keyboard.press("Escape");
    const release = Promise.withResolvers<void>();
    await page.route(/SettingService\/UpdateSetting/, async (route) => {
      await release.promise;
      await route.abort();
    });
    const save = page.getByRole("button", { name: COPY.policy.save });
    await save.click();
    await expect(save).toBeDisabled();

    // The label and the spinner still wait, then swap at once, and the spinner stays still.
    const spinner = save.getByTestId("mcp-progress");
    for (const part of [save.getByText(COPY.policy.save, { exact: true }), spinner]) {
      await expect(part).toHaveCSS("transition-delay", "0.2s");
      await expect(part).toHaveCSS("transition-duration", "0s");
    }
    await expect(spinner.locator("svg")).toHaveCSS("animation-name", "none");

    const remove = page.getByRole("list", { name: enUS.common.projects }).getByRole("button");
    const colors = () =>
      remove.evaluate(async (el) => {
        await Promise.all(el.getAnimations().map(({ finished }) => finished));
        const { color, backgroundColor } = getComputedStyle(el);
        return { color, backgroundColor };
      });
    await expect(remove).toBeDisabled();
    const rest = await colors();
    await remove.hover({ force: true });
    expect(await remove.evaluate((el) => el.matches(":hover"))).toBe(true);
    expect(await colors()).toEqual(rest);

    release.resolve();
    await expect(remove).toBeEnabled();
    expect(await colors()).not.toEqual(rest);
    expect(await readCapability()).toBe("READ_ONLY");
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

test.describe("The policy editor on a phone (X5)", () => {
  test.use({ hasTouch: true, viewport: { width: 375, height: 812 } });

  // How far up and down from its middle a control still answers.
  const reach = (control: Locator) =>
    control.evaluate((el) => {
      el.scrollIntoView({ block: "center" });
      const { left, width, top, height } = el.getBoundingClientRect();
      const answers = (y: number) => {
        const hit = document.elementFromPoint(left + width / 2, y);
        return !!hit && el.contains(hit);
      };
      let from = Math.round(top + height / 2);
      let to = from;
      while (answers(from - 1)) from--;
      while (answers(to + 1)) to++;
      return to - from + 1;
    });

  test("what a fold holds uses the width of the card", async ({ page }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await page.getByRole("button", { name: COPY.policy.edit }).tap();
    await page
      .getByRole("radio", { name: new RegExp(`^${COPY.policy.mode.customized.title}`) })
      .tap();
    const row = page.locator('[data-slot="switch-field"]', {
      has: page.getByRole("switch", { name: rowTitle("run-queries") }),
    });
    const label = row.getByText(rowTitle("run-queries"), { exact: true });
    const badge = row.getByText(COPY.ladder.tier.read, { exact: true });
    const heading = page.getByRole("heading", { name: COPY.ladder.group.databases });
    const fold = page.getByRole("button", { name: new RegExp(`^${COPY.ladder.heading}`) });
    const box = async (part: Locator) => (await part.boundingBox())!;

    await expect(badge).toBeVisible();
    expect((await box(heading)).x).toBe((await box(fold)).x + 1);
    // On the label's line, not under it.
    expect((await box(badge)).x).toBeGreaterThan((await box(label)).x + (await box(label)).width);

    // From 640px on, it lines up with the title behind the arrow.
    await page.setViewportSize({ width: 640, height: 812 });
    expect((await box(heading)).x).toBe((await box(fold)).x + 25);
  });

  test("a long project title leaves the archived badge on one line", async ({ page }) => {
    const title = "Quarterly revenue reporting for the finance operations warehouse";
    const project = await env.api.createProject(`mcp-archived-${Date.now()}`, title);
    await env.api.upsertSetting(
      "MCP",
      {
        mcp: {
          capability: "READ_ONLY",
          projectScope: "SELECTED_PROJECTS",
          allowedProjects: [project.name],
        },
      },
      "value.mcp.capability,value.mcp.project_scope,value.mcp.allowed_projects"
    );
    await env.api.deleteProject(project.name);
    const tag = page
      .getByRole("list", { name: enUS.common.projects })
      .getByRole("listitem")
      .filter({ hasText: title });
    const archived = tag.getByText(COPY.policy.projects.archived, { exact: true });
    const lines = () =>
      archived.evaluate((el) => {
        const text = document.createRange();
        text.selectNodeContents(el);
        return text.getClientRects().length;
      });

    await gotoMCPPage(page);
    await expect(archived).toBeVisible();
    expect(await lines()).toBe(1);
    await page.getByRole("button", { name: COPY.policy.edit }).tap();
    await expect(tag.getByRole("button")).toBeVisible();
    expect(await lines()).toBe(1);
    await page.getByRole("button", { name: "Cancel", exact: true }).tap();
  });

  test("a finger reaches the small controls, and learns why one is locked", async ({ page }) => {
    await setCapability("READ_ONLY");
    await gotoMCPPage(page);
    await openLadder(page);
    const refused = page.getByRole("switch", {
      name: new RegExp(COPY.ladder["show-refused"].replace("{{refused}}", "\\d+")),
    });
    // Its label carries the area.
    await expect.poll(() => reach(refused.locator("xpath=ancestor::label"))).toBeGreaterThanOrEqual(43);
    await page.getByRole("button", { name: COPY.policy.edit }).tap();
    await page
      .getByRole("radio", { name: new RegExp(`^${COPY.policy.mode.customized.title}`) })
      .tap();

    const switches = page.getByRole("switch", { name: rowTitle("run-queries") });
    await expect(switches).toBeVisible();
    for (const control of [
      switches,
      page.getByRole("button", {
        name: COPY.policy.capabilities.about.replace("{{row}}", rowTitle("run-queries")),
      }),
      page.getByRole("button", { name: new RegExp(`^${COPY.policy.projects.title}`) }),
    ]) {
      // Not while the list still grows open.
      await expect.poll(() => reach(control)).toBeGreaterThanOrEqual(43);
    }
    // A reason for screen readers alone is 1px high.
    const reason = await page
      .getByText(COPY.policy.capabilities["always-on"])
      .boundingBox();
    expect(reason!.height).toBeGreaterThan(10);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
    ).toBeLessThanOrEqual(0);

    await page.getByRole("button", { name: "Cancel", exact: true }).tap();
    await expect(page.getByRole("button", { name: COPY.policy.edit })).toBeFocused();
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
      // The bar rides on the card, which still grows as the switches unfold.
      await expect(page.getByRole("switch", { name: rowTitle("read-schemas") })).toBeVisible();
      await page.evaluate(() =>
        Promise.all(document.getAnimations().map(({ finished }) => finished.catch(() => {})))
      );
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
      // Its own buttons are always in view, so reaching them moves nothing.
      const first = page.getByRole("switch", { name: rowTitle(MCP_CAPABILITY_ROWS[1].id) });
      await first.focus();
      const before = await first.boundingBox();
      await page.getByRole("button", { name: "Cancel", exact: true }).focus();
      expect((await first.boundingBox())!.y).toBeCloseTo(before!.y, 0);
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
