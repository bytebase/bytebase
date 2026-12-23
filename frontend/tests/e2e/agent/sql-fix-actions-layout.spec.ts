import type { Locator, Page } from "@playwright/test";
import {
  answer,
  expect,
  test,
} from "../agent-token-budget/token-budget.fixture";
import { loadTestEnv } from "../framework/env";
import { PlanDetailPage } from "../plan-detail/plan-detail.page";
import {
  expectAgentActionAppearance,
  expectAgentResponseActionAlignment,
  expectCompactAgentResponseAction,
  expectTrailingAgentViewIcon,
} from "./agent-action-appearance";
import {
  captureSqlFixScreenshots as captureScreenshots,
  createSqlFixFixture,
  waitForRenderedSqlFixDiff as waitForRenderedDiff,
} from "./sql-fix-helpers";

test.setTimeout(180_000);

async function assertDialogActionLayout(
  page: Page,
  dialog: Locator,
  buttonLabels: string[]
) {
  const actions = dialog.locator("[data-agent-action-group]");
  await expect(actions).toHaveCount(1);
  await expect(actions.getByRole("button")).toHaveText(buttonLabels);
  const geometry = await actions.evaluate((node) => {
    const bounds = node.getBoundingClientRect();
    const previous = node.previousElementSibling?.getBoundingClientRect();
    const style = getComputedStyle(node);
    const buttons = Array.from(node.querySelectorAll("button"));
    return {
      final: node.parentElement?.lastElementChild === node,
      top: bounds.top,
      right: bounds.right,
      bottom: bounds.bottom,
      previousBottom: previous?.bottom,
      flexWrap: style.flexWrap,
      rowGap: style.rowGap,
      columnGap: style.columnGap,
      buttons: buttons.map((button) => {
        const rect = button.getBoundingClientRect();
        return {
          left: rect.left,
          right: rect.right,
          top: rect.top,
          bottom: rect.bottom,
          width: rect.width,
          overflow: button.scrollWidth - button.clientWidth,
        };
      }),
    };
  });
  const dialogBounds = await dialog.boundingBox();
  expect(dialogBounds).not.toBeNull();
  const viewport = page.viewportSize()!;
  expect(dialogBounds!.x).toBeGreaterThanOrEqual(0);
  expect(dialogBounds!.x + dialogBounds!.width).toBeLessThanOrEqual(
    viewport.width + 1
  );
  expect(dialogBounds!.y).toBeGreaterThanOrEqual(0);
  expect(dialogBounds!.y + dialogBounds!.height).toBeLessThanOrEqual(
    viewport.height + 1
  );
  expect(geometry.final).toBe(true);
  expect(geometry.flexWrap).toBe("wrap");
  expect(geometry.rowGap).toBe("8px");
  expect(geometry.columnGap).toBe("8px");
  expect(geometry.previousBottom).toBeDefined();
  expect(geometry.top).toBeGreaterThanOrEqual(geometry.previousBottom! - 1);
  expect(geometry.bottom).toBeLessThanOrEqual(
    dialogBounds!.y + dialogBounds!.height + 1
  );
  const last = geometry.buttons.at(-1)!;
  expect(Math.abs(last.right - geometry.right)).toBeLessThanOrEqual(1);
  for (const button of geometry.buttons) {
    expect(button.left).toBeGreaterThanOrEqual(dialogBounds!.x - 1);
    expect(button.right).toBeLessThanOrEqual(geometry.right + 1);
    expect(button.top).toBeGreaterThanOrEqual(geometry.top - 1);
    expect(button.bottom).toBeLessThanOrEqual(geometry.bottom + 1);
    expect(button.width).toBeGreaterThan(0);
    expect(button.overflow).toBeLessThanOrEqual(1);
  }
  const rows = new Map<number, number>();
  for (const button of geometry.buttons) {
    const center = Math.round((button.top + button.bottom) / 2);
    rows.set(center, Math.max(rows.get(center) ?? 0, button.right));
  }
  for (const right of rows.values()) {
    expect(Math.abs(right - geometry.right)).toBeLessThanOrEqual(1);
  }
  for (const command of await actions.getByRole("button").all()) {
    await expect(command).toHaveCSS("font-size", "14px");
    await expect(command).toHaveCSS("line-height", "20px");
    await expect(command).toHaveCSS("min-height", "36px");
    await expect(command).toHaveCSS("padding-top", "6px");
    await expect(command).toHaveCSS("padding-bottom", "6px");
    await expect(command).toHaveCSS("column-gap", "8px");
  }
}

