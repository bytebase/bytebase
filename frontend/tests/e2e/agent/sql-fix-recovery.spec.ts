import type { Locator, Page } from "@playwright/test";
import { expect, test } from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import {
  captureSqlFixScreenshots,
  createSqlFixFixture,
  openSqlFixDiagnostic,
  waitForRenderedSqlFixDiff,
} from "./sql-fix-helpers";

test.setTimeout(180_000);
test.use({ actionTimeout: 15_000 });

type Diagnostic = Awaited<ReturnType<typeof openSqlFixDiagnostic>>;

function trackMutations(page: Page) {
  const calls: string[] = [];
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (
      ["PATCH", "PUT", "DELETE"].includes(request.method()) ||
      (request.method() === "POST" &&
        /\/(?:Create|Update|Delete|Undelete|BatchRun|BatchCancel|Run|Approve|Reject|Query|Export)[^/]*$/.test(
          path
        ))
    )
      calls.push(`${request.method()} ${path}`);
  });
  return calls;
}

async function openAgent(page: Page) {
  await page
    .getByRole("button", { name: "Agent", exact: true })
    .and(page.locator("[data-agent-window]"))
    .click();
  await expect(
    page.locator("[data-agent-window]").getByRole("button", {
      name: "Minimize",
      exact: true,
    })
  ).toBeVisible();
}

async function expectAgentMinimized(page: Page) {
  await expect(
    page
      .getByRole("button", { name: "Agent", exact: true })
      .and(page.locator("[data-agent-window]"))
  ).toBeVisible();
}

async function revealPlan(diagnostic: Diagnostic) {
  await diagnostic.agent
    .getByRole("button", { name: "Minimize", exact: true })
    .click();
  await diagnostic.checks
    .getByRole("button", { name: "Close", exact: true })
    .click();
  await expect(diagnostic.checks).toBeHidden();
  await diagnostic.planPage.expandSection("Changes");
}

async function clickPlansNavigation(page: Page) {
  const mobileSidebar = page.getByRole("button", {
    name: "Open mobile sidebar",
    exact: true,
  });
  if (await mobileSidebar.isVisible()) await mobileSidebar.click();
  await page
    .getByRole("navigation", { name: "Navigation", exact: true })
    .getByRole("link", { name: "Plans", exact: true })
    .click();
}

async function openPlans(page: Page) {
  await clickPlansNavigation(page);
  await expect(page).toHaveURL(/\/projects\/[^/]+\/plans(?:\?.*)?$/);
}

async function openSavedPlan(page: Page, title: string, plan: string) {
  await openPlans(page);
  await page.getByTestId("plan-list-item").filter({ hasText: title }).click();
  await expect(page).toHaveURL(new RegExp(`/${plan}(?:/|$)`));
  await expect(
    page.locator(`input[data-plan-title-input="${plan}"]`)
  ).toHaveValue(title);
}

async function readEditor(page: Page, editor: Locator) {
  await page.evaluate(() => {
    const state = window as Window & { __bbSqlFixCopied?: string };
    state.__bbSqlFixCopied = undefined;
    window.addEventListener(
      "copy",
      (event) => {
        state.__bbSqlFixCopied = event.clipboardData?.getData("text/plain");
      },
      { once: true }
    );
  });
  const input = editor.locator("textarea.inputarea");
  await input.focus();
  await expect(input).toBeFocused();
  await page.keyboard.press("Control+a");
  await expect(editor.locator(".selected-text").first()).toBeVisible();
  await page.evaluate(() => document.execCommand("copy"));
  const copied = () =>
    page.evaluate(
      () => (window as Window & { __bbSqlFixCopied?: string }).__bbSqlFixCopied
    );
  await expect.poll(copied).not.toBeUndefined();
  const sql = (await copied())!;
  await page.keyboard.press("ArrowRight");
  return sql.replace(/\r\n/g, "\n");
}

