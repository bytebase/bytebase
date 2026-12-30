import { expect, test } from "@playwright/test";
import { loadTestEnv } from "../framework/env";
import { SqlEditorPage } from "../sql-editor/sql-editor.page";

test("Edit Labels keeps the footer stable and the draft editable after a failed save", async ({
  page,
}) => {
  const env = loadTestEnv();
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  let requests = 0;
  await page.route("**/BatchUpdateDatabases", async (route) => {
    requests++;
    await pending;
    await route.fulfill({
      status: 503,
      json: { code: "unavailable", message: "Test failure" },
    });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${env.baseURL}/${env.project}/databases`);
  await page
    .getByRole("row")
    .filter({ hasText: env.databaseId })
    .first()
    .getByRole("checkbox")
    .first()
    .click();
  await page.getByText("Edit Labels", { exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Edit Labels" });
  const button = (name: string) =>
    dialog.getByRole("button", { name, exact: true });
  await dialog.getByPlaceholder("Key", { exact: true }).fill("region");
  await dialog.getByPlaceholder("Value", { exact: true }).fill("west");
  await expect(button("Add label")).toHaveCSS("height", "32px");
  await expect(button("Add label")).toHaveCSS("width", "32px");
  await button("Add label").click();
  await page.evaluate(() => document.fonts.ready);
  const update = button("Update");
  const before = await update.boundingBox();
  try {
    await update.click();
    await expect.poll(() => requests).toBe(1);
    await expect(button("Updating")).toBeDisabled();
    expect(await button("Updating").boundingBox()).toEqual(before);
    await page.keyboard.press("Escape");
    await expect(dialog).toBeVisible();
  } finally {
    release();
  }
  await expect(
    dialog.getByRole("alert").filter({ hasText: "Couldn't update labels" })
  ).toBeVisible();
  await expect(button("Remove label region")).toBeEnabled();
  await expect(update).toBeEnabled();
  await expect(page.getByText(/Test failure/)).toHaveCount(0);
  expect(requests).toBe(1);
  await update.click({ timeout: 2000 });
  await expect.poll(() => requests).toBe(2);
});

test("approval actions have square targets and keyboard tooltips naming the step", async ({
  page,
}) => {
  await page.goto(`${loadTestEnv().baseURL}/custom-approval`);
  await page
    .getByRole("button", { name: "Create", exact: true })
    .first()
    .click();
  const dialog = page.getByRole("dialog");
  const add = dialog.getByRole("button", { name: "Add node" });
  await add.click();
  await add.click();
  for (const name of ["Move step 2 up", "Move step 2 down", "Delete step 2"]) {
    const control = dialog.getByRole("button", { name });
    await expect(control).toHaveCSS("width", "28px");
    await expect(control).toHaveCSS("height", "28px");
  }
  const move = dialog.getByRole("button", { name: "Move step 2 up" });
  await dialog.getByRole("button", { name: "Delete step 2" }).press("Shift+Tab");
  await expect(move).toBeFocused();
  await expect(
    page.getByText("Move step 2 up", { exact: true })
  ).toBeVisible();
});

for (const width of [390, 1440]) {
  test(`SQL split commands stay visible and restore focus at ${width}px`, async ({
    page,
  }) => {
    const env = loadTestEnv();
    await page.setViewportSize({ width, height: 900 });
    const editor = new SqlEditorPage(page, env.baseURL);
    await editor.gotoWithDb(
      env.project.split("/").pop()!,
      env.instanceId,
      env.databaseId
    );
    const run = page.getByRole("button", { name: "Run", exact: true });
    const settings = page.getByRole("button", {
      name: "Query settings",
      exact: true,
    });
    await expect(run).toBeDisabled();
    await expect(settings).toBeEnabled();
    await editor.runPreparedQuery("SELECT 1 AS button_test;");
    const filter = page.getByRole("textbox", {
      name: "Filter results",
      exact: true,
    });
    await expect(filter).toBeInViewport({ ratio: 1 });
    await filter.press("Tab");
    await expect(page.getByRole("radio", { name: "Table view" })).toBeFocused();
    await run.focus();
    await page.keyboard.press("Tab");
    await expect(settings).toBeFocused();
    await settings.press("Enter");
    await expect(settings).toHaveAttribute("aria-expanded", "true");
    await page.keyboard.press("Escape");
    await expect(settings).toHaveAttribute("aria-expanded", "false");
    await expect(settings).toBeFocused();
    const copy = page.getByRole("button", { name: "Copy all", exact: true });
    const format = page.getByRole("button", { name: "Choose copy format" });
    await expect(format).toBeInViewport({ ratio: 1 });
    await expect(copy).toBeInViewport({ ratio: 1 });
    const a = await copy.boundingBox();
    const b = await format.boundingBox();
    expect(a!.y).toEqual(b!.y);
    expect(a!.height).toEqual(b!.height);
    expect(b!.width).toEqual(b!.height);
    await format.press("Enter");
    await expect(page.getByRole("menu")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(format).toBeFocused();
  });
}