async function assertResponseActionLayout(
  response: Locator,
  reason: Locator,
  recovery: Locator
) {
  const actions = recovery.locator(
    "xpath=ancestor::*[@data-slot='alert-actions'][1]"
  );
  const alert = response.getByRole("alert");
  await expect(alert.locator("[data-slot='alert-actions']")).toHaveCount(1);
  await expectAgentResponseActionAlignment(recovery);
  await expect(actions.getByRole("button")).toHaveText([
    "View suggestion",
    "Review current SQL",
  ]);
  const geometry = await actions.evaluate((node) => {
    const bounds = node.getBoundingClientRect();
    const style = getComputedStyle(node);
    return {
      final: node.parentElement?.lastElementChild === node,
      left: bounds.left,
      right: bounds.right,
      top: bounds.top,
      flexWrap: style.flexWrap,
      rowGap: style.rowGap,
      columnGap: style.columnGap,
      owner: node.closest("[role='alert']")?.getBoundingClientRect().toJSON(),
      buttons: Array.from(node.querySelectorAll("button"), (button) => {
        const rect = button.getBoundingClientRect();
        return {
          left: rect.left,
          right: rect.right,
          top: rect.top,
          bottom: rect.bottom,
          overflow: button.scrollWidth - button.clientWidth,
        };
      }),
    };
  });
  const responseBounds = (await response.boundingBox())!;
  const reasonBounds = (await reason.boundingBox())!;
  const alertBounds = (await alert.boundingBox())!;
  expect(geometry.owner).toBeDefined();
  expect(geometry.owner!.left).toBe(alertBounds.x);
  expect(geometry.final).toBe(true);
  expect(geometry.flexWrap).toBe("wrap");
  expect(geometry.rowGap).toBe("8px");
  expect(geometry.columnGap).toBe("8px");
  expect(geometry.top).toBeGreaterThanOrEqual(
    reasonBounds.y + reasonBounds.height - 1
  );
  expect(geometry.left).toBeGreaterThanOrEqual(responseBounds.x - 1);
  expect(geometry.right).toBeLessThanOrEqual(
    responseBounds.x + responseBounds.width + 1
  );
  expect(geometry.left).toBeGreaterThan(alertBounds.x);
  expect(geometry.right).toBeLessThan(alertBounds.x + alertBounds.width);
  const rows = new Map<number, number>();
  for (const button of geometry.buttons) {
    expect(button.left).toBeGreaterThanOrEqual(geometry.left - 1);
    expect(button.right).toBeLessThanOrEqual(geometry.right + 1);
    expect(button.overflow).toBeLessThanOrEqual(1);
    const center = Math.round((button.top + button.bottom) / 2);
    rows.set(center, Math.min(rows.get(center) ?? Infinity, button.left));
  }
  for (const left of rows.values()) {
    expect(Math.abs(left - geometry.left)).toBeLessThanOrEqual(1);
  }
}