async function replaceEditor(page: Page, editor: Locator, sql: string) {
  const input = editor.locator("textarea.inputarea");
  await input.focus();
  await expect(input).toBeFocused();
  await page.keyboard.press("Control+a");
  await page.keyboard.insertText(sql);
  expect(await readEditor(page, editor)).toBe(sql);
}

async function expectReadOnlyPreview(
  page: Page,
  response: Locator,
  reason: string,
  recovery: string
) {
  const view = response.getByRole("button", {
    name: "View suggestion",
    exact: true,
  });
  await view.click();
  const preview = page.getByRole("dialog", {
    name: "View suggestion",
    exact: true,
  });
  await expect(preview).toBeVisible();
  await waitForRenderedSqlFixDiff(preview);
  await expect(preview.getByRole("alert")).toHaveText(reason);
  await expect(
    preview.getByText("Read-only suggestion", { exact: true })
  ).toBeVisible();
  await expect(
    preview.getByRole("button", { name: "Apply to draft" })
  ).toHaveCount(0);
  await expect(
    preview.locator("[data-agent-action-group]").getByRole("button")
  ).toHaveText(["Close", recovery]);
  return { preview, view };
}

for (const width of [390, 1440]) {
  test(`a single-target diagnosis on an unchanged multi-target plan offers recovery instead of Apply at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env, {
      targets: [env.database, `${env.instance}/databases/hr_prod`],
    });
    const capture = captureSqlFixScreenshots(testInfo, width);
    try {
      const diagnostic = await openSqlFixDiagnostic({
        page,
        provider,
        env,
        fixture,
        width,
        expectReady: false,
      });
      const mutations = trackMutations(page);
      const reason =
        "Cannot apply: this fix's target databases do not match the current change.";
      await expect(
        diagnostic.response.getByText(reason, { exact: true })
      ).toBeVisible();
      await expect(diagnostic.review).toHaveCount(0);
      await expect(
        diagnostic.response.getByRole("button", {
          name: "Review current SQL",
          exact: true,
        })
      ).toBeEnabled();
      await capture(
        diagnostic.response,
        `sql-fix-partial-target-entry-${width}.png`,
        "Single-target diagnosis cannot apply to an unchanged multi-target change"
      );
      const currentUrl = page.url();
      const { preview, view } = await expectReadOnlyPreview(
        page,
        diagnostic.response,
        reason,
        "Review current SQL"
      );
      expect(page.url()).toBe(currentUrl);
      await capture(
        preview,
        `sql-fix-partial-target-preview-${width}.png`,
        "Partial target coverage keeps prepared SQL read-only without a disabled Apply button"
      );
      await preview
        .locator("[data-agent-action-group]")
        .getByRole("button", {
          name: "Close",
          exact: true,
        })
        .click();
      await expect(preview).toBeHidden();
      await expect(view).toBeFocused();
      await revealPlan(diagnostic);
      expect(
        await readEditor(
          page,
          diagnostic.changes.locator(".monaco-editor").first()
        )
      ).toBe(fixture.sql);
      await expect(diagnostic.editSql).toBeEnabled();
      expect(
        (await env.api.getPlan(fixture.plan)).specs?.[0]?.changeDatabaseConfig
          ?.targets
      ).toEqual([env.database, `${env.instance}/databases/hr_prod`]);
      expect(mutations).toEqual([]);
      expect(provider.calls).toBe(1);
    } finally {
      await fixture.cleanup();
    }
  });

  test(`exact SQL-fix cancel and apply only affect the unsaved editor at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    try {
      const diagnostic = await openSqlFixDiagnostic({
        page,
        provider,
        env,
        fixture,
        width,
      });
      const mutations = trackMutations(page);
      await diagnostic.review.click();
      const review = page.getByRole("dialog", {
        name: "Review SQL fix",
        exact: true,
      });
      await waitForRenderedSqlFixDiff(review);
      await review.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(review).toBeHidden();
      await expect(diagnostic.review).toBeFocused();
      await revealPlan(diagnostic);
      const editor = diagnostic.changes.locator(".monaco-editor").first();
      expect(await readEditor(page, editor)).toBe(fixture.sql);
      await expect(diagnostic.editSql).toBeEnabled();
      await expect(
        diagnostic.changes.getByRole("button", { name: "Save", exact: true })
      ).toHaveCount(0);

      await openAgent(page);
      await diagnostic.review.click();
      await waitForRenderedSqlFixDiff(review);
      await review
        .getByRole("button", { name: "Apply to draft", exact: true })
        .click();
      await expect(review).toBeHidden();
      await expectAgentMinimized(page);
      await expect(
        diagnostic.changes.getByRole("button", { name: "Save", exact: true })
      ).toBeEnabled();
      await expect(editor.locator("textarea.inputarea")).toBeFocused();
      expect(await readEditor(page, editor)).toBe(fixture.replacement);
      await capture(
        diagnostic.changes,
        `sql-fix-applied-draft-${width}.png`,
        "Accepted suggestion remains an unsaved native SQL editor draft"
      );
      await openAgent(page);
      await expect(
        diagnostic.response.getByText(
          "Cannot apply: the current SQL differs from the SQL used to prepare this fix.",
          { exact: true }
        )
      ).toBeVisible();
      await diagnostic.response
        .getByRole("button", {
          name: "Review current SQL",
          exact: true,
        })
        .click();
      await expectAgentMinimized(page);
      expect(await readEditor(page, editor)).toBe(fixture.replacement);
      expect(
        (await env.api.getPlan(fixture.plan)).specs?.[0]?.changeDatabaseConfig
          ?.sheet
      ).toBe(fixture.sheet);
      expect(mutations).toEqual([]);
      expect(provider.calls).toBe(1);
    } finally {
      await fixture.cleanup();
    }
  });

  test(`a different saved plan previews and recovers the original change at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    let otherPlan = "";
    try {
      const title = `SQL-fix recovery destination ${Date.now()}`;
      const sheet = await env.api.createSheet(
        env.project,
        `${fixture.sql}\n-- Another saved plan`
      );
      otherPlan = (
        await env.api.createPlan(env.project, title, [
          { id: "recovery-other-spec", targets: [env.database], sheet },
        ])
      ).name;
      await env.api.createDraftIssue(env.project, title, otherPlan);
      expect(
        await env.api.listPlans(env.project, `title == "${title}"`)
      ).toEqual([expect.objectContaining({ name: otherPlan })]);
      const diagnostic = await openSqlFixDiagnostic({
        page,
        provider,
        env,
        fixture,
        width,
      });
      const mutations = trackMutations(page);
      await revealPlan(diagnostic);
      await openSavedPlan(page, title, otherPlan);
      await openAgent(page);
      const reason =
        "Cannot apply: this fix belongs to a different plan or editor context.";
      await expect(
        diagnostic.response.getByText(reason, { exact: true })
      ).toBeVisible();
      const recover = diagnostic.response.getByRole("button", {
        name: "Open original change",
        exact: true,
      });
      await expect(recover).toHaveAttribute(
        "data-agent-primary-action",
        "true"
      );
      await expect(
        diagnostic.response.locator("[data-agent-primary-action]")
      ).toHaveCount(1);
      await expect(diagnostic.review).toHaveCount(0);
      await capture(
        diagnostic.response,
        `sql-fix-context-entry-${width}.png`,
        "Different plan context explains why the original change must be reopened"
      );
      const currentUrl = page.url();
      const { preview, view } = await expectReadOnlyPreview(
        page,
        diagnostic.response,
        reason,
        "Open original change"
      );
      expect(page.url()).toBe(currentUrl);
      await capture(
        preview,
        `sql-fix-context-preview-${width}.png`,
        "Original prepared SQL snapshots remain read-only on a different saved plan"
      );
      await preview
        .locator("[data-agent-action-group]")
        .getByRole("button", { name: "Close", exact: true })
        .click();
      await expect(preview).toBeHidden();
      await expect(view).toBeFocused();
      expect(page.url()).toBe(currentUrl);
      await recover.click();
      await expect(page).toHaveURL(
        new RegExp(`/${fixture.plan}/specs/${fixture.specId}$`)
      );
      await expectAgentMinimized(page);
      await diagnostic.planPage.expandSection("Changes");
      expect(
        await readEditor(
          page,
          diagnostic.changes.locator(".monaco-editor").first()
        )
      ).toBe(fixture.sql);
      await expect(diagnostic.editSql).toBeEnabled();
      await expect(
        diagnostic.changes.getByRole("button", { name: "Save", exact: true })
      ).toHaveCount(0);
      expect(
        (await env.api.getPlan(otherPlan)).specs?.[0]?.changeDatabaseConfig
          ?.sheet
      ).toBe(sheet);
      expect(mutations).toEqual([]);
      expect(provider.calls).toBe(1);
    } finally {
      if (otherPlan) await env.api.closePlan(otherPlan);
      await fixture.cleanup();
    }
  });

  test(`canceling original-change navigation preserves another plan's unsaved SQL and Agent at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    let otherPlan = "";
    try {
      const title = `SQL-fix protected draft ${Date.now()}`;
      const otherSql = `${fixture.sql}\n-- Another saved plan`;
      const sheet = await env.api.createSheet(env.project, otherSql);
      otherPlan = (
        await env.api.createPlan(env.project, title, [
          { id: "protected-other-spec", targets: [env.database], sheet },
        ])
      ).name;
      await env.api.createDraftIssue(env.project, title, otherPlan);
      expect(
        await env.api.listPlans(env.project, `title == "${title}"`)
      ).toEqual([expect.objectContaining({ name: otherPlan })]);
      const diagnostic = await openSqlFixDiagnostic({
        page,
        provider,
        env,
        fixture,
        width,
      });
      const mutations = trackMutations(page);
      await revealPlan(diagnostic);
      await openSavedPlan(page, title, otherPlan);
      await diagnostic.planPage.expandSection("Changes");
      await diagnostic.editSql.click();
      const editor = diagnostic.changes.locator(".monaco-editor").first();
      const draft = `${otherSql}\n-- Keep this unsaved edit`;
      await replaceEditor(page, editor, draft);
      const sourceUrl = page.url();
      await openAgent(page);
      const recover = diagnostic.response.getByRole("button", {
        name: "Open original change",
        exact: true,
      });
      await recover.click();
      const guard = page.getByRole("alertdialog", {
        name: "Leave without saving?",
        exact: true,
      });
      await expect(guard).toBeVisible();
      expect(
        await guard.evaluate(
          (node) =>
            node.closest<HTMLElement>("[data-bb-layer-family]")?.dataset
              .bbLayerFamily
        )
      ).toBe("agent");
      await capture(
        page.locator("body"),
        `sql-fix-leave-guard-${width}.png`,
        "The unsaved-edit guard must remain actionable while Agent is open"
      );
      await guard.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(guard).toBeHidden();
      await expect(
        diagnostic.agent.getByRole("button", {
          name: "Minimize",
          exact: true,
        })
      ).toBeVisible();
      expect(page.url()).toBe(sourceUrl);
      await diagnostic.agent
        .getByRole("button", { name: "Minimize", exact: true })
        .click();
      expect(await readEditor(page, editor)).toBe(draft);
      await expect(
        diagnostic.changes.getByRole("button", { name: "Save", exact: true })
      ).toBeEnabled();
      await clickPlansNavigation(page);
      await expect(guard).toBeVisible();
      expect(
        await guard.evaluate(
          (node) =>
            node.closest<HTMLElement>("[data-bb-layer-family]")?.dataset
              .bbLayerFamily
        )
      ).toBe("overlay");
      await guard.getByRole("button", { name: "Cancel", exact: true }).click();
      await expect(guard).toBeHidden();
      expect(page.url()).toBe(sourceUrl);
      const mobileNavigation = page.getByRole("dialog", {
        name: "Navigation",
        exact: true,
      });
      if (await mobileNavigation.isVisible()) {
        await page.keyboard.press("Escape");
        await expect(mobileNavigation).toBeHidden();
      }
      await openAgent(page);
      await expect(recover).toBeEnabled();
      await expect(
        diagnostic.response.getByRole("button", {
          name: "View suggestion",
          exact: true,
        })
      ).toBeEnabled();
      await capture(
        diagnostic.response,
        `sql-fix-canceled-recovery-${width}.png`,
        "Canceled leave navigation leaves the diagnostic and recovery commands available"
      );
      expect(
        (await env.api.getPlan(otherPlan)).specs?.[0]?.changeDatabaseConfig
          ?.sheet
      ).toBe(sheet);
      expect(mutations).toEqual([]);
      expect(provider.calls).toBe(1);
    } finally {
      if (otherPlan) await env.api.closePlan(otherPlan);
      await fixture.cleanup();
    }
  });

  test(`discarding another plan's unsaved SQL completes original-change recovery at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    let otherPlan = "";
    try {
      const title = `SQL-fix discarded draft ${Date.now()}`;
      const otherSql = `${fixture.sql}\n-- Another saved plan`;
      const sheet = await env.api.createSheet(env.project, otherSql);
      otherPlan = (
        await env.api.createPlan(env.project, title, [
          {
            id: "discarded-other-spec",
            targets: [env.database],
            sheet,
          },
        ])
      ).name;
      await env.api.createDraftIssue(env.project, title, otherPlan);
      expect(
        await env.api.listPlans(env.project, `title == "${title}"`)
      ).toEqual([expect.objectContaining({ name: otherPlan })]);
      const diagnostic = await openSqlFixDiagnostic({
        page,
        provider,
        env,
        fixture,
        width,
      });
      const mutations = trackMutations(page);
      await revealPlan(diagnostic);
      await openSavedPlan(page, title, otherPlan);
      await diagnostic.planPage.expandSection("Changes");
      await diagnostic.editSql.click();
      const editor = diagnostic.changes.locator(".monaco-editor").first();
      await replaceEditor(
        page,
        editor,
        `${otherSql}\n-- Discard this local edit`
      );
      await openAgent(page);
      await diagnostic.response
        .getByRole("button", {
          name: "Open original change",
          exact: true,
        })
        .click();
      const guard = page.getByRole("alertdialog", {
        name: "Leave without saving?",
        exact: true,
      });
      await expect(guard).toBeVisible();
      expect(
        await guard.evaluate(
          (node) =>
            node.closest<HTMLElement>("[data-bb-layer-family]")?.dataset
              .bbLayerFamily
        )
      ).toBe("agent");
      await capture(
        page.locator("body"),
        `sql-fix-discard-guard-${width}.png`,
        "The Agent-initiated leave guard exposes Discard without manually minimizing Agent"
      );
      await guard
        .getByRole("button", { name: "Discard changes", exact: true })
        .click();
      await expect(guard).toBeHidden();
      await expect(page).toHaveURL(
        new RegExp(`/${fixture.plan}/specs/${fixture.specId}$`)
      );
      await expectAgentMinimized(page);
      await diagnostic.planPage.expandSection("Changes");
      expect(
        await readEditor(
          page,
          diagnostic.changes.locator(".monaco-editor").first()
        )
      ).toBe(fixture.sql);
      await expect(diagnostic.editSql).toBeEnabled();
      await expect(
        diagnostic.changes.getByRole("button", { name: "Save", exact: true })
      ).toHaveCount(0);
      await capture(
        page.locator("body"),
        `sql-fix-discard-destination-${width}.png`,
        "Accepted Discard returns to the original saved change and minimizes Agent"
      );
      expect(
        (await env.api.getPlan(fixture.plan)).specs?.[0]?.changeDatabaseConfig
          ?.sheet
      ).toBe(fixture.sheet);
      expect(
        (await env.api.getPlan(otherPlan)).specs?.[0]?.changeDatabaseConfig
          ?.sheet
      ).toBe(sheet);
      expect(mutations).toEqual([]);
      expect(provider.calls).toBe(1);
    } finally {
      if (otherPlan) await env.api.closePlan(otherPlan);
      await fixture.cleanup();
    }
  });

  test(`saved revision, target, and removed-change mismatches remain read-only at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureSqlFixScreenshots(testInfo, width);
    try {
      const diagnostic = await openSqlFixDiagnostic({
        page,
        provider,
        env,
        fixture,
        width,
      });
      const mutations = trackMutations(page);
      await revealPlan(diagnostic);
      const revisionSql = `${fixture.sql}\n-- A newer saved revision`;
      const newerSheet = await env.api.createSheet(env.project, revisionSql);
      const scenarios = [
        {
          name: "revision",
          specId: fixture.specId,
          sheet: newerSheet,
          target: env.database,
          sql: revisionSql,
          reason:
            "Cannot apply: this fix was prepared from a different SQL revision.",
          recovery: "Review current SQL",
        },
        {
          name: "targets",
          specId: fixture.specId,
          sheet: fixture.sheet,
          target: `${env.instance}/databases/hr_prod`,
          sql: fixture.sql,
          reason:
            "Cannot apply: this fix's target databases do not match the current change.",
          recovery: "Review current SQL",
        },
        {
          name: "spec",
          specId: "replacement-sql-fix-spec",
          sheet: fixture.sheet,
          target: env.database,
          sql: fixture.sql,
          reason:
            "Cannot apply: the SQL change used to prepare this fix no longer matches the current editor.",
          recovery: "Open original change",
        },
      ];
      for (const scenario of scenarios) {
        await env.api.updatePlanSpecs(fixture.plan, [
          {
            id: scenario.specId,
            changeDatabaseConfig: {
              targets: [scenario.target],
              sheet: scenario.sheet,
            },
          },
        ]);
        await openAgent(page);
        await expect(
          diagnostic.response.getByText(scenario.reason, { exact: true })
        ).toBeVisible({ timeout: 30_000 });
        const recover = diagnostic.response.getByRole("button", {
          name: scenario.recovery,
          exact: true,
        });
        await expect(recover).toBeEnabled();
        await expect(diagnostic.review).toHaveCount(0);
        await capture(
          diagnostic.response,
          `sql-fix-${scenario.name}-entry-${width}.png`,
          `Saved ${scenario.name} mismatch explains recovery before the suggestion action`
        );
        const currentUrl = page.url();
        const { preview } = await expectReadOnlyPreview(
          page,
          diagnostic.response,
          scenario.reason,
          scenario.recovery
        );
        expect(page.url()).toBe(currentUrl);
        await capture(
          preview,
          `sql-fix-${scenario.name}-preview-${width}.png`,
          `Saved ${scenario.name} mismatch exposes only the original snapshots and recovery`
        );
        await preview
          .getByRole("button", { name: scenario.recovery, exact: true })
          .click();
        await expect(preview).toBeHidden();
        await expectAgentMinimized(page);
        await diagnostic.planPage.expandSection("Changes");
        const editor = diagnostic.changes.locator(".monaco-editor").first();
        await expect(editor).toBeVisible();
        expect(await readEditor(page, editor)).toBe(scenario.sql);
        await expect(diagnostic.editSql).toBeEnabled();
        await expect(
          diagnostic.changes.getByRole("button", { name: "Save", exact: true })
        ).toHaveCount(0);
        expect((await env.api.getPlan(fixture.plan)).specs).toEqual([
          expect.objectContaining({
            id: scenario.specId,
            changeDatabaseConfig: expect.objectContaining({
              targets: [scenario.target],
              sheet: scenario.sheet,
            }),
          }),
        ]);
      }
      expect(mutations).toEqual([]);
      expect(provider.calls).toBe(1);
    } finally {
      await fixture.cleanup();
    }
  });
}
