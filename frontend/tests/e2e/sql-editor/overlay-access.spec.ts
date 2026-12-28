import { expect, type Locator, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";

async function checkDialog(dialog: Locator, desktopWidth: number) {
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 844, height: 390 },
    { width: 390, height: 844 },
  ]) {
    await dialog.page().setViewportSize(viewport);
    await expect(dialog).toHaveCSS("width", `${Math.min(desktopWidth, viewport.width - 32)}px`);
    await expect.poll(() => dialog.evaluate((el) =>
      el.scrollWidth <= el.clientWidth &&
      el.getBoundingClientRect().top >= 16 &&
      el.getBoundingClientRect().bottom <= innerHeight - 16
    )).toBe(true);
  }
}

test("preview and save keep their actions accessible and Escape only dismisses the folder picker", async ({ page }) => {
  const env = loadTestEnv();
  // Keep the draft local even when the autosave debounce elapses on slow CI.
  await page.route("**/bytebase.v1.SavedQueryService/CreateSavedQuery*", route => route.abort());
  await page.goto(`${env.baseURL}/sql-editor/${env.database}`);
  await page.locator('input[type="file"][accept*=".sql"]').first().setInputFiles({
    name: "preview.sql",
    mimeType: "application/sql",
    buffer: Buffer.from(`SELECT '${"a".repeat(200)}';`),
  });
  const preview = page.getByRole("dialog", { name: "Preview" });
  await checkDialog(preview, 576);
  await preview.getByRole("button", { name: "Confirm" }).click();
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "Save", exact: true }).click();
  const save = page.getByRole("dialog", { name: "Save query" });
  await checkDialog(save, 512);
  const title = save.getByRole("textbox").first();
  const folder = save.getByTestId("folder-input");
  await title.fill("Revenue report");
  await folder.fill("Reports/Monthly");
  const picker = page.getByRole("dialog", { name: "", exact: true });
  await expect(picker).toBeVisible();
  await expect(folder).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(picker).toBeHidden();
  await expect(folder).toBeFocused();
  await expect(title).toHaveValue("Revenue report");
  await expect(folder).toHaveValue("Reports / Monthly");
  await folder.click();
  await page.keyboard.press("Tab");
  await expect(save.getByRole("button", { name: "Close" })).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(folder).toBeFocused();
  await title.click();
  await expect(title).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(save).toBeHidden();

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "Saved queries", exact: true }).click();
  const close = page.getByTestId("saved-query-tree").getByRole("button", { name: "Close tab: Untitled" });
  const warnings: string[] = [];
  page.on("dialog", async dialog => {
    warnings.push(dialog.type());
    await dialog.dismiss();
  });
  for (const key of ["Enter", "Space"]) {
    await close.press(key);
    await expect(close).toBeFocused();
  }
  expect(warnings).toEqual(["confirm", "confirm"]);
});

test("an expiring role leaves both reminder actions reachable", async ({ page }) => {
  const env = loadTestEnv();
  await env.api.login(env.adminEmail, env.adminPassword);
  const project = await env.api.createProject(`e2e-reminder-${Date.now()}`, "Role reminder");
  try {
    const tomorrow = new Date(Date.now() + 86400000).toISOString();
    await env.api.appendProjectBinding(project.name, "roles/sqlEditorUser", [`user:${env.adminEmail}`], {
      expression: `request.time < timestamp("${tomorrow}")`,
    });
    await page.goto(`${env.baseURL}/sql-editor/${project.name}`);
    const reminder = page.getByRole("dialog", { name: "Role expiration reminder" });
    await checkDialog(reminder, 480);
    await reminder.getByRole("button", { name: "Go to the project page" }).click({ trial: true });
    await reminder.getByRole("button", { name: "Dismiss" }).click();
    await expect(reminder).toBeHidden();
  } finally {
    await env.api.deleteProject(project.name);
  }
});