for (const width of [320, 390, 1440]) {
  test(`runtime SQL-fix ready and stale actions fit at ${width}px`, async ({
    page,
    provider,
  }, testInfo) => {
    const env = loadTestEnv();
    const fixture = await createSqlFixFixture(env);
    const capture = captureScreenshots(testInfo, width);
    try {
      await page.setViewportSize({ width, height: 900 });
      await page.addInitScript(() => {
        localStorage.setItem("bb.language", "en-US");
        localStorage.setItem("bb.release", JSON.stringify({
          ignoreRemindModalTillNextRelease: true,
          nextCheckTs: Date.now() + 86_400_000,
        }));
      });
      provider.respond(answer(
        10,
        `Add NOT NULL to the proposed column. No statements were executed.\n\n\`\`\`sql replacement\n${fixture.replacement}\n\`\`\``
      ));
      const planPage = new PlanDetailPage(page, env.baseURL);
      await planPage.goto(
        env.project.split("/").at(-1)!,
        fixture.plan.split("/").at(-1)!
      );
      await planPage.dismissModals();
      await planPage.expandSection("Changes");
      const changes = page.locator("#plan-phase-changes");
      const editSql = changes
        .getByRole("button", { name: "Edit", exact: true })
        .filter({ hasText: /^Edit$/ });
      await expect(editSql).toBeEnabled();
      await changes.getByTestId("plan-check-row").getByRole("button").first().click();
      const checks = page.getByRole("dialog", { name: "Checks", exact: true });
      await expect(checks).toBeVisible();
      const effectfulCalls: string[] = [];
      page.on("request", (request) => {
        const path = new URL(request.url()).pathname;
        if (
          ["PATCH", "PUT", "DELETE"].includes(request.method()) ||
          (request.method() === "POST" &&
            /\/(?:Create|Update|Delete|Undelete|BatchRun|BatchCancel|Run|Approve|Reject|Query|Export|AdminExecute)[^/]*$/.test(path))
        ) {
          effectfulCalls.push(`${request.method()} ${path}`);
        }
      });
      await checks.getByRole("button", { name: "Ask Agent", exact: true }).click();
      const agent = page.locator("[data-agent-window]");
      const review = agent.locator("[data-agent-action-review-sql-fix]");
      await expect(review).toBeEnabled({ timeout: 30_000 });
      await expectAgentActionAppearance(review, "primary");
      await expectCompactAgentResponseAction(review);
      await review.click();
      const dialog = page.getByRole("dialog", {
        name: "Review SQL fix",
        exact: true,
      });
      await expect(dialog).toBeVisible();
      await waitForRenderedDiff(dialog);
      const apply = dialog.getByRole("button", {
        name: "Apply to draft",
        exact: true,
      });
      await expect(apply).toBeEnabled();
      await expect(dialog.getByRole("alert")).toHaveCount(0);
      await assertDialogActionLayout(page, dialog, ["Cancel", "Apply to draft"]);
      await page.mouse.move(0, 0);
      await capture(dialog, `sql-fix-ready-${width}.png`, "Runtime SQL-fix review ready to apply to unsaved draft");
      await dialog.getByRole("button", { name: "Cancel", exact: true }).click();

      await agent.getByRole("button", { name: "Minimize", exact: true }).click();
      await checks.getByRole("button", { name: "Close", exact: true }).click();
      await expect(checks).toBeHidden();
      await planPage.expandSection("Changes");
      await editSql.click();
      const editor = changes.locator(".monaco-editor").first();
      await expect(editor).toBeVisible();
      await editor.click();
      await page.keyboard.press("Control+a");
      const changedSql = `${fixture.sql}\n-- Changed locally after diagnosis`;
      await page.keyboard.insertText(changedSql);
      await expect(editor.locator(".view-lines")).toContainText("Changed locally after diagnosis");
      await expect(changes.getByRole("button", { name: "Save", exact: true })).toBeEnabled();

      await page
        .getByRole("button", { name: "Agent", exact: true })
        .and(page.locator("[data-agent-window]"))
        .click();
      const response = agent.locator("[data-agent-answer]").filter({
        hasText: "Add NOT NULL to the proposed column.",
      });
      const staleMessage =
        "Cannot apply: the current SQL differs from the SQL used to prepare this fix.";
      const reason = response.getByText(staleMessage, { exact: true });
      const recovery = response.locator("[data-agent-action-recover-sql-fix]");
      const view = response.locator("[data-agent-action-view-sql-fix]");
      await expect(reason).toBeVisible();
      await expect(review).toHaveCount(0);
      await expect(recovery).toBeEnabled();
      await expect(recovery).toHaveAttribute("data-agent-primary-action", "true");
      await expect(response.locator("[data-agent-primary-action]")).toHaveCount(1);
      await expect(view).toBeEnabled();
      await assertResponseActionLayout(response, reason, recovery);
      await expectAgentActionAppearance(recovery, "primary");
      await expectAgentActionAppearance(view, "secondary-outline");
      await expectCompactAgentResponseAction(recovery);
      await expectCompactAgentResponseAction(view);
      await expectTrailingAgentViewIcon(view);
      const iconOffset = await view.locator("svg").evaluate((icon) => {
        const child = icon.getBoundingClientRect();
        const button = icon.parentElement!.getBoundingClientRect();
        return Math.abs((child.top + child.bottom - button.top - button.bottom) / 2);
      });
      expect(iconOffset).toBeLessThanOrEqual(1);
      await page.mouse.move(0, 0);
      await capture(response, `sql-fix-stale-entry-${width}.png`, "Stale SQL-fix response explains the mismatch before View suggestion and Review current SQL");

      const sourceUrl = page.url();
      await view.click();
      const preview = page.getByRole("dialog", {
        name: "View suggestion",
        exact: true,
      });
      await expect(preview).toBeVisible();
      await waitForRenderedDiff(preview);
      await expect(preview.getByRole("alert")).toContainText(staleMessage);
      await expect(preview.getByRole("button", {
        name: "Apply to draft",
        exact: true,
      })).toHaveCount(0);
      await expect(preview.getByRole("button", {
        name: "Cancel",
        exact: true,
      })).toHaveCount(0);
      await expect(preview.getByRole("button", {
        name: "Review current SQL",
        exact: true,
      })).toBeEnabled();
      await expect(preview.locator(".monaco-diff-editor")).not.toContainText(
        "Changed locally after diagnosis"
      );
      await assertDialogActionLayout(page, preview, ["Close", "Review current SQL"]);
      await page.mouse.move(0, 0);
      await capture(preview, `sql-fix-stale-${width}.png`, "Read-only prepared SQL snapshots with Close and Review current SQL, without Apply");
      await preview.locator("[data-agent-action-group]").getByRole("button", {
        name: "Close",
        exact: true,
      }).click();
      await expect(preview).toBeHidden();
      await expect(view).toBeFocused();
      await expect(agent).toBeVisible();
      expect(page.url()).toBe(sourceUrl);
      await expect(editor.locator(".view-lines")).toContainText(
        "Changed locally after diagnosis"
      );
      await expect(changes.getByRole("button", {
        name: "Save",
        exact: true,
      })).toBeEnabled();
      expect(provider.calls).toBe(1);
      expect(effectfulCalls).toEqual([]);
      const persisted = await env.api.getPlan(fixture.plan);
      expect(persisted.specs?.[0]?.changeDatabaseConfig?.sheet).toBe(fixture.sheet);
    } finally {
      await fixture.cleanup();
    }
  });
}
